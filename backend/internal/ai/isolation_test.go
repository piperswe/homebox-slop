package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"golang.org/x/time/rate"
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
				g := &rt.options.TestTargets[i]

				g.Features = []string{FeatureRerank}
				d := testDraft()
				d.Connections[0].Provider = g.ID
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

func TestSingleSlotInteractivePriority(t *testing.T) {
	ctx := t.Context()
	rt := mockRuntime(t, config.DriverSqlite3, func(http.ResponseWriter, *http.Request) { t.Error("unexpected provider call") })
	r := route{runtime: rt, scope: addScope(t, rt.db), target: Target{Source: sourceKeyless}, connection: Connection{ID: "local", Concurrency: 1}}
	background := rt.limits.Context(ctx, true)
	_, release, err := r.acquire(background)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, finish, err := r.acquire(ctx)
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
	_, _, err = r.acquire(background)
	require.ErrorIs(t, err, ErrCapacity)
	release()
	require.NoError(t, <-done)
}

func TestInstanceProviderAdmission(t *testing.T) {
	ctx := t.Context()
	rt := NewRuntime(nil, nil)
	background := embed.NewInferenceLimits(4).Context(ctx, true)
	other := route{runtime: rt, scope: Scope{Group: uuid.New()}, target: Target{Source: sourceKeyless}, connection: Connection{ID: "other", Concurrency: 8}}
	r := other
	r.scope.Group = uuid.New()
	var releases []func()
	for i := range providerSlots - 1 {
		r.connection.ID = fmt.Sprintf("connection%d", i)
		r.target.ID = r.connection.ID
		_, release, err := r.acquire(background)
		require.NoError(t, err)
		releases = append(releases, release)
	}
	_, _, err := other.acquire(background)
	require.ErrorIs(t, err, ErrCapacity)
	_, done, err := other.acquire(ctx)
	require.NoError(t, err)
	_, _, err = r.acquire(ctx)
	require.ErrorIs(t, err, ErrCapacity)
	done()
	for _, release := range releases {
		release()
	}
	require.Empty(t, rt.pools)
	require.Zero(t, rt.activeRequests)

	// No refill: releasing a slot must not refund the attempt across groups.
	rt.attempts = rate.NewLimiter(0, 1)
	_, done, err = other.acquire(ctx)
	require.NoError(t, err)
	done()
	_, _, err = r.acquire(ctx)
	require.ErrorIs(t, err, ErrCapacity)
	require.Empty(t, rt.pools)
	require.Zero(t, rt.activeRequests)
}
