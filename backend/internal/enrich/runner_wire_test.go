package enrich

import (
	"context"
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
	t.Cleanup(func() {
		registry.Lock()
		defer registry.Unlock()
		delete(registry.stages, StageDocuments)
		delete(registry.stages, StageDrivers)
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
