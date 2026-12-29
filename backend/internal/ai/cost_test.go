package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// costRuntime answers a tag test, or a search test where the provider has
// no decisions, with whatever usage the case supplies.
func costRuntime(t *testing.T, provider string, price *Price, attempts int) (*Runtime, Scope, *atomic.Value, func() Evidence) {
	t.Helper()
	var usage atomic.Value
	var calls atomic.Int32
	usage.Store([]string{""})
	rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
		list := usage.Load().([]string)
		reply := list[(int(calls.Add(1))-1)%len(list)]
		if reply == "fail" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Path == embeddingsPath {
			_, _ = fmt.Fprintf(w, `{"data":[{"index":0,"embedding":[0,1]}]%s}`, reply)
			return
		}
		_, _ = fmt.Fprintf(w, `{"answers":{"t0":{"type":"noul","noul":0.9},"t1":{"type":"noul","noul":0.1}}%s}`, reply)
	})
	g := &rt.options.TestTargets[0]
	const model = "~vendor/x-latest"
	feature := FeatureTags
	g.Provider, g.Features, g.Data, g.Attempts = provider, []string{feature}, []string{"name", "paths"}, attempts
	ctx := t.Context()
	scope := addScope(t, rt.db)
	d := testDraft()
	d.Connections[0].Attempts = attempts
	if price != nil {
		g.Prices = map[string]Price{model: *price}
	}
	d.Profiles[0] = Profile{ID: "p1", Name: "Tags", Connection: "one", Model: model, Operation: opDecisions}
	if !slices.Contains(contracts[provider].operations, opDecisions) {
		feature = FeatureSearch
		g.Features, g.Data = []string{feature}, []string{fieldQuery, "name"}
		d.Profiles[0] = Profile{ID: "p1", Name: "Text", Connection: "one", Model: model, Operation: opEmbed, Dimensions: 2, BatchSize: 1}
	}
	d.Assignments = map[string]Assignment{feature: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	v, err := rt.SaveDraft(ctx, scope, 0, d)
	require.NoError(t, err)
	v, err = rt.SetCredential(ctx, scope, v, "one", "secret")
	require.NoError(t, err)
	return rt, scope, &usage, func() Evidence {
		calls.Store(0)
		ev, err := rt.Probe(ctx, scope, v, feature, "p1", true)
		require.NoError(t, err)
		return ev
	}
}

func TestProbeCost(t *testing.T) {
	request := int64(400)
	const reported = `,"model":"vendor/x-4","usage":{"input_tokens":120,"output_tokens":4,"cost":0.00002601}`
	t.Run("reported by the provider", func(t *testing.T) {
		rt, scope, usage, probe := costRuntime(t, providerRouter, nil, 1)
		usage.Store([]string{reported})
		ev := probe()
		require.Equal(t, supportedStatus, ev.Status)
		require.EqualValues(t, 27, ev.Cost)
		require.True(t, ev.Reported)
		require.False(t, ev.Unknown)
		require.Equal(t, "vendor/x-4", ev.Served)
		require.EqualValues(t, 120, ev.Input)
		// The overview counts it although nothing was reserved for it.
		admin, err := rt.Administration(t.Context(), scope)
		require.NoError(t, err)
		require.EqualValues(t, 27, admin.Cost)
		require.EqualValues(t, 27, admin.Spend)
		require.Zero(t, admin.Estimated)
		require.Zero(t, admin.UnknownCost)
		raw, err := json.Marshal(admin.Evidence)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"reportedCost":true`)

		// A free model costs nothing, which is not the same as unknown.
		usage.Store([]string{`,"usage":{"cost":0}`})
		ev = probe()
		require.Zero(t, ev.Cost)
		require.True(t, ev.Reported)
		require.False(t, ev.Unknown)
		require.Empty(t, ev.Served)

		// A reply without a cost is unknown, never free.
		usage.Store([]string{`,"usage":{"input_tokens":120}`})
		ev = probe()
		require.True(t, ev.Unknown)
		require.False(t, ev.Reported)
		usage.Store([]string{`,"usage":{"cost":0,"is_byok":true}`})
		ev = probe()
		require.True(t, ev.Unknown)
		require.False(t, ev.Reported)
		admin, err = rt.Administration(t.Context(), scope)
		require.NoError(t, err)
		require.EqualValues(t, 27, admin.Cost)
		require.EqualValues(t, 2, admin.UnknownCost)
	})
	t.Run("another provider's cost field is ignored", func(t *testing.T) {
		_, _, usage, probe := costRuntime(t, protocolOpenAI, nil, 1)
		usage.Store([]string{reported})
		ev := probe()
		require.Equal(t, supportedStatus, ev.Status)
		require.True(t, ev.Unknown)
		require.False(t, ev.Reported)
		require.Zero(t, ev.Cost)
	})
	t.Run("the owner's price is an estimate", func(t *testing.T) {
		rt, scope, usage, probe := costRuntime(t, protocolOpenAI, &Price{Request: &request}, 1)
		usage.Store([]string{`,"usage":{"input_tokens":120}`})
		ev := probe()
		require.Equal(t, supportedStatus, ev.Status)
		require.Equal(t, 3, ev.Attempts)
		require.EqualValues(t, 1200, ev.Cost)
		require.False(t, ev.Reported)
		require.False(t, ev.Unknown)
		admin, err := rt.Administration(t.Context(), scope)
		require.NoError(t, err)
		require.EqualValues(t, 1200, admin.Cost)
		require.EqualValues(t, 1200, admin.Estimated)
	})
	t.Run("the provider's figure replaces the owner's price", func(t *testing.T) {
		rt, scope, usage, probe := costRuntime(t, providerRouter, &Price{Request: &request}, 1)
		usage.Store([]string{reported})
		ev := probe()
		require.EqualValues(t, 27, ev.Cost)
		require.True(t, ev.Reported)
		admin, err := rt.Administration(t.Context(), scope)
		require.NoError(t, err)
		require.EqualValues(t, 27, admin.Spend)
		require.Zero(t, admin.Estimated)
	})
	t.Run("a failed attempt leaves the total incomplete", func(t *testing.T) {
		_, _, usage, probe := costRuntime(t, providerRouter, nil, 2)
		usage.Store([]string{"fail", reported})
		ev := probe()
		require.Equal(t, supportedStatus, ev.Status)
		require.Equal(t, 2, ev.Attempts)
		require.EqualValues(t, 27, ev.Cost)
		require.True(t, ev.Unknown)
		require.True(t, ev.Reported)
	})
	t.Run("a mixed total is an estimate", func(t *testing.T) {
		_, _, usage, probe := costRuntime(t, providerRouter, &Price{Request: &request}, 2)
		usage.Store([]string{"fail", reported})
		ev := probe()
		require.EqualValues(t, 427, ev.Cost)
		require.False(t, ev.Unknown)
		require.False(t, ev.Reported)
	})
}

// A limit is enforced with the owner's price before anything is sent. What
// the request then cost replaces the reservation.
func TestReportedCostUnderLimit(t *testing.T) {
	rate := int64(1000000)
	price := Price{InputPerMillion: &rate}
	rt, scope, usage, probe := costRuntime(t, providerRouter, &price, 1)
	ctx := t.Context()
	st, err := rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	b, err := rt.binding(scope, st.Draft, st.Version, FeatureTags, "p1")
	require.NoError(t, err)
	b.draft, b.monthly = true, 5000
	// Decisions have no bound on their input, so a token price cannot cap them.
	_, err = b.Decisions(ctx, 1)
	require.ErrorIs(t, err, ErrBudget)
	usage.Store([]string{`,"usage":{"total_tokens":50,"completion_tokens":1}`})
	// Without an input count the owner's token price gives no cost.
	ev := probe()
	require.True(t, ev.Unknown)
	require.Zero(t, ev.Cost)
}

// Stored results from before costs had a source count as estimates.
func TestOldEvidenceIsEstimated(t *testing.T) {
	var e Evidence
	require.NoError(t, json.Unmarshal([]byte(`{"status":"supported","attempts":1,"costMicros":400,"unknownCost":false}`), &e))
	require.False(t, e.Reported)
	require.EqualValues(t, 400, e.Cost)
}

// The cost shown is what settled requests cost. The limit also counts what
// is still reserved for requests that were never sent.
func TestCostAndReservedSpendDiffer(t *testing.T) {
	request := int64(400)
	rt, scope, usage, _ := costRuntime(t, providerRouter, &Price{Request: &request}, 1)
	usage.Store([]string{`,"usage":{"cost":0.000027}`})
	ctx := t.Context()
	st, err := rt.Read(ctx, scope.Group)
	require.NoError(t, err)
	b, err := rt.binding(scope, st.Draft, st.Version, FeatureTags, "p1")
	require.NoError(t, err)
	b.draft, b.monthly = true, 5000
	client, err := b.Decisions(ctx, 3)
	require.NoError(t, err)
	_, err = client.Score(ctx, `{"name":"White square"}`, []string{`["Shapes"]`, `["Books"]`}, nil)
	require.NoError(t, err)
	admin, err := rt.Administration(ctx, scope)
	require.NoError(t, err)
	require.EqualValues(t, 27, admin.Cost)
	require.Zero(t, admin.Estimated)
	require.Zero(t, admin.UnknownCost)
	require.EqualValues(t, 2*400+27, admin.Spend)
}
