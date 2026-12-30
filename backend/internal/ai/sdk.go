// Package ai implements collection-scoped inference administration.
package ai

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/maximhq/bifrost/core/providers/openai"
	"github.com/maximhq/bifrost/core/schemas"
)

var errProtocol = errors.New("invalid provider response")

const (
	opList      = "models"
	opEmbed     = "embeddings"
	opChat      = "chat/completions"
	opResponses = "responses"
	opRerank    = "rerank"
	// Model names on a compatible endpoint need not have OpenAI's capabilities.
	compatible schemas.ModelProvider = "homebox"
)

// wireObject lets Homebox apply approved provider extensions after Bifrost's
// custom marshalers. ExtraParams is not serialized by encoding/json.
func wireObject(request any) (map[string]any, error) {
	raw, err := json.Marshal(request)
	var m map[string]any
	if err != nil || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, ErrInvalid
	}
	return m, nil
}

func embeddingBody(p Profile, docs []string, task string, native bool) (map[string]any, error) {
	var dimensions *int
	if !p.OmitDimensions {
		dimensions = &p.Dimensions
	}
	m := map[string]any{}
	if native {
		m["input"] = docs
		// Workers /run identifies the model in the path.
		if dimensions != nil {
			m["dimensions"] = *dimensions
		}
	} else {
		input := make([]schemas.EmbeddingInputItem, len(docs))
		for i, doc := range docs {
			input[i].Content = schemas.EmbeddingContent{{Type: schemas.EmbeddingContentPartTypeText, Text: &doc}}
		}
		req, err := openai.ToOpenAIEmbeddingRequest(&schemas.BifrostEmbeddingRequest{Provider: compatible, Model: p.Model, Input: input, Params: &schemas.EmbeddingParameters{Dimensions: dimensions}}, compatible)
		if err != nil {
			return nil, ErrInvalid
		}
		// The SDK filters empty strings and collapses singletons. Both change
		// the probed wire contract and filtering also breaks row alignment.
		if req.Input == nil || len(req.Input.Texts) != len(docs) {
			req.Input = &openai.OpenAIEmbeddingInput{Texts: docs}
		}
		m, err = wireObject(req)
		if err != nil {
			return nil, err
		}
	}
	if task != "" {
		m["task"] = task
	}
	return m, nil
}

func rerankBody(model, query string, documents []string) (map[string]any, error) {
	docs := make([]schemas.RerankDocument, len(documents))
	for i, d := range documents {
		docs[i].Text = d
	}
	req := openai.ToOpenAIRerankRequest(&schemas.BifrostRerankRequest{Provider: compatible, Model: model, Query: query, Documents: docs, Params: &schemas.RerankParameters{TopN: schemas.Ptr(len(docs))}})
	// These endpoints require strings, including blank documents, not objects.
	return wireObject(struct {
		*openai.OpenAIRerankRequest
		Documents []string `json:"documents"`
	}{req, documents})
}

func captureBody(ctx context.Context, p Profile, body []byte) (map[string]any, error) {
	var in openai.OpenAIChatRequest
	if json.Unmarshal(body, &in) != nil || in.Model != p.Model || len(in.Messages) != 2 || in.ResponseFormat == nil {
		return nil, ErrInvalid
	}
	bc, cancel := schemas.NewBifrostContextWithCancel(ctx)
	defer cancel()
	bc.SetValue(schemas.BifrostContextKeyIsCustomProvider, true)
	req := in.ToBifrostChatRequest(bc)
	req.Provider, req.Model, req.Fallbacks = compatible, p.Model, nil
	req.Params.Temperature = p.Temperature
	req.Params.MaxCompletionTokens = schemas.Ptr(p.OutputLimit)
	if p.OutputMode == "json_object" {
		schema, err := wireObject(*req.Params.ResponseFormat)
		if err != nil {
			return nil, err
		}
		format, err := json.Marshal(schema)
		if err != nil || len(req.Input) != 2 || req.Input[0].Content == nil || req.Input[0].Content.ContentStr == nil {
			return nil, ErrInvalid
		}
		*req.Input[0].Content.ContentStr += " Return only JSON matching " + string(format)
		*req.Params.ResponseFormat = map[string]any{"type": "json_object"}
	}
	var wire any
	switch p.Operation {
	case opChat:
		wire = openai.ToOpenAIChatRequest(bc, req)
	case opResponses:
		wire = openai.ToOpenAIResponsesRequest(bc, req.ToResponsesRequest())
	default:
		return nil, ErrInvalid
	}
	m, err := wireObject(wire)
	if err != nil || m["model"] != p.Model {
		return nil, ErrInvalid
	}
	// Bifrost infers defaults and clamps small limits. Keep the exact options
	// authorized by the collection, including false and a zero temperature.
	m["stream"], m["store"] = false, false
	if p.Temperature != nil {
		m["temperature"] = *p.Temperature
	}
	if p.Operation == opChat {
		delete(m, "max_completion_tokens")
		m["max_tokens"] = p.OutputLimit
		if p.Reasoning != "" {
			m["reasoning_effort"] = p.Reasoning
		}
	} else {
		m["max_output_tokens"] = p.OutputLimit
		if p.Reasoning != "" {
			m["reasoning"] = map[string]string{"effort": p.Reasoning}
		}
		// Remove optional SDK defaults absent from the approved input.
		input, ok := m["input"].([]any)
		if !ok || len(input) != 2 {
			return nil, ErrInvalid
		}
		for _, item := range input {
			msg, ok := item.(map[string]any)
			if !ok {
				return nil, ErrInvalid
			}
			delete(msg, "type")
			parts, _ := msg["content"].([]any)
			for _, part := range parts {
				block, _ := part.(map[string]any)
				delete(block, "detail")
			}
		}
	}
	return m, nil
}
