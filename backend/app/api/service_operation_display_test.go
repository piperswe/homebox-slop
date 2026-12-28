package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func (o *mcpOwner) serviceRequest(method, path string, body any, status int) []byte {
	o.t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(o.t, err)
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant", o.gid.String())
	out := httptest.NewRecorder()
	o.r.ServeHTTP(out, req)
	require.Equal(o.t, status, out.Code, out.Body.String())
	return out.Body.Bytes()
}

func TestGarageServiceOperationLabelsByVehicleKind(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	for _, tc := range []struct {
		kind, label string
	}{
		{"automobile", "Inspect vehicle"},
		{"motorcycle", "Inspect vehicle"},
		{"bicycle", "Inspect complete bicycle"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			o := *o
			o.t = t
			item := o.create("items_create", map[string]any{"name": tc.kind + " fixture"})
			path := "/api/v1/entities/" + item.String()
			o.serviceRequest(http.MethodPut, path+"/vehicle", repo.VehicleUpdate{Kind: tc.kind, RequestKey: "profile-" + tc.kind}, http.StatusOK)
			var ops []repo.ServiceOperation
			require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_service_operations", map[string]any{
				"id": item, "q": tc.label, "suggestedOnly": true,
			})), &ops))
			var found bool
			for _, op := range ops {
				if op.Key == appointmentInspection {
					found = true
					require.Equal(t, tc.label, op.DisplayLabel)
					require.Equal(t, tc.kind, op.LabelVariant)
					require.Equal(t, 1, op.Revision)
				}
			}
			require.True(t, found)
			in := repo.ServiceVisitInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "inspect-" + tc.kind},
				Title:          "Inspection", Date: "2025-12-15",
				ServiceCost: garage.ServiceCost{Payer: appointmentPayer, CostKind: serviceTestUnknownCost},
				Lines:       []repo.ServiceLineInput{{OperationKey: appointmentInspection, OperationRevision: 1}},
			}
			var preview, saved repo.ServiceVisit
			require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodPost, path+"/visits/preview", in, http.StatusOK), &preview))
			require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodPost, path+"/visits", in, http.StatusCreated), &saved))
			for _, visit := range []repo.ServiceVisit{preview, saved} {
				require.Len(t, visit.Lines, 1)
				require.Equal(t, tc.label, visit.Lines[0].DisplayLabel)
				require.Equal(t, "Inspect vehicle or complete bicycle", visit.Lines[0].Definition.Label)
			}
			require.Contains(t, o.ok("vehicles_service_history", map[string]any{"id": item}), tc.label)
		})
	}
	var all repo.ServiceHistoryPage
	require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodGet, "/api/v1/garage/service-history", nil, http.StatusOK), &all))
	require.Len(t, all.Visits, 3)
	labels := make([]string, 0, len(all.Visits))
	for _, visit := range all.Visits {
		require.Len(t, visit.Lines, 1)
		labels = append(labels, visit.Lines[0].DisplayLabel)
	}
	require.ElementsMatch(t, []string{"Inspect vehicle", "Inspect vehicle", "Inspect complete bicycle"}, labels)
}

func TestGarageWindowFilmServiceOperation(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Film installation fixture"})
	path := "/api/v1/entities/" + item.String()
	o.serviceRequest(http.MethodPut, path+"/vehicle", repo.VehicleUpdate{Kind: testGarageAutomobile, RequestKey: "film-profile"}, http.StatusOK)
	var ops []repo.ServiceOperation
	require.NoError(t, json.Unmarshal([]byte(o.ok("vehicles_service_operations", map[string]any{
		"id": item, "q": "window tint", "suggestedOnly": true,
	})), &ops))
	require.Len(t, ops, 1)
	require.Equal(t, "window_film.install", ops[0].Key)
	require.Equal(t, "Install window film", ops[0].Label)
	require.Len(t, ops[0].Fields, 4)
	for _, field := range ops[0].Fields {
		require.False(t, field.Required)
	}
	total := int64(75000)
	visit := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "install-film"},
		Title:          "Film installation", Date: "2025-12-15",
		ServiceCost: garage.ServiceCost{Payer: appointmentPayer, CostKind: "actual", Currency: "usd", TotalMinor: &total},
		Evidence:    []repo.EvidenceLink{},
		Lines: []repo.ServiceLineInput{{
			OperationKey: ops[0].Key, OperationRevision: ops[0].Revision, Notes: "From installer invoice",
			ServiceBreakdown: garage.ServiceBreakdown{AmountMinor: &total},
			Answers: map[string]garage.ServiceAnswer{
				"recorded_panes": {Value: "Windshield and panoramic roof"},
				"product":        {Value: "Example brand and series"},
				"recorded_shade": {Value: "70% VLT on windshield"},
			},
		}},
	}
	var preview, saved repo.ServiceVisit
	require.NoError(t, json.Unmarshal(o.serviceRequest(http.MethodPost, path+"/visits/preview", visit, http.StatusOK), &preview))
	const visitArgument = "visit"
	require.NoError(t, json.Unmarshal([]byte(o.ok(garageLogTool, map[string]any{"id": item, visitArgument: visit})), &saved))
	require.Len(t, saved.Lines, 1)
	require.Equal(t, preview.Lines[0].Answers, saved.Lines[0].Answers)
	require.Equal(t, "70% VLT on windshield", saved.Lines[0].Answers["recorded_shade"].Value)
	require.Equal(t, saved.TotalMinor, saved.Lines[0].AmountMinor)
	require.Equal(t, "From installer invoice", saved.Lines[0].Notes)
}
