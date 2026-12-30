package ai

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	classPurchaseDate   = "purchaseDate"
	classPurchaseSeller = "purchaseSeller"
	maker               = "manufacturer"
	modelClass          = "modelNumber"
	otherProfile        = "other"
	classDocuments      = "documents"
	classPaths          = "paths"
	classSerials        = "serials"
	classSummary        = keyDescription
	agentModel          = "Example/Agent"
	strongProfile       = "strong"
	toolsSignal         = "tools"
)

// The single requirement table for enrichment (plan amendment F5).
var enrichRows = map[string][]string{
	FeatureEnrichIdentify:  {"name", "entityType", classSummary, maker, modelClass, "notes", "customFields", classSerials, FeaturePhotos},
	FeatureEnrichRecord:    {"name", "entityType", classSummary, maker, modelClass, "customFields", "tags"},
	FeatureEnrichDocuments: {"name", maker, modelClass},
	FeatureEnrichDrivers:   {"name", maker, modelClass},
	FeatureEnrichPurchase:  {"name", maker, modelClass, "receipts", classPurchaseDate, classPurchaseSeller, "purchasePrice"},
	FeatureEnrichWarranty:  {"name", maker, modelClass},
	FeatureEnrichValue:     {"name", maker, modelClass, "condition", "quantity", "relatedItems"},
	FeatureEnrichCable:     {"name", maker, modelClass, "customFields"},
	FeatureEnrichGarage:    {"name", maker, modelClass},
}

func TestRequirements_EnrichFeatures(t *testing.T) {
	require.Equal(t, []string{FeatureEnrichIdentify, FeatureEnrichRecord, FeatureEnrichDocuments, FeatureEnrichDrivers,
		FeatureEnrichPurchase, FeatureEnrichWarranty, FeatureEnrichValue, FeatureEnrichCable, FeatureEnrichGarage}, EnrichFeatures())
	require.Equal(t, append(EnrichFeatures(), FeatureEnrichDefault), EnrichAssignable())
	var union []string
	for _, f := range EnrichFeatures() {
		r, ok := requirement(f)
		require.True(t, ok, f)
		assert.ElementsMatch(t, []string{opChat, opResponses}, r.Operations, f)
		assert.Equal(t, []string{toolsSignal}, r.Required, f)
		assert.ElementsMatch(t, enrichRows[f], r.Data, f)
		if f != FeatureEnrichPurchase {
			assert.NotContains(t, r.Data, "receipts", "only purchase reads receipts")
		}
		if f == FeatureEnrichIdentify {
			assert.Equal(t, []string{signalVision}, r.Optional)
		} else {
			assert.Empty(t, r.Optional, f)
		}
		assert.NotContains(t, r.Data, "purchase", "the purchase class was split")
		for _, class := range r.Data {
			if !slices.Contains(union, class) {
				union = append(union, class)
			}
		}
	}
	r, ok := requirement(FeatureEnrichDefault)
	require.True(t, ok)
	assert.ElementsMatch(t, []string{opChat, opResponses}, r.Operations)
	assert.Equal(t, []string{toolsSignal}, r.Required)
	assert.Equal(t, []string{signalVision}, r.Optional)
	assert.ElementsMatch(t, union, r.Data)
	for _, f := range []string{"receipts", "receipts.index"} {
		_, ok := requirement(f)
		assert.True(t, ok, f)
		assert.NotContains(t, EnrichAssignable(), f)
	}
}

func TestRequirements_WebStagesNeverGetSerials(t *testing.T) {
	for _, f := range []string{FeatureEnrichRecord, FeatureEnrichDocuments, FeatureEnrichDrivers, FeatureEnrichWarranty, FeatureEnrichValue, FeatureEnrichCable, FeatureEnrichGarage} {
		r, _ := requirement(f)
		assert.NotContains(t, r.Data, classSerials, f)
		assert.NotContains(t, r.Data, "receipts", f)
		assert.NotContains(t, r.Data, FeaturePhotos, f)
		assert.NotContains(t, r.Data, "purchasePrice", f)
	}
}

// Dotted feature IDs cannot be vue-i18n keys when one is a prefix of another.
func TestRequirements_LocaleKeys(t *testing.T) {
	raw, err := os.ReadFile("../../../frontend/locales/en.json")
	require.NoError(t, err)
	var locale struct {
		AI struct {
			Features map[string]string `json:"features"`
			Fields   map[string]string `json:"fields"`
		} `json:"ai"`
	}
	require.NoError(t, json.Unmarshal(raw, &locale))
	for _, r := range Requirements() {
		assert.NotEmpty(t, locale.AI.Features[strings.ReplaceAll(r.Feature, ".", "_")], "ai.features for %s", r.Feature)
		for _, class := range r.Data {
			assert.NotEmpty(t, locale.AI.Fields[class], "ai.fields.%s", class)
		}
	}
}

func enrichTarget() Target {
	g := testTarget()
	g.Timeout = 120
	g.Features = append(EnrichAssignable(), FeatureInvoice)
	r, _ := requirement(FeatureEnrichDefault)
	g.Data = append(slices.Clone(r.Data), classDocuments)
	return g
}

func enrichDraft() Settings {
	return Settings{
		Connections: []Connection{{ID: "one", Name: "Test", Provider: "text", Enabled: true, Timeout: 120, Attempts: 1, Concurrency: 1}},
		Profiles: []Profile{
			{ID: "fast", Name: "Fast", Connection: "one", Model: agentModel, Operation: opChat, OutputLimit: 4096, OutputMode: schemaMode, Reasoning: "low"},
			{ID: strongProfile, Name: "Strong", Connection: "one", Model: agentModel, Operation: opChat, OutputLimit: 4096, OutputMode: schemaMode, Reasoning: "high"},
			{ID: otherProfile, Name: "Other", Connection: "one", Model: "Example/Other", Operation: opResponses, OutputLimit: 4096, OutputMode: schemaMode},
		},
		Assignments: map[string]Assignment{FeatureEnrichDefault: {Mode: ModeAssigned, Profile: "fast", Data: []string{"name", maker, modelClass}}},
	}
}

func TestEnrichAssignment_Rules(t *testing.T) {
	p := Options{TestTargets: []Target{enrichTarget()}}
	gid := uuid.New()
	check := func(feature string, a Assignment) error {
		d := enrichDraft()
		d.Assignments = map[string]Assignment{feature: a}
		return p.validateProfiles(gid, d)
	}
	data := []string{"name"}
	// One model may appear twice with a different reasoning effort, as the escalation profile.
	for _, f := range EnrichAssignable() {
		require.NoError(t, check(f, Assignment{Mode: ModeAssigned, Profile: "fast", Alternatives: []string{strongProfile}, Data: data}), f)
		require.ErrorIs(t, check(f, Assignment{Mode: ModeAssigned, Profile: "fast", Alternatives: []string{strongProfile, otherProfile}, Data: data}), ErrInvalid, f)
		require.ErrorIs(t, check(f, Assignment{Mode: ModeAssigned, Profile: "fast", Alternatives: []string{"fast"}, Data: data}), ErrInvalid, f)
		require.ErrorIs(t, check(f, Assignment{Mode: ModeAssigned, Profile: "fast", Data: []string{classDocuments}}), ErrPolicy, f)
	}
	require.NoError(t, check(FeatureEnrichWarranty, Assignment{Mode: ModeAssigned, Profile: "fast", Data: []string{"name", classPurchaseDate, classPurchaseSeller}}))
	require.ErrorIs(t, check(FeatureEnrichWarranty, Assignment{Mode: ModeAssigned, Profile: "fast", Data: []string{"name", classPurchaseDate, "purchasePrice"}}), ErrPolicy)
	// Garage still selects by model ID.
	require.ErrorIs(t, check(FeatureInvoice, Assignment{Mode: ModeAssigned, Profile: "fast", Alternatives: []string{strongProfile}, Data: []string{classDocuments, FeaturePhotos}}), ErrInvalid)
	require.NoError(t, check(FeatureInvoice, Assignment{Mode: ModeAssigned, Profile: "fast", Alternatives: []string{otherProfile}, Data: []string{classDocuments, FeaturePhotos}}))
	for _, f := range EnrichFeatures() {
		require.NoError(t, check(f, Assignment{Mode: ModeDefault}), f)
		require.ErrorIs(t, check(f, Assignment{Mode: ModeDefault, Profile: "fast"}), ErrInvalid, f)
		require.ErrorIs(t, check(f, Assignment{Mode: ModeDefault, Data: data}), ErrInvalid, f)
	}
	for _, f := range []string{FeatureEnrichDefault, FeatureInvoice, FeatureTags, FeatureSearch, FeatureReceipts, FeatureReceiptsIndex} {
		require.ErrorIs(t, check(f, Assignment{Mode: ModeDefault}), ErrInvalid, f)
	}
}

func TestEnrichProfile_VisionFlag(t *testing.T) {
	g := enrichTarget()
	for _, op := range []string{opChat, opResponses} {
		p := Profile{ID: "p", Name: "P", Connection: "one", Model: "m", Operation: op, OutputLimit: 100, OutputMode: schemaMode, Vision: true}
		require.NoError(t, validateOptions(p, g), op)
	}
	// Other transports keep rejecting options that mean nothing to them.
	p := Profile{ID: "p", Name: "P", Connection: "one", Model: "m", Operation: opEmbed, Dimensions: 2, BatchSize: 1, Vision: true}
	require.ErrorIs(t, validateOptions(p, g), ErrInvalid)
}

func TestEnrichValidData(t *testing.T) {
	text := Profile{Operation: opChat}
	vision := Profile{Operation: opChat, Vision: true}
	for _, tc := range []struct {
		feature string
		profile Profile
		data    []string
		want    bool
	}{
		{FeatureEnrichRecord, text, []string{"name", "tags"}, true},
		{FeatureEnrichRecord, text, []string{"tags"}, false},
		{FeatureEnrichRecord, text, []string{"name", classSerials}, false},
		{FeatureEnrichRecord, vision, []string{"name"}, true},
		{FeatureEnrichIdentify, text, []string{"name", FeaturePhotos}, false},
		{FeatureEnrichIdentify, vision, []string{"name", FeaturePhotos}, true},
		{FeatureEnrichIdentify, vision, []string{"name", classSerials}, true},
		{FeatureEnrichDefault, text, []string{"name", "receipts", "condition"}, true},
		{FeatureEnrichDefault, text, []string{"name", FeaturePhotos}, false},
		{FeatureEnrichDefault, vision, []string{"name", FeaturePhotos}, true},
		{FeatureEnrichDefault, vision, []string{FeaturePhotos}, false},
	} {
		b := Binding{route: route{feature: tc.feature, profile: tc.profile}, data: tc.data}
		assert.Equal(t, tc.want, b.validData(), "%s %v vision=%v", tc.feature, tc.data, tc.profile.Vision)
	}
	// Existing features keep their own rules.
	assert.True(t, Binding{route: route{feature: FeatureOdometer}, data: []string{FeaturePhotos}}.validData())
	assert.True(t, Binding{route: route{feature: FeatureInvoice}, data: []string{classDocuments, FeaturePhotos}}.validData())
	assert.False(t, Binding{route: route{feature: FeatureTags}, data: []string{"name", classPaths, FeaturePhotos}}.validData())
}

func TestEnrichDefault_SaveDraftNormalises(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			rt := mockRuntime(t, driver)
			rt.options.TestTargets = []Target{enrichTarget()}
			scope := addScope(t, rt.db)
			ctx := t.Context()
			d := enrichDraft()
			d.Assignments[FeatureEnrichValue] = Assignment{Mode: ModeDisabled}
			d.Assignments[FeatureEnrichRecord] = Assignment{Mode: ModeAssigned, Profile: otherProfile, Data: []string{"name", "tags"}}
			_, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			for _, f := range EnrichFeatures() {
				switch f {
				case FeatureEnrichValue:
					require.Equal(t, ModeDisabled, st.Draft.Assignments[f].Mode)
				case FeatureEnrichRecord:
					require.Equal(t, otherProfile, st.Draft.Assignments[f].Profile)
				default:
					require.Equal(t, Assignment{Mode: ModeDefault, Data: []string{}}, st.Draft.Assignments[f], f)
				}
			}
			require.Equal(t, ModeAssigned, st.Draft.Assignments[FeatureEnrichDefault].Mode)
			// A collection that never touched enrichment is normalised the same way and stays unassigned.
			other := addScope(t, rt.db)
			rt.options.TestTargets = append(rt.options.TestTargets, testTarget())
			rt.options.TestTargets[1].ID = "plain"
			plain := testDraft()
			plain.Connections[0].Provider = "plain"
			_, err = rt.SaveDraft(ctx, other, 0, plain)
			require.NoError(t, err)
			st, err = rt.Read(ctx, other.Group)
			require.NoError(t, err)
			require.Equal(t, ModeDefault, st.Draft.Assignments[FeatureEnrichIdentify].Mode)
			_, exists := st.Draft.Assignments[FeatureEnrichDefault]
			require.False(t, exists)
		})
	}
}

func TestPolicy_TimeoutBounds(t *testing.T) {
	g := template(protocolOpenAI)
	require.Equal(t, 300, g.Timeout)
	c := testDraft().Connections[0]
	c.Timeout = 300
	require.NoError(t, validateConnection(c, g))
	c.Timeout = 301
	require.ErrorIs(t, validateConnection(c, g), ErrPolicy)
	for _, list := range [][]Descriptor{ProviderDescriptors().Providers, ProviderDescriptors().Protocols} {
		for _, d := range list {
			for _, f := range d.Fields {
				if f.Key == "timeout" {
					require.Equal(t, 300, f.Max, d.ID)
					require.Equal(t, "25", f.Default, d.ID)
				}
			}
		}
	}
}
