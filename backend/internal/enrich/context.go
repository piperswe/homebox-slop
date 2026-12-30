package enrich

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// Observations is Identify's private phase-one answer. The stage extends the
// guard and persists secrets separately before starting research.
type Observations struct {
	SerialPhotoID uuid.UUID `json:"serialPhotoId,omitzero"`
	Brand         string    `json:"brand"`
	Model         string    `json:"model"`
	Serial        string    `json:"serial"`
	Barcode       string    `json:"barcode"`
	Labels        []string  `json:"labels"`
}

// AttemptMeter shares one lease and reservation ledger across model and source requests.
type AttemptMeter struct {
	rc         *RunContext
	mu         sync.Mutex
	sourceCost int64
	unknown    bool
	err        error
}

// Meter returns the adapter to inject into the guarded source client during
// attempt setup. RunStage installs the same adapter on the model context.
func (rc *RunContext) Meter() *AttemptMeter {
	if rc.meter == nil || rc.meter.rc != rc {
		rc.meter = &AttemptMeter{rc: rc}
	}
	return rc.meter
}

// Begin admits one wire attempt, including transport retries.
func (m *AttemptMeter) Begin(ctx context.Context, bound int64, priced bool) (ai.Settle, error) {
	return m.reserve(ctx, "model", bound, priced)
}

type embeddingMeter struct{ *AttemptMeter }

func (m embeddingMeter) Begin(ctx context.Context, bound int64, priced bool) (ai.Settle, error) {
	return m.reserve(ctx, "embedding", bound, priced)
}

// WithEmbeddingMeter charges each private query wire attempt to this run.
func (rc *RunContext) WithEmbeddingMeter(ctx context.Context) context.Context {
	return ai.WithMeter(ctx, embeddingMeter{rc.Meter()})
}

// Reserve admits an individually priced source call.
func (m *AttemptMeter) Reserve(ctx context.Context, kind string, micros int64) (func(context.Context, int64, bool), error) {
	return m.reserve(ctx, kind, micros, true)
}

func (m *AttemptMeter) reserve(ctx context.Context, kind string, bound int64, priced bool) (ai.Settle, error) {
	rc := m.rc
	if rc.Repos == nil || rc.Repos.Enrich == nil || rc.AttemptID == uuid.Nil {
		return nil, repo.ErrLeaseLost
	}
	ledger := rc.Repos.Enrich
	id, err := ledger.Reserve(ctx, rc.GroupID, rc.RunID, rc.Token, rc.AttemptID, kind, bound, priced)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, cost int64, known bool) {
		// Settle owns the detached deadline, retries and correction of reaped rows.
		err := ledger.Settle(ctx, id, cost, known)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.err = errors.Join(m.err, err)
		if kind == "source" || kind == "embedding" {
			m.sourceCost += cost
			m.unknown = m.unknown || !known
		}
	}, nil
}

func (m *AttemptMeter) totals() (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sourceCost, m.unknown, m.err
}
