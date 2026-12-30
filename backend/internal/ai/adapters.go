package ai

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Binding is an immutable assignment. The transport owns the credential,
// recipient, retry options and model, even for native providers.
type Binding struct {
	inherits []string
	route
	data []string
}

// Allows reports whether this assignment permits a data category.
func (b Binding) Allows(field string) bool { return slices.Contains(b.data, field) }

// Profile returns a copy of the configured model options.
func (b Binding) Profile() Profile { return b.profile }

// Recipient identifies the origin without private path segments.
func (b Binding) Recipient() string { return origin(b.target.Endpoint) }

// Model describes the effective member-visible model.
func (b Binding) Model() config.CaptureModel {
	return config.CaptureModel{Provider: b.target.Provider, Model: b.profile.Model, Vision: b.profile.Vision && b.Allows(FeaturePhotos) || b.feature == FeatureInvoice || b.feature == FeatureOdometer}
}

var pathModel = regexp.MustCompile(`^[@a-zA-Z0-9_-][a-zA-Z0-9_.@-]*(/[@a-zA-Z0-9_-][a-zA-Z0-9_.@-]*)+$`)

func (b Binding) contract() contract { return contracts[b.target.Provider] }

// variant is the operation in the request format the profile selects.
func (b Binding) variant() string { return variant(b.profile.Operation, b.profile.Format) }

func (b Binding) dialect() string { return b.contract().dialects[b.variant()] }

// unwrap accepts a reply with or without the provider's REST envelope.
func unwrap(raw []byte) ([]byte, error) {
	var envelope struct {
		Success *bool
		Result  json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, errProtocol
	}
	if envelope.Success == nil {
		return raw, nil
	}
	if !*envelope.Success || len(envelope.Result) == 0 {
		return nil, errProtocol
	}
	return envelope.Result, nil
}

func (b Binding) endpoint() (string, error) {
	path := b.contract().route(b.variant())
	if strings.Contains(path, "{model}") {
		if !pathModel.MatchString(b.profile.Model) {
			return "", ErrInvalid
		}
		path = strings.ReplaceAll(path, "{model}", b.profile.Model)
	}
	return b.target.Endpoint + path, nil
}

func (b Binding) invoke(ctx context.Context, payload []byte, limit int64, res *Reservation) ([]byte, error) {
	endpoint, err := b.endpoint()
	if err != nil {
		return nil, err
	}

	return b.request(ctx, outbound{operation: b.profile.Operation, endpoint: endpoint, sdk: b.viaSDK(), payload: payload, limit: limit}, res)
}

func (b Binding) payload(ctx context.Context, m map[string]any) ([]byte, error) {
	raw, err := b.body(m)
	if err != nil {
		return nil, err
	}
	return b.invoke(ctx, raw, 16<<20, nil)
}

func (b Binding) viaSDK() bool { return slices.Contains(b.contract().sdk, b.variant()) }

func (b Binding) body(m map[string]any) ([]byte, error) {
	maps.Copy(m, b.contract().extra)
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, ErrInvalid
	}
	return raw, nil
}

// Text returns an encoder scoped to this revision.
func (b Binding) Text() embed.Provider { return textEncoder{b} }

type textEncoder struct{ Binding }

func (textEncoder) ManagesIndexTimeout() {}

func (t textEncoder) Name() string  { return t.target.Provider }
func (t textEncoder) Model() string { return t.profile.Model }
func (t textEncoder) Dimensions() int {
	if t.profile.Truncate > 0 {
		return t.profile.Truncate
	}
	return t.profile.Dimensions
}
func (t textEncoder) MaxBatchSize() int { return t.profile.BatchSize }
func (t textEncoder) DefaultMinScore() float64 {
	if t.profile.Threshold > 0 {
		return t.profile.Threshold
	}
	return .4
}
func (t textEncoder) SupportsMRL() bool { return false }
func (t textEncoder) EmbedQuery(ctx context.Context, q string) ([]float32, error) {
	if !t.Allows(fieldQuery) {
		return nil, ErrPolicy
	}
	vec, err := t.encode(ctx, []string{t.profile.QueryPrefix + q}, t.profile.QueryTask)
	if err != nil {
		return nil, err
	}
	return vec[0], nil
}
func (t textEncoder) EmbedDocuments(ctx context.Context, docs []string) ([][]float32, error) {
	return t.encode(ctx, docs, t.profile.DocumentTask)
}
func (t textEncoder) encode(ctx context.Context, docs []string, task string) ([][]float32, error) {
	p := t.profile
	if p.Operation != opEmbed || len(docs) < 1 || len(docs) > p.BatchSize {
		return nil, ErrInvalid
	}
	// The model's own endpoint names the model in its path.
	native := t.dialect() == dialectInput
	m := map[string]any{"input": docs}
	if !native {
		m["model"] = p.Model
	}
	if !p.OmitDimensions {
		m["dimensions"] = p.Dimensions
	}
	if task != "" {
		m["task"] = task
	}
	raw, err := t.payload(ctx, m)
	if err == nil && native {
		raw, err = unwrap(raw)
	}
	if err != nil {
		return nil, err
	}
	var reply struct {
		Model *string
		Data  []struct {
			Index     *int
			Embedding []*float32
		}
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply.Data) != len(docs) || native && reply.Model != nil && *reply.Model != p.Model {
		return nil, errProtocol
	}
	vec := make([][]float32, len(docs))
	for _, item := range reply.Data {
		if item.Index == nil || *item.Index < 0 || *item.Index >= len(vec) || vec[*item.Index] != nil || len(item.Embedding) != p.Dimensions {
			return nil, errProtocol
		}
		v := make([]float32, t.Dimensions())
		var norm float64
		for i, x := range item.Embedding {
			if x == nil || math.IsNaN(float64(*x)) || math.IsInf(float64(*x), 0) {
				return nil, errProtocol
			}
			if i < len(v) {
				v[i] = *x
				norm += float64(*x) * float64(*x)
			}
		}
		if norm == 0 {
			return nil, errProtocol
		}
		if p.Normalize {
			for i, x := range v {
				v[i] = float32(float64(x) / math.Sqrt(norm))
			}
		}
		vec[*item.Index] = v
	}
	return vec, nil
}

// Rerank accepts already-filtered documents, returning scores by input index.
func (b Binding) Rerank(ctx context.Context, query string, documents []string) (map[int]float64, error) {
	if b.profile.Operation != opRerank || !b.Allows(fieldQuery) || len(documents) == 0 || len(documents) > b.profile.Candidates {
		return nil, ErrPolicy
	}
	m := map[string]any{"model": b.profile.Model, fieldQuery: query, "documents": documents, "top_n": len(documents)}
	workers := b.dialect() == dialectContexts
	if workers {
		contexts := make([]map[string]string, len(documents))
		for i, doc := range documents {
			if doc == "" {
				doc = " "
			}
			contexts[i] = map[string]string{"text": doc}
		}
		m = map[string]any{fieldQuery: query, "contexts": contexts, "top_k": len(documents)}
	}
	raw, err := b.payload(ctx, m)
	if err == nil && workers {
		raw, err = unwrap(raw)
	}
	if err != nil {
		return nil, err
	}
	type score struct {
		Index     *int
		Relevance *float64 `json:"relevance_score"`
		ID        *int
		Score     *float64
	}
	var reply struct {
		Results  []score
		Response []score
	}
	if json.Unmarshal(raw, &reply) != nil {
		return nil, errProtocol
	}
	if workers {
		reply.Results = reply.Response
	}
	if len(reply.Results) != len(documents) {
		return nil, errProtocol
	}
	result := map[int]float64{}
	for _, s := range reply.Results {
		i, v := s.Index, s.Relevance
		if workers {
			i, v = s.ID, s.Score
		}
		if i == nil || *i < 0 || *i >= len(documents) || v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			return nil, errProtocol
		}
		if _, ok := result[*i]; ok {
			return nil, errProtocol
		}
		value := *v
		if workers {
			value = embed.WorkersAIRerankScore(value)
		}
		if value < 0 || value > 1 {
			return nil, errProtocol
		}
		result[*i] = value
	}
	return result, nil
}

// Decisions reserves every batch before the first one can be sent.
func (b Binding) Decisions(ctx context.Context, n int) (decisions.Client, error) {
	if b.profile.Operation != opDecisions {
		return nil, ErrPolicy
	}
	res, err := b.runtime.Reserve(ctx, b.allowance(), n)
	if err != nil {
		return nil, err
	}
	return decisions.Managed(b.Model(), func(ctx context.Context, body []byte) ([]byte, error) {
		return b.invoke(ctx, body, 128<<10, res)
	}), nil
}

// Extractor uses the same schema and strict extraction decoder as legacy capture.
func (b Binding) Extractor() capture.Extractor {
	return capture.Managed(b.Model(), b.generate)
}

func (b Binding) generate(ctx context.Context, body []byte) ([]byte, error) {
	var m map[string]any
	p := b.profile
	if json.Unmarshal(body, &m) != nil || p.Operation != opChat && p.Operation != opResponses {
		return nil, ErrInvalid
	}
	delete(m, "temperature")
	if p.Temperature != nil {
		m["temperature"] = *p.Temperature
	}
	m["max_tokens"] = p.OutputLimit
	if p.Reasoning != "" {
		m["reasoning_effort"] = p.Reasoning
	}
	if p.OutputMode == "json_object" {
		format, _ := json.Marshal(m["response_format"])
		messages := m["messages"].([]any)
		system := messages[0].(map[string]any)
		system["content"] = system["content"].(string) + " Return only JSON matching " + string(format)
		m["response_format"] = map[string]any{"type": "json_object"}
	}
	if p.Operation == opResponses {
		asResponses(m, p)
	}
	raw, err := b.payload(ctx, m)
	if err != nil || p.Operation == opChat {
		return raw, err
	}
	return responseContent(raw)
}

func asResponses(m map[string]any, p Profile) {
	messages := m["messages"].([]any)
	for _, message := range messages {
		parts, _ := message.(map[string]any)["content"].([]any)
		for _, part := range parts {
			c := part.(map[string]any)
			if c["type"] == "image_url" {
				c["type"] = "input_image"
				c["image_url"] = c["image_url"].(map[string]any)["url"]
			} else {
				c["type"] = "input_text"
			}
		}
	}
	format := m["response_format"].(map[string]any)
	if schema, ok := format["json_schema"].(map[string]any); ok {
		delete(format, "json_schema")
		maps.Copy(format, schema)
	}
	m["text"] = map[string]any{"format": format}
	m["input"] = messages
	m["max_output_tokens"] = p.OutputLimit
	if p.Reasoning != "" {
		m["reasoning"] = map[string]string{"effort": p.Reasoning}
	}
	for _, key := range []string{"messages", "response_format", "max_tokens", "reasoning_effort"} {
		delete(m, key)
	}
}

func responseContent(raw []byte) ([]byte, error) {
	var result struct {
		Status string
		Output []struct {
			Type    string
			Content []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != "completed" {
		return nil, errProtocol
	}
	text := ""
	for _, o := range result.Output {
		if o.Type == "reasoning" {
			continue
		}
		if o.Type != "message" || len(o.Content) != 1 || o.Content[0].Type != "output_text" || strings.TrimSpace(o.Content[0].Text) == "" || text != "" {
			return nil, errProtocol
		}
		text = o.Content[0].Text
	}
	if text == "" {
		return nil, errProtocol
	}
	return json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": text}}}})
}

const fieldQuery = "query"
