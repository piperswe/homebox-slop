package enrich

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

func TestRegister_PrivateStageWithWebToolPanics(t *testing.T) {
	stageFixture(t)
	require.Panics(t, func() { Register(Definition{Stage: StagePurchase, Tools: []string{searchTool}}) })
}

func TestItemRead_HonoursDataClasses(t *testing.T) {
	m, d, rc := stageFixture(t, callTool(itemTool, "{}"), submitTurn())
	item := repo.EntityOut{SerialNumber: "Secret123"}
	item.Name = "lamp"
	var err error
	rc.Item, err = Project(item, Projection{Stage: d.Stage, Model: m})
	require.NoError(t, err)
	r, _, _, err := RunStage(t.Context(), m, d, rc, rc.Item)
	require.Equal(t, StateVerified, r.State)
	require.NoError(t, err)
	require.Contains(t, m.messages[3].Text, "lamp")
	require.NotContains(t, m.messages[3].Text, "Secret123")
	require.NotContains(t, m.messages[3].Text, "assetId")
}

type recordingSource struct{ requests []string }

func (s *recordingSource) Secret(context.Context, string) (string, error) { return "fixture", nil }
func (s *recordingSource) Do(name string, r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
	}
	s.requests = append(s.requests, r.URL.String()+" "+string(body))
	data := `{"items":[{"title":"Lamp","description":"91 Hidden Street","brand":"Fiction","model":"LX"}]}`
	if name == "exa" {
		data = `{"results":[{"title":"Manual","url":"https://example.invalid/manual"}]}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func TestToolsFor_PhaseAndSourceAccess(t *testing.T) {
	m, d, rc := stageFixture(t)
	s := &recordingSource{}
	rc.Research.Search = sources.NewExa(s, s)
	rc.Research.Reader = &testReader{}
	rc.Research.Barcode.Client = s
	rc.Research.decodeVIN = func(context.Context, sources.VINAccess) (sources.VINRecord, error) {
		return sources.VINRecord{Make: "Maker"}, nil
	}
	names := func() []string {
		var out []string
		for _, tool := range ToolsFor(d, rc) {
			out = append(out, tool.Spec.Name)
		}
		return out
	}
	rc.PhaseOne = true
	require.Equal(t, []string{itemTool, photoTool}, names())
	rc.PhaseOne = false
	require.Equal(t, []string{itemTool, searchTool, pageTool, barcodeTool}, names())
	rc.Caller.IdentifierAccess = true
	m.fakeModel[serialClass] = true
	require.NotContains(t, names(), vinTool)
	require.True(t, researchAvailable(vinTool, StageIdentify, rc))
	rc.Caller.CredentialKind = "workload"
	require.False(t, researchAvailable(vinTool, StageIdentify, rc))
	require.NotContains(t, names(), vinTool)
	rc.Settings.Sources["exa"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"record"}}
	require.NotContains(t, names(), searchTool)
}

func TestRunStage_GuardedLookupsWire(t *testing.T) {
	for _, op := range []string{"chat/completions", "responses"} {
		t.Run(op, func(t *testing.T) {
			_, d, rc := stageFixture(t)
			f := newWireStage(t, op,
				aitest.Step{Tool: searchTool, Arguments: `{"query":"PX%2531%2532345"}`},
				aitest.Step{Tool: barcodeTool, Arguments: `{"barcode":"036000291452"}`},
				aitest.Step{Tool: barcodeTool, Arguments: `{"barcode":"999"}`},
				aitest.Step{Tool: barcodeTool, Arguments: `{"barcode":"0123 4567 8905"}`},
				aitest.Step{Tool: searchTool, Arguments: `{"query":"Fiction LX"}`},
				aitest.Step{Tool: "submit_result", Arguments: validAnswer})
			b := f.publish(t)
			d.Limits.MaxTurns = 6
			rc.Guard = NewGuard("036000291452", "", "", "", nil, ObservedSecrets("PX12345", "", "", nil))
			s := &recordingSource{}
			rc.Research.Search = sources.NewExa(s, s)
			rc.Research.Barcode.Client = s
			r, _, _, err := RunStage(t.Context(), b, d, rc, Inputs{Text: "lamp"})
			require.NoError(t, err)
			require.Equal(t, StateVerified, r.State)
			require.Len(t, s.requests, 2)
			require.Contains(t, s.requests[0], "012345678905")
			require.Contains(t, s.requests[1], "Fiction LX")
			for _, request := range s.requests {
				require.NoError(t, rc.Guard.Check(request))
				require.NotContains(t, request, "Hidden Street")
			}
			last := string(f.provider.Body(f.provider.Count() - 1))
			require.Contains(t, last, "Fiction")
			require.NotContains(t, last, "Hidden Street")
			require.Contains(t, last, "blocked: the text contains a private identifier")
			require.True(t, rc.Retrieved.HasLookup("upcitemdb", "manufacturer"))
			require.False(t, rc.Retrieved.HasLookup("upcitemdb", "description"))
		})
	}
}
