package mcp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

func TestGaragePreviewWriteRequestKeySchema(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	toolsByName := map[string]tools.ToolDef{}
	for _, tool := range tools.AllTools(&tools.Env{}) {
		toolsByName[tool.Name] = tool
	}
	for _, tc := range []struct {
		name    string
		payload string
		args    map[string]any
		fields  map[string]any
	}{
		{name: "vehicles_log_service", payload: "visit", args: map[string]any{"id": id}, fields: map[string]any{}},
		{name: "vehicles_change_wheel_fitment", payload: "command", args: map[string]any{}, fields: map[string]any{
			"changes": []map[string]any{{"kind": "fit", "partId": id, "at": map[string]any{"date": "2025-01-01", "order": 1}}},
		}},
		{name: "vehicles_change_installations", payload: "command", args: map[string]any{}, fields: map[string]any{}},
		{name: "vehicles_record_odometer", payload: "reading", args: map[string]any{"id": id}, fields: map[string]any{
			"at": map[string]any{"date": "2025-04-01", "order": 1}, "rawValue": "123", "unit": "mi",
		}},
		{name: "meters_record_reading", payload: "reading", args: map[string]any{"id": id, "meterId": id}, fields: map[string]any{
			"at": map[string]any{"date": "2025-04-01", "order": 1}, "rawValue": "123", "unit": "mi",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool, found := toolsByName[tc.name]
			require.True(t, found)
			tc.args[tc.payload] = tc.fields
			check := func() error {
				raw, err := json.Marshal(tc.args)
				require.NoError(t, err)
				_, err = parseArguments(tool, raw)
				return err
			}
			require.ErrorContains(t, check(), "requestKey")
			tc.args["preview"] = false
			require.ErrorContains(t, check(), "requestKey")
			tc.args["preview"] = true
			require.NoError(t, check())
			tc.args["preview"] = false
			tc.fields["requestKey"] = ""
			require.Error(t, check())
			tc.fields["requestKey"] = "retry-unique"
			require.NoError(t, check())
		})
	}
}

func TestIssueTimelineRequiresCompleteCursor(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	for _, tool := range tools.AllTools(&tools.Env{}) {
		if tool.Name != "vehicles_issue_evidence" {
			continue
		}
		args := map[string]any{"id": id, "recordId": id}
		check := func() error {
			raw, err := json.Marshal(args)
			require.NoError(t, err)
			_, err = parseArguments(tool, raw)
			return err
		}
		require.NoError(t, check())
		args["cursor"] = id
		require.Error(t, check())
		args["beforeDate"] = "2025-04-01"
		require.NoError(t, check())
		delete(args, "cursor")
		require.Error(t, check())
		return
	}
	t.Fatal("missing vehicles_issue_evidence tool")
}

func TestGarageNullableNestedRequests(t *testing.T) {
	for _, test := range []struct {
		name    string
		payload string
	}{
		{"meters_record_reading", `{"id":"11111111-1111-1111-1111-111111111111","meterId":"22222222-2222-2222-2222-222222222222","reading":{"expectedRevision":0,"requestKey":"read-1","at":{"date":"2025-01-01","order":1,"time":null},"rawValue":"222","unit":"mi","tripStart":null,"transition":null,"sourceKey":null,"reason":null}}`},
		{"vehicles_save_wheel_item", `{"id":"11111111-1111-1111-1111-111111111111","specification":{"kind":"tire","requestKey":"wheel-1","expectedRevision":0,"startingDistance":null}}`},
		{"vehicles_save_wheel_measurement", `{"id":"11111111-1111-1111-1111-111111111111","measurement":{"requestKey":"measurement-1","expectedRevision":0,"at":{"date":"2025-01-01","order":1,"time":null},"kind":"pressure","value":"32","unit":"psi","basis":"cold","tireId":null,"lineId":null}}`},
		{"vehicles_change_wheel_fitment", `{"preview":true,"command":{"changes":[{"kind":"remove","partId":"11111111-1111-1111-1111-111111111111","installationId":null,"hostId":null,"fitReadings":null,"removalReadings":null,"fitOdometerHost":null,"at":{"date":"2025-01-01","order":1,"time":null}}],"odometers":null}}`},
		{"vehicles_change_wheel_fitment", `{"preview":true,"command":{"changes":[{"kind":"fit","partId":"11111111-1111-1111-1111-111111111111","at":{"date":"2025-01-01","order":1}}],"odometers":[{"hostId":"22222222-2222-2222-2222-222222222222","readingId":null,"meterId":null,"observation":null}]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, tool := range tools.AllTools(&tools.Env{}) {
				if tool.Name == test.name {
					_, err := parseArguments(tool, json.RawMessage(test.payload))
					require.NoError(t, err)
					return
				}
			}
			t.Fatalf("missing tool %s", test.name)
		})
	}
}
