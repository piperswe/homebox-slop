package enrich

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

const fileTestHost = "example.com"
const testFileURL = "https://example.com/X10.exe?model=X10"
const downloadArgs = `{"url":"https://example.com/X10.exe?model=X10","expect":"installer","category":"driver","title":"Driver"}`

func fileToolsFixture(t *testing.T) (Definition, *RunContext) {
	t.Helper()
	_, d, rc := stageFixture(t)
	d.Stage = StageDrivers
	d.Tools = []string{downloadTool, archiveTool, pageTool}
	d.Owns = []string{"attachment:driver", "link:driver"}
	rc.RunID = uuid.New()
	rc.Identity = &Identity{Model: "X10"}
	rc.Guard = NewGuard("PRIVATE123", "", "", "", nil, nil)
	for _, source := range []string{"download", "wayback", "fetch"} {
		rc.Settings.Sources[source] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"drivers"}}
	}
	var err error
	rc.Research, err = new(Runner).research(rc, d.Stage, "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rc.Stager.Close()) })
	return d, rc
}

type filesTransport struct{ s *httptest.Server }

func (f filesTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.URL.Scheme = "http"
	local.URL.Host = f.s.Listener.Addr().String()
	resp, err := f.s.Client().Transport.RoundTrip(local)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

func fileContext(t *testing.T, filename string) context.Context {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename="+filename)
		_, _ = io.WriteString(w, "MZbinary")
	}))
	t.Cleanup(s.Close)
	return context.WithValue(t.Context(), sources.TestTransportKey{}, filesTransport{s})
}

func TestRunStage_FileToolsWire(t *testing.T) {
	for _, op := range []string{"chat/completions", "responses"} {
		t.Run(op, func(t *testing.T) {
			d, rc := fileToolsFixture(t)
			d.Limits.MaxTurns = 6
			rc.Settings.TrustedDomains = []string{fileTestHost}
			f := newWireStage(t, op,
				aitest.Step{Tool: downloadTool, Arguments: strings.Replace(downloadArgs, "X10", "PRIVATE123", 1)},
				aitest.Step{Tool: archiveTool, Arguments: `{"url":"https://example.com/PRIVATE123"}`},
				aitest.Step{Tool: downloadTool, Arguments: strings.Replace(downloadArgs, "driver", "PRIVATE123", 1)},
				aitest.Step{Tool: archiveTool, Arguments: `{"url":["PRIVATE123"]}`},
				aitest.Step{Tool: downloadTool, Arguments: downloadArgs},
				aitest.Step{Tool: submit, Arguments: validAnswer})
			b := f.publish(t)
			result, tr, _, err := RunStage(fileContext(t, "PRIVATE123.exe"), b, d, rc, Inputs{Text: "lamp"})
			require.NoError(t, err)
			require.Equal(t, StateVerified, result.State)
			for i := 0; i < f.provider.Count(); i++ {
				require.NotContains(t, string(f.provider.Body(i)), "PRIVATE123")
			}
			last := string(f.provider.Body(f.provider.Count() - 1))
			require.Contains(t, last, "invalid parameter category")
			require.Contains(t, last, "invalid parameter url")
			require.Contains(t, last, "sha256")
			for _, e := range tr.Events {
				if !e.Restricted {
					b, err := json.Marshal(e)
					require.NoError(t, err)
					require.NotContains(t, string(b), "PRIVATE123")
				}
			}
			require.False(t, rc.Retrieved.Mentions(testFileURL))
			require.False(t, rc.Retrieved.HasURL(testFileURL))
			require.True(t, rc.Retrieved.CanLink(testFileURL))
		})
	}
}

type filePage struct {
	page sources.Page
	err  error
}

func (p filePage) Read(context.Context, string) (sources.Page, error) { return p.page, p.err }

func TestPageRead_ModelEvidence(t *testing.T) {
	_, rc := fileToolsFixture(t)
	rc.Settings.TrustedDomains = []string{fileTestHost}
	for _, host := range []string{fileTestHost, "elsewhere.org"} {
		page := "https://" + host + "/products"
		rc.Research.Reader = filePage{page: sources.Page{URL: page, Heading: "Product X10", Text: "X100", Links: []sources.Link{
			{URL: "https://example.com/1", Context: "driver X100", HasAncestor: true},
			{URL: "https://example.com/2", Context: "driver x10!", HasAncestor: true},
			{URL: "https://example.com/3", Context: "driver"},
		}}}
		out, err := pageRead(t.Context(), rc, []byte(`{"url":"`+page+`"}`))
		require.NoError(t, err)
		raw, err := json.Marshal(out.Value)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "Heading")
		require.NotContains(t, string(raw), "Links")
		require.False(t, rc.Retrieved.HasLink(page, "https://example.com/1"))
		require.Equal(t, host == fileTestHost, rc.Retrieved.HasLink(page, "https://example.com/2"))
		require.Equal(t, host == fileTestHost, rc.Retrieved.HasLink(page, "https://example.com/3"))
	}
	require.True(t, modelMatch("WH-1000XM4", "model WH 1000xm4."))
	require.False(t, modelMatch("WH-1000XM4", "WH-1000XM5"))
}

func TestDownload_DeniedDestinationOverridesCarriedRefusal(t *testing.T) {
	_, rc := fileToolsFixture(t)
	out, err := download(t.Context(), rc, []byte(downloadArgs))
	require.NoError(t, err)
	require.Contains(t, out.Value, "refused")
	require.True(t, rc.Retrieved.CanLink(testFileURL))
	rc.Research.Reader = filePage{err: httputil.ErrDestination}
	_, err = pageRead(t.Context(), rc, []byte(downloadArgs))
	require.ErrorIs(t, err, httputil.ErrDestination)
	_, err = download(t.Context(), rc, []byte(downloadArgs))
	require.NoError(t, err)
	require.False(t, rc.Retrieved.CanLink(testFileURL))
	next := &RunContext{Retrieved: &Retrieved{}, Stager: sources.NewStager(t.TempDir(), sources.NewPublicClient(0, 0, Guard{}, nil, nil), nil, 0, 0)}
	next.carryDownloads(rc)
	require.NotEmpty(t, next.Stager.Refusals())
	require.False(t, next.Retrieved.CanLink(testFileURL))
}

func TestDownload_OnlyServerNameProvesModel(t *testing.T) {
	_, rc := fileToolsFixture(t)
	rc.Settings.TrustedDomains = []string{fileTestHost}
	_, err := download(fileContext(t, "X10.exe"), rc, []byte(downloadArgs))
	require.NoError(t, err)
	require.True(t, rc.Retrieved.Mentions(testFileURL))
}

func TestItemRead_OmitsFileFingerprints(t *testing.T) {
	_, _, rc := stageFixture(t)
	rc.Item.Values = map[string]json.RawMessage{"files:documents": []byte(`"private"`)}
	for _, rc.PhaseOne = range []bool{true, false} {
		out, err := itemRead(t.Context(), rc, nil)
		require.NoError(t, err)
		require.Empty(t, out.Value)
		require.NotEmpty(t, rc.Item.Values)
	}
}

func TestToolsFor_BarcodeAlone(t *testing.T) {
	_, d, rc := stageFixture(t)
	d.Tools = []string{barcodeTool}
	rc.Repos = &repo.AllRepos{Entities: &repo.EntityRepository{}}
	rc.Research.Barcode.Client = &recordingSource{}
	for _, source := range []string{"icecat", "upcitemdb"} {
		rc.Settings.Sources = map[string]repo.EnrichSourceConfig{source: {Enabled: true, Stages: []string{"identify"}}}
		tools := ToolsFor(d, rc)
		require.Len(t, tools, 1)
		require.Equal(t, barcodeTool, tools[0].Spec.Name)
	}
	d.Tools = d.Tools[:1]
	require.Len(t, ToolsFor(d, rc), 1)
}

type icecatFixture struct{ recordingSource }

func (*icecatFixture) Do(string, *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"GeneralInfo":{"Brand":"Acme","ProductName":"PRIVATE123","BrandPartCode":"X10","Category":{"Name":{"Value":"Lamps"}}}}}`))}, nil
}

func TestBarcodeLookup_IcecatOnly(t *testing.T) {
	_, _, rc := stageFixture(t)
	rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"icecat": {Enabled: true, Stages: []string{"identify"}}}
	rc.Guard = NewGuard("PRIVATE123", "", "", "", nil, nil)
	rc.Research.Barcode.Client = &icecatFixture{}
	rc.Research.Barcode.Secrets = &icecatFixture{}
	out, err := barcodeLookup(t.Context(), rc, []byte(`{"barcode":"4006381333931"}`))
	require.NoError(t, err)
	require.Equal(t, []map[string]string{{"source": "icecat", brandField: "Acme", modelField: "X10", "category": "Lamps"}}, out.Value)
	for _, field := range []string{brandField, modelField} {
		require.True(t, rc.Retrieved.HasLookup("icecat", field))
	}
	require.False(t, rc.Retrieved.HasLookup("icecat", "category"))
}

func TestStager_CleanOldRuns(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old")
	fresh := filepath.Join(root, "fresh")
	require.NoError(t, os.Mkdir(old, 0700))
	require.NoError(t, os.Mkdir(fresh, 0700))
	then := time.Now().Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(old, then, then))
	cleanStaging(root, time.Now())
	require.NoDirExists(t, old)
	require.DirExists(t, fresh)
}

func TestToolsFor_FileSourceAvailability(t *testing.T) {
	d, rc := fileToolsFixture(t)
	tools := ToolsFor(d, rc)
	require.Len(t, tools, 3)
	require.Equal(t, downloadTool, tools[0].Spec.Name)
	require.Contains(t, string(tools[0].Spec.Parameters), `"enum":["driver"]`)
	require.Equal(t, archiveTool, tools[1].Spec.Name)
	delete(rc.Settings.Sources, "download")
	delete(rc.Settings.Sources, "wayback")
	require.Len(t, ToolsFor(d, rc), 1)
	d.Stage = StageIdentify
	for _, name := range []string{"download", "wayback"} {
		rc.Settings.Sources[name] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"identify"}}
	}
	require.Empty(t, ToolsFor(d, rc))
}

type archiveFixture struct{}

func (archiveFixture) Do(string, *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"archived_snapshots":{"closest":{"available":true,"url":"https://web.archive.org/web/20240201120000/PRIVATE123","timestamp":"20240201120000","status":"200"}}}`))}, nil
}

func TestArchiveFind_GuardsOutputAndRecordsNoEvidence(t *testing.T) {
	_, rc := fileToolsFixture(t)
	rc.Research.Archive = archiveFixture{}
	out, err := archiveFind(t.Context(), rc, []byte(downloadArgs))
	require.NoError(t, err)
	require.NotContains(t, out.Value, "archivedUrl")
	require.Contains(t, out.Value, "rawUrl")
	require.False(t, rc.Retrieved.HasAttempted(testFileURL))
	require.False(t, rc.Retrieved.CanLink(testFileURL))
}

func TestPageRead_FileTargets(t *testing.T) {
	d, rc := fileToolsFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `<li>X10 <a href="/packages/driver.zip">Download   <b>now</b></a></li>`)
	}))
	t.Cleanup(server.Close)
	ctx := context.WithValue(t.Context(), sources.TestTransportKey{}, filesTransport{server})
	const page = "https://example.com/support"
	read := func(stage Stage) []byte {
		d.Stage = stage
		rc.Settings.Sources["fetch"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{string(stage)}}
		for _, tool := range ToolsFor(d, rc) {
			if tool.Spec.Name == pageTool {
				out, err := tool.Run(ctx, rc, []byte(`{"url":"`+page+`"}`))
				require.NoError(t, err)
				raw, err := json.Marshal(out.Value)
				require.NoError(t, err)
				require.LessOrEqual(t, len(raw), 60000)
				return raw
			}
		}
		t.Fatal("missing page tool")
		return nil
	}
	plain, err := json.Marshal(sources.Page{URL: page, Via: "fetch", Text: "X10 Download now"})
	require.NoError(t, err)
	for _, stage := range []Stage{StageIdentify, StageRecord} {
		var got map[string]any
		require.NoError(t, json.Unmarshal(read(stage), &got))
		require.Regexp(t, "^P[0-9a-f]{8}$", got["handle"])
		delete(got, "handle")
		require.JSONEq(t, string(plain), string(writerJSON(got)))
	}
	raw := string(read(StageDrivers))
	require.Contains(t, raw, `"links":[{"url":"https://example.com/packages/driver.zip","text":"Download now"}]`)
	require.NotContains(t, raw, "Context")
	require.NotContains(t, raw, "HasAncestor")

	p := sources.Page{URL: page, Links: []sources.Link{{URL: "/bad.zip"}, {URL: "ftp://example.com/a.zip"}, {URL: page + strings.Repeat("a", 2048) + ".zip"}}}
	for i := 0; i < 65; i++ {
		p.Links = append(p.Links, sources.Link{URL: fmt.Sprintf("%s/%d", page, i)})
	}
	p.Links = append(p.Links, sources.Link{URL: page + "/get", Text: "Get Firmware"}, sources.Link{URL: page + "/a.ZIP?v=1", Text: strings.Repeat("界", 81), Context: "private"}, sources.Link{URL: page + "/a.ZIP?v=1"}, sources.Link{URL: page + "/b.pdf"})
	rc.Research.Reader = filePage{page: p}
	var result struct{ Links []struct{ URL, Text string } }
	raw = string(read(StageDrivers))
	require.NotContains(t, raw, "private")
	require.NoError(t, json.Unmarshal([]byte(raw), &result))
	require.Len(t, result.Links, 60)
	require.Equal(t, page+"/a.ZIP?v=1", result.Links[0].URL)
	require.Equal(t, strings.Repeat("界", 80), result.Links[0].Text)
	require.Equal(t, page+"/b.pdf", result.Links[1].URL)
	require.Equal(t, page+"/get", result.Links[2].URL)
	require.Equal(t, page+"/56", result.Links[59].URL)
	p.Text = strings.Repeat("界", 40000)
	rc.Research.Reader = filePage{page: p}
	require.Contains(t, string(read(StageDrivers)), page+"/a.ZIP?v=1")
}
