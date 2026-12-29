package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

func TestGarageWheelRESTAndMCP(t *testing.T) {
	owner := newContactOwner(t)
	enableTestGarage(t, owner)
	vehicle := owner.create("items_create", map[string]any{"name": "M7 road vehicle"})
	location := owner.location("M7 storage", uuid.Nil)
	set := owner.item("M7 seasonal set", location)
	vehicleURL := "/api/v1/entities/" + vehicle.String()
	setURL := "/api/v1/entities/" + set.String() + "/wheel-item"
	request := func(method, path string, gid uuid.UUID, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+owner.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Tenant", gid.String())
		recorder := httptest.NewRecorder()
		owner.r.ServeHTTP(recorder, req)
		return recorder
	}
	record := request(http.MethodPut, vehicleURL+"/vehicle", owner.gid, repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: uuid.NewString()})
	require.Equal(t, http.StatusOK, record.Code, record.Body.String())
	record = request(http.MethodGet, setURL, owner.gid, nil)
	require.Equal(t, http.StatusOK, record.Code, record.Body.String())
	require.JSONEq(t, "null", record.Body.String())
	grant := func(scope string) string {
		browser := newMCPBrowser(t, owner.r)
		return browser.tokens(browser.consent(owner.token, scope)).AccessToken
	}
	reader, writer := grant(oauth.ScopeInventoryRead), grant(oauth.ScopeInventoryWrite)
	const saveWheelSpec = "vehicles_save_wheel_item"
	const readTireSets = "vehicles_tire_sets"
	const expectedRevision = "expectedRevision"
	spec := map[string]any{"id": set, "specification": map[string]any{
		"kind": "tire_set", "layout": "four", testServiceRequestKey: "m7-register", expectedRevision: 0,
	}}
	_, denied := owner.callRaw(reader, saveWheelSpec, spec)
	require.Contains(t, denied, "error")
	encoded, err := json.Marshal(spec)
	require.NoError(t, err)
	code := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", saveWheelSpec, encoded)}
	_, denied = owner.callRaw(reader, garageCodeWrite, code)
	require.Contains(t, denied, "error")
	saved, failed := owner.callAs(writer, saveWheelSpec, spec)
	require.False(t, failed, saved)
	replayed, failed := owner.callAs(writer, garageCodeWrite, code)
	require.False(t, failed, replayed)
	var result struct{ Result json.RawMessage }
	require.NoError(t, json.Unmarshal([]byte(replayed), &result))
	require.JSONEq(t, saved, string(result.Result))
	const privateNotes = "private warranty fixture"
	require.NoError(t, owner.a.db.GarageWheelItem.Update().Where(garagewheelitem.ItemID(set)).
		SetWarrantyMonths(36).SetWarrantyNotes(privateNotes).SetWarrantyDistance("10000").SetWarrantyUnit("mi").Exec(t.Context()))
	warrantyKeys := []string{"warrantyDistance", "warrantyUnit", "warrantyMonths", "warrantyNotes"}
	read, failed := owner.callAs(reader, "vehicles_wheel_item", map[string]any{"id": set})
	require.False(t, failed, read)
	var specification map[string]any
	require.NoError(t, json.Unmarshal([]byte(read), &specification))
	require.Contains(t, specification, "storage")
	for _, key := range warrantyKeys {
		require.NotContains(t, specification, key)
	}
	specification[expectedRevision] = specification["revision"]
	specification[testServiceRequestKey], specification["size"] = "m7-edit-roundtrip", "225/45R17"
	roundtrip, failed := owner.callAs(writer, saveWheelSpec, map[string]any{"id": set, "specification": specification})
	require.False(t, failed, roundtrip)
	require.Contains(t, roundtrip, "225/45R17")
	for _, key := range warrantyKeys {
		require.NotContains(t, roundtrip, key)
	}
	storedWheel := request(http.MethodGet, setURL, owner.gid, nil)
	var warranty repo.WheelItemView
	require.NoError(t, json.Unmarshal(storedWheel.Body.Bytes(), &warranty))
	require.Equal(t, privateNotes, warranty.WarrantyNotes)
	require.Equal(t, 36, warranty.WarrantyMonths)
	require.Equal(t, "10000", warranty.WarrantyDistance)
	require.Equal(t, "mi", warranty.WarrantyUnit)
	for _, value := range []string{"", privateNotes} {
		specification["warrantyNotes"] = value
		owner.fails(saveWheelSpec, map[string]any{"id": set, "specification": specification}, "validation_error")
	}
	delete(specification, "warrantyNotes")
	const changeURL = "/api/v1/garage/wheel-fitments"
	command := repo.WheelFitmentInput{RequestKey: "m7-mount", ConfirmWarnings: true, Changes: []repo.WheelFitmentChange{{
		InstallationChangeInput: repo.InstallationChangeInput{Kind: garage.FitPart, PartID: set, HostID: &vehicle,
			At: garage.UsagePoint{Date: "2025-09-12", Order: 1}},
	}}}
	preview := request(http.MethodPost, changeURL+"/preview", owner.gid, command)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	mounted := request(http.MethodPost, changeURL, owner.gid, command)
	require.Equal(t, http.StatusOK, mounted.Code, mounted.Body.String())
	foreign, err := owner.a.repos.Groups.GroupCreate(t.Context(), "Other wheel collection", owner.uid)
	require.NoError(t, err)
	enabled := true
	_, err = owner.a.repos.Groups.GroupUpdate(t.Context(), foreign.ID, repo.GroupUpdate{
		Name: foreign.Name, Currency: foreign.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: &enabled},
	})
	require.NoError(t, err)
	command.RequestKey = "m7-foreign-mount"
	foreignResult := request(http.MethodPost, changeURL, foreign.ID, command)
	require.Equal(t, http.StatusBadRequest, foreignResult.Code, foreignResult.Body.String())
	rest := request(http.MethodGet, vehicleURL+"/tire-sets", owner.gid, nil)
	require.Equal(t, http.StatusOK, rest.Code, rest.Body.String())
	require.Equal(t, "private, no-store", rest.Header().Get("Cache-Control"))
	require.Equal(t, http.StatusNotFound, request(http.MethodGet, vehicleURL+"/tire-sets", foreign.ID, nil).Code)
	mcp, failed := owner.callAs(reader, readTireSets, map[string]any{"id": vehicle})
	require.False(t, failed, mcp)
	var expected map[string]any
	require.NoError(t, json.Unmarshal(rest.Body.Bytes(), &expected))
	for _, key := range []string{"tireSets", "mountedSets"} {
		for _, row := range expected[key].([]any) {
			for _, field := range warrantyKeys {
				delete(row.(map[string]any), field)
			}
		}
	}
	safeList, err := json.Marshal(expected)
	require.NoError(t, err)
	require.JSONEq(t, string(safeList), mcp)
}
