package enrich

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/ent/runtime"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/postgres"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

const postgresDialect = "postgres"

type wireStage struct {
	limits   *embed.InferenceLimits
	provider *aitest.Provider
	rt       *ai.Runtime
	scope    ai.Scope
	settings ai.Settings
	version  int64
	client   *ent.Client
	db       *sql.DB
}

func newWireStage(t *testing.T, op string, steps ...aitest.Step) *wireStage {
	t.Helper()
	return wireDatabase(t, "sqlite3", op, steps...)
}

func wireDatabase(t *testing.T, driver, op string, steps ...aitest.Step) *wireStage {
	t.Helper()
	dialect, dsn := driver, filepath.Join(t.TempDir(), "agent.db")+"?_fk=1&_pragma=busy_timeout=5000&_pragma=journal_mode=WAL"
	if driver == postgresDialect {
		dialect = "pgx"
		dsn = os.Getenv("TEST_POSTGRES_URL")
		if dsn == "" {
			t.Skip("set TEST_POSTGRES_URL for PostgreSQL")
		}
		admin, err := sql.Open(dialect, dsn)
		require.NoError(t, err)
		name := "enrich_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = admin.Exec("CREATE DATABASE " + name)
		require.NoError(t, err)
		t.Cleanup(func() { _, err := admin.Exec("DROP DATABASE " + name); require.NoError(t, err); _ = admin.Close() })
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		u.Path = "/" + name
		dsn = u.String()
	}
	db, err := sql.Open(dialect, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	fs, err := migrations.Migrations(driver)
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect(driver))
	require.NoError(t, goose.Up(db, driver))
	f := &wireStage{db: db, provider: &aitest.Provider{Sequence: steps}, scope: ai.Scope{Group: uuid.New(), Actor: uuid.New()}, client: ent.NewClient(ent.Driver(entsql.OpenDB(driver, db)))}
	_, err = db.Exec(`INSERT INTO groups(id,created_at,updated_at,name,currency) VALUES($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,'Test','usd')`, f.scope.Group)
	require.NoError(t, err)
	server := httptest.NewServer(f.provider)
	t.Cleanup(server.Close)
	fee := int64(10)
	target := ai.Target{ID: "local", Provider: "openai", Endpoint: server.URL + "/v1", Networks: []string{"127.0.0.1/32"}, Source: "keyless", Version: 1, Timeout: 120, Concurrency: 8, Attempts: 2, Features: ai.EnrichAssignable(), Data: []string{"name", serialClass}, Prices: map[string]ai.Price{"m": {Request: &fee}}}
	target.Data = append(target.Data, profileGrant, "manufacturer", "modelNumber", "description", "photos", "receipts", "purchaseDate", "purchaseSeller", "purchasePrice")
	f.limits = embed.NewInferenceLimits(8)
	f.rt = ai.NewRuntime(ai.NewStore(db, ai.Options{ManualOnly: true, TestTargets: []ai.Target{target}}), f.limits)
	f.settings = ai.Settings{Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: "local", Enabled: true, Timeout: 120, Attempts: 2, Concurrency: 8}}, Profiles: []ai.Profile{{ID: "fast", Name: "Fast", Connection: "one", Model: "m", Operation: op, OutputLimit: 4096, OutputMode: "json_schema"}}, Assignments: map[string]ai.Assignment{ai.FeatureEnrichDefault: {Mode: ai.ModeAssigned, Profile: "fast", Data: []string{"name", serialClass}}}}
	return f
}

func (f *wireStage) publish(t *testing.T) ai.Binding {
	t.Helper()
	ctx := t.Context()
	var err error
	f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, f.settings)
	require.NoError(t, err)
	for _, profile := range f.settings.Profiles {
		_, err = f.rt.Probe(ctx, f.scope, f.version, ai.FeatureEnrichDefault, profile.ID, true)
		require.NoError(t, err)
	}
	plan, err := f.rt.Plan(ctx, f.scope, f.version, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	in := ai.Approval{Version: f.version, Digest: plan.Digest}
	for _, flow := range plan.Flows {
		if flow.Changed {
			in.Approve = append(in.Approve, flow.Digest)
		}
	}
	f.version, err = f.rt.Apply(ctx, f.scope, in, false)
	require.NoError(t, err)
	snap, err := f.rt.Resolve(ctx, f.scope)
	require.NoError(t, err)
	b, err := snap.Lookup(ctx, ai.FeatureEnrichIdentify, "fast")
	require.NoError(t, err)
	return b
}

type switchBinding struct {
	ai.Binding
	change func()
}

func (s *switchBinding) Converse(ctx context.Context, msgs []ai.Message, tools []ai.ToolSpec, required string) (ai.Turn, error) {
	turn, err := s.Binding.Converse(ctx, msgs, tools, required)
	if s.change != nil {
		s.change()
		s.change = nil
	}
	return turn, err
}

func TestRunStage_BindingChangeWire(t *testing.T) {
	for _, op := range []string{"chat/completions", "responses"} {
		for _, change := range []string{serialClass, "connection", "equivalent"} {
			t.Run(op+"/"+change, func(t *testing.T) {
				_, d, rc := stageFixture(t)
				f := newWireStage(t, op, aitest.Step{Tool: itemTool, Arguments: "{}", Input: 4, Output: 2}, aitest.Step{Tool: "submit_result", Arguments: validAnswer, Input: 4, Output: 2})
				m := &switchBinding{Binding: f.publish(t)}
				item := repo.EntityOut{SerialNumber: "ZX123456", Notes: "81 Imaginary Street"}
				item.Name = "Lamp"
				project := func(model Model) Inputs {
					in, err := Project(item, Projection{Stage: d.Stage, Model: model})
					require.NoError(t, err)
					return in
				}
				rc.Item = project(m)
				rc.Guard = NewGuard(item.SerialNumber, "", "", "", nil, nil)
				var fresh ai.Binding
				m.change = func() {
					switch change {
					case serialClass:
						a := f.settings.Assignments[ai.FeatureEnrichDefault]
						a.Data = []string{"name"}
						f.settings.Assignments[ai.FeatureEnrichDefault] = a
					case "connection":
						c := f.settings.Connections[0]
						c.ID = "two"
						c.Name = "Second"
						f.settings.Connections = append(f.settings.Connections, c)
						f.settings.Profiles[0].Connection = "two"
					default:
						f.settings.Profiles[0].Name = "Renamed"
					}
					fresh = f.publish(t)
				}
				rc.ResolveModel = func(context.Context) (Model, error) { return fresh, nil }
				before := f.provider.Count()
				r, _, _, err := RunStage(t.Context(), m, d, rc, rc.Item)
				require.NotContains(t, string(f.provider.Body(before)), item.SerialNumber)
				if change != "equivalent" {
					require.ErrorIs(t, err, ai.ErrConflict)
					rc.Item = project(fresh)
					rc.Retrieved = &Retrieved{}
					r, _, _, err = RunStage(t.Context(), fresh, d, rc, rc.Item)
				}
				require.NoError(t, err)
				require.Equal(t, StateVerified, r.State)
				raw := string(f.provider.Body(f.provider.Count() - 1))
				require.NotContains(t, raw, item.Notes)
				if change == serialClass {
					require.NotContains(t, raw, item.SerialNumber)
				}
				if change == "equivalent" {
					require.Contains(t, raw, "call_")
				} else {
					require.NotContains(t, raw, "call_")
				}
			})
		}
	}
}

func TestRunStage_RealMeterAndTranscript(t *testing.T) {
	_, d, rc := stageFixture(t)
	f := newWireStage(t, "responses", aitest.Step{Status: 503, Input: 3, Output: 1}, aitest.Step{Tool: "submit_result", Arguments: validAnswer, Input: 5, Output: 2})
	b := f.publish(t)
	ctx := t.Context()
	f.attempt(t, rc)
	ledger := rc.Repos.Enrich
	rc.PhaseOne = true
	_, tr, _, err := RunStage(ctx, b, d, rc, Inputs{})
	require.NoError(t, err)
	rows, err := f.client.EnrichReservation.Query().All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.True(t, row.CostKnown)
		require.EqualValues(t, 10, *row.SettledMicros)
	}
	events, err := ledger.Transcript(ctx, rc.GroupID, rc.AttemptID)
	require.NoError(t, err)
	require.Len(t, events, len(tr.Events))
	for _, event := range events {
		require.True(t, event.Restricted)
	}
}

func (f *wireStage) attempt(t *testing.T, rc *RunContext) {
	t.Helper()
	ctx := t.Context()
	rc.GroupID = f.scope.Group
	typ, err := f.client.EntityType.Create().SetName("Item").SetGroupID(rc.GroupID).Save(ctx)
	require.NoError(t, err)
	item, err := f.client.Entity.Create().SetEntityType(typ).SetName("lamp").SetGroupID(rc.GroupID).Save(ctx)
	require.NoError(t, err)
	ledger := repo.NewEnrichRepository(f.client)
	_, err = ledger.CreateBatch(ctx, rc.GroupID, repo.EnrichInitiator{UserID: f.scope.Actor}, repo.EnrichBatchCreate{Explicit: true, ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	claim, ok, err := ledger.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	rc.RunID, rc.Token = claim.Run.ID, claim.Token
	rc.AttemptID, err = ledger.StartAttempt(ctx, rc.GroupID, rc.RunID, rc.Token, "identify", "fast", false, time.Now())
	require.NoError(t, err)
	rc.Repos = &repo.AllRepos{Enrich: ledger}
}

func TestAttemptMeterConcurrent(t *testing.T) {
	for _, driver := range []string{"sqlite3", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			f := wireDatabase(t, driver, "chat/completions", aitest.Step{Text: "done", Input: 2, Output: 1})
			f.settings.Profiles[0].Daily = 40
			b := f.publish(t)
			rc := &RunContext{}
			f.attempt(t, rc)
			ctx := ai.WithMeter(ai.WithCeiling(f.limits.Context(t.Context(), true)), rc.Meter())
			settings, err := rc.Repos.Enrich.Settings(ctx, rc.GroupID)
			require.NoError(t, err)
			settings.PerItemMicros = 30
			_, err = rc.Repos.Enrich.SaveSettings(ctx, rc.GroupID, settings.Version, settings)
			require.NoError(t, err)
			before := f.provider.Count()
			spent, err := f.rt.MonthSpend(ctx, rc.GroupID)
			require.NoError(t, err)
			daily := func() int {
				var n int
				require.NoError(t, f.db.QueryRow("SELECT COALESCE(SUM(amount),0) FROM ai_allowances WHERE scope LIKE 'profile/%'").Scan(&n))
				return n
			}
			base := daily()
			results := make(chan error, 20)
			for range 20 {
				go func() { _, err := b.Converse(ctx, []ai.Message{{Role: "user", Text: "test"}}, nil, ""); results <- err }()
			}
			var failures []error
			for range 20 {
				if err := <-results; err != nil {
					failures = append(failures, err)
				}
			}
			require.Len(t, failures, 17)
			for _, err := range failures {
				require.Equal(t, "ceiling:item", PauseReason(err), "%v", err)
			}
			require.Equal(t, 3, f.provider.Count()-before)
			require.Equal(t, 3, daily()-base)
			after, err := f.rt.MonthSpend(ctx, rc.GroupID)
			require.NoError(t, err)
			require.EqualValues(t, 30, after-spent)
			require.Equal(t, 3, f.client.EnrichReservation.Query().CountX(ctx))
		})
	}
}

func TestAttemptMeterSettlements(t *testing.T) {
	for _, mode := range []string{"monthly", "charged failure", "source"} {
		t.Run(mode, func(t *testing.T) {
			_, d, rc := stageFixture(t)
			f := newWireStage(t, "responses", aitest.Step{Status: 400, Input: 2, Output: 1})
			if mode == "monthly" {
				f.settings.MonthlyMicros = 20
			}
			b := f.publish(t)
			f.attempt(t, rc)
			ctx := t.Context()
			before := f.provider.Count()
			switch mode {
			case "source":
				settle, err := rc.Meter().Reserve(ctx, "source", 23)
				require.NoError(t, err)
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				settle(cancelled, 23, true)
				rc.Token = uuid.New()
				_, err = rc.Meter().Begin(ctx, 1, true)
				require.ErrorIs(t, err, repo.ErrLeaseLost)
			case "charged failure":
				_, _, usage, err := RunStage(ctx, b, d, rc, Inputs{Text: "fixture"})
				require.ErrorIs(t, err, ai.ErrProvider)
				require.EqualValues(t, 10, usage.CostMicros)
			case "monthly":
				_, _, usage, err := RunStage(ctx, b, d, rc, Inputs{Text: "fixture"})
				require.Equal(t, "ceiling:ai_month", PauseReason(err), "%v", err)
				require.Zero(t, usage.CostMicros)
				require.Equal(t, before, f.provider.Count())
			}
			row, err := f.client.EnrichReservation.Query().Only(ctx)
			require.NoError(t, err)
			require.True(t, row.CostKnown)
			require.Equal(t, map[string]int64{"source": 23, "charged failure": 10, "monthly": 0}[mode], *row.SettledMicros)
		})
	}
}
