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
	// Reported is true when the provider stated every cost counted here.
	// Otherwise the cost is an estimate from a price.
	Reported bool `json:"reportedCost"`
	// Served is the model that answered when it is not the one requested.
	Served string `json:"servedModel,omitempty"`
	// HTTPStatus and Detail describe the last attempt when it failed.
	HTTPStatus int    `json:"httpStatus,omitempty"`
	Detail     string `json:"detail,omitempty"`
}
type meter struct {
	mu    sync.Mutex
	value Evidence
	// estimated is set once any counted cost did not come from the provider.
	estimated bool
}

func (m *meter) record(paid bill, used measured, requested string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value.Attempts++
	if used.input > 0 && used.input <= 1<<30 {
		m.value.Input += used.input
	}
	if used.output > 0 && used.output <= 1<<30 {
		m.value.Output += used.output
	}
	if paid.known {
		m.value.Cost += paid.cost
		m.estimated = m.estimated || paid.source != costProvider
	} else {
		m.value.Unknown = true
	}
	m.value.Served = ""
	if used.model != requested {
		m.value.Served = used.model
	}
}

// evidence is what the attempts so far add up to.
func (m *meter) evidence() Evidence {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.value
	e.Reported = !m.estimated && (e.Cost > 0 || e.Attempts > 0 && !e.Unknown)
	return e
}

// outcome keeps the reason of the last attempt only.
func (m *meter) outcome(r wireResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value.HTTPStatus, m.value.Detail = 0, ""
	if r.err != nil && r.detail != "" {
		m.value.HTTPStatus, m.value.Detail = r.status, r.detail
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
	e := b.meter.evidence()
	e.Revision = version
	e.Feature, e.Profile, e.TestedAt, e.Latency = feature, id, rt.now().Unix(), time.Since(start).Milliseconds()
	e.Status = supportedStatus
	if err != nil {
		e.Status = failureCode(err)
		if errors.Is(err, errProtocol) || errors.Is(err, capture.ErrOutput) || errors.Is(err, decisions.ErrProvider) {
			e.Status = "unsupported"
		}
		// The provider answered, but not with what the operation needs.
		if e.Status == "unsupported" && e.Detail == "" {
			e.Detail = detailReply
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

func synthetic() []byte { return square(color.Black, color.White) }

// square draws a centred square. Probes compare two different images.
func square(ground, fill color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for y := range 96 {
		for x := range 96 {
			c := ground
			if x >= 24 && x < 72 && y >= 24 && y < 72 {
				c = fill
			}
			img.Set(x, y, c)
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

// testImages proves that each claimed input changes the result. A model
// that ignores images, text or one half of a joint input returns the same
// vector twice and must not earn the signal.
func (b Binding) testImages(ctx context.Context, signals []string) ([]string, error) {
	enc := b.Images()
	first, second := synthetic(), square(color.White, color.Black)
	const query, other = "white square", "blue circle"
	distinct := func(pairs ...[2][]float32) error {
		for _, pair := range pairs {
			var dot float64
			for i, x := range pair[0] {
				dot += float64(x) * float64(pair[1][i])
			}
			if dot >= 0.999 {
				return errProtocol
			}
		}
		return nil
	}
	image1, err := enc.EmbedImage(ctx, first)
	if err != nil {
		return nil, err
	}
	image2, err := enc.EmbedImage(ctx, second)
	if err != nil {
		return nil, err
	}
	if err := distinct([2][]float32{image1, image2}); err != nil {
		return nil, err
	}
	if b.profile.CrossModal {
		text1, err := enc.EmbedText(ctx, query)
		if err != nil {
			return nil, err
		}
		text2, err := enc.EmbedText(ctx, other)
		if err != nil {
			return nil, err
		}
		if err := distinct([2][]float32{text1, text2}, [2][]float32{text1, image1}); err != nil {
			return nil, err
		}
		signals = append(signals, opCrossModal)
	}
	if b.profile.Joint {
		joint, err := enc.EmbedJoint(ctx, query, first)
		if err != nil {
			return nil, err
		}
		text, err := enc.EmbedJoint(ctx, other, first)
		if err != nil {
			return nil, err
		}
		picture, err := enc.EmbedJoint(ctx, query, second)
		if err != nil {
			return nil, err
		}
		if err := distinct([2][]float32{joint, text}, [2][]float32{joint, picture}); err != nil {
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
