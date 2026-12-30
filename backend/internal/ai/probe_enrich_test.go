package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// agent answers the capability test on either wire format: it calls echo
// with the value it was asked for, then replies once the result comes back.
func agent(body []byte) (string, <-chan struct{}) {
	responses := bytes.Contains(body, []byte(`"input":`))
	answered := bytes.Contains(body, []byte(`"function_call_output"`)) || bytes.Contains(body, []byte(`"role":"tool"`))
	switch {
	case responses && answered:
		return responsesReplyJSON("completed", 40, 4, messageItem), nil
	case responses:
		return responsesReplyJSON("completed", 30, 8, reasoningItem, strings.Replace(callItem, `{\"value\":\"x\"}`, `{\"value\":\"white square\"}`, 1)), nil
	case answered:
		return chatText("done", 40, 4), nil
	}
	return chatCalls(30, 8, [3]string{call1, "echo", `{"value":"white square"}`}), nil
}

type enrichFixture struct {
	rt       *Runtime
	scope    Scope
	provider *scripted
	version  int64
}

// newEnrichFixture saves a draft with a vision chat profile as the default,
// a Responses profile as its escalation, and Documents on a profile of its own.
func newEnrichFixture(t *testing.T, driver string, edit func(*Target, *Settings)) *enrichFixture {
	t.Helper()
	db := fixtureDB(t, driver)
	s := &scripted{respond: agent}
	g := enrichTarget()
	g.Source, g.Concurrency = sourceKeyless, 8
	g.Endpoint, g.Networks = newLocalServer(t, s.handler)+"/v1", []string{"127.0.0.1/32"}
	d := enrichDraft()
	d.Connections[0].Concurrency = 8
	d.Profiles = []Profile{
		{ID: "fast", Name: "Fast", Connection: "one", Model: agentModel, Operation: opChat, OutputLimit: 4096, OutputMode: schemaMode, Reasoning: "low", Vision: true},
		{ID: strongProfile, Name: "Strong", Connection: "one", Model: agentModel, Operation: opResponses, OutputLimit: 4096, OutputMode: schemaMode, Reasoning: "high", Vision: true},
	}
	d.Assignments = map[string]Assignment{
		FeatureEnrichDefault:   {Mode: ModeAssigned, Profile: "fast", Alternatives: []string{strongProfile}, Data: []string{"name", maker, modelClass, classSummary, "tags", FeaturePhotos}},
		FeatureEnrichDocuments: {Mode: ModeAssigned, Profile: strongProfile, Data: []string{"name", modelClass}},
		FeatureEnrichValue:     {Mode: ModeDisabled},
	}
	if edit != nil {
		edit(&g, &d)
	}
	require.True(t, g.validEndpoint())
	rt := NewRuntime(NewStore(db, Options{ManualOnly: true, TestTargets: []Target{g}}), embed.NewInferenceLimits(8))
	f := &enrichFixture{rt: rt, scope: addScope(t, db), provider: s}
	var err error
	f.version, err = rt.SaveDraft(t.Context(), f.scope, 0, d)
	require.NoError(t, err)
	return f
}

func (f *enrichFixture) probe(t *testing.T, feature, id string) Evidence {
	t.Helper()
	e, err := f.rt.Probe(t.Context(), f.scope, f.version, feature, id, true)
	require.NoError(t, err)
	return e
}

// publish plans and applies the draft, approving every changed flow.
func (f *enrichFixture) publish(t *testing.T) Impact {
	t.Helper()
	plan, err := f.rt.Plan(t.Context(), f.scope, f.version, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	in := Approval{Version: f.version, Digest: plan.Digest}
	for _, flow := range plan.Flows {
		if flow.Changed {
			in.Approve = append(in.Approve, flow.Digest)
		}
	}
	f.version, err = f.rt.Apply(t.Context(), f.scope, in, false)
	require.NoError(t, err)
	return plan
}

func (f *enrichFixture) lookup(t *testing.T, feature, id string) (Binding, error) {
	t.Helper()
	snap, err := f.rt.Resolve(t.Context(), f.scope)
	require.NoError(t, err)
	return snap.Lookup(t.Context(), feature, id)
}

func (f *enrichFixture) ready(t *testing.T) *enrichFixture {
	t.Helper()
	f.probe(t, FeatureEnrichDefault, "fast")
	f.probe(t, FeatureEnrichDefault, strongProfile)
	f.publish(t)
	return f
}

func TestStageTestUsesDefaultDestinationPolicy(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(g *Target, d *Settings) {
		g.Features = []string{FeatureEnrichDefault}
		d.Assignments = map[string]Assignment{}
	})
	ctx := t.Context()
	ids := []string{"fast", strongProfile}
	_, err := f.rt.ProbeBudget(ctx, f.scope, f.version, FeatureEnrichRecord, ids)
	require.NoError(t, err)
	rows, err := f.rt.Compare(ctx, f.scope, f.version, FeatureEnrichRecord, ids, true)
	require.NoError(t, err)
	require.Len(t, rows, len(ids))
	for _, e := range rows {
		require.Equal(t, FeatureEnrichDefault, e.Feature)
		require.Equal(t, supportedStatus, e.Status)
	}
	st, err := f.rt.Read(ctx, f.scope.Group)
	require.NoError(t, err)
	_, err = f.rt.binding(f.scope, st.Draft, f.version, FeatureEnrichRecord, "fast")
	require.ErrorIs(t, err, ErrPolicy, "a shared test does not authorize the stage")
}

func TestProbe_StageFeatureCallsEchoTool(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(_ *Target, d *Settings) {
		d.Profiles[1].Vision = false
		d.Assignments = map[string]Assignment{}
	})
	e := f.probe(t, FeatureEnrichDefault, "fast")
	require.Equal(t, supportedStatus, e.Status)
	require.Equal(t, []string{toolsSignal, signalVision}, e.Signals)
	require.Equal(t, 2, e.Attempts)
	require.Equal(t, 120, e.Timeout)
	require.Equal(t, int64(70), e.Input)
	require.Equal(t, 2, f.provider.count())
	first := string(f.provider.body(t, 0))
	require.Contains(t, first, `"tool_choice":{"function":{"name":"echo"},"type":"function"}`)
	require.Contains(t, first, "data:image/jpeg;base64,", "a vision profile is tested with the synthetic image")
	require.Contains(t, first, "white square")
	second := string(f.provider.body(t, 1))
	require.Contains(t, second, `"role":"tool"`)
	require.Contains(t, second, `"tool_choice":"auto"`)

	// Older clients can still request a stage, including one that never sees photos.
	e = f.probe(t, FeatureEnrichRecord, "fast")
	require.Equal(t, FeatureEnrichDefault, e.Feature)
	require.Equal(t, supportedStatus, e.Status)
	require.Equal(t, []string{toolsSignal, signalVision}, e.Signals)
	require.Contains(t, string(f.provider.body(t, 2)), "image_url")
	st, err := f.rt.Read(t.Context(), f.scope.Group)
	require.NoError(t, err)
	rows, err := f.rt.EvidenceFor(t.Context(), f.scope, st.Draft)
	require.NoError(t, err)
	var fast []Evidence
	for _, row := range rows {
		if row.Profile == "fast" {
			fast = append(fast, row)
		}
	}
	require.Len(t, fast, 2)
	require.Contains(t, fast, e)
	require.Contains(t, fast, Evidence{Profile: "fast", Feature: FeatureInvoice, Status: "unknown"})

	e = f.probe(t, FeatureEnrichDefault, strongProfile)
	require.Equal(t, supportedStatus, e.Status)
	require.Equal(t, []string{toolsSignal}, e.Signals, "a profile without the flag is never sent an image")
	require.NotContains(t, string(f.provider.body(t, 4)), "input_image")
	require.Contains(t, string(f.provider.body(t, 5)), "gAAAA-opaque", "the second turn replays the first turn's items")
}

func TestProbe_StageFeatureFailsWithoutToolCall(t *testing.T) {
	for name, respond := range map[string]func([]byte) (string, <-chan struct{}){
		"text": func([]byte) (string, <-chan struct{}) { return chatText("white square", 10, 2), nil },
		"wrong value": func([]byte) (string, <-chan struct{}) {
			return chatCalls(10, 2, [3]string{call1, "echo", `{"value":"blue circle"}`}), nil
		},
		"wrong tool": func([]byte) (string, <-chan struct{}) {
			return chatCalls(10, 2, [3]string{call1, "lookup", `{"value":"white square"}`}), nil
		},
		"never answers": func([]byte) (string, <-chan struct{}) {
			return chatCalls(10, 2, [3]string{call1, "echo", `{"value":"white square"}`}), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEnrichFixture(t, config.DriverSqlite3, nil)
			f.provider.respond = respond
			e := f.probe(t, FeatureEnrichDefault, "fast")
			require.Equal(t, "unsupported", e.Status)
			require.Empty(t, e.Signals)
			plan, err := f.rt.Plan(t.Context(), f.scope, f.version, false)
			require.NoError(t, err)
			require.Contains(t, plan.Blocked, "enrich/fast/probe")
		})
	}
}

func TestProbe_EnrichmentNeedsALongConnectionTimeout(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(_ *Target, d *Settings) { d.Connections[0].Timeout = 119 })
	_, err := f.rt.Probe(t.Context(), f.scope, f.version, FeatureEnrichDefault, "fast", true)
	require.ErrorIs(t, err, ErrConnectionTimeout)
	require.ErrorContains(t, err, "120 seconds")
	require.Zero(t, f.provider.count())
}

func TestEnrichFeature_DraftProbePublishResolve(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newEnrichFixture(t, driver, nil)
			ctx := t.Context()
			st, err := f.rt.Read(ctx, f.scope.Group)
			require.NoError(t, err)
			require.Equal(t, ModeDefault, st.Draft.Assignments[FeatureEnrichRecord].Mode, "a stage with no assignment follows the default")

			plan, err := f.rt.Plan(ctx, f.scope, f.version, false)
			require.NoError(t, err)
			require.ElementsMatch(t, []string{"enrich/fast/probe", "enrich/strong/probe", "enrich.documents/strong/probe"}, plan.Blocked)
			f.probe(t, FeatureEnrichDefault, "fast")
			f.probe(t, FeatureEnrichDefault, strongProfile)
			plan = f.publish(t)
			require.Len(t, plan.Flows, 3, "an inheriting stage has no flow of its own")
			require.Empty(t, plan.Disabled, "a stage on the default is not being switched off")

			// The default itself, and its escalation alternative.
			b, err := f.lookup(t, FeatureEnrichDefault, "")
			require.NoError(t, err)
			require.Equal(t, "fast", b.Profile().ID)
			require.True(t, b.Model().Vision)
			b, err = f.lookup(t, FeatureEnrichDefault, strongProfile)
			require.NoError(t, err)
			require.Equal(t, opResponses, b.Profile().Operation)

			// An inheriting stage: the default's profile, limited to the stage's own row.
			b, err = f.lookup(t, FeatureEnrichRecord, "")
			require.NoError(t, err)
			require.Equal(t, "fast", b.Profile().ID)
			require.ElementsMatch(t, []string{"name", maker, modelClass, classSummary, "tags"}, b.OrderedData())
			require.False(t, b.Allows(FeaturePhotos))
			require.False(t, b.Model().Vision)
			_, err = b.Converse(ctx, []Message{{Role: roleUser, Text: "u", Images: [][]byte{picture(t, 8, 8)}}}, nil, "")
			require.ErrorIs(t, err, ErrInvalid, "Record never sends a photo, even on a vision profile")
			turn, err := b.Converse(ctx, []Message{{Role: roleUser, Text: "u"}}, []ToolSpec{echoTool}, "")
			require.NoError(t, err)
			require.Len(t, turn.Calls, 1)
			b, err = f.lookup(t, FeatureEnrichIdentify, "")
			require.NoError(t, err)
			require.ElementsMatch(t, []string{"name", maker, modelClass, classSummary, FeaturePhotos}, b.OrderedData())
			require.True(t, b.Model().Vision)
			b, err = f.lookup(t, FeatureEnrichRecord, strongProfile)
			require.NoError(t, err, "the escalation profile serves an inheriting stage too")
			require.Equal(t, strongProfile, b.Profile().ID)
			_, err = f.lookup(t, FeatureEnrichRecord, "missing")
			require.ErrorIs(t, err, ErrPolicy)

			// A stage with an assignment of its own, and one that is switched off.
			b, err = f.lookup(t, FeatureEnrichDocuments, "")
			require.NoError(t, err)
			require.Equal(t, strongProfile, b.Profile().ID)
			require.Equal(t, []string{"name", modelClass}, b.OrderedData())
			_, err = f.lookup(t, FeatureEnrichDocuments, "fast")
			require.ErrorIs(t, err, ErrPolicy)
			_, err = f.lookup(t, FeatureEnrichValue, "")
			require.ErrorIs(t, err, ErrPolicy, "a disabled stage never falls back to the default")

			// Adding or removing an inheriting stage changes what the default's approval covers.
			st, err = f.rt.Read(ctx, f.scope.Group)
			require.NoError(t, err)
			d := st.Draft
			d.Assignments[FeatureEnrichWarranty] = Assignment{Mode: ModeDisabled}
			f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, d)
			require.NoError(t, err)
			plan, err = f.rt.Plan(ctx, f.scope, f.version, false)
			require.NoError(t, err)
			require.Empty(t, plan.Blocked)
			require.Equal(t, []string{FeatureEnrichWarranty}, plan.Disabled)
			changed := map[string]bool{}
			for _, flow := range plan.Flows {
				changed[flow.Feature+"/"+flow.Profile] = flow.Changed
			}
			require.Equal(t, map[string]bool{"enrich/fast": true, "enrich/strong": true, "enrich.documents/strong": false}, changed)
			_, err = f.rt.Apply(ctx, f.scope, Approval{Version: f.version, Digest: plan.Digest}, false)
			require.ErrorIs(t, err, ErrPolicy, "the change needs approval again")

			// Switching the default off leaves every stage that followed it unassigned.
			d.Assignments[FeatureEnrichDefault] = Assignment{Mode: ModeDisabled}
			st, err = f.rt.Read(ctx, f.scope.Group)
			require.NoError(t, err)
			f.version, err = f.rt.SaveDraft(ctx, f.scope, st.Version, d)
			require.NoError(t, err)
			plan = f.publish(t)
			require.Contains(t, plan.Disabled, FeatureEnrichDefault)
			require.Contains(t, plan.Disabled, FeatureEnrichRecord)
			_, err = f.lookup(t, FeatureEnrichRecord, "")
			require.ErrorIs(t, err, ErrPolicy)
			_, err = f.lookup(t, FeatureEnrichDocuments, "")
			require.NoError(t, err)
		})
	}
}

func TestPublication_ReviewListsStageFeature(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(_ *Target, d *Settings) {
		d.Assignments = map[string]Assignment{FeatureEnrichIdentify: {Mode: ModeAssigned, Profile: "fast", Data: []string{"name", classSerials, FeaturePhotos}}}
	})
	f.probe(t, FeatureEnrichIdentify, "fast")
	plan, err := f.rt.Plan(t.Context(), f.scope, f.version, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	require.Len(t, plan.Flows, 1)
	flow := plan.Flows[0]
	require.Equal(t, FeatureEnrichIdentify, flow.Feature)
	require.Equal(t, "fast", flow.Profile)
	require.Equal(t, f.rt.options.TestTargets[0].Endpoint, flow.Endpoint, "the review names the recipient")
	require.Equal(t, agentModel, flow.Model)
	require.Equal(t, []string{"name", classSerials, FeaturePhotos}, flow.Data)
	require.True(t, flow.Changed)
}

func TestPublication_OneEnrichmentTestCoversAllStages(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(_ *Target, d *Settings) {
		for _, stage := range EnrichFeatures() {
			d.Assignments[stage] = Assignment{Mode: ModeAssigned, Profile: "fast", Data: []string{"name"}}
		}
		d.Assignments[FeatureEnrichDefault] = Assignment{Mode: ModeDisabled}
		d.Assignments[FeatureEnrichIdentify] = Assignment{Mode: ModeAssigned, Profile: "fast", Data: []string{"name", FeaturePhotos}}
	})
	f.probe(t, FeatureEnrichDefault, "fast")
	require.Equal(t, 2, f.provider.count())
	f.publish(t)
	b, err := f.lookup(t, FeatureEnrichRecord, "")
	require.NoError(t, err)
	require.False(t, b.Model().Vision)
	// Photos are offered only with a vision profile.
	st, err := f.rt.Read(t.Context(), f.scope.Group)
	require.NoError(t, err)
	d := st.Draft
	d.Profiles[0].Vision = false
	f.version, err = f.rt.SaveDraft(t.Context(), f.scope, f.version, d)
	require.NoError(t, err)
	f.probe(t, FeatureEnrichDefault, "fast")
	plan, err := f.rt.Plan(t.Context(), f.scope, f.version, false)
	require.NoError(t, err)
	require.Equal(t, []string{"enrich.identify/fast/data"}, plan.Blocked)
}

func putEvidence(t *testing.T, rt *Runtime, b Binding, timeout int, signals ...string) {
	t.Helper()
	raw, err := json.Marshal(Evidence{Profile: b.profile.ID, Feature: b.feature, Status: supportedStatus, Signals: signals, Dimensions: b.profile.Dimensions, Timeout: timeout})
	require.NoError(t, err)
	_, err = rt.db.Exec(`INSERT INTO ai_probes(group_id,profile_id,scope,evidence,tested_at) VALUES($1,$2,$3,$4,1)
 ON CONFLICT(group_id,profile_id,scope) DO UPDATE SET evidence=excluded.evidence`, b.scope.Group, b.profile.ID, b.evidenceID(), string(raw))
	require.NoError(t, err)
}

// E4: every existing operation keeps its own vision rule.
func TestPublication_ExistingVisionRulesUnchanged(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, nil)
	rt, scope := f.rt, f.scope
	bind := func(feature string, p Profile, timeout int) Binding {
		p.ID = "p"
		return Binding{route: route{runtime: rt, scope: scope, feature: feature, profile: p, connection: Connection{ID: "one", Timeout: timeout}}}
	}
	ctx := t.Context()
	for name, tc := range map[string]struct {
		b       Binding
		signals []string
		want    error
	}{
		"image profile":                 {bind(FeaturePhotos, Profile{Operation: opImage, Dimensions: 4}, 25), []string{opImage}, nil},
		"cross-modal image needs proof": {bind(FeaturePhotos, Profile{Operation: opImage, Dimensions: 4, CrossModal: true}, 25), []string{opImage}, ErrProbe},
		"cross-modal image":             {bind(FeaturePhotos, Profile{Operation: opImage, Dimensions: 4, CrossModal: true}, 25), []string{opImage, opCrossModal}, nil},
		"regions profile":               {bind(FeatureRegions, Profile{Operation: opRegions, Regions: 3}, 25), []string{opRegions}, nil},
		"invoice without the flag":      {bind(FeatureInvoice, Profile{Operation: opChat}, 25), []string{signalVision, "extraction"}, nil},
		"invoice always needs vision":   {bind(FeatureInvoice, Profile{Operation: opChat}, 25), []string{"extraction"}, ErrProbe},
		"invoice with the flag":         {bind(FeatureInvoice, Profile{Operation: opChat, Vision: true}, 25), []string{signalVision, "extraction"}, nil},
		"tags with vision needs proof":  {bind(FeatureTags, Profile{Operation: opDecisions, Vision: true}, 25), []string{"binary"}, ErrProbe},
		"tags with vision":              {bind(FeatureTags, Profile{Operation: opDecisions, Vision: true}, 25), []string{"binary", signalVision}, nil},
		"text stage on a vision model":  {bind(FeatureEnrichRecord, Profile{Operation: opChat, Vision: true}, 120), []string{toolsSignal}, nil},
		"photo stage needs proof":       {bind(FeatureEnrichIdentify, Profile{Operation: opChat, Vision: true}, 120), []string{toolsSignal}, ErrProbe},
		"photo stage":                   {bind(FeatureEnrichIdentify, Profile{Operation: opChat, Vision: true}, 120), []string{toolsSignal, signalVision}, nil},
		"photo stage on a text model":   {bind(FeatureEnrichIdentify, Profile{Operation: opChat}, 120), []string{toolsSignal}, nil},
		"stage on a short connection":   {bind(FeatureEnrichRecord, Profile{Operation: opChat}, 60), []string{toolsSignal}, ErrConnectionTimeout},
	} {
		tested := tc.b
		if enrichFeature(tested.feature) {
			tested.feature = FeatureEnrichDefault
		}
		putEvidence(t, rt, tested, tc.b.connection.Timeout, tc.signals...)
		err := tc.b.verifyEvidence(ctx, rt.db)
		if tc.want == nil {
			require.NoError(t, err, name)
		} else {
			require.ErrorIs(t, err, tc.want, name)
		}
	}
	// C23: evidence gathered on a shorter timeout does not cover enrichment.
	b := bind(FeatureEnrichRecord, Profile{Operation: opChat}, 120)
	putEvidence(t, rt, b, 60, toolsSignal)
	require.ErrorIs(t, b.verifyEvidence(ctx, rt.db), ErrProbe)
}

// J1: usage above a bounded reservation is a provider fault.
func TestConverse_OverrunSuspendsProfileAndCancelsInFlight(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(g *Target, _ *Settings) {
		g.Prices = map[string]Price{agentModel: {InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000)}}
	}).ready(t)
	ctx := t.Context()
	release := make(chan struct{})
	defer close(release)
	f.provider.respond = func(body []byte) (string, <-chan struct{}) {
		switch {
		case bytes.Contains(body, []byte("wait here")):
			return chatText("late", 10, 2), release
		case bytes.Contains(body, []byte("overrun")):
			return chatText("done", 100, 90000), nil
		}
		return agent(body)
	}
	b, err := f.lookup(t, FeatureEnrichRecord, "")
	require.NoError(t, err)
	before := f.provider.count()
	inflight := make(chan error, 1)
	go func() {
		_, err := b.Converse(ctx, []Message{{Role: roleUser, Text: "wait here"}}, nil, "")
		inflight <- err
	}()
	require.Eventually(t, func() bool { return f.provider.count() == before+1 }, 5*time.Second, 5*time.Millisecond)

	_, err = b.Converse(ctx, []Message{{Role: roleUser, Text: "overrun"}}, nil, "")
	require.ErrorIs(t, err, ErrUsage)
	spent, err := f.rt.MonthSpend(ctx, f.scope.Group)
	require.NoError(t, err)
	require.GreaterOrEqual(t, spent, int64(90100), "the overrun is settled in full")

	select {
	case err := <-inflight:
		require.ErrorIs(t, err, ErrProbe, "the profile's other open call is cancelled")
	case <-time.After(10 * time.Second):
		t.Fatal("the in-flight call was not cancelled")
	}
	_, err = b.Converse(ctx, []Message{{Role: roleUser, Text: "again"}}, nil, "")
	require.ErrorIs(t, err, ErrProbe)
	for _, feature := range []string{FeatureEnrichRecord, FeatureEnrichDefault, FeatureEnrichIdentify} {
		_, err = f.lookup(t, feature, "")
		require.ErrorIs(t, err, ErrProbe, feature)
	}
	_, err = f.lookup(t, FeatureEnrichDocuments, "")
	require.NoError(t, err, "another profile keeps working")
	admin, err := f.rt.Administration(ctx, f.scope)
	require.NoError(t, err)
	statuses := map[string]string{}
	for _, e := range admin.Evidence {
		statuses[e.Feature+"/"+e.Profile] = e.Status
	}
	require.Equal(t, suspendedStatus, statuses["enrich/fast"])

	// Testing the profile again lifts the suspension.
	f.provider.respond = agent
	st, err := f.rt.Read(ctx, f.scope.Group)
	require.NoError(t, err)
	e, err := f.rt.Probe(ctx, f.scope, st.Version, FeatureEnrichDefault, "fast", true)
	require.NoError(t, err)
	require.Equal(t, supportedStatus, e.Status)
	_, err = f.lookup(t, FeatureEnrichRecord, "")
	require.NoError(t, err)
}

// E3 and H9: the time a test may take is known before the first call.
func TestProbeBudget(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(_ *Target, d *Settings) {
		for _, id := range []string{"third", "fourth", "fifth"} {
			p := d.Profiles[0]
			p.ID, p.Reasoning = id, "medium"
			d.Profiles = append(d.Profiles, p)
		}
	})
	ctx := t.Context()
	budget := func(feature string, ids ...string) (time.Duration, error) {
		return f.rt.ProbeBudget(ctx, f.scope, f.version, feature, ids)
	}
	d, err := budget(FeatureEnrichDefault, "fast")
	require.NoError(t, err)
	require.Equal(t, (2*120+10)*time.Second, d, "two turns on one key")
	d, err = budget(FeatureEnrichDefault, "fast", strongProfile)
	require.NoError(t, err)
	require.Equal(t, (2*2*120+10)*time.Second, d)
	d, err = budget(FeatureEnrichDefault, "fast", strongProfile, "third")
	require.NoError(t, err)
	require.Equal(t, 730*time.Second, d, "comparison above the old limit now fits")

	g := &f.rt.options.TestTargets[0]
	g.Timeout = 300
	st, err := f.rt.Read(ctx, f.scope.Group)
	require.NoError(t, err)
	st.Draft.Connections[0].Timeout = 300
	f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, st.Draft)
	require.NoError(t, err)
	d, err = budget(FeatureEnrichDefault, "fast")
	require.NoError(t, err)
	require.Equal(t, 610*time.Second, d, "full connection timeout now fits")

	// Five two-turn probes fit exactly at the new 1,500-second ceiling.
	ids := []string{"fast", strongProfile, "third", "fourth", "fifth"}
	st.Draft.Connections[0].Timeout = 149
	f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, st.Draft)
	require.NoError(t, err)
	d, err = budget(FeatureEnrichDefault, ids...)
	require.NoError(t, err)
	require.Equal(t, 1500*time.Second, d)

	st.Draft.Connections[0].Timeout = 150
	f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, st.Draft)
	require.NoError(t, err)
	_, err = budget(FeatureEnrichDefault, ids...)
	require.ErrorIs(t, err, ErrProbeBudget)
	require.ErrorContains(t, err, "1510 seconds")
	require.ErrorContains(t, err, "limit of 1500")
	require.ErrorContains(t, err, "compare fewer profiles at a time")

	// Scaled time: both turns of a slow provider finish inside the deadline that was computed.
	f.rt.unit = 5 * time.Millisecond
	st.Draft.Connections[0].Timeout = 120
	f.version, err = f.rt.SaveDraft(ctx, f.scope, f.version, st.Draft)
	require.NoError(t, err)
	f.provider.delay = 60 * f.rt.unit
	d, err = budget(FeatureEnrichDefault, "fast", strongProfile)
	require.NoError(t, err)
	require.Equal(t, 490*f.rt.unit, d)
	bounded, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	started := time.Now()
	result, err := f.rt.Compare(bounded, f.scope, f.version, FeatureEnrichDefault, []string{"fast", strongProfile}, true)
	require.NoError(t, err)
	require.Less(t, time.Since(started), d)
	for _, e := range result {
		require.Equal(t, supportedStatus, e.Status)
	}
}

func TestProbeBudget_SingleJointPhotoProfile(t *testing.T) {
	rt, scope, g := imageRuntime(t, providerGemini, &encoder{})
	g.Timeout = 300
	draft := testDraft()
	draft.Connections[0].Timeout = 213
	draft.Profiles[0] = imageProfile("google/gemini-embedding-2")
	draft.Assignments = map[string]Assignment{FeaturePhotos: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	ctx := t.Context()
	version, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	_, err = rt.ProbeBudget(ctx, scope, version, FeaturePhotos, []string{"p1"})
	require.ErrorIs(t, err, ErrProbeBudget)
	require.ErrorContains(t, err, "1501 seconds")
	require.ErrorContains(t, err, "connection timeout to 212 seconds")

	draft.Connections[0].Timeout = 212
	version, err = rt.SaveDraft(ctx, scope, version, draft)
	require.NoError(t, err)
	d, err := rt.ProbeBudget(ctx, scope, version, FeaturePhotos, []string{"p1"})
	require.NoError(t, err)
	require.Equal(t, 1494*time.Second, d)
}

func TestBinding_TestCalls(t *testing.T) {
	calls := func(feature string, p Profile) int {
		return Binding{route: route{feature: feature, profile: p}}.testCalls()
	}
	require.Equal(t, 2, calls(FeatureEnrichDefault, Profile{Vision: true}))
	require.Equal(t, 2, calls(FeatureEnrichValue, Profile{}))
	require.Equal(t, 2, calls(FeatureSearch, Profile{BatchSize: 8}))
	require.Equal(t, 3, calls(FeatureSearch, Profile{BatchSize: 1}))
	require.Equal(t, 1, calls(FeatureRerank, Profile{}))
	require.Equal(t, 1, calls(FeatureTags, Profile{}))
	require.Equal(t, 2, calls(FeatureTags, Profile{Vision: true}))
	require.Equal(t, 2, calls(FeaturePhotos, Profile{}))
	require.Equal(t, 4, calls(FeaturePhotos, Profile{CrossModal: true}))
	require.Equal(t, 7, calls(FeaturePhotos, Profile{CrossModal: true, Joint: true}))
	require.Equal(t, 1, calls(FeatureRegions, Profile{}))
	require.Equal(t, 1, calls(FeatureInvoice, Profile{}))
}

func TestSeal_RoundTripAndAADMismatch(t *testing.T) {
	rt := NewRuntime(NewStore((*sql.DB)(nil), Options{sealKey: bytes.Repeat([]byte{7}, 32)}), nil)
	sealed, err := rt.Seal([]byte("g1/exa"), []byte("key"))
	require.NoError(t, err)
	require.NotContains(t, string(sealed), "key")
	again, err := rt.Seal([]byte("g1/exa"), []byte("key"))
	require.NoError(t, err)
	require.NotEqual(t, sealed, again, "each seal uses a fresh nonce")
	plain, err := rt.Unseal([]byte("g1/exa"), sealed)
	require.NoError(t, err)
	require.Equal(t, "key", string(plain))
	_, err = rt.Unseal([]byte("g2/exa"), sealed)
	require.Error(t, err)
	sealed[len(sealed)-1] ^= 1
	_, err = rt.Unseal([]byte("g1/exa"), sealed)
	require.ErrorIs(t, err, ErrKey)

	keyless := NewRuntime(NewStore((*sql.DB)(nil), Options{}), nil)
	_, err = keyless.Seal([]byte("g1/exa"), []byte("key"))
	require.ErrorIs(t, err, ErrKey)
	_, err = keyless.Unseal([]byte("g1/exa"), again)
	require.ErrorIs(t, err, ErrKey)
	other := NewRuntime(NewStore((*sql.DB)(nil), Options{sealKey: bytes.Repeat([]byte{8}, 32)}), nil)
	_, err = other.Unseal([]byte("g1/exa"), again)
	require.ErrorIs(t, err, ErrKey)
}

func TestProtect_WithAndWithoutKey(t *testing.T) {
	aad := []byte("g1/exa")
	var none *Runtime
	keyless := NewRuntime(NewStore((*sql.DB)(nil), Options{}), nil)
	keyed := NewRuntime(NewStore((*sql.DB)(nil), Options{sealKey: bytes.Repeat([]byte{7}, 32)}), nil)
	for _, rt := range []*Runtime{none, keyless} {
		stored, err := rt.Protect(aad, []byte("key"))
		require.NoError(t, err)
		for _, reader := range []*Runtime{none, keyless, keyed} {
			plain, err := reader.Reveal(aad, stored)
			require.NoError(t, err, "a value saved before a key was set stays readable")
			require.Equal(t, "key", string(plain))
		}
	}
	sealed, err := keyed.Protect(aad, []byte("key"))
	require.NoError(t, err)
	require.NotContains(t, string(sealed), "key")
	plain, err := keyed.Reveal(aad, sealed)
	require.NoError(t, err)
	require.Equal(t, "key", string(plain))
	_, err = keyed.Reveal([]byte("g2/exa"), sealed)
	require.ErrorIs(t, err, ErrKey)
	_, err = keyless.Reveal(aad, sealed)
	require.ErrorIs(t, err, ErrKey)
	_, err = none.Reveal(aad, sealed)
	require.ErrorIs(t, err, ErrKey)
}

func TestSeal_InstanceKey(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.SealKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	sealed, err := Open(nil, cfg, nil, nil).Seal([]byte("owner"), []byte("source"))
	require.NoError(t, err)
	plain, err := Open(nil, cfg, nil, nil).Unseal([]byte("owner"), sealed)
	require.NoError(t, err)
	require.Equal(t, []byte("source"), plain)
	cfg.AI.SealKey = "invalid"
	_, err = Open(nil, cfg, nil, nil).Seal(nil, plain)
	require.ErrorIs(t, err, ErrKey)
}

// A comparison budgets each profile at its own connection timeout. Three
// ordinary search probes fit within the computed budget.
func TestProbeBudget_MixedConnections(t *testing.T) {
	// A scaled second long enough that a slow runner under the race detector
	// still answers inside a connection's timeout.
	const unit = 100 * time.Millisecond
	server := &scripted{delay: unit, replies: []string{`{"data":[{"index":0,"embedding":[0,1]}]}`}}
	rt := mockRuntime(t, config.DriverSqlite3, server.handler, server.handler)
	rt.unit = unit
	for i := range rt.options.TestTargets {
		rt.options.TestTargets[i].Source = sourceKeyless
	}
	scope := addScope(t, rt.db)
	draft := testDraft()
	second := draft.Connections[0]
	second.ID, second.Provider, second.Timeout = "two", "text1", 20
	draft.Connections = append(draft.Connections, second)
	ids := []string{"p1", "p2", "p3"}
	draft.Profiles[0].BatchSize = 1
	for _, id := range ids[1:] {
		p := draft.Profiles[0]
		p.ID, p.Connection = id, second.ID
		draft.Profiles = append(draft.Profiles, p)
	}
	ctx := t.Context()
	version, err := rt.SaveDraft(ctx, scope, 0, draft)
	require.NoError(t, err)
	budget, err := rt.ProbeBudget(ctx, scope, version, FeatureSearch, ids)
	require.NoError(t, err)
	require.Equal(t, (10+3*(25+20+20))*unit, budget)
	bounded, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result, err := rt.Compare(bounded, scope, version, FeatureSearch, ids, true)
	require.NoError(t, err)
	require.Len(t, result, 3)
	for _, e := range result {
		require.Equal(t, supportedStatus, e.Status)
	}
	require.Equal(t, 9, server.count())
}
