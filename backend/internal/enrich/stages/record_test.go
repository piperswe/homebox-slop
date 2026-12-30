package stages

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func recordInputsForTest(t *testing.T, item repo.EntityOut) (enrich.Definition, *enrich.RunContext, enrich.Inputs) {
	t.Helper()
	d, ok := enrich.Lookup(spec.StageRecord)
	require.True(t, ok)
	m := &script{t: t}
	in, err := enrich.Project(item, enrich.Projection{Stage: d.Stage, Model: m})
	require.NoError(t, err)
	rc := &enrich.RunContext{Model: m, Item: in, Identity: &spec.Identity{Level: "family", Model: "Pine"}}
	in, err = d.Inputs(t.Context(), rc)
	require.NoError(t, err)
	return d, rc, in
}

func TestRecord_OwnsExistingCustomFieldsOnly(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	item := repo.EntityOut{Fields: []repo.EntityFieldData{{ID: a, Name: "Finish", Type: "text"}, {ID: b, Name: "Finish", Type: "text"}}}
	d, _, in := recordInputsForTest(t, item)
	require.ElementsMatch(t, []string{"name", "aiDescription", "tags", "custom:*"}, d.Owns)
	require.Nil(t, d.FamilyRule)
	require.True(t, projectedCustom(in, enrich.Change{Field: "custom:Finish", Ref: b}))
	require.False(t, projectedCustom(in, enrich.Change{Field: "custom:Finish", Ref: uuid.New()}))
	require.False(t, projectedCustom(in, enrich.Change{Field: "custom:Unknown", Ref: a}))
}

func TestRecord_InputsMoveAIResearchedFirst(t *testing.T) {
	const desc = "Owner notes\n## AI Researched\nData sheet\n## Care\nKeep dry"
	item := repo.EntityOut{EntitySummary: repo.EntitySummary{Description: desc}, AIDescription: "Prior summary"}
	_, rc, in := recordInputsForTest(t, item)
	require.Contains(t, in.Extra, rc.Item.Text)
	require.JSONEq(t, string(encode(desc)), string(in.Values["description"]))
	require.Contains(t, in.Extra, "Prior summary")
	require.Contains(t, in.Extra, "Pine")
	require.Contains(t, in.Extra, "family")
	require.Contains(t, in.Extra, "Keep dry")
}

func TestRecord_TagTreeCarriesIDs(t *testing.T) {
	id, parent := uuid.New(), uuid.New()
	_, _, in := recordInputsForTest(t, repo.EntityOut{EntitySummary: repo.EntitySummary{Tags: []repo.TagSummary{{ID: id, Name: "Lighting"}}}})
	require.Contains(t, in.Extra, id.String())
	addTagTree(&in, []map[string]any{{"id": id, "name": "Lighting", "parentId": parent}})
	require.Contains(t, in.Extra, id.String())
	require.Contains(t, in.Extra, parent.String())
}

func TestRecord_NoSerialOrLocationInInputs(t *testing.T) {
	_, _, in := recordInputsForTest(t, repo.EntityOut{Location: &repo.EntitySummary{Name: "Private attic"}, SerialNumber: "HIDDEN111", Notes: "Personal", AIDescription: "HIDDEN111"})
	for _, s := range []string{"HIDDEN111", "Private attic", "Personal"} {
		require.NotContains(t, in.Text+in.Extra, s)
	}
}

func TestRecord_ClearingAIDescriptionDoesNotReopen(t *testing.T) {
	_, rc, in := recordInputsForTest(t, repo.EntityOut{AIDescription: "Old facts"})
	_, _, cleared := recordInputsForTest(t, repo.EntityOut{})
	require.Equal(t, enrich.Fingerprint(spec.StageRecord, in, rc.Identity, ""), enrich.Fingerprint(spec.StageRecord, cleared, rc.Identity, ""))
}

func TestRecord_FamilyAndHeldItemProposals(t *testing.T) {
	item := repo.EntityOut{EntitySummary: repo.EntitySummary{Name: "Lamp", Description: "Pine lamp"}}
	d, rc, in := recordInputsForTest(t, item)
	m := &script{t: t, calls: []ai.ToolCall{submit(`{"state":"verified","reason":"supported","changes":[
 {"field":"name","value":"Pine Lamp","basis":"inferred","source":{"kind":"held_item","field":"name"}},
 {"field":"aiDescription","value":"Pine lamp","basis":"observed","source":{"kind":"held_item","field":"description"}},
 {"field":"tags","value":["` + uuid.NewString() + `"],"basis":"inferred","source":{"kind":"held_item","field":"description"}}],
 "asks":[{"kind":"new_tag","subject":"Desk","evidence":[{"kind":"held_item","field":"description"}]}]}`)}}
	r, _, _, err := enrich.RunStage(t.Context(), m, d, rc, in)
	require.NoError(t, err)
	require.Len(t, r.Changes, 3)
	require.Len(t, r.Asks, 1)
	require.Equal(t, "name", r.Changes[0].Source.Field)
	var summary string
	require.NoError(t, json.Unmarshal(r.Changes[1].Value, &summary))
	require.Contains(t, summary, "Family level")
}
