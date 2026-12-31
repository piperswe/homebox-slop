package enrich

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

func TestPublicViewIsStructured(t *testing.T) {
	rc := &RunContext{Mode: ModePublic, Model: fakeModel{"name": true, "customFields": true}, Guard: NewGuard("PRIVATE987", "", "", "", nil, nil), Item: Inputs{Text: "secret", Extra: "secret", Values: map[string]json.RawMessage{"name": writerJSON("Lamp"), "description": writerJSON("secret"), "custom:key": writerJSON("secret"), "productBarcode": writerJSON("PRIVATE987")}}}
	view := PublicView(rc)
	require.Contains(t, view.Text, "Lamp")
	require.NotContains(t, string(writerJSON(view)), "secret")
	require.NotContains(t, string(writerJSON(view)), "PRIVATE987")
	out, err := itemRead(t.Context(), rc, nil)
	require.NoError(t, err)
	require.Equal(t, view.Values, out.Value)
	a := agent{rc: rc}
	original := ai.Turn{Text: "PRIVATE987", Opaque: []json.RawMessage{writerJSON(map[string]any{"nested": []string{"PRIVATE987"}})}}
	replay := a.replay(original)
	require.Equal(t, "[withheld]", replay.Text)
	require.NotContains(t, string(writerJSON(replay)), "PRIVATE987")
	require.Contains(t, string(writerJSON(original)), "PRIVATE987")
}
func TestRecordPageHandlesAreAttemptLocal(t *testing.T) {
	r := &Retrieved{}
	h := r.PageHandle("https://example.com/book")
	require.Regexp(t, "^P[0-9a-f]{8}$", h)
	require.Empty(t, (&Retrieved{}).PageURL(h))
	require.Equal(t, "https://example.com/book", r.PageURL(h))
}

func TestPublicNestedStrings(t *testing.T) {
	g := NewGuard("UNDER9876", "asset9364", "1HGCM82633A004352", "", nil, nil)
	v := json.RawMessage(`{"nested":[{"identifier":"1HGCM82633A004352","description":"ordinary","more":["asset9364","UNDER9876"]}]}`)
	require.JSONEq(t, `{"nested":[{"identifier":"[withheld]","description":"ordinary","more":["[withheld]","[withheld]"]}]}`, string(scrubArguments(g, v)))
}

func TestIdentify_VINDecodeGateMatrix(t *testing.T) {
	for _, allow := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			for _, access := range []bool{false, true} {
				rc := &RunContext{Model: fakeModel{"serials": allow}}
				rc.Caller.IdentifierAccess = access
				rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"nhtsa": {Enabled: enabled, Stages: []string{string(StageIdentify)}}}
				count := 0
				rc.Research.decodeVIN = func(context.Context, sources.VINAccess) (sources.VINRecord, error) {
					count++
					return sources.VINRecord{Make: "Aster"}, nil
				}
				for range 2 {
					rc.Retrieved = &Retrieved{}
					require.NoError(t, rc.KeyedResearch(t.Context(), ""))
					require.Equal(t, allow && enabled && access, rc.Retrieved.HasLookup("nhtsa", "manufacturer"))
				}
				require.Equal(t, allow && enabled && access, count == 1)
			}
		}
	}
}
