package enrich_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

type localFileServer struct{ server *httptest.Server }

func (s localFileServer) RoundTrip(r *http.Request) (*http.Response, error) {
	q := r.Clone(r.Context())
	q.URL.Scheme = "http"
	q.URL.Host = s.server.Listener.Addr().String()
	resp, err := s.server.Client().Transport.RoundTrip(q)
	if resp != nil {
		resp.Request = r
	}
	return resp, err
}

type fileGate struct {
	*gate
	web, model atomic.Int32
}

const productAnswer = `{"state":"verified","reason":"label","identity":{"brand":"Fictum","model":"X10","level":"exact"}}`
const driverAddress = "https://files.example.com/file.exe?unit=MARKER"

func newFileGate(t *testing.T) *fileGate {
	t.Helper()
	g := &fileGate{gate: acceptance(t)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.web.Add(1)
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=X10.exe")
		_, _ = io.WriteString(w, "MZbinary")
	}))
	t.Cleanup(server.Close)
	g.ctx = context.WithValue(g.ctx, sources.TestTransportKey{}, localFileServer{server})
	g.settings(func(s *repo.EnrichSettings) {
		s.TrustedDomains = []string{"example.com"}
		s.Sources["download"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{string(enrich.StageDocuments), string(enrich.StageDrivers)}}
	})
	handle := regexp.MustCompile(`handle[^a-z0-9]+([0-9a-f]{16})`)
	g.provider.Respond = func(_ int, b []byte) aitest.Step {
		switch aitest.Stage(b) {
		case identifyStage:
			return resultStep(productAnswer)
		case string(enrich.StageRecord):
			return resultStep(recorded)
		case string(enrich.StageDocuments):
			g.model.Add(1)
			return resultStep(`{"state":"search_exhausted","reason":"nothing"}`)
		case string(enrich.StageDrivers):
			g.model.Add(1)
			m := handle.FindSubmatch(b)
			if m == nil {
				return aitest.Step{Tool: "download", Arguments: `{"url":"` + driverAddress + `","expect":"installer","category":"driver","title":"Driver"}`}
			}
			return resultStep(fmt.Sprintf(`{"state":"verified","reason":"found","files":[{"handle":"%[1]s","category":"driver","title":"MARKER","version":"MARKER","source":{"kind":"retrieved","url":"%[2]s"}}],"platforms":[{"platform":"windows","architecture":"any","status":"archived","handle":"%[1]s"},{"platform":"linux","architecture":"any","status":"archived","handle":"%[1]s"}]}`, m[1], driverAddress))
		}
		return aitest.Step{Status: 400}
	}
	return g
}

func (g *fileGate) settings(fn func(*repo.EnrichSettings)) {
	s, err := g.r.Enrich.Settings(g.ctx, g.gid)
	require.NoError(g.t, err)
	fn(&s)
	_, err = g.r.Enrich.SaveSettings(g.ctx, g.gid, s.Version, s)
	require.NoError(g.t, err)
}

func (g *fileGate) next() { g.id = g.add(); g.in.ItemIDs = []uuid.UUID{g.id} }

func (g *fileGate) research() repo.EnrichRun {
	r := g.execute(g.start())
	require.Equal(g.t, "done", r.State, "%+v", r.Stages)
	require.Equal(g.t, "verified", row(r, "verify").State)
	require.Equal(g.t, "verified", row(r, string(enrich.StageDrivers)).State, "%+v", row(r, string(enrich.StageDrivers)))
	return r
}

func (g *fileGate) files() []repo.EnrichAttachment {
	items, err := g.r.Enrich.Attachments(g.ctx, g.gid, g.id)
	require.NoError(g.t, err)
	return items
}

func TestProductCache_SecondIdenticalItemMakesNoModelOrWebRequest(t *testing.T) {
	g := newFileGate(t)
	g.research()
	a := g.files()
	require.Len(t, a, 2)
	n, w := g.model.Load(), g.web.Load()
	g.next()
	r := g.research()
	require.Equal(t, n, g.model.Load())
	require.Equal(t, w, g.web.Load())
	b := g.files()
	require.Len(t, b, 2)
	for _, v := range b {
		require.NotContains(t, fmt.Sprint(v), "MARKER")
		if v.Category == "driver" {
			require.True(t, v.Path == a[0].Path || v.Path == a[1].Path)
		}
	}
	var d enrich.Decision
	require.NoError(t, json.Unmarshal(row(r, string(enrich.StageDrivers)).Decision, &d))
	require.Len(t, d.Platforms, 2)
	require.Equal(t, "archived", d.Platforms[1].Status)
}

func TestProductCache_NotWrittenByDryRun(t *testing.T) {
	g := newFileGate(t)
	g.in.DryRun = true
	g.research()
	require.Empty(t, g.files())
	require.Zero(t, g.db.EnrichProductCache.Query().CountX(g.ctx))
}

func TestProductCache_ForcedBatchRunsAndRefreshes(t *testing.T) {
	g := newFileGate(t)
	g.research()
	g.in.Force = true
	n := g.model.Load()
	g.research()
	require.Greater(t, g.model.Load(), n)
	require.Equal(t, 2, g.db.EnrichProductCache.Query().CountX(g.ctx))
}

func TestProductCache_MissingFileFallsBackToARun(t *testing.T) {
	g := newFileGate(t)
	r := g.research()
	_, err := enrich.NewWriter(g.r).Undo(g.ctx, g.gid, g.who.UserID, r.ID)
	require.NoError(t, err)
	g.next()
	n := g.web.Load()
	g.research()
	require.Greater(t, g.web.Load(), n)
}

func TestProductCache_IgnoredAfter180Days(t *testing.T) {
	g := newFileGate(t)
	g.research()
	g.db.EnrichProductCache.Update().SetUpdatedAt(time.Now().Add(-181 * 24 * time.Hour)).ExecX(g.ctx)
	g.next()
	n := g.model.Load()
	g.research()
	require.Greater(t, g.model.Load(), n)
}

func TestProductCache_ScopedToGroup(t *testing.T) {
	g := newFileGate(t)
	g.research()
	key, _ := enrich.IdentityKey(enrich.Identity{Brand: "Fictum", Model: "X10", Level: "exact"})
	_, _, ok, err := g.r.Enrich.ProductCache(g.ctx, uuid.New(), key, string(enrich.StageDrivers))
	require.NoError(t, err)
	require.False(t, ok)
}

func TestProductCache_HostNoLongerTrustedIsAMiss(t *testing.T) {
	g := newFileGate(t)
	g.research()
	g.settings(func(s *repo.EnrichSettings) { s.TrustedDomains = nil })
	g.next()
	g.provider.Respond = nil
	g.provider.Stages[identifyStage] = []aitest.Step{resultStep(productAnswer)}
	for _, stage := range []string{string(enrich.StageDrivers), string(enrich.StageDocuments)} {
		g.provider.Stages[stage] = []aitest.Step{resultStep(`{"state":"search_exhausted","reason":"fresh"}`)}
	}
	require.Equal(t, "fresh", row(g.run(), string(enrich.StageDrivers)).Reason)
}

func TestProductCache_NewlyTrustedSiteIsAMiss(t *testing.T) {
	g := newFileGate(t)
	g.research()
	for _, change := range []func(*repo.EnrichSettings){func(s *repo.EnrichSettings) { s.TrustedDomains = append(s.TrustedDomains, "example.org") }, func(s *repo.EnrichSettings) { s.Conventions = "Linux" }, func(s *repo.EnrichSettings) { s.MaxFileBytes++ }, func(s *repo.EnrichSettings) { s.SearchBackend = "kagi" }} {
		g.settings(change)
		g.next()
		n := g.model.Load()
		g.research()
		require.Greater(t, g.model.Load(), n)
	}
}

func TestDrivers_SameManifestIsNotRewritten(t *testing.T) {
	g := newFileGate(t)
	g.research()
	n := g.model.Load()
	g.research()
	require.Equal(t, n, g.model.Load())
	g.in.Force = true
	g.research()
	require.Len(t, g.files(), 2)
}

func TestDrivers_ManifestSupersededNotDeleted(t *testing.T) {
	g := newFileGate(t)
	first := g.research()
	g.in.Force = true
	prev := g.provider.Respond
	g.provider.Respond = func(i int, b []byte) aitest.Step {
		s := prev(i, b)
		s.Arguments = strings.ReplaceAll(s.Arguments, "windows", "macos")
		return s
	}
	g.research()
	require.Len(t, g.files(), 3)
	_, err := enrich.NewWriter(g.r).Undo(g.ctx, g.gid, g.who.UserID, first.ID)
	require.NoError(t, err)
	require.Len(t, g.files(), 1)
	require.Equal(t, "manifest", g.files()[0].Basis)
}

func TestFileStages_Escalation(t *testing.T) {
	for _, dry := range []bool{false, true} {
		g := newGate(t, "responses", true)
		g.in.DryRun = dry
		g.provider.Stages[identifyStage] = []aitest.Step{resultStep(productAnswer)}
		for _, s := range []string{string(enrich.StageDocuments), string(enrich.StageDrivers)} {
			args := `{"state":"verified","reason":"none"}`
			if s == string(enrich.StageDrivers) {
				args = `{"state":"verified","reason":"none","platforms":[{"platform":"linux","architecture":"any","status":"revision_needed"}]}`
			}
			g.provider.Stages[s] = []aitest.Step{resultStep(args), resultStep(`{"state":"search_exhausted","reason":"second"}`)}
		}
		r := g.run()
		for _, s := range []string{string(enrich.StageDocuments), string(enrich.StageDrivers)} {
			require.Equal(t, "second", row(r, s).Reason)
		}
	}
}

func TestDocuments_RefusalSurvivesEscalation(t *testing.T) {
	g := newGate(t, "responses", true)
	g.settings(func(s *repo.EnrichSettings) {
		s.Sources["download"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{string(enrich.StageDocuments)}}
	})
	g.provider.Stages[identifyStage] = []aitest.Step{resultStep(productAnswer)}
	g.provider.Stages[string(enrich.StageDrivers)] = []aitest.Step{resultStep(`{"state":"not_applicable","reason":"none"}`)}
	g.provider.Stages[string(enrich.StageDocuments)] = []aitest.Step{
		{Tool: "download", Arguments: `{"url":"https://files.example.org/manual.pdf","expect":"pdf","category":"manual","title":"Guide"}`, Input: 10, Output: 10},
		resultStep(`{"state":"unresolved","reason":"unknown"}`),
		resultStep(`{"state":"not_applicable","reason":"nothing else"}`),
	}
	run := g.run()
	require.Equal(t, "done", run.State)
	row := row(run, string(enrich.StageDocuments))
	require.Equal(t, 2, row.Attempts)
	var d enrich.Decision
	require.NoError(t, json.Unmarshal(row.Decision, &d))
	require.Len(t, d.Files, 1)
	require.True(t, d.Files[0].Link)
	require.Equal(t, "files.example.org is not one of the collection's trusted download sites", d.Files[0].Blocker)
}
