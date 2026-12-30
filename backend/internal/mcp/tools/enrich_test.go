package tools

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/ent/runtime"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	_ "github.com/sysadminsmedia/homebox/backend/internal/data/migrations/sqlite3"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/stages"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

// Publish against a local provider so Start reaches selection validation.
func enrichmentRuntime(t *testing.T, db *sql.DB, scope ai.Scope) *ai.Runtime {
	ctx := t.Context()
	server := httptest.NewServer(&aitest.Provider{})
	t.Cleanup(server.Close)
	target := ai.Target{ID: "local", Provider: "openai", Endpoint: server.URL + "/v1", Networks: []string{"127.0.0.1/32"}, Source: "keyless", Version: 1, Timeout: 120, Concurrency: 8, Attempts: 2, Features: ai.EnrichAssignable(), Data: []string{"name"}}
	rt := ai.NewRuntime(ai.NewStore(db, ai.Options{ManualOnly: true, TestTargets: []ai.Target{target}}), embed.NewInferenceLimits(8))
	settings := ai.Settings{
		Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: "local", Enabled: true, Timeout: 120, Attempts: 2, Concurrency: 8, Prices: map[string]ai.Price{"m": {Request: new(int64(10))}}}},
		Profiles:    []ai.Profile{{ID: "fast", Name: "Fast", Connection: "one", Model: "m", Operation: "responses", OutputLimit: 4096, OutputMode: "json_schema"}},
		Assignments: map[string]ai.Assignment{ai.FeatureEnrichDefault: {Mode: ai.ModeAssigned, Profile: "fast", Data: []string{"name"}}},
	}
	v, err := rt.SaveDraft(ctx, scope, 0, settings)
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, v, ai.FeatureEnrichDefault, "fast", true)
	require.NoError(t, err)
	plan, err := rt.Plan(ctx, scope, v, false)
	require.NoError(t, err)
	approval := ai.Approval{Version: v, Digest: plan.Digest}
	for _, flow := range plan.Flows {
		if flow.Changed {
			approval.Approve = append(approval.Approve, flow.Digest)
		}
	}
	_, err = rt.Apply(ctx, scope, approval, false)
	require.NoError(t, err)
	return rt
}

var registerEnrichment = sync.OnceFunc(func() { enrich.RegisterTools(); stages.RegisterAll() })

func TestEnrichmentTools(t *testing.T) {
	registerEnrichment()
	db, err := sql.Open("sqlite3", t.TempDir()+"/tools.db?_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	fs, err := migrations.Migrations("sqlite3")
	require.NoError(t, err)
	goose.SetBaseFS(fs)
	require.NoError(t, goose.SetDialect("sqlite3"))
	require.NoError(t, goose.Up(db, "sqlite3"))
	client := ent.NewClient(ent.Driver(entsql.OpenDB("sqlite3", db)))
	bus := eventbus.New()
	go func() { _ = bus.Run(t.Context()) }()
	r := repo.New(client, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	ctx := t.Context()
	group, err := r.Groups.GroupCreate(ctx, "Workshop", uuid.Nil)
	require.NoError(t, err)
	user, err := r.Users.Create(ctx, repo.UserCreate{Name: "Rey", Email: "rey@example.test", DefaultGroupID: group.ID, Password: new("fictional-password")})
	require.NoError(t, err)
	add := func(gid uuid.UUID) uuid.UUID {
		shelf, err := r.EntityTypes.GetDefault(ctx, gid, true)
		require.NoError(t, err)
		typ, err := r.EntityTypes.GetDefault(ctx, gid, false)
		require.NoError(t, err)
		parent, err := r.Entities.Create(repo.WithoutHistory(ctx), gid, repo.EntityCreate{Name: "Shelf", EntityTypeID: shelf.ID})
		require.NoError(t, err)
		item, err := r.Entities.Create(repo.WithoutHistory(ctx), gid, repo.EntityCreate{Name: "Camera", ParentID: parent.ID, EntityTypeID: typ.ID})
		require.NoError(t, err)
		return item.ID
	}
	id := add(group.ID)
	other, err := r.Groups.GroupCreate(ctx, "Other", uuid.Nil)
	require.NoError(t, err)
	foreign := add(other.ID)
	ctx = services.SetUserCtx(ctx, &user, "")
	rt := enrichmentRuntime(t, db, ai.Scope{Group: group.ID, Actor: user.ID})
	env := &Env{Repos: r, Services: &services.AllServices{Enrich: services.NewEnrichService(r, rt, config.BarcodeAPIConf{}, nil)}, Config: Config{WebURL: "https://example.test", AppBase: "/home/"}}
	tools := map[string]ToolDef{}
	for _, tool := range AllTools(env) {
		tools[tool.Name] = tool
	}
	call := func(t *testing.T, c context.Context, name string, args map[string]any) any {
		t.Helper()
		require.NotNil(t, tools[name].Handler, name)
		out, err := tools[name].Handler(c, args)
		require.NoError(t, err)
		return out
	}
	t.Run("StartRejectsOtherCollection", func(t *testing.T) {
		require.NotNil(t, tools["enrichment_start"].Handler)
		_, err := tools["enrichment_start"].Handler(ctx, map[string]any{"itemIds": []string{foreign.String()}})
		require.ErrorIs(t, err, repo.ErrEnrichInvalid)
	})
	args := map[string]any{"itemIds": []string{id.String()}, "explicit": true}
	estimate := call(t, ctx, "enrichment_estimate", args).(services.Estimate)
	require.Equal(t, 1, estimate.Items)
	require.NotEmpty(t, estimate.Stages)
	t.Run("CredentialContext", func(t *testing.T) {
		id := uuid.New()
		key := services.SetAPIKeyAuth(ctx)
		_, err := enrichmentCaller(key, env)
		require.ErrorIs(t, err, errUnauthenticated)
		c, err := enrichmentCaller(services.SetStaticAPIKeyAuth(key, id), env)
		require.NoError(t, err)
		require.Equal(t, "api_key", c.Initiator.CredentialKind)
		require.Equal(t, &id, c.Initiator.CredentialID)
		require.True(t, c.Initiator.IdentifierAccess)
		workload := services.SetWorkloadIdentityAuth(key, id)
		c, err = enrichmentCaller(workload, env)
		require.NoError(t, err)
		require.Equal(t, "workload", c.Initiator.CredentialKind)
		require.Equal(t, &id, c.Initiator.CredentialID)
		require.False(t, c.Initiator.IdentifierAccess)
		scopes := []string{oauth.ScopeInventoryRead}
		c, err = enrichmentCaller(repo.WithCableActor(oauth.WithGrantScopes(ctx, scopes), user.ID, repo.CableRead), env)
		require.NoError(t, err)
		require.Equal(t, "oauth", c.Initiator.CredentialKind)
		require.Equal(t, scopes, c.Initiator.Scopes)
		require.Nil(t, c.Initiator.CredentialID)
		require.True(t, c.CableRead)
		require.False(t, c.Initiator.CableAccess)
	})
	start := call(t, ctx, "enrichment_start", args).(map[string]any)
	batch := start["batchId"].(uuid.UUID)
	require.Equal(t, 1, start["total"])
	require.Equal(t, "https://example.test/home/enrichment/"+batch.String(), start["url"])
	byBatch := map[string]any{"batchId": batch.String()}
	call(t, ctx, "enrichment_batch_get", byBatch)
	call(t, ctx, "enrichment_batches_list", nil)
	call(t, ctx, "enrichment_runs_list", byBatch)
	claim, ok, err := r.Enrich.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	photo := uuid.New()
	apply := func(stage enrich.Stage, field, value string) {
		aid, err := r.Enrich.StartAttempt(ctx, group.ID, claim.Run.ID, claim.Token, string(stage), "fast", false, time.Now())
		require.NoError(t, err)
		rc := &enrich.RunContext{Repos: r, RunID: claim.Run.ID, GroupID: group.ID, EntityID: id, BatchID: batch, Token: claim.Token, AttemptID: aid, Retrieved: &enrich.Retrieved{}}
		rc.Retrieved.AddImage(photo)
		item, err := r.Entities.GetOneByGroup(ctx, group.ID, id)
		require.NoError(t, err)
		in := enrich.Inputs{Revision: item.UpdatedAt, Values: map[string]json.RawMessage{"name": json.RawMessage(`"Camera"`), repo.HistoryFieldSerialNumber: json.RawMessage(`""`)}}
		change := enrich.Change{Field: field, Value: json.RawMessage(value), Basis: "observed", Source: enrich.Evidence{Kind: "held_item", AttachmentID: &photo}}
		_, err = enrich.NewWriter(r).Apply(ctx, rc, enrich.Definition{Stage: stage, Owns: []string{field}}, in, enrich.Result{State: enrich.StateVerified, Changes: []enrich.Change{change}})
		require.NoError(t, err)
	}
	apply(enrich.StageIdentify, repo.HistoryFieldSerialNumber, `"SECRET-1234"`)
	byRun := map[string]any{"runId": claim.Run.ID.String()}
	t.Run("WorkloadRunHidesSerialAndEvidence", func(t *testing.T) {
		detail := func(c context.Context) string {
			b, err := json.Marshal(call(t, c, "enrichment_run_get", byRun))
			require.NoError(t, err)
			return string(b)
		}
		visible := detail(ctx)
		masked := detail(services.SetWorkloadIdentityAuth(services.SetAPIKeyAuth(ctx), uuid.New()))
		for _, v := range []string{"SECRET-1234", photo.String()} {
			require.Contains(t, visible, v)
			require.NotContains(t, masked, v)
		}
	})
	apply(enrich.StageRecord, "name", `"New camera"`)
	t.Run("AnswerAppliesChange", func(t *testing.T) {
		qs := call(t, ctx, "enrichment_questions_list", byBatch).([]repo.EnrichQuestion)
		require.Len(t, qs, 1)
		call(t, ctx, "enrichment_question_answer", map[string]any{"questionId": qs[0].ID.String(), "choice": "apply", "note": "Confirmed"})
		item, err := r.Entities.GetOneByGroup(ctx, group.ID, id)
		require.NoError(t, err)
		require.Equal(t, "New camera", item.Name)
	})
	call(t, ctx, "enrichment_item_status", map[string]any{"itemId": id.String()})
	call(t, ctx, "enrichment_run_undo", byRun)
}
