package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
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
	return digest([]any{b.scope.Group, b.feature, p, b.connection.CredentialVersion, b.target.destination(), b.target.Version})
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
	if !ok || !found || !connected || !slices.Contains(req.Operations, p.Operation) {
		return Binding{}, ErrInvalid
	}
	if !c.Enabled {
		return Binding{}, problem(ErrInvalid, "profile.connection_disabled", "connection")
	}
	g, err := rt.options.target(scope.Group, c)
	if err != nil || !slices.Contains(g.Features, feature) || !c.permits(p.Model) || validateConnection(c, g) != nil || validateOptions(p, g) != nil {
		return Binding{}, ErrPolicy
	}
	b := Binding{route: route{runtime: rt, scope: scope, connection: c, target: g, profile: p, feature: feature, revision: rev, monthly: s.MonthlyMicros}, data: s.Assignments[feature].Data}
	if _, err := b.endpoint(); err != nil {
		return Binding{}, err
	}
	if g.Provider == providerGemini && p.Model != "google/gemini-embedding-2" || g.Provider == providerWorkers && (p.Operation == opRegions && p.Model != config.WorkersAIGroundingModel || p.Operation == opImage && p.Model != config.WorkersAIImageModel) {
		return Binding{}, problem(ErrPolicy, "profile.model_unsupported", "model")
	}
	return b, nil
}

// Probe tests only fixed synthetic data. No draft fields are used as examples.
func (rt *Runtime) Probe(ctx context.Context, scope Scope, version int64, feature, id string, consent bool) (Evidence, error) {
	if scope.Actor == [16]byte{} {
		return Evidence{}, ErrPolicy
	}
	if !consent {
		return Evidence{}, problem(ErrPolicy, "test.consent", "")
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
	b.draft = true
	b.monthly = st.Active.MonthlyMicros
	req, _ := requirement(feature)
	b.data = req.Data
	start := time.Now()
	b.meter = &meter{}
	signals, err := b.test(ctx)
	b.meter.mu.Lock()
	e := b.meter.value
	b.meter.mu.Unlock()
	e.Revision = version
	e.Feature, e.Profile, e.TestedAt, e.Latency = feature, id, rt.now().Unix(), time.Since(start).Milliseconds()
	e.Status = supportedStatus
	if err != nil {
		e.Status = failureCode(err)
		if errors.Is(err, errProtocol) || errors.Is(err, capture.ErrOutput) || errors.Is(err, decisions.ErrProvider) {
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
		return nil, problem(ErrInvalid, "compare.count", "")
	}
	seen := map[string]bool{}
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		_, err := rt.binding(scope, st.Draft, version, feature, id)
		// Keep the named cause, with the status this check has always had.
		var named *Problem
		if errors.As(err, &named) && !seen[id] {
			return nil, problem(ErrInvalid, named.Code, named.Path)
		}
		if err != nil || seen[id] {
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
		return nil, ErrInvalid
	}
	return signals, nil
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
