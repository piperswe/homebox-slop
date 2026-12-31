package main

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	v1 "github.com/sysadminsmedia/homebox/backend/app/api/handlers/v1"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const enrichmentPath = "/api/v1/enrichment/"

func publishEnrichModel(t *testing.T, o *mcpOwner) {
	t.Helper()
	ctx := t.Context()
	files, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	for _, name := range []string{"20261231000042_ai_settings.sql", "20261231000045_household_ai.sql", "20261231000046_ai_cost_source.sql", "20261231000054_ai_settlements.sql"} {
		raw, err := fs.ReadFile(files, "sqlite3/"+name)
		require.NoError(t, err)
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		_, err = o.a.db.Sql().ExecContext(ctx, up)
		require.NoError(t, err)
	}
	provider := httptest.NewServer(&aitest.Provider{})
	t.Cleanup(provider.Close)
	target := ai.Target{ID: "local", Provider: "openai", Endpoint: provider.URL + "/v1", Networks: []string{"127.0.0.1/32"}, Source: "keyless", Version: 1, Timeout: 120, Concurrency: 4, Attempts: 1, Features: ai.EnrichAssignable(), Data: []string{"name"}}
	rt := ai.NewRuntime(ai.NewStore(o.a.db.Sql(), ai.Options{ManualOnly: true, TestTargets: []ai.Target{target}}), embed.NewInferenceLimits(4))
	scope := ai.Scope{Group: o.gid, Actor: o.uid}
	fee := int64(10)
	draft := ai.Settings{Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: "local", Enabled: true, Timeout: 120, Attempts: 1, Concurrency: 4, Prices: map[string]ai.Price{"m": {Request: &fee}}}},
		Profiles:    []ai.Profile{{ID: "fast", Name: "Fast", Connection: "one", Model: "m", Operation: "responses", OutputLimit: 4096, OutputMode: "json_schema"}},
		Assignments: map[string]ai.Assignment{ai.FeatureEnrichDefault: {Mode: ai.ModeAssigned, Profile: "fast", Data: []string{"name"}}}}
	version, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	_, err = rt.Probe(ctx, scope, version, ai.FeatureEnrichDefault, "fast", true)
	require.NoError(t, err)
	plan, err := rt.Plan(ctx, scope, version, false)
	require.NoError(t, err)
	approval := ai.Approval{Version: version, Digest: plan.Digest}
	for _, flow := range plan.Flows {
		if flow.Changed {
			approval.Approve = append(approval.Approve, flow.Digest)
		}
	}
	_, err = rt.Apply(ctx, scope, approval, false)
	require.NoError(t, err)
	o.a.services.Enrich = services.NewEnrichService(o.a.repos, rt, o.a.conf.Barcode, nil)
}

func TestEnrichMemberBatch(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	uid, member := o.member("batch@example.test")
	item := o.item("Lamp", o.location("Shed", uuid.Nil))
	in := services.StartInput{ItemIDs: []uuid.UUID{item}}
	call := func(method, path string, body any, code int) string {
		t.Helper()
		res := f.request(method, enrichmentPath+path, member, o.gid.String(), body)
		require.Equal(t, code, res.Code, path+" "+res.Body.String())
		return res.Body.String()
	}
	require.Contains(t, call("POST", "batches", services.StartInput{}, 422), "invalid")
	require.Contains(t, call("POST", "batches", in, 422), "no_model")
	publishEnrichModel(t, o)
	require.Contains(t, call("POST", "estimate", in, 200), `"items":1`)
	var b repo.EnrichBatch
	require.NoError(t, json.Unmarshal([]byte(call("POST", "batches", in, 201)), &b))
	require.Equal(t, uid, b.CreatedBy)
	path := "batches/" + b.ID.String()
	for _, p := range []string{"batches", path, path + "/runs"} {
		require.Contains(t, call("GET", p, nil, 200), b.ID.String())
	}
	for _, op := range []string{"pause", "resume", "cancel"} {
		call("POST", path+"/"+op, nil, 204)
	}
	key, err := o.a.services.User.CreateAPIKey(t.Context(), uid, repo.APIKeyCreate{Name: "batch key"})
	require.NoError(t, err)
	res := f.request("POST", enrichmentPath+"batches", key.Token, o.gid.String(), in)
	require.Equal(t, 201, res.Code, res.Body.String())
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &b))
	saved, err := o.a.repos.Enrich.Batch(t.Context(), o.gid, b.ID)
	require.NoError(t, err)
	require.Equal(t, "api_key", saved.Initiator.CredentialKind)
	require.Equal(t, &key.ID, saved.Initiator.CredentialID)
	auth, err := o.a.verifyMCPToken(t.Context(), key.Token)
	require.NoError(t, err)
	require.Equal(t, key.ID, auth.APIKeyID)
}

func TestEnrichSecrets(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, member := o.member("secret@example.test")
	const marker = "secret-not-for-output"
	call := func(token, method, path string, body any, code int) string {
		t.Helper()
		res := f.request(method, enrichmentPath+path, token, o.gid.String(), body)
		require.NotContains(t, res.Body.String(), marker)
		require.Equal(t, code, res.Code, res.Body.String())
		return res.Body.String()
	}
	const pair = "sources/ebay/secrets"
	values := map[string]string{"ebay_client_id": "id", "ebay_client_secret": marker}
	payload := map[string]any{"values": values}
	call(member, "PUT", pair, payload, 403)
	call(member, "DELETE", pair, nil, 403)
	call(o.token, "PUT", "secrets/ebay_client_id", v1.EnrichSecret{Value: marker}, 422)
	call(o.token, "DELETE", "secrets/ebay_client_secret", nil, 422)
	call(o.token, "PUT", "sources/exa/secrets", payload, 422)
	call(o.token, "PUT", pair, payload, 204)
	delete(values, "ebay_client_secret")
	call(o.token, "PUT", pair, payload, 422)
	require.Contains(t, call(o.token, "GET", "settings", nil, 200), `"secretsSet":["ebay_client_id","ebay_client_secret"]`)
	call(o.token, "DELETE", pair, nil, 204)
	const path = "secrets/exa"
	body := v1.EnrichSecret{Value: marker}
	call(member, "PUT", path, body, 403)
	call(member, "DELETE", path, nil, 403)
	call(member, "GET", "settings", nil, 403)
	call(member, "GET", "sources", nil, 403)
	call(o.token, "PUT", path, map[string]string{"unexpectedSecret": marker}, 400)
	call(member, "PUT", "settings", repo.DefaultEnrichSettings(), 403)
	// No sealing key is needed, as for connection credentials.
	call(o.token, "PUT", path, body, 204)
	require.Contains(t, call(o.token, "GET", "settings", nil, 200), `"secretsSet":["exa"]`)
	cfg := &config.Config{}
	cfg.AI.SealKey = base64.StdEncoding.EncodeToString(make([]byte, 32))
	o.a.services.Enrich = services.NewEnrichService(o.a.repos, ai.Open(nil, cfg, nil, nil), cfg.Barcode, nil)
	call(o.token, "PUT", path, body, 204)
	require.Contains(t, call(o.token, "GET", "settings", nil, 200), `"secretsSet":["exa"]`)
	require.Contains(t, call(o.token, "GET", "sources", nil, 200), `"name":"exa"`)
	call(o.token, "DELETE", path, nil, 204)
	require.Contains(t, call(o.token, "GET", "settings", nil, 200), `"secretsSet":[]`)
}

func TestEnrichProjectionAndTenantIsolation(t *testing.T) {
	f := newConnectorFixture(t)
	o := f.owner
	_, member := o.member("read@example.test")
	ctx := t.Context()
	r := o.a.repos.Enrich
	in := services.StartInput{ItemIDs: []uuid.UUID{f.item}}
	b, err := r.CreateBatch(ctx, o.gid, repo.EnrichInitiator{UserID: o.uid}, repo.EnrichBatchCreate{ItemIDs: in.ItemIDs})
	require.NoError(t, err)
	claim, ok, err := r.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	id := claim.Run.ID
	aid, err := r.StartAttempt(ctx, o.gid, id, claim.Token, "identify", "hidden-profile", false, time.Now())
	require.NoError(t, err)
	require.NoError(t, r.AppendTranscript(ctx, o.gid, id, claim.Token, aid, repo.EnrichTranscriptEvent{Kind: "message", Restricted: true, Payload: json.RawMessage(`"serial-private"`)}))
	q, err := r.AskQuestion(ctx, o.gid, id, claim.Token, repo.EnrichQuestion{Stage: "identify", AttemptID: aid, Subject: repo.HistoryFieldSerialNumber, Kind: spec.QuestionOverwrite, Choices: json.RawMessage(`[{"ID":"keep"}]`), Proposed: json.RawMessage(`"serial-private"`), Evidence: json.RawMessage(`[{"title":"private-evidence"}]`)})
	require.NoError(t, err)
	err = r.Apply(ctx, o.gid, id, claim.Token, func(w *repo.EnrichWrite) error {
		return w.SaveStage("identify", repo.EnrichStageUpdate{State: "waiting", Decision: json.RawMessage(`{"asked":[{"field":"serialNumber","value":"serial-private","source":{"title":"private-evidence"}}]}`)})
	})
	require.NoError(t, err)
	batch := enrichmentPath + "batches/" + b.ID.String()
	run := enrichmentPath + "runs/" + id.String()
	item := f.path + "/enrichment"
	questions := enrichmentPath + "questions"
	transcript := enrichmentPath + "attempts/" + aid.String() + "/transcript"
	res := f.request("GET", transcript, member, o.gid.String(), nil)
	require.Equal(t, 200, res.Code)
	require.Contains(t, res.Body.String(), `"Payload":null`)
	require.NotContains(t, res.Body.String(), "serial-private")
	require.Contains(t, f.request("GET", transcript+"?identifiers=true", o.token, o.gid.String(), nil).Body.String(), "serial-private")
	require.Equal(t, 422, f.request("GET", run+"/attempts?pageSize=201", member, o.gid.String(), nil).Code)
	require.Equal(t, 422, f.request("POST", questions+"/"+q.ID.String()+"/answer?identifiers=true", member, o.gid.String(), repo.AnswerInput{Choice: "bogus"}).Code)
	for _, p := range []string{run, run + "/attempts", item, item + "/runs", batch + "/runs", questions + "?item=" + f.item.String()} {
		res := f.request("GET", p, member, o.gid.String(), nil)
		require.Equal(t, 200, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), id.String())
		for _, marker := range []string{"serial-private", "private-evidence", "hidden-profile"} {
			require.NotContains(t, res.Body.String(), marker)
		}
	}
	for _, p := range []string{run, item} {
		res := f.request("GET", p+"?identifiers=true", o.token, o.gid.String(), nil)
		require.Contains(t, res.Body.String(), "serial-private")
		require.Contains(t, res.Body.String(), "private-evidence")
	}
	require.Equal(t, 200, f.request("POST", questions+"/"+q.ID.String()+"/answer?identifiers=true", member, o.gid.String(), repo.AnswerInput{Choice: "keep"}).Code)
	require.Equal(t, 200, f.request("POST", batch+"/answer-all", member, o.gid.String(), v1.EnrichAnswerAll{Key: "rename:name", Choice: "keep"}).Code)
	require.Equal(t, 200, f.request("POST", run+"/undo", member, o.gid.String(), nil).Code)
	other, err := o.a.repos.Groups.GroupCreate(ctx, "Second", o.uid)
	require.NoError(t, err)
	for _, p := range []string{batch, batch + "/runs", run, run + "/attempts", item, item + "/runs", questions + "?item=" + f.item.String(), questions + "?batch=" + b.ID.String(), transcript} {
		res := f.request("GET", p, o.token, other.ID.String(), nil)
		require.Equal(t, 404, res.Code, p+" "+res.Body.String())
	}
	for p, body := range map[string]any{batch + "/pause": nil, batch + "/resume": nil, batch + "/cancel": nil, run + "/undo": nil, questions + "/" + q.ID.String() + "/answer": repo.AnswerInput{Choice: "keep"}, batch + "/answer-all": v1.EnrichAnswerAll{Key: "rename:name", Choice: "keep"}, enrichmentPath + "estimate": in, enrichmentPath + "batches": in} {
		res := f.request("POST", p, o.token, other.ID.String(), body)
		require.Equal(t, 404, res.Code, p+" "+res.Body.String())
	}
}

func TestStartRevaluation_RunsOnlyValue(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	uid, token := o.member("member-value@example.test")
	ctx := t.Context()
	item := o.item("Desk lamp", o.location("Office", uuid.Nil))
	require.NoError(t, o.a.db.Entity.UpdateOneID(item).SetEstimatedMarketValue(0).SetEstimatedMarketValueDate(time.Now().UTC().AddDate(-2, 0, 0)).Exec(repo.FixtureCtx(ctx)))
	call := func(method string, body any, code int) []byte {
		r := f.request(method, enrichmentPath+"revalue", token, o.gid.String(), body)
		require.Equal(t, code, r.Code, r.Body.String())
		return r.Body.Bytes()
	}
	require.Contains(t, string(call("GET", nil, 200)), `"count":1`)
	call("POST", map[string]bool{}, 422)
	s := repo.DefaultEnrichSettings()
	revision := 0
	save := func() {
		var err error
		revision, err = o.a.repos.Enrich.SaveSettings(ctx, o.gid, revision, s)
		require.NoError(t, err)
	}
	s.Sources["exa"] = repo.EnrichSourceConfig{Enabled: false, Stages: []string{string(spec.StageValue)}}
	save()
	require.Contains(t, string(call("GET", nil, 200)), `"blocked":"no_source"`)
	call("POST", map[string]bool{}, 422)
	s.Sources["exa"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{string(spec.StageValue)}}
	save()
	require.Contains(t, string(call("GET", nil, 200)), `"blocked":"no_model"`)
	call("POST", map[string]bool{}, 422)
	publishEnrichModel(t, o)
	s.DisabledStages = []string{string(spec.StageValue)}
	save()
	require.Contains(t, string(call("GET", nil, 200)), `"blocked":"value_off"`)
	call("POST", map[string]bool{}, 422)
	s.DisabledStages = nil
	s.RevaluationDays = 0
	save()
	require.Contains(t, string(call("GET", nil, 200)), `"count":0`)
	call("POST", map[string]bool{}, 422)
	s.RevaluationDays = 365
	save()
	var batch repo.EnrichBatch
	require.NoError(t, json.Unmarshal(call("POST", map[string]bool{"dryRun": true, "silent": true}, 201), &batch))
	require.Equal(t, uid, batch.CreatedBy)
	require.Equal(t, []string{string(spec.StageValue)}, batch.Stages)
	require.True(t, batch.DryRun)
	require.True(t, batch.Silent)
}

func TestRevaluationCap(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, token := o.member("reviewer@example.test")
	room := o.location("Room", uuid.Nil)
	extra := o.item("Extra lamp", room)
	typ := o.entity(extra).EntityType.ID
	old := time.Now().UTC().AddDate(-2, 0, 0)
	ctx := repo.FixtureCtx(t.Context())
	for range 50 {
		items := make([]*ent.EntityCreate, 100)
		for i := range items {
			items[i] = o.a.db.Entity.Create().SetGroupID(o.gid).SetEntityTypeID(typ).SetParentID(room).SetName("Lamp").SetQuantity(1).SetEstimatedMarketValue(25).SetEstimatedMarketValueDate(old)
		}
		require.NoError(t, o.a.db.Entity.CreateBulk(items...).Exec(ctx))
	}
	check := func(capped bool) {
		t.Helper()
		r := f.request("GET", enrichmentPath+"revalue", token, o.gid.String(), nil)
		require.Equal(t, 200, r.Code, r.Body.String())
		var p services.RevaluePreview
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &p))
		require.Equal(t, 5000, p.Count)
		require.Equal(t, capped, p.Capped)
	}
	check(false)
	require.NoError(t, o.a.db.Entity.UpdateOneID(extra).SetEstimatedMarketValue(25).SetEstimatedMarketValueDate(old).Exec(ctx))
	check(true)
}
