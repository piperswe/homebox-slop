package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type connectorFixture struct {
	owner       *mcpOwner
	item, meter uuid.UUID
	path        string
	input       repo.ConnectorGrantInput
}

func newConnectorFixture(t *testing.T) connectorFixture {
	t.Helper()
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Adapter vehicle"})
	path := "/api/v1/entities/" + item.String()
	f := connectorFixture{owner: o, item: item, path: path}
	profile := f.request(http.MethodPut, path+"/vehicle", o.token, o.gid.String(), repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: "adapter-profile"})
	require.Equal(t, 200, profile.Code, profile.Body.String())
	f.meter = f.createMeter(t, "Fixture odometer", true)
	f.input = repo.ConnectorGrantInput{Source: garage.ConnectorBMW, MeterID: &f.meter, AllowReadings: true,
		Consent: true, ExpiresAt: time.Now().Add(time.Hour)}
	return f
}

func (f connectorFixture) createMeter(t *testing.T, name string, primary bool) uuid.UUID {
	t.Helper()
	input := repo.MeterUpdate{RequestKey: name, MeterSettings: repo.MeterSettings{
		Name: name, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", Primary: primary,
	}}
	response := f.request(http.MethodPost, f.path+"/meters", f.owner.token, f.owner.gid.String(), input)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var meter repo.MeterSummary
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &meter))
	return meter.ID
}

func (f connectorFixture) request(method, path, token, tenant string, body any) *httptest.ResponseRecorder {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if tenant != "" {
		req.Header.Set("X-Tenant", tenant)
	}
	w := httptest.NewRecorder()
	f.owner.r.ServeHTTP(w, req)
	return w
}

func (f connectorFixture) issue(t *testing.T, path string, input repo.ConnectorGrantInput) repo.ConnectorGrantIssued {
	t.Helper()
	response := f.request(http.MethodPost, path, f.owner.token, f.owner.gid.String(), input)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	var out repo.ConnectorGrantIssued
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	require.Len(t, out.Secret, 47)
	return out
}

const connectorIntegration = "/api/v1/garage/integration/"

func TestGarageConnectorRESTAuthorization(t *testing.T) {
	f := newConnectorFixture(t)
	o := f.owner
	path := f.path + "/connectors"
	zeroPath := "/api/v1/entities/" + uuid.Nil.String() + "/connectors"
	require.Equal(t, http.StatusNotFound, f.request(http.MethodGet, zeroPath, o.token, o.gid.String(), nil).Code)
	_, member := o.member("connector-member@example.test")
	apiKey, err := o.a.services.User.CreateAPIKey(t.Context(), o.uid, repo.APIKeyCreate{Name: "Unrelated static key"})
	require.NoError(t, err)
	for _, token := range []string{member, apiKey.Token} {
		denied := f.request(http.MethodPost, path, token, o.gid.String(), f.input)
		require.Equal(t, http.StatusForbidden, denied.Code)
	}
	noConsent := f.input
	noConsent.Consent = false
	require.Equal(t, http.StatusBadRequest, f.request(http.MethodPost, path, o.token, o.gid.String(), noConsent).Code)
	otherMeter := f.input
	wrongID := f.createMeter(t, "Nonprimary counter", false)
	otherMeter.MeterID = &wrongID
	require.Equal(t, http.StatusNotFound, f.request(http.MethodPost, path, o.token, o.gid.String(), otherMeter).Code)
	otherGroup, err := o.a.repos.Groups.GroupCreate(t.Context(), "Other connector collection", o.uid)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, f.request(http.MethodPost, path, o.token, otherGroup.ID.String(), f.input).Code)

	grant := f.issue(t, path, f.input)
	list := f.request(http.MethodGet, path, o.token, o.gid.String(), nil)
	require.Equal(t, http.StatusOK, list.Code)
	require.NotContains(t, list.Body.String(), grant.Secret)
	require.NotContains(t, list.Body.String(), "secret")
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodGet, connectorIntegration+"summary", apiKey.Token, "", nil).Code)
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodGet, connectorIntegration+"summary", o.token, "", nil).Code)
	require.Equal(t, http.StatusForbidden, f.request(http.MethodGet, connectorIntegration+"summary", grant.Secret, "", nil).Code)

	sample := garage.ConnectorReading{ObservedAt: time.Now().Add(-time.Hour), Value: "42", Unit: "km"}
	readings := connectorIntegration + "readings"
	diagnostic := garage.ConnectorDiagnostics{ObservedAt: sample.ObservedAt, Codes: []string{"P0133"}}
	require.Equal(t, http.StatusForbidden, f.request(http.MethodPost, connectorIntegration+"diagnostic-drafts", grant.Secret, "", diagnostic).Code)
	require.Equal(t, http.StatusBadRequest, f.request(http.MethodPost, readings, grant.Secret, o.gid.String(), sample).Code)
	require.Equal(t, http.StatusBadRequest, f.request(http.MethodPost, readings+"?meterId="+f.meter.String(), grant.Secret, "", sample).Code)
	require.Equal(t, http.StatusBadRequest, f.request(http.MethodPost, readings, grant.Secret, "", map[string]any{
		"observedAt": sample.ObservedAt, "value": sample.Value, "unit": sample.Unit, "vin": "sensitive fixture",
	}).Code)
	require.Equal(t, http.StatusMethodNotAllowed, f.request(http.MethodGet, readings, grant.Secret, "", nil).Code)
	require.Equal(t, http.StatusNotFound, f.request(http.MethodPost, readings+"/"+f.meter.String(), grant.Secret, "", sample).Code)
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodGet, path, grant.Secret, o.gid.String(), nil).Code)

	rotated := f.issue(t, path+"/"+grant.Grant.ID.String()+"/rotate", f.input)
	require.NotEqual(t, grant.Secret, rotated.Secret)
	require.Equal(t, grant.Grant.ID, rotated.Grant.ID)
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodPost, readings, grant.Secret, "", sample).Code)
	require.Equal(t, http.StatusOK, f.request(http.MethodPost, readings, rotated.Secret, "", sample).Code)
	require.Equal(t, http.StatusNoContent, f.request(http.MethodDelete, path+"/"+grant.Grant.ID.String(), o.token, o.gid.String(), nil).Code)
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodPost, readings, rotated.Secret, "", sample).Code)

	summaryInput := f.input
	summaryInput.AllowReadings = false
	summaryInput.AllowSummary = true
	summary := f.issue(t, path, summaryInput)
	require.Equal(t, http.StatusForbidden, f.request(http.MethodPost, readings, summary.Secret, "", sample).Code)
	result := f.request(http.MethodGet, connectorIntegration+"summary", summary.Secret, "", nil)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), `"value":"42"`)
	require.NotContains(t, result.Body.String(), f.meter.String())
	require.NotContains(t, result.Body.String(), f.item.String())
}

func TestGarageConnectorReplayAndQuarantine(t *testing.T) {
	f := newConnectorFixture(t)
	path := f.path + "/connectors"
	grant := f.issue(t, path, f.input)
	stamp := time.Now().UTC().Truncate(24 * time.Hour).Add(-12 * time.Hour)
	sample := garage.ConnectorReading{ObservedAt: stamp, Value: "12345", Unit: "km"}
	post := func(reading garage.ConnectorReading, status int, state string) {
		t.Helper()
		response := f.request(http.MethodPost, connectorIntegration+"readings", grant.Secret, "", reading)
		require.Equal(t, status, response.Code, response.Body.String())
		if state != "" {
			require.JSONEq(t, `{"status":"`+state+`"}`, response.Body.String())
		}
	}
	post(sample, 200, "accepted")
	post(sample, 200, "duplicate")
	post(garage.ConnectorReading{ObservedAt: stamp, Value: "12346", Unit: "km"}, 409, "")
	post(garage.ConnectorReading{ObservedAt: stamp.Add(time.Hour), Value: "12346", Unit: "km"}, 200, "sampled")
	reset := garage.ConnectorReading{ObservedAt: stamp.Add(2 * time.Hour), Value: "12", Unit: "km"}
	post(reset, 200, "quarantined")
	post(reset, 200, "duplicate")
	post(garage.ConnectorReading{ObservedAt: stamp.Add(3 * time.Hour), Value: "25000", Unit: "km"}, 200, "quarantined")
	post(garage.ConnectorReading{ObservedAt: stamp.Add(-8 * 24 * time.Hour), Value: "12300", Unit: "km"}, 200, "quarantined")
	post(garage.ConnectorReading{ObservedAt: stamp, Value: "15", Unit: "h"}, 400, "")
	post(garage.ConnectorReading{ObservedAt: stamp, Value: "10000001", Unit: "km"}, 400, "")
	post(garage.ConnectorReading{ObservedAt: time.Now().Add(time.Hour), Value: "12346", Unit: "km"}, 400, "")
	ctx := t.Context()
	history, err := f.owner.a.repos.Garage.UsageHistory(ctx, f.owner.gid, f.item, f.meter, uuid.Nil, 10, time.Now())
	require.NoError(t, err)
	require.Len(t, history.Readings, 1)
	require.Equal(t, garage.ConnectorBMW.Label(), history.Latest.Source)
	view, err := f.owner.a.repos.Garage.Connectors(ctx, f.owner.gid, f.item, time.Now())
	require.NoError(t, err)
	require.Len(t, view.Drafts, 3)
	require.NoError(t, f.owner.a.repos.Garage.PurgeConnectorDrafts(ctx, time.Now().Add(31*24*time.Hour)))
	view, err = f.owner.a.repos.Garage.Connectors(ctx, f.owner.gid, f.item, time.Now())
	require.NoError(t, err)
	require.Empty(t, view.Drafts)
}

func TestGarageConnectorRateLimitAndExpiry(t *testing.T) {
	f := newConnectorFixture(t)
	grant := f.issue(t, f.path+"/connectors", f.input)
	service := f.owner.a.services.Garage
	ctx := services.NewContext(t.Context())
	stamp := time.Now().Truncate(time.Minute).Add(time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range cap(errs) {
		wg.Go(func() {
			_, err := service.AuthorizeConnectorRequest(ctx, grant.Secret, stamp)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else {
			require.ErrorIs(t, err, repo.ErrConnectorLimit)
		}
	}
	require.Equal(t, 12, accepted)
	_, err := service.AuthorizeConnectorRequest(ctx, grant.Secret, stamp.Add(time.Minute))
	require.NoError(t, err)
	_, err = service.AuthorizeConnectorRequest(ctx, grant.Secret, grant.Grant.ExpiresAt)
	require.ErrorIs(t, err, repo.ErrConnectorUnauthorized)
}

func TestGarageConnectorDiagnosticApprovalRequiresInteractiveOwner(t *testing.T) {
	f := newConnectorFixture(t)
	o := f.owner
	grant := f.issue(t, f.path+"/connectors", repo.ConnectorGrantInput{
		Source: garage.ConnectorOBD, Consent: true, ExpiresAt: time.Now().Add(time.Hour),
	})
	diagnostic := garage.ConnectorDiagnostics{ObservedAt: time.Now().Add(-time.Minute), Codes: []string{"P0133"}}
	res := f.request(http.MethodPost, connectorIntegration+"diagnostic-drafts", grant.Secret, "", diagnostic)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.JSONEq(t, `{"status":"quarantined"}`, res.Body.String())
	view, err := o.a.repos.Garage.Connectors(t.Context(), o.gid, f.item, time.Now())
	require.NoError(t, err)
	require.Len(t, view.Drafts, 1)
	path := f.path + "/connector-drafts/" + view.Drafts[0].ID.String() + "/confirm"
	input := repo.ConnectorDiagnosticApproval{IssueID: uuid.New(), Confirmed: true, RequestKey: "confirm-auth"}
	require.Equal(t, http.StatusUnauthorized, f.request(http.MethodPost, path, grant.Secret, "", input).Code)
	_, member := o.member("diagnostic-member@example.test")
	require.Equal(t, http.StatusForbidden, f.request(http.MethodPost, path, member, o.gid.String(), input).Code)
	require.Equal(t, http.StatusNotFound, f.request(http.MethodPost, path, o.token, o.gid.String(), input).Code)
	issue := f.request(http.MethodPost, f.path+"/issues", o.token, o.gid.String(), repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "diagnostic-retired-issue"}, Title: "Check engine light", Severity: "moderate",
	})
	require.Equal(t, http.StatusCreated, issue.Code, issue.Body.String())
	var saved services.IssueWriteResult
	require.NoError(t, json.Unmarshal(issue.Body.Bytes(), &saved))
	input.IssueID = saved.ID
	archived := true
	require.NoError(t, o.a.repos.Entities.Patch(t.Context(), o.gid, f.item, repo.EntityPatch{Archived: &archived}))
	retired := f.request(http.MethodPost, path, o.token, o.gid.String(), input)
	require.Equal(t, http.StatusConflict, retired.Code, retired.Body.String())
	remaining, err := o.a.repos.Garage.Connectors(t.Context(), o.gid, f.item, time.Now())
	require.NoError(t, err)
	require.Equal(t, view.Drafts, remaining.Drafts)
}
