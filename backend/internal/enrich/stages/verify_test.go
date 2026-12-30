package stages

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestBuildOutcome_ListsEveryStage(t *testing.T) {
	d, ok := enrich.Lookup(spec.StageVerify)
	require.True(t, ok)
	require.Empty(t, d.Feature)
	require.NotNil(t, d.Run)
	stages := []spec.StageResult{
		{Stage: spec.StageIdentify, State: spec.StateWaiting, Decision: spec.Decision{Asked: []spec.DecisionChange{{}}}},
		{Stage: spec.StageRecord, State: spec.StateBlocked, Reason: "waiting:identify"},
		{Stage: spec.StageDrivers, State: spec.StateNotApplicable, Reason: "stage_off"},
		{Stage: spec.StageVerify, State: spec.StateVerified},
	}
	o := spec.BuildOutcome(stages)
	require.Len(t, o.Stages, 10)
	require.Equal(t, 1, o.Questions)
	for i, s := range o.Stages {
		require.Equal(t, spec.Stages()[i], s.Stage)
		require.NotEmpty(t, s.State)
		if s.State != spec.StateVerified {
			require.NotEmpty(t, s.Reason)
		}
	}
	states := map[spec.Stage]spec.State{}
	for _, s := range o.Stages {
		states[s.Stage] = s.State
	}
	require.True(t, spec.Settled(states))
}

func historyChange(value string) repo.ItemChange {
	return repo.ItemChange{ID: uuid.New(), Kind: repo.HistoryFieldKind, Field: "manufacturer", New: encode(value), Actor: repo.Actor{Kind: repo.ActorEnrichment}}
}

func TestVerify_ReadBackMismatchEndsRetry(t *testing.T) {
	h := historyChange("Fictum")
	r, err := readBack(repo.EntityOut{Manufacturer: "Another"}, []repo.ItemChange{h}, func(string, uuid.UUID) (repo.ItemChange, bool, error) { return h, true, nil }, 0)
	require.NoError(t, err)
	require.Equal(t, spec.StateRetry, r.State)
	require.Contains(t, r.Reason, "manufacturer")
	require.NotContains(t, r.Reason, "Fictum")
}

func TestVerify_UserEditSinceIsNotAMismatch(t *testing.T) {
	h := historyChange("Fictum")
	later := historyChange("Personal")
	later.Actor.Kind = repo.ActorUser
	r, err := readBack(repo.EntityOut{Manufacturer: "Personal"}, []repo.ItemChange{h}, func(string, uuid.UUID) (repo.ItemChange, bool, error) { return later, true, nil }, 1)
	require.NoError(t, err)
	require.Equal(t, spec.StateVerified, r.State)
	require.Equal(t, "1", r.Notes["openQuestions"])
	later.Actor.Kind = repo.ActorSystem
	r, err = readBack(repo.EntityOut{Manufacturer: "Personal"}, []repo.ItemChange{h}, func(string, uuid.UUID) (repo.ItemChange, bool, error) { return later, true, nil }, 0)
	require.NoError(t, err)
	require.Equal(t, spec.StateRetry, r.State)
}

func TestVerify_NewestPerFieldAndReference(t *testing.T) {
	const finishName = "Finish"
	a, b := uuid.New(), uuid.New()
	item := repo.EntityOut{Manufacturer: "New", Fields: []repo.EntityFieldData{{ID: a, Name: finishName, Type: "text", TextValue: "Oak"}, {ID: b, Name: finishName, Type: "text", TextValue: "Pine"}}}
	row := func(id uuid.UUID, v string) repo.ItemChange {
		return repo.ItemChange{ID: uuid.New(), Kind: repo.HistoryCustomField, Field: finishName, RefID: &id, New: encode(map[string]string{"value": v}), Actor: repo.Actor{Kind: repo.ActorEnrichment}}
	}
	rows := []repo.ItemChange{historyChange("Old"), historyChange("New"), row(a, "Wrong"), row(b, "Pine")}
	newest := func(field string, id uuid.UUID) (repo.ItemChange, bool, error) {
		require.Equal(t, "custom:"+finishName, field)
		require.Equal(t, a, id)
		return rows[2], true, nil
	}
	r, err := readBack(item, rows, newest, 0)
	require.NoError(t, err)
	require.Equal(t, spec.StateRetry, r.State)
	rows[2] = row(a, "Oak")
	r, err = readBack(item, rows, newest, 0)
	require.NoError(t, err)
	require.Equal(t, spec.StateVerified, r.State)
}

func TestVerify_SimulatedQuestionsNeedNoWrites(t *testing.T) {
	var result enrich.Result
	d := spec.Decision{Simulated: true, Asked: []spec.DecisionChange{{}, {}}}
	run := repo.EnrichRun{Stages: []repo.EnrichStageRow{{Stage: "record", State: "waiting", Decision: encode(d)}}}
	require.NoError(t, simulatedVerdict(run, &result))
	require.Equal(t, spec.StateVerified, result.State)
	require.Equal(t, "2", result.Notes["openQuestions"])
}

func TestAttachmentIntact_AllowsARecategorizationByAPerson(t *testing.T) {
	const guide, sum = "manual", "abc"
	published := spec.FileOutcome{Category: guide, SHA256: sum}
	require.True(t, attachmentIntact(repo.EnrichAttachment{Category: guide, SHA256: sum, Revision: 1}, published))
	require.True(t, attachmentIntact(repo.EnrichAttachment{Category: "warranty", SHA256: sum, Revision: 2}, published))
	require.False(t, attachmentIntact(repo.EnrichAttachment{Category: "warranty", SHA256: sum, Revision: 1}, published))
	require.False(t, attachmentIntact(repo.EnrichAttachment{Category: guide, SHA256: "other", Revision: 2}, published))
	require.False(t, attachmentIntact(repo.EnrichAttachment{Category: guide, Revision: 1}, published))

	link := spec.FileOutcome{Category: guide, Link: true, URL: "https://example.test/m.pdf"}
	require.True(t, attachmentIntact(repo.EnrichAttachment{Category: "driver", Link: true, Path: link.URL, Revision: 3}, link))
	require.False(t, attachmentIntact(repo.EnrichAttachment{Category: guide, Link: true, Path: "https://example.test/other", Revision: 1}, link))
	require.False(t, attachmentIntact(repo.EnrichAttachment{Category: guide, SHA256: sum, Revision: 1}, link))
}
