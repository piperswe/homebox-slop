package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestManagedIsolation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			var leaked atomic.Bool
			var calls [2]atomic.Int32
			handler := func(i int) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					calls[i].Add(1)
					var payload struct{ Query string }
					if json.NewDecoder(r.Body).Decode(&payload) != nil || r.Header.Get("Authorization") != fmt.Sprintf("Bearer secret-%d", i) || (payload.Query != "square" && payload.Query != fmt.Sprintf("private-%d", i)) {
						leaked.Store(true)
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					_, _ = fmt.Fprint(w, `{"results":[{"index":0,"relevance_score":0.8}]}`)
				}
			}
			rt := mockRuntime(t, driver, handler(0), handler(1))
			rt.deployment.Driver = embeddingDriver
			rt.robust = true
			ctx := t.Context()
			scopes := []Scope{addScope(t, rt.db), addScope(t, rt.db)}
			bindings := make([]Binding, 2)
			for i, scope := range scopes {
				g := &rt.policy.Grants[i]
				g.Groups = []string{scope.Group.String()}
				g.Features = []string{FeatureRerank}
				d := testDraft()
				d.Connections[0].Grant = g.ID
				d.Profiles[0] = Profile{ID: "p1", Name: "Rank", Model: "test/rank", Connection: "one", Operation: opRerank, Candidates: 1}
				d.Assignments = map[string]Assignment{FeatureRerank: {Mode: ModeAssigned, Profile: "p1", Data: []string{"name", fieldQuery}}}
				_, err := rt.SaveDraft(ctx, scope, 0, d)
				require.NoError(t, err)
				_, err = rt.SetCredential(ctx, scope, 1, "one", fmt.Sprintf("secret-%d", i))
				require.NoError(t, err)
			}
			var wg sync.WaitGroup
			for i, scope := range scopes {
				wg.Go(func() {
					ev, err := rt.Probe(ctx, scope, 2, FeatureRerank, "p1", true)
					if err != nil || ev.Status != supportedStatus {
						t.Errorf("probe %d failed: %v %s", i, err, ev.Status)
					}
				})
			}
			wg.Wait()
			for i, scope := range scopes {
				plan, err := rt.Plan(ctx, scope, 2, false)
				require.NoError(t, err)
				require.Empty(t, plan.Blocked)
				_, err = rt.Apply(ctx, scope, Approval{Version: 2, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
				require.NoError(t, err)
				snap, err := rt.Resolve(ctx, scope)
				require.NoError(t, err)
				bindings[i], err = snap.Lookup(ctx, FeatureRerank, "")
				require.NoError(t, err)
			}
			for i, b := range bindings {
				wg.Go(func() {
					for range 3 {
						if _, err := b.Rerank(ctx, fmt.Sprintf("private-%d", i), []string{"Item"}); err != nil {
							t.Errorf("rank %d failed: %v", i, err)
						}
					}
				})
			}
			wg.Wait()
			require.False(t, leaked.Load())
			for i, scope := range scopes {
				require.EqualValues(t, 4, calls[i].Load())
				rows, err := rt.Usage(ctx, scope.Group, scope.Actor, rt.now(), rt.now())
				require.NoError(t, err)
				require.Len(t, rows, 1)
				require.EqualValues(t, 4, rows[0].Attempts)
				rows, err = rt.Usage(ctx, scope.Group, scopes[1-i].Actor, rt.now(), rt.now())
				require.NoError(t, err)
				require.Empty(t, rows)
			}
			_, err := rt.db.Exec("DELETE FROM ai_probes WHERE group_id=$1", scopes[0].Group)
			require.NoError(t, err)
			_, err = bindings[0].Rerank(ctx, "private-0", []string{"Item"})
			require.ErrorIs(t, err, ErrProbe)
			require.EqualValues(t, 4, calls[0].Load())
			require.NoError(t, bindings[1].check(ctx))
			require.NoError(t, rt.retireGroup(ctx, scopes[0].Group))
		})
	}
}

func TestPoolWeightsAndCapacity(t *testing.T) {
	ctx := t.Context()
	rt := mockRuntime(t, config.DriverSqlite3, func(http.ResponseWriter, *http.Request) { t.Error("unexpected provider call") })
	g := testGrant()
	g.Source = sourceHandle
	for i, weight := range []int{3, 1} {
		file := filepath.Join(t.TempDir(), "key")
		require.NoError(t, os.WriteFile(file, []byte(fmt.Sprintf("key-%d", i)), 0600))
		g.Keys = append(g.Keys, KeyRef{File: file, Weight: weight})
	}
	r := route{runtime: rt, scope: addScope(t, rt.db), grant: g, connection: Connection{ID: "c", Concurrency: 2}}
	counts := map[string]int{}
	for range 20 {
		k, release, err := r.acquire(ctx, -1)
		require.NoError(t, err)
		counts[k]++
		release()
	}
	require.Equal(t, map[string]int{"key-0": 15, "key-1": 5}, counts)
	_, first, err := r.acquire(ctx, 0)
	require.NoError(t, err)
	defer first()
	key, second, err := r.acquire(ctx, -1)
	require.NoError(t, err)
	defer second()
	require.Equal(t, "key-1", key)
	_, _, err = r.acquire(ctx, -1)
	require.ErrorIs(t, err, ErrCapacity)
}

func TestSingleSlotInteractivePriority(t *testing.T) {
	ctx := t.Context()
	rt := mockRuntime(t, config.DriverSqlite3, func(http.ResponseWriter, *http.Request) { t.Error("unexpected provider call") })
	r := route{runtime: rt, scope: addScope(t, rt.db), grant: Grant{Source: sourceKeyless}, connection: Connection{ID: "local", Concurrency: 1}}
	background := rt.limits.Context(ctx, true)
	_, release, err := r.acquire(background, -1)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, finish, err := r.acquire(ctx, -1)
		if err == nil {
			finish()
		}
		done <- err
	}()
	require.Eventually(t, func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		for _, p := range rt.pools {
			if p.waiting != nil {
				return true
			}
		}
		return false
	}, time.Second, time.Millisecond)
	_, _, err = r.acquire(background, -1)
	require.ErrorIs(t, err, ErrCapacity)
	release()
	require.NoError(t, <-done)
}
