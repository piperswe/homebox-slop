package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// E3: a capability test outlives the server's write timeout, and one that
// could not finish inside the limit is refused before any provider call.
func TestAIProbeDeadline(t *testing.T) {
	o := newContactOwner(t)
	files, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	for _, name := range []string{"20261231000042_ai_settings.sql", "20261231000045_household_ai.sql", "20261231000046_ai_cost_source.sql", "20261231000054_ai_settlements.sql"} {
		migration, err := fs.ReadFile(files, "sqlite3/"+name)
		require.NoError(t, err)
		up, _, _ := strings.Cut(string(migration), "-- +goose Down")
		_, err = o.a.db.Sql().ExecContext(t.Context(), up)
		require.NoError(t, err)
	}
	const shortWriteTimeout = 300 * time.Millisecond
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls.Add(1)
		// Each of the two turns takes longer than the server would wait.
		select {
		case <-time.After(shortWriteTimeout + 100*time.Millisecond):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"value\":\"white square\"}"}}]}}],"usage":{"prompt_tokens":30,"completion_tokens":8}}`
		if bytes.Contains(raw, []byte(`"role":"tool"`)) {
			reply = `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"white square"}}],"usage":{"prompt_tokens":40,"completion_tokens":4}}`
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(provider.Close)

	const model, chat = "Example/Agent", "chat/completions"
	features := append(ai.EnrichAssignable(), ai.FeatureSearch)
	target := ai.Target{ID: "agent", Provider: "openai", Endpoint: provider.URL + "/v1", Source: "keyless", Version: 1,
		Timeout: 300, Concurrency: 4, Attempts: 1, Features: features, Data: []string{"name", "tags"}, Networks: []string{"127.0.0.1/32"}}
	rt := ai.NewRuntime(ai.NewStore(o.a.db.Sql(), ai.Options{ManualOnly: true, TestTargets: []ai.Target{target}}), embed.NewInferenceLimits(4))
	o.a.services.AI = rt
	scope := ai.Scope{Group: o.gid, Actor: o.uid}
	draft := ai.Settings{
		Connections: []ai.Connection{{ID: "one", Name: "Test", Provider: target.ID, Enabled: true, Timeout: 120, Attempts: 1, Concurrency: 4}},
		Assignments: map[string]ai.Assignment{},
	}
	for _, id := range []string{"a", "b", "c"} {
		draft.Profiles = append(draft.Profiles, ai.Profile{ID: id, Name: id, Connection: "one", Model: model, Operation: chat, OutputLimit: 1024, OutputMode: "json_schema"})
	}
	version, err := rt.SaveDraft(t.Context(), scope, 0, draft)
	require.NoError(t, err)

	deadlines := make(chan time.Time, 4)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.r.ServeHTTP(delayedCaptureResponse{ResponseWriter: w, extended: deadlines}, r)
	}))
	server.Config.WriteTimeout = shortWriteTimeout
	server.Start()
	t.Cleanup(server.Close)
	post := func(path string, body any) (int, []byte, time.Time) {
		t.Helper()
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/v1/groups/ai"+path, bytes.NewReader(data))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("X-Tenant", o.gid.String())
		req.Header.Set("Content-Type", "application/json")
		started := time.Now()
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, raw, started
	}
	type probe struct {
		Version  int64    `json:"version"`
		Feature  string   `json:"feature"`
		Consent  bool     `json:"consent"`
		Profiles []string `json:"profiles,omitempty"`
	}
	input := probe{Version: version, Feature: ai.FeatureEnrichDefault, Consent: true}

	status, raw, started := post("/profiles/a/probe", input)
	require.Equal(t, http.StatusOK, status, string(raw))
	var evidence ai.Evidence
	require.NoError(t, json.Unmarshal(raw, &evidence))
	require.Equal(t, "supported", evidence.Status)
	require.Equal(t, []string{"tools"}, evidence.Signals)
	require.Equal(t, 120, evidence.Timeout)
	require.EqualValues(t, 2, calls.Load())
	require.Greater(t, time.Since(started), 2*shortWriteTimeout, "the test ran past the server's write timeout")
	// Two turns on one key at 120 seconds each, plus ten.
	require.InDelta(t, 250, (<-deadlines).Sub(started).Seconds(), 5)

	input.Profiles = []string{"a", "b"}
	status, raw, started = post("/compare", input)
	require.Equal(t, http.StatusOK, status, string(raw))
	var compared []ai.Evidence
	require.NoError(t, json.Unmarshal(raw, &compared))
	require.Len(t, compared, 2)
	require.EqualValues(t, 6, calls.Load())
	require.InDelta(t, 490, (<-deadlines).Sub(started).Seconds(), 5)

	// Three enrichment profiles could take 730 seconds: now accepted.
	input.Profiles = []string{"a", "b", "c"}
	status, raw, started = post("/compare", input)
	require.Equal(t, http.StatusOK, status, string(raw))
	require.NoError(t, json.Unmarshal(raw, &compared))
	require.Len(t, compared, 3)
	require.EqualValues(t, 12, calls.Load())
	require.InDelta(t, 730, (<-deadlines).Sub(started).Seconds(), 5)

	// Three profiles at 250 seconds per request exceed the new limit.
	draft.Connections[0].Timeout = 250
	version, err = rt.SaveDraft(t.Context(), scope, version, draft)
	require.NoError(t, err)
	input.Version = version
	status, raw, _ = post("/compare", input)
	require.Equal(t, http.StatusBadRequest, status, string(raw))
	require.Contains(t, string(raw), "1510 seconds")
	require.Contains(t, string(raw), "limit of 1500")
	require.Contains(t, string(raw), "compare fewer profiles at a time")
	// The settings page words a refusal from its code, not from this sentence.
	require.Contains(t, string(raw), `"code":"test.compare_too_long"`)
	require.Contains(t, string(raw), `"seconds":"1510"`)
	require.Contains(t, string(raw), `"limit":"1500"`)
	require.EqualValues(t, 12, calls.Load())
	require.Empty(t, deadlines)

	// Without consent nothing is computed or sent.
	input.Consent = false
	status, _, _ = post("/profiles/a/probe", input)
	require.Equal(t, http.StatusForbidden, status)
	require.EqualValues(t, 12, calls.Load())
}
