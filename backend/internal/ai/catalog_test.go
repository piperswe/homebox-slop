package ai

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func mockRuntime(t *testing.T, driver string, handlers ...http.HandlerFunc) *Runtime {
	t.Helper()
	db := fixtureDB(t, driver)
	policy := Policy{Enabled: true, ManualOnly: true, RequestsPerDay: 1000, key: bytes.Repeat([]byte{3}, 32)}
	for i, h := range handlers {
		server := httptest.NewServer(h)
		t.Cleanup(server.Close)
		g := testGrant()
		if i > 0 {
			g.ID = fmt.Sprintf("text%d", i)
		}
		g.Endpoint = server.URL + "/v1"
		g.Networks = []string{"127.0.0.1/32"}
		require.True(t, g.valid())
		policy.Grants = append(policy.Grants, g)
	}
	return NewRuntime(NewStore(db, policy), embed.NewInferenceLimits(4))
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
	second := d.Connections[0]
	second.ID = "two"
	second.Grant = "text1"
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
		c, err := rt.Models(ctx, scope, id, true, 0, 0, 100)
		require.NoError(t, err)
		return c
	}
	refresh := func(id string) error {
		queued, err := rt.RefreshModels(ctx, a, id, true, 0, true)
		require.NoError(t, err)
		require.True(t, queued)
		queued, err = rt.RefreshModels(ctx, a, id, true, 0, true)
		require.NoError(t, err)
		require.False(t, queued)
		job := <-rt.jobs
		return job.route.refresh(ctx, job.lease)
	}
	require.Empty(t, read(a, "one").Models)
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
	state.Store(0)
	require.NoError(t, refresh("one"))
	require.True(t, read(a, "one").Models[0].Available)
	state.Store(1)
	require.Error(t, refresh("one"))
	require.True(t, read(a, "one").Stale)
	require.Len(t, read(a, "one").Models, 2)
	_, err := rt.SetCredential(ctx, a, 3, "one", "rotated")
	require.NoError(t, err)
	require.Empty(t, read(a, "one").Models)
}
