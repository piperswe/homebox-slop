package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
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
	require.Equal(t, 404, f.request("POST", inboxPath+"/dismiss", member, gid, map[string]string{"id": "enrichment:" + uuid.NewString()}).Code)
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
		_, err = r.AskQuestion(ctx, o.gid, c.Run.ID, c.Token, repo.EnrichQuestion{Stage: string(stage), AttemptID: aid, Kind: spec.QuestionOverwrite, Subject: repo.HistoryFieldSerialNumber + ":" + string(stage), Prompt: "Replace?", Current: json.RawMessage(`"hidden-old"`), Proposed: json.RawMessage(`"hidden-new"`), Evidence: json.RawMessage(`[{"title":"hidden-source"}]`), Choices: json.RawMessage(`[{"ID":"keep","Label":"Keep"}]`)})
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
}
