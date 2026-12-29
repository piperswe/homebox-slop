package ai

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func mockRuntime(t *testing.T, driver string, handlers ...http.HandlerFunc) *Runtime {
	t.Helper()
	db := fixtureDB(t, driver)
	options := Options{ManualOnly: true}
	for i, h := range handlers {
		server := httptest.NewServer(h)
		t.Cleanup(server.Close)
		g := testTarget()
		if i > 0 {
			g.ID = fmt.Sprintf("text%d", i)
		}
		g.Endpoint = server.URL + "/v1"
		g.Networks = []string{"127.0.0.1/32"}

		options.TestTargets = append(options.TestTargets, g)
	}
	return NewRuntime(NewStore(db, options), embed.NewInferenceLimits(4))
}

func TestCatalogIsolation(t *testing.T) {
	ctx := t.Context()
	var state atomic.Int32
	var calls atomic.Int32
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer secret-a" || r.URL.Path != "/v1/models" || r.Method != "GET" {
			w.WriteHeader(401)
			return
		}
		switch state.Load() {
		case 1:
			_, _ = fmt.Fprint(w, `{"data":[],"has_more":true}`)
		case 2:
			_, _ = fmt.Fprint(w, `{"data":[]}`)
		default:
			if r.URL.Query().Get("after") == "first" {
				_, _ = fmt.Fprint(w, `{"data":[{"id":"Model/b"}]}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"data":[{"id":"Model/A"}],"has_more":true,"last_id":"first"}`)
		}
	}, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-b" {
			w.WriteHeader(401)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"Private/C"}]}`)
	})
	a, b := addScope(t, rt.db), addScope(t, rt.db)
	d := testDraft()
	d.Profiles[0].Model = "Model/A"
	second := d.Connections[0]
	second.ID = "two"
	second.Provider = "text1"
	d.Connections = append(d.Connections, second)
	for _, scope := range []Scope{a, b} {
		_, err := rt.SaveDraft(ctx, scope, 0, d)
		require.NoError(t, err)
		_, err = rt.SetCredential(ctx, scope, 1, "one", "secret-a")
		require.NoError(t, err)
		_, err = rt.SetCredential(ctx, scope, 2, "two", "secret-b")
		require.NoError(t, err)
	}
	read := func(scope Scope, id string) Catalog {
		c, err := rt.Models(ctx, scope, id, true, 0, 100)
		require.NoError(t, err)
		return c
	}
	refresh := func(id string) error {
		queued, err := rt.RefreshModels(ctx, a, id, true, true)
		require.NoError(t, err)
		require.True(t, queued)
		queued, err = rt.RefreshModels(ctx, a, id, true, true)
		require.NoError(t, err)
		require.False(t, queued)
		job := <-rt.jobs
		return job.route.refresh(ctx, job.lease)
	}
	require.Empty(t, read(a, "one").Models)
	_, err := rt.RefreshModels(ctx, a, "one", true, false)
	require.ErrorIs(t, err, ErrPolicy)
	_, err = rt.RefreshModels(ctx, a, "one", false, false)
	require.ErrorIs(t, err, ErrPolicy)
	require.Zero(t, calls.Load())
	require.NoError(t, refresh("one"))
	require.EqualValues(t, 2, calls.Load())
	require.Empty(t, read(b, "one").Models)
	require.NoError(t, refresh("two"))
	require.Equal(t, "Private/C", read(a, "two").Models[0].ID)
	require.Equal(t, "Model/A", read(a, "one").Models[0].ID)
	state.Store(2)
	require.NoError(t, refresh("one"))
	require.False(t, read(a, "one").Models[0].Available)
	owner, err := rt.Administration(ctx, a)
	require.NoError(t, err)
	require.Equal(t, "unlisted", owner.Facts["p1"]["listing"].Value)
	other, err := rt.Administration(ctx, b)
	require.NoError(t, err)
	require.NotContains(t, other.Facts["p1"], "listing")
	state.Store(0)
	require.NoError(t, refresh("one"))
	require.True(t, read(a, "one").Models[0].Available)
	owner, err = rt.Administration(ctx, a)
	require.NoError(t, err)
	require.NotContains(t, owner.Facts["p1"], "listing")
	state.Store(1)
	require.Error(t, refresh("one"))
	require.True(t, read(a, "one").Stale)
	require.Len(t, read(a, "one").Models, 2)
	_, err = rt.SetCredential(ctx, a, 3, "one", "rotated")
	require.NoError(t, err)
	require.Empty(t, read(a, "one").Models)
}

func TestCatalogScheduleAndRotation(t *testing.T) {
	ctx := t.Context()
	var count atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Error("unexpected inference request")
			w.WriteHeader(400)
			return
		}
		if count.Add(1) == 2 {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"Private"}]}`)
	})

	rt.options.ManualOnly = false
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	rt.now = func() time.Time { return now }
	scope := addScope(t, rt.db)
	draft := testDraft()
	draft.Assignments = nil
	_, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	_, err = rt.SetCredential(ctx, scope, 1, "one", "key")
	require.NoError(t, err)
	rt.scheduleCatalogs(ctx)
	require.Empty(t, rt.jobs)
	plan, err := rt.Plan(ctx, scope, 2, false)
	require.NoError(t, err)
	_, err = rt.Apply(ctx, scope, Approval{Version: 2, Digest: plan.Digest}, false)
	require.NoError(t, err)
	require.Len(t, rt.jobs, 1)
	job := <-rt.jobs
	require.NoError(t, job.route.refresh(ctx, job.lease))
	catalog, err := rt.Models(ctx, scope, "one", false, 0, 20)
	require.NoError(t, err)
	require.Len(t, catalog.Models, 1)
	require.InDelta(t, 6*3600, catalog.RefreshAt-now.Unix(), 1080)
	rt.scheduleCatalogs(ctx)
	require.Empty(t, rt.jobs)
	now = now.Add(7 * time.Hour)
	rt.scheduleCatalogs(ctx)
	require.Len(t, rt.jobs, 1)
	job = <-rt.jobs
	done := make(chan error, 1)
	go func() { done <- job.route.refresh(ctx, job.lease) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("listing did not start")
	}
	_, err = rt.SetCredential(ctx, scope, 3, "one", "replacement")
	require.NoError(t, err)
	plan, err = rt.Plan(ctx, scope, 4, false)
	require.NoError(t, err)
	_, err = rt.Apply(ctx, scope, Approval{Version: 4, Digest: plan.Digest}, false)
	require.NoError(t, err)
	close(release)
	require.Error(t, <-done)
	updated, err := rt.Models(ctx, scope, "one", false, 0, 20)
	require.NoError(t, err)
	require.Empty(t, updated.Models)
	require.EqualValues(t, 2, count.Load())
}

func TestCatalogScopeIgnoresPrices(t *testing.T) {
	ctx := t.Context()
	rt := NewRuntime(NewStore(fixtureDB(t, config.DriverSqlite3), Options{}), nil)
	scope := addScope(t, rt.db)
	c := Connection{ID: "one", Name: "Public", Provider: protocolOpenAI, Endpoint: "https://example.com/v1", Source: sourceKeyless, Enabled: true, Timeout: 25, Attempts: 1, Concurrency: 1}
	draft := Settings{Connections: []Connection{c}}
	v, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	before, err := rt.catalogRoute(ctx, scope, c.ID, true)
	require.NoError(t, err)
	var zero int64
	rate := int64(123)
	draft.Connections[0].Prices = map[string]Price{"": {Request: &zero}, "model": {Request: &rate}}
	_, err = rt.SaveDraft(ctx, scope, v, draft)
	require.NoError(t, err)
	after, err := rt.catalogRoute(ctx, scope, c.ID, true)
	require.NoError(t, err)
	require.Equal(t, before.access, after.access)
	cost, known := after.allowance().Price.cost(0, 0)
	require.True(t, known)
	require.Zero(t, cost)
}
