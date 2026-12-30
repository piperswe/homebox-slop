package enrich

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

// Test-only bridge to the real publication fixture for external runner tests.
func WireModels(t *testing.T, scope ai.Scope, op, change string) (Models, *aitest.Provider) {
	f := newWireStage(t, op, aitest.Step{Tool: itemTool, Arguments: "{}", Input: 4, Output: 2}, aitest.Step{Tool: submit, Arguments: `{"state":"verified","reason":"label","identity":{"brand":"Lamp","level":"exact"}}`, Input: 4, Output: 2})
	_, err := f.db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Workshop','usd')`, scope.Group)
	require.NoError(t, err)
	f.scope = scope
	f.publish(t)
	m := &revisionModels{Models: NewModels(f.rt)}
	if change != "" {
		m.change = func() {
			if change == "connection" {
				c := f.settings.Connections[0]
				c.ID = "two"
				c.Name = "Other"
				f.settings.Connections = append(f.settings.Connections, c)
				f.settings.Profiles[0].Connection = "two"
			}
			a := f.settings.Assignments[ai.FeatureEnrichDefault]
			a.Data = []string{"name"}
			f.settings.Assignments[ai.FeatureEnrichDefault] = a
			f.publish(t)
		}
	}
	return m, f.provider
}

type revisionModels struct {
	Models
	change func()
}

func (m *revisionModels) For(ctx context.Context, gid, uid uuid.UUID, feature, override string, escalate bool) (Model, string, error) {
	b, p, err := m.Models.For(ctx, gid, uid, feature, override, escalate)
	if err == nil && m.change != nil {
		cb := m.change
		m.change = nil
		return &switchBinding{Binding: b.(ai.Binding), change: cb}, p, nil
	}
	return b, p, err
}

func ParallelDefinitions(t *testing.T, run func(context.Context, *RunContext) (Result, error)) {
	docs, _ := Lookup(StageDocuments)
	drivers, _ := Lookup(StageDrivers)
	registry.Lock()
	delete(registry.stages, StageDocuments)
	delete(registry.stages, StageDrivers)
	registry.Unlock()
	t.Cleanup(func() {
		registry.Lock()
		defer registry.Unlock()
		registry.stages[StageDocuments] = docs
		registry.stages[StageDrivers] = drivers
	})
	for _, stage := range []Stage{StageDocuments, StageDrivers} {
		Register(Definition{Stage: stage, Run: run})
	}
}

func PublishedRuntime(t *testing.T, scope ai.Scope) *ai.Runtime {
	f := newWireStage(t, "responses")
	_, err := f.db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Workshop','usd')`, scope.Group)
	require.NoError(t, err)
	f.scope = scope
	f.settings.Connections[0].Prices = map[string]ai.Price{"m": {Request: new(int64(10))}}
	f.publish(t)
	return f.rt
}

func PostgresRunnerDB(t *testing.T) *ent.Client { return writerDB(t, true) }

// AcceptanceRuntime shares the migrated inventory database with the AI ledger.
// Publish after inventory setup so the approvals belong to the actual collection.
func AcceptanceRuntime(t *testing.T, op string, retry bool) (*ent.Client, *aitest.Provider, func(ai.Scope) *ai.Runtime) {
	return gateRuntime(t, op, retry, false)
}

func ReceiptRuntime(t *testing.T) (*ent.Client, *aitest.Provider, func(ai.Scope) *ai.Runtime) {
	return gateRuntime(t, "responses", false, true)
}

func gateRuntime(t *testing.T, op string, retry, receipts bool) (*ent.Client, *aitest.Provider, func(ai.Scope) *ai.Runtime) {
	driver := "sqlite3"
	if os.Getenv("TEST_POSTGRES_URL") != "" {
		driver = postgresDialect
	}
	w := wireDatabase(t, driver, op)
	if receipts {
		w.settings.Assignments[ai.FeatureEnrichPurchase] = ai.Assignment{Mode: ai.ModeAssigned, Profile: "fast", Data: []string{"name", brandField, modelField, "receipts", "purchaseDate", "purchaseSeller", "purchasePrice"}}
		w.provider.Stages = map[string][]aitest.Step{}
	} else {
		w.settings.Assignments[ai.FeatureEnrichWarranty] = ai.Assignment{Mode: ai.ModeDisabled}
	}
	w.settings.Assignments[ai.FeatureEnrichGarage] = ai.Assignment{Mode: ai.ModeAssigned, Profile: "fast", Data: []string{"name", brandField, modelField, profileGrant}}
	w.settings.Profiles[0].Vision = true
	w.settings.Connections[0].Prices = map[string]ai.Price{"m": {Request: new(int64(10)), ImageTokens: new(int64(26000)), InputPerMillion: new(int64(0)), OutputPerMillion: new(int64(0))}}
	a := w.settings.Assignments[ai.FeatureEnrichDefault]
	a.Data = []string{"name", brandField, modelField, "description", "photos"}
	if retry {
		p := w.settings.Profiles[0]
		p.ID, p.Name = "strong", "Strong"
		w.settings.Profiles = append(w.settings.Profiles, p)
		a.Alternatives = []string{p.ID}
	}
	w.settings.Assignments[ai.FeatureEnrichDefault] = a
	return w.client, w.provider, func(scope ai.Scope) *ai.Runtime {
		w.scope = scope
		w.publish(t)
		return w.rt
	}
}
