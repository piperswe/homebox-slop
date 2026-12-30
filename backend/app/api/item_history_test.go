package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	historyMaker      = "Northwind"
	historyKeyMaker   = "manufacturer"
	historyKeySerial  = "serialNumber"
	historySerial     = "SN-4471-A"
	historySecondUser = "outsider@example.com"
	// historyOwner is the name newMCPOwner registers its user with.
	historyOwner = "Owner"
)

func (o *mcpOwner) history(token, id, query string) (int, repo.ItemHistoryPage) {
	o.t.Helper()
	rec := o.rest(http.MethodGet, "/entities/"+id+"/history"+query, token, nil)
	var page repo.ItemHistoryPage
	if rec.Code == http.StatusOK {
		require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), &page), rec.Body.String())
		assert.Equal(o.t, "private, no-store", rec.Header().Get("Cache-Control"))
	}
	return rec.Code, page
}

func (o *mcpOwner) put(token string, id uuid.UUID, change func(map[string]any)) {
	o.t.Helper()
	rec := o.rest(http.MethodPut, "/entities/"+id.String(), token, o.putBody(id, change))
	require.Equal(o.t, http.StatusOK, rec.Code, rec.Body.String())
}

func historyChange(t *testing.T, page repo.ItemHistoryPage, field string) repo.ItemChange {
	t.Helper()
	for _, change := range page.Changes {
		if change.Kind == repo.HistoryFieldKind && change.Field == field {
			return change
		}
	}
	require.Failf(t, "no change", "no change to %q in %+v", field, page.Changes)
	return repo.ItemChange{}
}

func TestItemHistoryEndpoint(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("History kit", uuid.Nil)
	o.put(o.token, id, func(body map[string]any) { body[historyKeyMaker] = historyMaker })

	code, page := o.history(o.token, id.String(), "")
	require.Equal(t, http.StatusOK, code)
	change := historyChange(t, page, historyKeyMaker)
	assert.JSONEq(t, `"Northwind"`, string(change.New))
	assert.Equal(t, repo.ActorUser, change.Actor.Kind)
	assert.Equal(t, repo.OriginWeb, change.Actor.Origin)
	assert.Equal(t, historyOwner, change.Actor.Label)
	assert.Equal(t, o.uid, change.Actor.UserID)
	assert.NotEqual(t, uuid.Nil, change.ChangeSet)

	t.Run("another collection gets 404", func(t *testing.T) {
		ctx := context.Background()
		const password = "a different long password"
		_, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{Name: "Outsider", Email: historySecondUser, Password: password})
		require.NoError(t, err)
		tokens, err := o.a.services.User.Login(ctx, historySecondUser, password, false)
		require.NoError(t, err)
		code, _ := o.history(tokens.Raw, id.String(), "")
		assert.Equal(t, http.StatusNotFound, code)
	})

	t.Run("signed out gets 401", func(t *testing.T) {
		code, _ := o.history("", id.String(), "")
		assert.Equal(t, http.StatusUnauthorized, code)
	})

	t.Run("an item that does not exist gets 404", func(t *testing.T) {
		code, _ := o.history(o.token, uuid.NewString(), "")
		assert.Equal(t, http.StatusNotFound, code)
	})

	t.Run("limit is capped at 200 and pages follow the cursor", func(t *testing.T) {
		ctx := context.Background()
		rows := make([]*ent.ItemHistoryCreate, 0, 230)
		// Timestamps as the history writer makes them: UTC, whole microseconds.
		base := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
		for i := range 230 {
			at := base.Add(time.Duration(i) * time.Microsecond)
			rows = append(rows, o.a.db.ItemHistory.Create().SetGroupID(o.gid).SetEntityID(id).
				SetCreatedAt(at).SetUpdatedAt(at).
				SetChangeSet(uuid.New()).SetActorKind(repo.ActorSystem).SetActorLabel("System").
				SetKind(repo.HistoryFieldKind).SetField("notes").SetNewValue(`"x"`))
		}
		require.NoError(t, o.a.db.ItemHistory.CreateBulk(rows...).Exec(ctx))

		code, first := o.history(o.token, id.String(), "?limit=1000")
		require.Equal(t, http.StatusOK, code)
		assert.Len(t, first.Changes, 200)
		require.NotEmpty(t, first.NextCursor)

		code, rest := o.history(o.token, id.String(), "?limit=1000&cursor="+first.NextCursor)
		require.Equal(t, http.StatusOK, code)
		seen := map[uuid.UUID]bool{}
		for _, change := range append(first.Changes, rest.Changes...) {
			assert.False(t, seen[change.ID], "a change is returned once")
			seen[change.ID] = true
		}
		// 230 inserted, the create, and the manufacturer change.
		assert.Len(t, seen, 232)
		assert.Empty(t, rest.NextCursor)

		code, def := o.history(o.token, id.String(), "")
		require.Equal(t, http.StatusOK, code)
		assert.Len(t, def.Changes, 50)
	})

	t.Run("bad paging is refused", func(t *testing.T) {
		for _, query := range []string{"?limit=abc", "?limit=0", "?limit=-3", "?cursor=not-a-cursor"} {
			code, _ := o.history(o.token, id.String(), query)
			assert.Equal(t, http.StatusUnprocessableEntity, code, query)
		}
	})
}

// The three ways in: the web app, an API key over REST, and an API key
// through an MCP tool. Each is recorded as what it was.
func TestItemHistoryRecordsHowAChangeArrived(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("Origin kit", uuid.Nil)
	key, err := o.a.services.User.CreateAPIKey(context.Background(), o.uid, repo.APIKeyCreate{Name: "Sync key"})
	require.NoError(t, err)

	o.put(o.token, id, func(body map[string]any) { body[historyKeyMaker] = "First" })
	o.put(key.Token, id, func(body map[string]any) { body[historyKeyMaker] = "Second" })
	var item map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_get", map[string]any{"id": id.String()})), &item))
	text, failed := o.callAs(key.Token, "items_update", map[string]any{
		"id": id.String(), testMCPVersionKey: item["updatedAt"], historyKeyMaker: "Third",
	})
	require.False(t, failed, text)

	code, page := o.history(o.token, id.String(), "")
	require.Equal(t, http.StatusOK, code)
	type arrival struct{ value, kind, origin, label string }
	var got []arrival
	for _, change := range page.Changes {
		if change.Kind == repo.HistoryFieldKind && change.Field == historyKeyMaker {
			got = append(got, arrival{string(change.New), change.Actor.Kind, change.Actor.Origin, change.Actor.Label})
		}
	}
	assert.Equal(t, []arrival{
		{`"Third"`, repo.ActorAPIKey, repo.OriginMCP, "Sync key"},
		{`"Second"`, repo.ActorAPIKey, repo.OriginAPI, "Sync key"},
		{`"First"`, repo.ActorUser, repo.OriginWeb, historyOwner},
	}, got)
}

// A vehicle's serial number is an identifier. Its history rows stay, with
// who and when, and the values are for a caller who asks for identifiers and
// may have them.
func TestItemHistoryWithholdsVehicleSerial(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("Runabout", uuid.Nil)
	o.put(o.token, id, func(body map[string]any) { body[historyKeySerial] = historySerial })

	_, page := o.history(o.token, id.String(), "")
	plain := historyChange(t, page, historyKeySerial)
	assert.False(t, plain.Masked)
	assert.Contains(t, string(plain.New), historySerial)

	// The profile arrives after the serial number was recorded.
	ctx := repo.FixtureCtx(context.Background())
	require.NoError(t, o.a.db.VehicleProfile.Create().SetEntityID(id).
		SetKind("automobile").SetDefinitionVersion(1).SetRevision(1).SetIdentifierFormat("vin").
		SetWheelLayout("x").SetPropulsion("x").SetFinalDrive("x").SetSuspension("x").SetBattery("x").
		SetRegistration(true).SetDistanceUnit("km").SetRidingHours(false).Exec(ctx))

	rec := o.rest(http.MethodGet, "/entities/"+id.String()+"/history", o.token, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), historySerial, "a passive read carries no serial number")
	_, page = o.history(o.token, id.String(), "")
	masked := historyChange(t, page, historyKeySerial)
	assert.True(t, masked.Masked)
	assert.JSONEq(t, `null`, string(masked.New))
	assert.Equal(t, historyOwner, masked.Actor.Label)
	assert.False(t, masked.At.IsZero())

	_, page = o.history(o.token, id.String(), "?identifiers=true")
	shown := historyChange(t, page, historyKeySerial)
	assert.False(t, shown.Masked)
	assert.Contains(t, string(shown.New), historySerial)

	// A workload identity never gets identifiers, and asking is refused.
	workload := services.Context{
		Context: services.SetWorkloadIdentityAuth(context.Background(), uuid.New()),
		UID:     o.uid, GID: o.gid,
	}
	_, err := o.a.services.Entities.History(workload, id, "", 0, true)
	require.ErrorIs(t, err, services.ErrVehicleIdentifiers)
	seen, err := o.a.services.Entities.History(workload, id, "", 0, false)
	require.NoError(t, err)
	hidden := historyChange(t, seen, historyKeySerial)
	assert.True(t, hidden.Masked)
	assert.JSONEq(t, `null`, string(hidden.New))
	assert.Equal(t, historyOwner, hidden.Actor.Label)
}
