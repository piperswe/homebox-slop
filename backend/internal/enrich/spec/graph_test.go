package spec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNext_IdentifyFirst(t *testing.T) {
	run, _ := Next(nil, nil, nil, nil)
	require.Equal(t, []Stage{StageIdentify}, run)
}
func TestNext_BranchesRunTogetherAfterIdentify(t *testing.T) {
	run, _ := Next(map[Stage]State{StageIdentify: StateVerified}, &Identity{Level: "exact", Brand: "Acme", Model: "X"}, nil, nil)
	require.Subset(t, run, []Stage{StageRecord, StageDocuments, StageDrivers, StagePurchase, StageValue})
}
func TestNext_WarrantyWaitsForPurchase(t *testing.T) {
	s := map[Stage]State{StageIdentify: StateVerified}
	run, _ := Next(s, &Identity{}, nil, nil)
	require.NotContains(t, run, StageWarranty)
	s[StagePurchase] = StateVerified
	run, _ = Next(s, &Identity{}, nil, nil)
	require.Contains(t, run, StageWarranty)
}
func TestNext_VerifyLast(t *testing.T) {
	s := map[Stage]State{StageIdentify: StateWaiting}
	run, b := Next(s, nil, nil, nil)
	require.Empty(t, run)
	require.Equal(t, "waiting:identify", b[StageRecord])
	for k := range b {
		s[k] = StateBlocked
	}
	run, _ = Next(s, nil, nil, nil)
	require.Equal(t, []Stage{StageVerify}, run)
	require.False(t, Settled(s))
	s[StageVerify] = StateVerified
	require.True(t, Settled(s))
}
func TestNext_NoIdentityBlocksDependents(t *testing.T) {
	_, b := Next(map[Stage]State{StageIdentify: StateVerified}, nil, nil, nil)
	require.Len(t, b, 8)
}
func TestNext_FamilyLevel(t *testing.T) {
	id := &Identity{Level: "family", Brand: "Acme", Model: "X", SettlingMarking: "plate"}
	s := map[Stage]State{StageIdentify: StateVerified}
	run, b := Next(s, id, nil, nil)
	require.Contains(t, run, StageRecord)
	require.Equal(t, "Variant not established: plate", b[StageDrivers])
	id.FamilySharesDrivers = true
	run, _ = Next(s, id, nil, nil)
	require.Contains(t, run, StageDrivers)
}
func TestNext_DisabledAndOnly(t *testing.T) {
	run, b := Next(map[Stage]State{StageIdentify: StateVerified}, &Identity{}, []Stage{StagePurchase}, []Stage{StageWarranty})
	require.Equal(t, []Stage{StageWarranty}, run)
	require.Equal(t, "stage_off", b[StagePurchase])
}
func TestBuildOutcome_ListsEveryStage(t *testing.T) {
	o := BuildOutcome([]StageResult{{Stage: StageIdentify, State: StateWaiting, Decision: Decision{Asked: []DecisionChange{{}}}}})
	require.Len(t, o.Stages, 10)
	require.Equal(t, 1, o.Questions)
	for _, s := range o.Stages {
		require.NotEmpty(t, s.Reason)
	}
}

func TestNext_FileIdentityGate(t *testing.T) {
	for _, id := range []Identity{{Brand: "Acme", Model: "X"}, {Level: "exact", Brand: "Acme", Model: " "}, {Level: "family", FamilySharesDrivers: true, Model: "X"}} {
		run, b := Next(map[Stage]State{StageIdentify: StateUnresolved}, &id, nil, nil)
		for _, stage := range []Stage{StageDocuments, StageDrivers} {
			require.NotContains(t, run, stage)
			if id.Level == "family" && stage == StageDocuments {
				require.Equal(t, "Variant not established: ", b[stage])
				continue
			}
			require.Equal(t, "The brand and model are needed", b[stage])
		}
	}
}

func TestBuildOutcome_CountsAddedFilesAndLinks(t *testing.T) {
	o := BuildOutcome([]StageResult{{Stage: StageDocuments, Decision: Decision{Files: []FileOutcome{{}, {Link: true}, {Skipped: "duplicate"}, {Link: true, Skipped: "duplicate"}}}}})
	require.Equal(t, 1, o.Files)
	require.Equal(t, 1, o.Links)
}
