package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Evidence is the sanitized outcome of a task-specific test of every key.
type Evidence struct {
	Revision   int64    `json:"revision"`
	Profile    string   `json:"profile"`
	Feature    string   `json:"feature"`
	Status     string   `json:"status"`
	TestedAt   int64    `json:"testedAt"`
	Latency    int64    `json:"latencyMs"`
	Signals    []string `json:"signals"`
	Dimensions int      `json:"dimensions"`
	Attempts   int      `json:"attempts"`
	Input      int64    `json:"inputTokens"`
	Output     int64    `json:"outputTokens"`
	Cost       int64    `json:"costMicros"`
	Unknown    bool     `json:"unknownCost"`
	// Timeout is the connection timeout, in seconds, the test ran with.
	Timeout int `json:"timeoutSeconds"`
}
type meter struct {
	mu    sync.Mutex
	value Evidence
}

func (m *meter) record(price Price, in, out int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value.Attempts++
	if in > 0 && in <= 1<<30 {
		m.value.Input += in
	}
	if out > 0 && out <= 1<<30 {
		m.value.Output += out
	}
	if cost, ok := price.cost(in, out); ok {
		m.value.Cost += cost
	} else {
		m.value.Unknown = true
	}
}

func (b Binding) evidenceID() string {
	p := b.profile
	p.Name, p.Daily, p.ReviewSelected = p.ID, 0, false
	return digest([]any{b.scope.Group, b.feature, p, b.connection.CredentialVersion, b.grant.destination(), b.grant.Version, b.grant.Keys})
}

func (b Binding) evidence(ctx context.Context, q reader) (Evidence, error) {
	var raw string
	err := q.QueryRowContext(ctx, "SELECT evidence FROM ai_probes WHERE group_id=$1 AND profile_id=$2 AND scope=$3", b.scope.Group, b.profile.ID, b.evidenceID()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Evidence{Profile: b.profile.ID, Feature: b.feature, Status: "unknown"}, nil
	}
	if err != nil {
		return Evidence{}, err
	}
	var e Evidence
	if json.Unmarshal([]byte(raw), &e) != nil {
		return Evidence{}, ErrInvalid
	}
	return e, nil
}

func (rt *Runtime) binding(scope Scope, s Settings, rev int64, feature, id string) (Binding, error) {
	req, ok := requirement(feature)
	p, found := s.profile(id)
	c, connected := s.connection(p.Connection)
	if !ok || !found || !connected || !c.Enabled || !slices.Contains(req.Operations, p.Operation) {
		return Binding{}, ErrInvalid
	}
	g, err := rt.policy.grant(scope.Group, c.Grant)
	if err != nil || !slices.Contains(g.Features, feature) || !c.permits(g, p.Model) || validateConnection(c, g) != nil || validateOptions(p, g) != nil {
		return Binding{}, ErrPolicy
	}
	b := Binding{route: route{runtime: rt, scope: scope, connection: c, grant: g, profile: p, feature: feature, revision: rev, monthly: s.MonthlyMicros}, data: s.Assignments[feature].Data, keyIndex: -1}
	if feature == FeatureEnrichDefault {
		b.inherits = s.inheriting()
	}
	if _, err := b.endpoint(); err != nil {
		return Binding{}, err
	}
	if g.Provider == providerGemini && p.Model != "google/gemini-embedding-2" || g.Provider == providerWorkers && (p.Operation == opRegions && p.Model != config.WorkersAIGroundingModel || p.Operation == opImage && p.Model != config.WorkersAIImageModel) {
		return Binding{}, ErrPolicy
	}
	return b, nil
}

// Probe tests only fixed synthetic data. No draft fields are used as examples.
func (rt *Runtime) Probe(ctx context.Context, scope Scope, version int64, feature, id string, consent bool) (Evidence, error) {
	if !consent || scope.Actor == [16]byte{} {
		return Evidence{}, ErrPolicy
	}
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return Evidence{}, err
	}
	if st.Version != version {
		return Evidence{}, ErrConflict
	}
	b, err := rt.binding(scope, st.Draft, version, feature, id)
	if err != nil {
		return Evidence{}, err
	}
	if enrichFeature(feature) && b.connection.Timeout < EnrichTimeout {
		return Evidence{}, ErrConnectionTimeout
	}
	b.draft = true
	b.monthly = st.Active.MonthlyMicros
	req, _ := requirement(feature)
	b.data = req.Data
	start := time.Now()
	b.meter = &meter{}
	var signals []string
	for i := 0; i < max(1, len(b.grant.Keys)); i++ {
		b.keyIndex = i
		signals, err = b.test(ctx)
		if err != nil {
			break
		}
	}
	b.meter.mu.Lock()
	e := b.meter.value
	b.meter.mu.Unlock()
	e.Revision = version
	e.Feature, e.Profile, e.TestedAt, e.Latency = feature, id, rt.now().Unix(), time.Since(start).Milliseconds()
	e.Status, e.Timeout = supportedStatus, b.connection.Timeout
	if err != nil {
		e.Status = failureCode(err)
		if errors.Is(err, errProtocol) || errors.Is(err, ErrUsage) || errors.Is(err, capture.ErrOutput) || errors.Is(err, decisions.ErrProvider) {
			e.Status = "unsupported"
		}
	} else {
		e.Signals, e.Dimensions = signals, b.profile.Dimensions
	}
	if err := b.check(ctx); err != nil {
		return Evidence{}, err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return Evidence{}, err
	}
	// Transient outages are reported to the owner but never overwrite a
	// successful or incompatible observation for the same configuration.
	if e.Status == supportedStatus || e.Status == "unsupported" || e.Status == "authentication" {
		_, err = rt.db.ExecContext(ctx, `INSERT INTO ai_probes(group_id,profile_id,scope,evidence,tested_at)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT(group_id,profile_id,scope) DO UPDATE SET evidence=excluded.evidence,tested_at=excluded.tested_at`, scope.Group, id, b.evidenceID(), string(raw), e.TestedAt)
	}
	return e, err
}

// Compare performs the same metered probes without changing assignments.
func (rt *Runtime) Compare(ctx context.Context, scope Scope, version int64, feature string, ids []string, consent bool) ([]Evidence, error) {
	if len(ids) < 2 || len(ids) > 5 {
		return nil, ErrInvalid
	}
	seen := map[string]bool{}
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := rt.binding(scope, st.Draft, version, feature, id); err != nil || seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
	}
	out := make([]Evidence, 0, len(ids))
	for _, id := range ids {
		e, err := rt.Probe(ctx, scope, version, feature, id, consent)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func synthetic() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := 24; y < 72; y++ {
		for x := 24; x < 72; x++ {
			img.Set(x, y, color.White)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

func (b Binding) test(ctx context.Context) ([]string, error) {
	r, _ := requirement(b.feature)
	signals := slices.Clone(r.Required)
	switch b.feature {
	case FeatureSearch:
		t := b.Text()
		if _, err := t.EmbedQuery(ctx, "white square"); err != nil {
			return nil, err
		}
		docs := []string{"white square", "blue circle"}
		for chunk := range slices.Chunk(docs, t.MaxBatchSize()) {
			if _, err := t.EmbedDocuments(ctx, chunk); err != nil {
				return nil, err
			}
		}
	case FeatureRerank:
		_, err := b.Rerank(ctx, "square", []string{"white square", "blue circle"}[:min(2, b.profile.Candidates)])
		return signals, err
	case FeatureTags:
		for i := 0; i < 2; i++ {
			var photos [][]byte
			if i == 1 {
				if !b.profile.Vision {
					break
				}
				photos = [][]byte{synthetic()}
				signals = append(signals, "vision")
			}
			client, err := b.Decisions(ctx, 1)
			if err != nil {
				return nil, err
			}
			if _, err = client.Score(ctx, `{"name":"White square"}`, []string{`["Shapes"]`, `["Books"]`}, photos); err != nil {
				return nil, err
			}
		}
	case FeatureInvoice, FeatureOdometer:
		_, err := b.Extractor().Extract(ctx, b.feature, []capture.Page{{Number: 1, JPEG: synthetic()}})
		return signals, err
	case FeaturePhotos:
		return b.testImages(ctx, signals)
	case FeatureRegions:
		boxes, err := embed.WithIdentityRegions(b.Detector(), "white square").Regions(ctx, synthetic())
		if err != nil {
			return nil, err
		}
		if len(boxes) == 0 {
			return nil, errProtocol
		}
	default:
		if enrichFeature(b.feature) {
			return b.testTools(ctx, signals, slices.Contains(r.Data, FeaturePhotos))
		}
		return nil, ErrInvalid
	}
	return signals, nil
}

// testTools has the model call one tool and then answer from its result. An
// image goes along only to a vision profile on a feature that may see photos.
func (b Binding) testTools(ctx context.Context, signals []string, photos bool) ([]string, error) {
	const name, want = "echo", "white square"
	tools := []ToolSpec{{Name: name, Description: "Returns the value it is given.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"value":{"type":"string"}},"required":["value"],"additionalProperties":false}`)}}
	first := Message{Role: roleUser, Text: `Call the echo tool with the value "` + want + `". When you have its result, reply with that result.`}
	if b.profile.Vision && photos {
		first.Images = [][]byte{synthetic()}
		signals = append(signals, signalVision)
	}
	turn, err := b.Converse(ctx, []Message{first}, tools, name)
	if err != nil {
		return nil, err
	}
	var args struct {
		Value string `json:"value"`
	}
	if len(turn.Calls) != 1 || turn.Calls[0].Name != name || json.Unmarshal(turn.Calls[0].Arguments, &args) != nil || !strings.EqualFold(strings.TrimSpace(args.Value), want) {
		return nil, errProtocol
	}
	turn, err = b.Converse(ctx, []Message{first,
		{Role: roleAssistant, Text: turn.Text, Calls: turn.Calls, Opaque: turn.Opaque},
		{Role: roleTool, CallID: turn.Calls[0].ID, Text: want}}, tools, "")
	if err != nil {
		return nil, err
	}
	if len(turn.Calls) != 0 || strings.TrimSpace(turn.Text) == "" {
		return nil, errProtocol
	}
	return signals, nil
}

// testCalls is the largest number of requests test makes with one credential.
func (b Binding) testCalls() int {
	p, calls := b.profile, 1
	switch {
	case b.feature == FeatureSearch:
		batch := max(1, p.BatchSize)
		calls += (2 + batch - 1) / batch
	case b.feature == FeatureTags && p.Vision:
		calls++
	case b.feature == FeaturePhotos:
		for _, extra := range []bool{p.CrossModal, p.Joint} {
			if extra {
				calls++
			}
		}
	case enrichFeature(b.feature):
		calls = 2
	}
	return calls
}

// ProbeLimit is the longest a capability test or comparison may take, in seconds.
const ProbeLimit = 600

// ErrProbeBudget means a test could not finish inside ProbeLimit.
var ErrProbeBudget = errors.New("test would take too long")

// ErrConnectionTimeout means the connection gives a tool-calling turn too little time.
var ErrConnectionTimeout = fmt.Errorf("enrichment needs a connection timeout of at least %d seconds", EnrichTimeout)

// ProbeBudget returns how long testing these profiles may take at worst: every
// request, with every key in the pool, running into its connection timeout.
// It contacts no provider and refuses a test that cannot fit ProbeLimit.
func (rt *Runtime) ProbeBudget(ctx context.Context, scope Scope, version int64, feature string, ids []string) (time.Duration, error) {
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return 0, err
	}
	if st.Version != version {
		return 0, ErrConflict
	}
	total, requests, keys := 10, 0, 1
	for _, id := range ids {
		b, err := rt.binding(scope, st.Draft, version, feature, id)
		if err != nil && len(ids) != 1 {
			return 0, ErrInvalid // as Compare reports it
		}
		if err != nil {
			return 0, err
		}
		keys = max(1, len(b.grant.Keys))
		requests = b.testCalls() * keys
		total += requests * b.connection.Timeout
	}
	switch fits := (ProbeLimit - 10) / max(1, requests); {
	case total <= ProbeLimit:
		return rt.seconds(total), nil
	case len(ids) != 1:
		return 0, fmt.Errorf("%w: this comparison could take %d seconds, above the limit of %d; compare two at a time", ErrProbeBudget, total, ProbeLimit)
	case enrichFeature(feature) && fits < EnrichTimeout:
		return 0, fmt.Errorf("%w: this test makes %d requests and could take %d seconds, above the limit of %d; a pool of %d keys cannot be tested at the %d-second minimum for enrichment",
			ErrProbeBudget, requests, total, ProbeLimit, keys, EnrichTimeout)
	default:
		return 0, fmt.Errorf("%w: this test makes %d requests and could take %d seconds, above the limit of %d; lower the connection timeout to %d seconds or less",
			ErrProbeBudget, requests, total, ProbeLimit, fits)
	}
}

func (b Binding) testImages(ctx context.Context, signals []string) ([]string, error) {
	enc := b.Images()
	img := synthetic()
	if _, err := enc.EmbedImage(ctx, img); err != nil {
		return nil, err
	}
	if b.profile.CrossModal {
		if _, err := enc.EmbedText(ctx, "white square"); err != nil {
			return nil, err
		}
		signals = append(signals, opCrossModal)
	}
	if b.profile.Joint {
		if _, err := enc.EmbedJoint(ctx, "white square", img); err != nil {
			return nil, err
		}
		signals = append(signals, opJoint)
	}
	return signals, nil
}

// EvidenceFor returns scoped observations without contacting a provider.
func (rt *Runtime) EvidenceFor(ctx context.Context, scope Scope, draft Settings) ([]Evidence, error) {
	out := []Evidence{}
	for _, profile := range draft.Profiles {
		for _, req := range Requirements() {
			if !slices.Contains(req.Operations, profile.Operation) {
				continue
			}
			b, err := rt.binding(scope, draft, 0, req.Feature, profile.ID)
			if err != nil {
				continue
			}
			e, err := b.evidence(ctx, rt.db)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
	}
	return out, nil
}

const supportedStatus = "supported"
