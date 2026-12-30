package ai

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// The review names what blocks a publication and what it changes.
func TestReviewExplainsItself(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			rt := mockRuntime(t, driver, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, `{"results":[{"index":0,"relevance_score":0.8},{"index":1,"relevance_score":0.2}]}`)
			})
			rt.robust = true
			rt.deployment.Driver = embeddingDriver
			rt.options.TestTargets[0].Features = []string{FeatureRerank}
			scope := addScope(t, rt.db)
			ctx := t.Context()
			d := testDraft()
			d.Profiles[0] = Profile{ID: "p1", Name: "Rank", Model: "Foo", Connection: "one", Operation: opRerank, Candidates: 10}
			d.Assignments = map[string]Assignment{FeatureRerank: {Mode: ModeAssigned, Profile: "p1", Data: []string{fieldQuery}}}
			_, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)

			admin, err := rt.Administration(ctx, scope)
			require.NoError(t, err)
			require.Equal(t, 3, admin.Unpublished)

			// The query alone is not enough data for reranking. Everything else
			// that is missing is listed with it, so that one review shows it all.
			impact, err := rt.Plan(ctx, scope, 1, false)
			require.NoError(t, err)
			require.Equal(t, []string{"rerank/p1/data", "rerank/p1/key", "rerank/p1/probe"}, impact.Blocked)

			d.Assignments[FeatureRerank] = Assignment{Mode: ModeAssigned, Profile: "p1", Data: []string{fieldQuery, "name"}}
			_, err = rt.SaveDraft(ctx, scope, 1, d)
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 2, false)
			require.NoError(t, err)
			require.Equal(t, []string{"rerank/p1/key", "rerank/p1/probe"}, impact.Blocked)

			_, err = rt.SetCredential(ctx, scope, 2, "one", "secret")
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 3, false)
			require.NoError(t, err)
			require.Equal(t, []string{"rerank/p1/probe"}, impact.Blocked)

			_, err = rt.Probe(ctx, scope, 3, FeatureRerank, "p1", true)
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 3, false)
			require.NoError(t, err)
			require.Empty(t, impact.Blocked)
			require.Equal(t, int64(0), impact.From)
			require.Equal(t, int64(4), impact.To)
			require.Zero(t, impact.RollbackRevision)
			require.Equal(t, []Change{
				{sectionConnection, kindAdded, "one", "Test", []string{}},
				{sectionProfile, kindAdded, "p1", "Rank", []string{}},
				{sectionAssignment, kindAdded, FeatureRerank, FeatureRerank, []string{}},
			}, impact.Changes)
			again, err := rt.Plan(ctx, scope, 3, false)
			require.NoError(t, err)
			require.Equal(t, impact.Digest, again.Digest)

			v, err := rt.Apply(ctx, scope, Approval{Version: 3, Digest: impact.Digest, Approve: []string{impact.Flows[0].Digest}}, false)
			require.NoError(t, err)
			require.Equal(t, impact.To, v)
			admin, err = rt.Administration(ctx, scope)
			require.NoError(t, err)
			require.Zero(t, admin.Unpublished)

			// With nothing changed the review still works and says so.
			impact, err = rt.Plan(ctx, scope, 4, false)
			require.NoError(t, err)
			require.Empty(t, impact.Changes)
			require.Empty(t, impact.Blocked)
			require.Equal(t, int64(4), impact.From)

			// A limit and a name are listed by field, never by value.
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			next := st.Draft
			next.MonthlyMicros = 5000000
			next.Profiles[0].Name = "Ranker"
			_, err = rt.SaveDraft(ctx, scope, 4, next)
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 5, false)
			require.NoError(t, err)
			require.Equal(t, []Change{
				{sectionProfile, kindChanged, "p1", "Ranker", []string{"name"}},
				{sectionLimits, kindChanged, "", "", []string{"monthlyMicros"}},
			}, impact.Changes)
			_, err = rt.Apply(ctx, scope, Approval{Version: 5, Digest: impact.Digest}, false)
			require.NoError(t, err)

			// A rollback names the revision it restores.
			back, err := rt.Plan(ctx, scope, 6, true)
			require.NoError(t, err)
			require.True(t, back.Rollback)
			require.Equal(t, int64(4), back.RollbackRevision)
			require.Equal(t, int64(6), back.From)
			require.Equal(t, int64(7), back.To)
			require.Equal(t, []Change{
				{sectionProfile, kindChanged, "p1", "Rank", []string{"name"}},
				{sectionLimits, kindChanged, "", "", []string{"monthlyMicros"}},
			}, back.Changes)
			// The settings it restores come along, so that a review can show each value.
			require.NotNil(t, back.Restores)
			require.Equal(t, "Rank", back.Restores.Profiles[0].Name)
			require.Zero(t, back.Restores.MonthlyMicros)
			require.Nil(t, impact.Restores)

			// A connection in use cannot be dropped, and the refusal says where it is used.
			var used *Problem
			_, err = rt.SaveDraft(ctx, scope, 6, Settings{})
			require.ErrorAs(t, err, &used)
			require.Equal(t, "connection.in_use", used.Code)
			require.Equal(t, map[string]string{"reason": "published"}, used.Params)

			// A disabled connection is named instead of aborting silently.
			_, err = rt.Disable(ctx, scope, 6, "one")
			require.NoError(t, err)
			_, err = rt.Plan(ctx, scope, 7, false)
			var p *Problem
			require.ErrorAs(t, err, &p)
			require.Equal(t, "profile.connection_disabled", p.Code)
			require.Equal(t, "profiles[0].connection", p.Path)
			// Nor can the earlier revision be restored, and the refusal says why.
			_, err = rt.Plan(ctx, scope, 7, true)
			require.ErrorIs(t, err, ErrPolicy)
			require.ErrorAs(t, err, &p)
			require.Equal(t, "rollback.connection", p.Code)
			require.Equal(t, map[string]string{"revision": "4", "reason": "disabled"}, p.Params)
			require.Equal(t, "connections[0]", p.Path)
			admin, err = rt.Administration(ctx, scope)
			require.NoError(t, err)
			require.Equal(t, &Refusal{Code: "rollback.connection", Field: "connections[0]", Params: p.Params}, admin.RollbackBlocked)
			_, err = rt.Probe(ctx, scope, 7, FeatureRerank, "p1", true)
			require.ErrorAs(t, err, &p)
			require.Equal(t, "profile.connection_disabled", p.Code)
			_, err = rt.Compare(ctx, scope, 7, FeatureRerank, []string{"p1", "p1"}, true)
			require.ErrorAs(t, err, &p)
			require.Equal(t, "profile.connection_disabled", p.Code)
			require.ErrorIs(t, err, ErrInvalid)
			_, err = rt.Compare(ctx, scope, 7, FeatureRerank, []string{"p1"}, true)
			require.ErrorAs(t, err, &p)
			require.Equal(t, "compare.count", p.Code)
			_, err = rt.Probe(ctx, scope, 7, FeatureRerank, "p1", false)
			require.ErrorAs(t, err, &p)
			require.Equal(t, "test.consent", p.Code)
			require.ErrorIs(t, err, ErrPolicy)

			// Re-enabling with otherwise identical settings is still a publication.
			st, err = rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			next = st.Draft
			next.Connections[0].Enabled = true
			_, err = rt.SaveDraft(ctx, scope, 7, next)
			require.NoError(t, err)
			impact, err = rt.Plan(ctx, scope, 8, false)
			require.NoError(t, err)
			require.NotEmpty(t, impact.Flows)
			require.True(t, impact.Flows[0].Changed)

			var resets int
			_, err = rt.SetOverride(ctx, scope, 8, "p1", signalVision, "supported", "seen in the provider documentation")
			require.NoError(t, err)
			_, err = rt.SetOverride(ctx, scope, 9, "p1", signalVision, "", "no longer needed")
			require.NoError(t, err)
			require.NoError(t, rt.db.QueryRowContext(ctx, "SELECT count(*) FROM ai_audit WHERE group_id=$1 AND action='override_reset'", scope.Group).Scan(&resets))
			require.Equal(t, 1, resets)
			require.NoError(t, rt.db.QueryRowContext(ctx, "SELECT count(*) FROM ai_audit WHERE group_id=$1 AND action='override'", scope.Group).Scan(&resets))
			require.Equal(t, 1, resets)
		})
	}
}

func TestUsageProblems(t *testing.T) {
	rt := mockRuntime(t, config.DriverSqlite3)
	rt.now = func() time.Time { return time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC) }
	scope := Scope{Group: uuid.New()}
	for _, c := range []struct{ from, to, code, path string }{
		{"yesterday", "", "usage.date", "from"},
		{"", "2026-5-1", "usage.date", "to"},
		{"2026-06-01", "", "usage.range", "from"},
		{"2026-01-01", "2026-05-01", "usage.span", "to"},
	} {
		_, err := rt.UsageRange(t.Context(), scope, c.from, c.to)
		var p *Problem
		require.ErrorAs(t, err, &p, c.code)
		require.Equal(t, c.code, p.Code)
		require.Equal(t, c.path, p.Path)
		require.ErrorIs(t, err, ErrInvalid)
	}
	_, err := rt.UsageRange(t.Context(), scope, "2026-05-01", "2026-05-20")
	require.NoError(t, err)
}

// Each sentence shown on an assignment card must match what validData accepts.
func TestDataRulesMatchTheirDescription(t *testing.T) {
	ok := func(feature string, p Profile, provider string, data ...string) bool {
		return Binding{route: route{feature: feature, profile: p, target: Target{Provider: provider}}, data: data}.validData()
	}
	// Search and reranking: the query and at least one field to compare it with.
	for _, f := range []string{FeatureSearch, FeatureRerank} {
		require.False(t, ok(f, Profile{}, "", "query"))
		require.False(t, ok(f, Profile{}, "", "name", "notes"))
		require.True(t, ok(f, Profile{}, "", "query", "name"))
	}
	// Tags: name and location path; photos only with a profile that reads photos.
	require.False(t, ok(FeatureTags, Profile{}, "", "name"))
	require.True(t, ok(FeatureTags, Profile{}, "", "name", "paths"))
	require.False(t, ok(FeatureTags, Profile{}, "", "name", "paths", "photos"))
	require.True(t, ok(FeatureTags, Profile{Vision: true}, "", "name", "paths", "photos"))
	// Invoices: documents and photos. Odometer: photos.
	require.False(t, ok(FeatureInvoice, Profile{}, "", "documents"))
	require.True(t, ok(FeatureInvoice, Profile{}, "", "documents", "photos"))
	require.False(t, ok(FeatureOdometer, Profile{}, ""))
	require.True(t, ok(FeatureOdometer, Profile{}, "", "photos"))
	// Photo search: photos; the query for text search over images; the name for joint input.
	require.True(t, ok(FeaturePhotos, Profile{}, "", "photos"))
	require.False(t, ok(FeaturePhotos, Profile{CrossModal: true}, "", "photos"))
	require.True(t, ok(FeaturePhotos, Profile{CrossModal: true}, "", "photos", "query"))
	require.False(t, ok(FeaturePhotos, Profile{CrossModal: true, Joint: true}, "", "photos", "query"))
	require.True(t, ok(FeaturePhotos, Profile{CrossModal: true, Joint: true}, "", "photos", "query", "name"))
	// Regions: photos, and the name on Workers AI.
	require.True(t, ok(FeatureRegions, Profile{}, "", "photos"))
	require.False(t, ok(FeatureRegions, Profile{}, providerWorkers, "photos"))
	require.True(t, ok(FeatureRegions, Profile{}, providerWorkers, "photos", "name"))
}

func TestReviewInheritedEnrichment(t *testing.T) {
	stage := FeatureEnrichIdentify
	settings := func(mode string) Settings {
		return Settings{Assignments: map[string]Assignment{
			FeatureEnrichDefault: {Mode: ModeAssigned, Profile: "main"},
			stage:                {Mode: mode},
		}}
	}
	off, inherited := settings(ModeDisabled), settings(ModeDefault)
	require.Equal(t, []Change{{sectionAssignment, kindAdded, stage, stage, []string{}}}, changes(off, inherited))
	require.Equal(t, []Change{{sectionAssignment, kindRemoved, stage, stage, []string{}}}, changes(inherited, off))
	own := settings(ModeAssigned)
	own.Assignments[stage] = Assignment{Mode: ModeAssigned, Profile: "custom"}
	require.Equal(t, []Change{{sectionAssignment, kindChanged, stage, stage, []string{"mode", "profile"}}}, changes(own, inherited))
}
