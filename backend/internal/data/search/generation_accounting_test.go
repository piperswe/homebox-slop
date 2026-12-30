package search

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// ledgerBuild is a published text index that waits to be built, with a
// provider that records what it was asked to embed.
type ledgerBuild struct {
	db     *ent.Client
	rt     *ai.Runtime
	e      *EmbeddingEngine
	scope  ai.Scope
	inputs sync.Map
	calls  atomic.Int32
	repeat atomic.Bool
	// armed makes the next recorded cost fail until heal is called.
	armed  atomic.Bool
	faults atomic.Int32
}

func newLedgerBuild(t *testing.T, experimental bool, wait time.Duration, items ...string) *ledgerBuild {
	t.Helper()
	ctx := t.Context()
	f := &ledgerBuild{}
	f.db = openMigratedTestDSN(t, "file:"+filepath.Join(t.TempDir(), "index.db")+"?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1")
	group, kind := newTestFixture(t, f.db)
	for _, name := range items {
		_, err := f.db.Entity.Create().SetGroup(group).SetEntityType(kind).SetName(name).Save(ctx)
		require.NoError(t, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Input []string }
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rows := []any{}
		for i, input := range in.Input {
			if f.armed.Load() || f.faults.Load() > 0 {
				f.calls.Add(1)
				if _, seen := f.inputs.LoadOrStore(input, true); seen {
					f.repeat.Store(true)
				}
			}
			rows = append(rows, map[string]any{"index": i, "embedding": []int{1, 0}})
		}
		// The first request of the build is answered, and its cost cannot
		// be recorded.
		if f.armed.CompareAndSwap(true, false) {
			f.faults.Add(1)
			_, _ = f.db.Sql().Exec("CREATE TRIGGER fail_settlements BEFORE INSERT ON ai_settlements BEGIN SELECT RAISE(ABORT,'fault'); END")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
	t.Cleanup(server.Close)
	t.Cleanup(f.heal)
	f.scope = ai.Scope{Group: group.ID, Actor: uuid.New()}
	var cfg config.Config
	cfg.Search.Driver = DriverEmbedding
	if experimental {
		// The strategy that embeds an item's identity and its text apart.
		cfg.Search.Embedding.Experimental, cfg.Search.Embedding.ExperimentalStrategy = true, "legacy"
	}
	// One request at a time, so the request after the fault is the next one.
	cfg.Search.Embedding.IndexConcurrency = 1
	f.rt = ai.Open(f.db.Sql(), &cfg, embed.NewInferenceLimits(4), IndexCapacity(f.db.Dialect(), 0))
	f.rt.PaceAccounting(wait, 20*time.Millisecond)
	f.e = newEmbeddingEngineWithProvider(embed.Unavailable(), cfg.Search.Embedding, f.db, nil, false, f.rt)
	t.Cleanup(func() { _ = f.e.Close() })
	d := ai.Settings{
		Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: "openai", Endpoint: server.URL + "/v1", Local: true, Source: "keyless", Enabled: true, Attempts: 1, Concurrency: 1, Timeout: 15}},
		Profiles:    []ai.Profile{{ID: "p", Connection: "one", Name: "Text", Model: "first", Operation: "embeddings", BatchSize: 1, Dimensions: 2}},
		Assignments: map[string]ai.Assignment{ai.FeatureSearch: {Mode: ai.ModeAssigned, Profile: "p", Data: []string{"name", "query"}}},
	}
	v, err := f.rt.SaveDraft(ctx, f.scope, 0, d)
	require.NoError(t, err)
	ev, err := f.rt.Probe(ctx, f.scope, v, ai.FeatureSearch, "p", true)
	require.NoError(t, err)
	require.Equal(t, "supported", ev.Status)
	plan, err := f.rt.Plan(ctx, f.scope, v, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	_, err = f.rt.Apply(ctx, f.scope, ai.Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}, Clear: len(plan.Purge) > 0}, false)
	require.NoError(t, err)
	// Publication has tested the profile. Only the build's requests count.
	f.armed.Store(true)
	return f
}

func (f *ledgerBuild) heal() {
	_, _ = f.db.Sql().Exec("DROP TRIGGER IF EXISTS fail_settlements")
}

// run works on the build until it reaches one of the statuses.
func (f *ledgerBuild) run(t *testing.T, statuses ...string) ai.JobProgress {
	t.Helper()
	work, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); f.rt.RunBuilds(work, f.e.buildGeneration) }()
	var job ai.JobProgress
	require.Eventually(t, func() bool {
		var err error
		job, err = f.rt.Job(t.Context(), f.scope.Group)
		if err != nil {
			return false
		}
		for _, status := range statuses {
			if job.Status == status {
				return true
			}
		}
		return false
	}, 20*time.Second, 20*time.Millisecond)
	cancel()
	<-done
	return job
}

func (f *ledgerBuild) number(t *testing.T, query string) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.Sql().QueryRow(query).Scan(&n))
	return n
}

// Issue 1613: a cost that could not be recorded at once does not pause the
// build as a used-up daily allowance. The build waits with what it has, the
// cost is recorded, and nothing is sent or paid for twice.
func TestBuildWaitsForUnrecordedCost(t *testing.T) {
	for name, experimental := range map[string]bool{"one request per item": false, "two requests per item": true} {
		t.Run(name, func(t *testing.T) {
			f := newLedgerBuild(t, experimental, time.Minute, "Camera", "Tripod")
			healed := make(chan struct{})
			go func() {
				defer close(healed)
				for f.faults.Load() == 0 {
					time.Sleep(10 * time.Millisecond)
				}
				// Long enough for the next request to be waiting.
				time.Sleep(1500 * time.Millisecond)
				f.heal()
			}()
			job := f.run(t, "complete", "paused")
			<-healed
			require.Equal(t, "complete", job.Status, job.Failure)
			if experimental {
				// An item without details has the same identity and text,
				// so the count says that nothing was sent again.
				require.EqualValues(t, 4, f.calls.Load(), "two requests for each item, none repeated")
			} else {
				require.EqualValues(t, 2, f.calls.Load())
				require.False(t, f.repeat.Load(), "no input is sent twice")
			}
			require.Positive(t, f.number(t, "SELECT COUNT(*) FROM ai_text_vectors"))
			require.Zero(t, f.number(t, "SELECT COALESCE(SUM(attempts-settled),0) FROM ai_usage"), "every request is recorded")
			require.Equal(t, f.number(t, "SELECT COALESCE(SUM(attempts),0) FROM ai_usage"), f.number(t, "SELECT COUNT(*) FROM ai_settlements"), "each once")
		})
	}
}

// A cost that stays unrecorded stops the build without trying every other
// input, and under its own name. Resuming finishes it without repeating
// what was already sent.
func TestBuildStopsOnUnrecordedCost(t *testing.T) {
	f := newLedgerBuild(t, false, 300*time.Millisecond, "Camera", "Tripod", "Lens", "Flash", "Filter")
	started := time.Now()
	job := f.run(t, "complete", "paused", "retrying")
	require.Equal(t, "paused", job.Status)
	require.Equal(t, "unrecorded", job.Failure)
	require.Zero(t, job.RetryAt)
	require.Less(t, time.Since(started), 10*time.Second, "the remaining inputs do not each wait")
	require.EqualValues(t, 1, f.calls.Load(), "nothing is sent while a cost is unconfirmed")
	require.Equal(t, 1, f.number(t, "SELECT COUNT(*) FROM ai_text_vectors"), "the answer that was paid for is kept")

	f.heal()
	require.Eventually(t, func() bool {
		return f.number(t, "SELECT COALESCE(SUM(attempts-settled),0) FROM ai_usage") == 0
	}, 10*time.Second, 20*time.Millisecond)
	st, err := f.rt.Read(t.Context(), f.scope.Group)
	require.NoError(t, err)
	_, err = f.rt.Command(t.Context(), f.scope, ai.JobCommand{Version: st.Version, Action: "resume", Key: "resume-1"})
	require.NoError(t, err)
	job = f.run(t, "complete", "paused")
	require.Equal(t, "complete", job.Status, job.Failure)
	require.False(t, f.repeat.Load(), "no input is sent twice")
	require.EqualValues(t, 5, f.calls.Load())
	require.Equal(t, 5, f.number(t, "SELECT COUNT(*) FROM ai_text_vectors"))
}

type haltError struct{}

func (haltError) Error() string      { return "halt" }
func (haltError) HaltIndexing() bool { return true }

// An error that halts indexing decides the outcome of a run, whatever else
// failed before or after it.
func TestHaltingErrorWins(t *testing.T) {
	halt, other := error(haltError{}), errors.New("provider unavailable")
	limited := embed.ManagedFailure(&http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"60"}}}, nil, other)
	require.True(t, embed.IsRateLimited(limited))
	for _, order := range [][]error{{halt, other, limited}, {other, halt, limited}, {limited, other, halt}} {
		var kept error
		for _, err := range order {
			kept = PreferIndexError(kept, err)
		}
		require.Equal(t, halt, kept)
	}
	require.False(t, embed.HaltsIndexing(other))
	require.False(t, embed.HaltsIndexing(nil))
}

// Work that is paid for is not thrown away when a run stops: results of jobs
// that had started still reach the consumer, a later halting error included.
func TestDrainIndexJobsKeepsStartedResults(t *testing.T) {
	const workers = 4
	started := make(chan struct{}, workers)
	release := make(chan struct{})
	go func() {
		for range workers {
			<-started
		}
		close(release)
	}()
	var seen []error
	var kept error
	stored := 0
	DrainIndexJobs(t.Context(), workers, 20, func(i int) error {
		if i >= workers {
			return errors.New("not started")
		}
		started <- struct{}{}
		<-release
		switch i {
		case 0:
			return errors.New("provider unavailable")
		case 1:
			return haltError{}
		}
		return nil
	}, func(err error) bool {
		seen = append(seen, err)
		if err == nil {
			stored++
			return true
		}
		kept = PreferIndexError(kept, err)
		return false
	})
	require.Less(t, len(seen), 20, "the run stops at the first failure")
	require.Equal(t, 2, stored)
	require.Equal(t, error(haltError{}), kept)
}
