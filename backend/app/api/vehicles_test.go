package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const testGarageAutomobile = "automobile"

func enableTestGarage(t *testing.T, o *mcpOwner) {
	t.Helper()
	ctx := context.Background()
	g, err := o.a.repos.Groups.GroupByID(ctx, o.gid)
	require.NoError(t, err)
	enabled := true
	_, err = o.a.repos.Groups.GroupUpdate(ctx, o.gid, repo.GroupUpdate{
		Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: &enabled},
	})
	require.NoError(t, err)
}

func TestGarageVehicleRESTAndMCPParity(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Garage parity fixture", "manufacturer": "Example Motors"})
	other := o.create("items_create", map[string]any{"name": "Ordinary fixture"})
	itemPath := "/api/v1/entities/" + item.String()
	path := itemPath + "/vehicle"
	const vin = "1M8GDM9AXKP042788"

	do := func(method, path string, body any, tenant uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+o.token)
		if tenant != uuid.Nil {
			req.Header.Set("X-Tenant", tenant.String())
		}
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		return res
	}

	setup := do(http.MethodGet, "/api/v1/entities/"+other.String()+"/vehicle", nil, o.gid)
	require.Equal(t, http.StatusOK, setup.Code)
	require.JSONEq(t, setup.Body.String(), o.ok("vehicles_get", map[string]any{"id": other}))
	for _, cursor := range []string{uuid.Nil.String(), "", "invalid"} {
		o.fails("vehicles_list", map[string]any{"cursor": cursor}, "validation_error")
	}

	put := do(http.MethodPut, path, repo.VehicleUpdate{Kind: testGarageAutomobile, VIN: vin, RequestKey: "rest-enable"}, o.gid)
	require.Equal(t, http.StatusOK, put.Code, put.Body.String())
	require.NotContains(t, put.Body.String(), vin)
	list := do(http.MethodGet, "/api/v1/garage?lifecycle=active", nil, o.gid)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.Equal(t, "private, no-store", list.Header().Get("Cache-Control"))
	mcpList := o.ok("vehicles_list", map[string]any{"lifecycle": "active"})
	require.JSONEq(t, list.Body.String(), mcpList)
	require.NotContains(t, mcpList, vin)
	require.NotContains(t, mcpList, `"item":`)
	expanded := do(http.MethodGet, "/api/v1/garage?lifecycle=active&includeItem=true", nil, o.gid)
	require.Equal(t, http.StatusOK, expanded.Code, expanded.Body.String())
	require.Equal(t, "private, no-store", expanded.Header().Get("Cache-Control"))
	var expandedPage repo.VehiclePage
	require.NoError(t, json.Unmarshal(expanded.Body.Bytes(), &expandedPage))
	require.Len(t, expandedPage.Vehicles, 1)
	require.NotNil(t, expandedPage.Vehicles[0].Item)
	require.Equal(t, item, expandedPage.Vehicles[0].Item.ID)
	require.NotContains(t, expanded.Body.String(), vin)

	rest := do(http.MethodGet, path, nil, o.gid)
	require.Equal(t, http.StatusOK, rest.Code, rest.Body.String())
	require.Equal(t, "private, no-store", rest.Header().Get("Cache-Control"))
	args := map[string]any{"id": item}
	mcp := o.ok("vehicles_get", args)
	require.JSONEq(t, rest.Body.String(), mcp)
	require.NotContains(t, mcp, vin)
	code := `return call("vehicles_get", {id: "` + item.String() + `"});`
	codeMode := o.ok("codemode_read", map[string]any{"code": code})
	require.Contains(t, codeMode, "Garage parity fixture")
	require.NotContains(t, codeMode, vin)

	explicit := do(http.MethodGet, path+"?identifiers=true", nil, o.gid)
	require.Equal(t, "private, no-store", explicit.Header().Get("Cache-Control"))
	require.Contains(t, explicit.Body.String(), vin)
	args["identifiers"] = true
	require.JSONEq(t, explicit.Body.String(), o.ok("vehicles_get", args))

	alternate, err := o.a.repos.Groups.GroupCreate(ctx, "Alternate collection", o.uid)
	require.NoError(t, err)
	wrongTenant := do(http.MethodGet, path+"?identifiers=true", nil, alternate.ID)
	require.Equal(t, http.StatusNotFound, wrongTenant.Code, wrongTenant.Body.String())
	require.NotContains(t, wrongTenant.Body.String(), vin)
	user, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{
		Name: "Outside", Email: "vehicle-outsider@example.test", Password: "nonstandard fixture password",
	})
	require.NoError(t, err)
	token, err := o.a.services.User.Login(ctx, user.Email, "nonstandard fixture password", false)
	require.NoError(t, err)
	foreign, failed := o.callAs(token.Raw, "vehicles_get", args)
	require.True(t, failed, foreign)
	require.NotContains(t, foreign, vin)

	o.fails("items_split", map[string]any{"id": item, "splitQuantity": 0.5}, "single non-location item")
	for _, pair := range [][2]uuid.UUID{{other, item}, {item, other}} {
		o.fails("items_merge", map[string]any{
			testMergeSourceID: pair[0], testMergeTargetID: pair[1],
			"combineQuantity": false, "sourceDisposition": "archive",
		}, repo.ErrGarageMerge.Error())
	}
	require.False(t, o.entity(item).Archived)
	require.False(t, o.entity(other).Archived)
	batch := o.ok("items_batch_update", map[string]any{
		"updates": []map[string]any{{"id": item, "quantity": 2}},
	})
	require.Contains(t, batch, "single non-location item")
	guard := do(http.MethodPatch, itemPath, map[string]any{"quantity": 2}, o.gid)
	require.Equal(t, http.StatusConflict, guard.Code, guard.Body.String())
	latest, err := o.a.repos.Entities.GetOneByGroup(ctx, o.gid, item)
	require.NoError(t, err)
	require.InDelta(t, 1, latest.Quantity, 0)

	archive := do(http.MethodPatch, itemPath, map[string]any{"archived": true}, o.gid)
	require.Equal(t, http.StatusOK, archive.Code, archive.Body.String())
	restore := do(http.MethodPatch, itemPath, map[string]any{"archived": false}, o.gid)
	require.Equal(t, http.StatusConflict, restore.Code, restore.Body.String())
	require.Contains(t, restore.Body.String(), repo.ErrGarageResume.Error())
	o.ok("items_patch", map[string]any{"id": item, "archived": false, "confirmGarageResume": true})
	require.False(t, o.entity(item).Archived)
}

func TestGarageVehicleOrdinaryMemberCanWriteProfile(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Shared bicycle"})
	_, member := o.member("garage-member@example.test")
	req := httptest.NewRequest(http.MethodPut, "/api/v1/entities/"+item.String()+"/vehicle",
		bytes.NewBufferString(`{"kind":"bicycle","requestKey":"member-setup","frameNumber":"fixture-frame"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+member)
	req.Header.Set("X-Tenant", o.gid.String())
	res := httptest.NewRecorder()
	o.r.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
}
