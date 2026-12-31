package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const inboxPath = "/api/v1/inbox"

func TestInbox_FailedRunEntryAndDismissIsShared(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, member := o.member("inbox-member@example.test")
	ctx := t.Context()
	item := o.item("Lamp", o.location("Shelf", uuid.Nil))
	r := o.a.repos.Enrich
	_, err := r.CreateBatch(ctx, o.gid, repo.EnrichInitiator{UserID: o.uid, CredentialKind: "session"}, repo.EnrichBatchCreate{ItemIDs: []uuid.UUID{item}})
	require.NoError(t, err)
	c, ok, err := r.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = r.StartAttempt(ctx, o.gid, c.Run.ID, c.Token, string(spec.StageIdentify), "test", false, time.Now())
	require.NoError(t, err)
	require.NoError(t, r.ReleaseRun(ctx, o.gid, c.Run.ID, c.Token, "failed"))
	id := "enrichment_failed:" + c.Run.ID.String()
	body := map[string]string{"id": id}
	gid := o.gid.String()
	require.Equal(t, 401, f.request("GET", inboxPath, "", "", nil).Code)
	list := f.request("GET", inboxPath, member, gid, nil)
	require.Equal(t, 200, list.Code, list.Body.String())
	require.Equal(t, "private, no-store", list.Header().Get("Cache-Control"))
	for _, want := range []string{id, "Lamp", "identify", "rerun", "dismiss"} {
		require.Contains(t, list.Body.String(), want)
	}
	req := httptest.NewRequest(http.MethodPost, inboxPath+"/dismiss", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+member)
	req.Header.Set("X-Tenant", gid)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://unrelated.invalid")
	res := httptest.NewRecorder()
	o.r.ServeHTTP(res, req)
	require.Equal(t, 403, res.Code)
	require.Equal(t, 409, f.request("POST", inboxPath+"/dismiss", member, gid, map[string]string{"id": "enrichment:" + uuid.NewString()}).Code)
	require.Equal(t, 204, f.request("POST", inboxPath+"/dismiss", member, gid, body).Code)
	require.JSONEq(t, "[]", f.request("GET", inboxPath, member, gid, nil).Body.String())
	require.JSONEq(t, `{"count":0}`, f.request("GET", inboxPath+"/count", member, gid, nil).Body.String())
	// One collection has one Inbox: the owner no longer sees it either.
	require.JSONEq(t, `{"count":0}`, f.request("GET", inboxPath+"/count", o.token, gid, nil).Body.String())
	require.NoError(t, o.a.repos.Entities.DeleteByGroup(ctx, o.gid, item))
	require.JSONEq(t, "[]", f.request("GET", inboxPath, o.token, gid, nil).Body.String())
}

func TestInbox_ProjectedValuesAndCounts(t *testing.T) {
	o := newContactOwner(t)
	ctx := t.Context()
	item := o.item("Lamp", o.location("Shelf", uuid.Nil))
	who := repo.EnrichInitiator{UserID: o.uid, CredentialKind: "session"}
	r := o.a.repos.Enrich
	_, err := r.CreateBatch(ctx, o.gid, who, repo.EnrichBatchCreate{ItemIDs: []uuid.UUID{item}})
	require.NoError(t, err)
	c, ok, err := r.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	for _, stage := range []spec.Stage{spec.StageIdentify, spec.StageCable} {
		aid, err := r.StartAttempt(ctx, o.gid, c.Run.ID, c.Token, string(stage), "test", false, time.Now())
		require.NoError(t, err)
		_, err = r.AskQuestion(ctx, o.gid, c.Run.ID, c.Token, repo.EnrichQuestion{Stage: string(stage), AttemptID: aid, Kind: spec.QuestionOverwrite, Subject: map[spec.Stage]string{spec.StageIdentify: repo.HistoryFieldSerialNumber + ":identify", spec.StageCable: "cable:kind"}[stage], Prompt: map[spec.Stage]string{spec.StageIdentify: "Replace?", spec.StageCable: "Cable?"}[stage], Current: json.RawMessage(`"hidden-old"`), Proposed: json.RawMessage(`"hidden-new"`), Evidence: json.RawMessage(`[{"title":"hidden-source"}]`), Choices: json.RawMessage(`[{"ID":"keep","Label":"Keep"}]`)})
		require.NoError(t, err)
	}
	require.NoError(t, o.a.db.VehicleProfile.Create().SetEntityID(item).
		SetKind("automobile").SetDefinitionVersion(1).SetRevision(1).SetIdentifierFormat("vin").
		SetWheelLayout("x").SetPropulsion("x").SetFinalDrive("x").SetSuspension("x").SetBattery("x").
		SetRegistration(true).SetDistanceUnit("km").SetRidingHours(false).Exec(repo.FixtureCtx(ctx)))
	f := connectorFixture{owner: o}
	_, member := o.member("inbox-privacy@example.test")
	plain := f.request(http.MethodGet, inboxPath, member, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, plain.Code, plain.Body.String())
	require.Contains(t, plain.Body.String(), "Replace?")
	require.NotContains(t, plain.Body.String(), "hidden-")
	explicit := f.request(http.MethodGet, inboxPath+"?identifiers=true", member, o.gid.String(), nil)
	require.Contains(t, explicit.Body.String(), "hidden-new")
	require.Contains(t, explicit.Body.String(), "hidden-source")
	caller := services.EnrichCaller{GroupID: o.gid, Initiator: who}
	caller.Initiator.CredentialKind = "workload"
	caller.Initiator.IdentifierAccess = true
	entries, err := o.a.services.Inbox.List(ctx, caller, time.Now())
	require.NoError(t, err)
	require.Len(t, entries, 1)
	b, err := json.Marshal(entries)
	require.NoError(t, err)
	require.NotContains(t, string(b), "hidden-")
	caller.CableRead = true
	n, err := o.a.services.Inbox.Count(ctx, caller, time.Now())
	require.NoError(t, err)
	require.Equal(t, 2, n)
	entries, err = o.a.services.Inbox.List(ctx, caller, time.Now())
	require.NoError(t, err)
	for _, entry := range entries {
		require.Equal(t, "open", entry.Actions[0].Kind)
	}
	caller.Initiator.CredentialKind = "session"
	entries, err = o.a.services.Inbox.List(ctx, caller, time.Now())
	require.NoError(t, err)
	require.Len(t, entries, 2)
	for _, entry := range entries {
		require.Equal(t, "open", entry.Actions[0].Kind)
	}
	caller.Initiator.CableAccess = true
	entries, err = o.a.services.Inbox.List(ctx, caller, time.Now())
	require.NoError(t, err)
	require.Len(t, entries, 2)
	for _, entry := range entries {
		if entry.Statement == "Cable?" {
			require.Equal(t, "answer", entry.Actions[0].Kind)
			return
		}
	}
	t.Fatal("missing Cable question")
}

func TestInbox_DuplicateHTTP(t *testing.T) {
	t.Run("sqlite3", func(t *testing.T) { checkDuplicateHTTP(t, newContactOwner(t)) })
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("TEST_POSTGRES_URL")
		if dsn == "" {
			t.Skip("set TEST_POSTGRES_URL to a disposable server")
		}
		admin, err := sql.Open("pgx", dsn)
		require.NoError(t, err)
		t.Cleanup(func() { _ = admin.Close() })
		name := "inbox_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		_, err = admin.Exec("CREATE DATABASE " + name)
		require.NoError(t, err)
		t.Cleanup(func() { _, err := admin.Exec("DROP DATABASE " + name + " WITH (FORCE)"); require.NoError(t, err) })
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		u.Path = "/" + name
		db, err := sql.Open("pgx", u.String())
		require.NoError(t, err)
		a, tokens := newAuthTestAppWithClient(t, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))))
		a, _, _, _ = configureMCPTestRouter(t, a, tokens, func(c *config.Config) { c.Options.AllowRegistration = true })
		usr, err := a.services.User.GetSelf(t.Context(), tokens.Raw)
		require.NoError(t, err)
		a.bus = eventbus.New()
		router := chi.NewMux()
		a.mountRoutes(router, errchain.New(mid.Errors(zerolog.Nop())), a.repos)
		checkDuplicateHTTP(t, &mcpOwner{t: t, a: a, r: router, token: tokens.Raw, uid: usr.ID, gid: usr.DefaultGroupID})
	})
}
func checkDuplicateHTTP(t *testing.T, o *mcpOwner) {
	t.Helper()
	ctx := repo.FixtureCtx(t.Context())
	shelf := o.location("Shelf", uuid.Nil)
	for _, name := range []string{"Lumen", "Arc"} {
		id := o.item(name, shelf)
		o.a.db.Entity.UpdateOneID(id).SetSerialNumber("CODE 1234").ExecX(ctx)
	}
	f := connectorFixture{owner: o}
	gid := o.gid.String()
	var rows []struct{ ID string }
	require.NoError(t, json.Unmarshal(f.request("GET", inboxPath, o.token, gid, nil).Body.Bytes(), &rows))
	require.Len(t, rows, 1)
	require.Len(t, rows[0].ID, 92)
	body := map[string]any{"id": rows[0].ID}
	require.Equal(t, 204, f.request("POST", inboxPath+"/dismiss", o.token, gid, body).Code)
	require.Equal(t, 409, f.request("POST", inboxPath+"/dismiss", o.token, gid, body).Code)
	for _, days := range []int{0, 31} {
		body["days"] = days
		require.Equal(t, 422, f.request("POST", inboxPath+"/snooze", o.token, gid, body).Code)
	}
}
