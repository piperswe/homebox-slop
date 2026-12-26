package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
)

const (
	changeInstallationsTool = "vehicles_change_installations"
	readInstallationsTool   = "vehicles_installation_history"
)

func TestGarageInstallationsRESTAndOAuth(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	host := o.create("items_create", map[string]any{"name": "Vehicle with accessories"})
	part := o.create("items_create", map[string]any{"name": "Accessory"})
	grant := func(scope string) string {
		browser := newMCPBrowser(t, o.r)
		return browser.tokens(browser.consent(o.token, scope)).AccessToken
	}
	reader, writer := grant(oauth.ScopeInventoryRead), grant(oauth.ScopeInventoryWrite)
	in := repo.InstallationCommandInput{RequestKey: "oauth-fit", Changes: []repo.InstallationChangeInput{{
		Kind: garage.FitPart, PartID: part, HostID: &host, At: garage.UsagePoint{Date: "2025-12-08", Order: 1},
	}}}
	args := map[string]any{"command": in}
	encoded, err := json.Marshal(args)
	require.NoError(t, err)
	mode := map[string]any{"code": fmt.Sprintf("return call('%s', %s);", changeInstallationsTool, encoded)}
	_, denied := o.callRaw(reader, changeInstallationsTool, args)
	require.Contains(t, denied, "error")
	_, denied = o.callRaw(reader, garageCodeWrite, mode)
	require.Contains(t, denied, "error")
	logged, failed := o.callAs(writer, changeInstallationsTool, args)
	require.False(t, failed, logged)
	same, failed := o.callAs(writer, garageCodeWrite, mode)
	require.False(t, failed, same)
	var wrapped struct {
		Result json.RawMessage `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(same), &wrapped))
	require.JSONEq(t, logged, string(wrapped.Result))
	var result repo.InstallationActionView
	require.NoError(t, json.Unmarshal([]byte(logged), &result))
	require.Len(t, result.Changes, 1)
	read := func(gid uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/entities/"+host.String()+"/installations", nil)
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", gid.String())
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		return res
	}
	response := read(o.gid)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	listed, failed := o.callAs(reader, readInstallationsTool, map[string]any{"id": host})
	require.False(t, failed, listed)
	require.JSONEq(t, response.Body.String(), listed)
	usageURL := "/api/v1/entities/" + part.String() + "/installations/usage?dimension=distance&unit=mi"
	usageReq := httptest.NewRequest(http.MethodGet, usageURL, nil)
	usageReq.Header.Set("Authorization", "Bearer "+o.token)
	usageResponse := httptest.NewRecorder()
	o.r.ServeHTTP(usageResponse, usageReq)
	require.Equal(t, http.StatusOK, usageResponse.Code, usageResponse.Body.String())
	var restUsage, mcpUsage repo.MountedUsageView
	require.NoError(t, json.Unmarshal(usageResponse.Body.Bytes(), &restUsage))
	viaMCP, failed := o.callAs(reader, "vehicles_component_usage", map[string]any{"id": part, testUsageDimension: "distance", "unit": "mi"})
	require.False(t, failed, viaMCP)
	require.NoError(t, json.Unmarshal([]byte(viaMCP), &mcpUsage))
	for _, view := range []repo.MountedUsageView{restUsage, mcpUsage} {
		require.Equal(t, "km", view.NormalizedUnit)
		require.Empty(t, view.KnownNormalized)
		require.Empty(t, view.StoredPeriods)
		require.Len(t, view.GapPeriods, 1)
		require.Equal(t, "meter_missing_or_ambiguous", view.GapPeriods[0].Reason)
		require.Equal(t, in.Changes[0].At, *view.GapPeriods[0].Start)
	}
	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other fitment collection", o.uid)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, read(foreign.ID).Code)
}

func TestGarageSaleConfirmationsMCPAndCodeMode(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	browser := newMCPBrowser(t, o.r)
	writer := browser.tokens(browser.consent(o.token, oauth.ScopeInventoryWrite)).AccessToken
	foreign, err := o.a.repos.Groups.GroupCreate(t.Context(), "Separate Garage fixtures", uuid.Nil)
	require.NoError(t, err)
	foreignItem, err := o.a.repos.Entities.Create(t.Context(), foreign.ID, repo.EntityCreate{Name: "Foreign component", Quantity: 1})
	require.NoError(t, err)
	for _, mode := range []string{"direct", "code mode"} {
		t.Run(mode, func(t *testing.T) {
			checkMCPSaleConfirmations(t, o, writer, foreignItem.ID, mode == "code mode")
		})
	}
}

func checkMCPSaleConfirmations(t *testing.T, o *mcpOwner, writer string, foreign uuid.UUID, codeMode bool) {
	t.Helper()
	const (
		tool     = "items_update"
		includes = "garageSaleIncludes"
		keeps    = "garageSaleKeeps"
		soldDate = "2025-12-20"
	)
	host := o.create("items_create", map[string]any{"name": "Vehicle sale check"})
	fitted := o.create("items_create", map[string]any{"name": "Fitted accessory"})
	kept := o.create("items_create", map[string]any{"name": "Spare key in storage"})
	sc := services.Context{Context: t.Context(), GID: o.gid, UID: o.uid}
	component, err := o.a.services.Garage.SaveComponent(sc, kept, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "designate-" + host.String()},
		DesignatedHostID: &host, Kind: "key", Origin: garage.OriginUnknown, Confidence: serviceTestUnknownCost}, time.Now())
	require.NoError(t, err)
	var fit repo.InstallationActionView
	logged := o.ok(changeInstallationsTool, map[string]any{"command": repo.InstallationCommandInput{RequestKey: "fit-" + host.String(),
		Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: fitted, HostID: &host, At: garage.UsagePoint{Date: "2025-12-08", Order: 1}}}}})
	require.NoError(t, json.Unmarshal([]byte(logged), &fit))
	require.Len(t, fit.Changes, 1)

	call := func(id uuid.UUID, installed []repo.RetainedInstallation, kept []repo.RetainedComponent) (string, bool) {
		t.Helper()
		args := map[string]any{"id": id, "soldDate": soldDate}
		if installed != nil {
			args[includes] = installed
		}
		if kept != nil {
			args[keeps] = kept
		}
		if !codeMode {
			return o.callAs(writer, tool, args)
		}
		encoded, err := json.Marshal(args)
		require.NoError(t, err)
		return o.callAs(writer, garageCodeWrite, map[string]any{"code": fmt.Sprintf("return call('%s', %s);", tool, encoded)})
	}
	installed := []repo.RetainedInstallation{{ID: fit.Changes[0].ID, Revision: fit.Changes[0].Revision}}
	keptParts := []repo.RetainedComponent{{PartID: kept, Revision: component.Revision}}

	for _, attempt := range []struct {
		installed []repo.RetainedInstallation
		kept      []repo.RetainedComponent
	}{
		{nil, keptParts}, {installed, nil},
		{[]repo.RetainedInstallation{{ID: installed[0].ID, Revision: installed[0].Revision + 1}}, keptParts},
		{installed, []repo.RetainedComponent{{PartID: kept, Revision: component.Revision + 1}}},
		{installed, []repo.RetainedComponent{{PartID: foreign, Revision: component.Revision}}},
	} {
		out, failed := call(host, attempt.installed, attempt.kept)
		require.True(t, failed, out)
		require.Contains(t, out, repo.ErrPartsSale.Error())
	}
	out, failed := call(foreign, installed, keptParts)
	require.True(t, failed, out)
	state, err := o.a.repos.Entities.GetOneByGroup(sc, o.gid, host)
	require.NoError(t, err)
	require.True(t, state.SoldDate.Time().IsZero())
	out, failed = call(host, installed, keptParts)
	require.False(t, failed, out)
	state, err = o.a.repos.Entities.GetOneByGroup(sc, o.gid, host)
	require.NoError(t, err)
	require.Equal(t, soldDate, state.SoldDate.String())
}
