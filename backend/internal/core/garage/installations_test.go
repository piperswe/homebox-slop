package garage

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const installationToday = "2026-12-26"

func mountPoint(day, clock string, order int) UsagePoint {
	return UsagePoint{Date: "2026-12-" + day, Time: clock, Order: order}
}

func TestInstallationBatchReplaceTransferAndUndo(t *testing.T) {
	car, otherCar := uuid.New(), uuid.New()
	factory, spare := uuid.New(), uuid.New()
	position, otherPosition := uuid.New(), uuid.New()
	factoryFit, replacementFit, transferredFit := uuid.New(), uuid.New(), uuid.New()
	installed := []Installation{{ID: factoryFit, PartID: factory, HostID: car, PositionID: position,
		Start: mountPoint("01", "", 1), Observed: true, Revision: 1}}
	replacement := []InstallationAction{
		{Kind: FitPart, NewID: replacementFit, PartID: spare, HostID: car, PositionID: position, At: mountPoint("05", "10:00", 1)},
		{Kind: RemovePart, InstallationID: factoryFit, PartID: factory, ExpectedRevision: 1, At: mountPoint("05", "10:00", 1)},
	}
	_, err := PlanInstallationBatch(installed, replacement[:1], installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)
	changes, err := PlanInstallationBatch(installed, replacement, installationToday)
	require.NoError(t, err)
	require.True(t, changes[1].After.Observed)
	require.Nil(t, installed[0].End)
	installed = []Installation{changes[1].After, changes[0].After}
	fit := InstallationAction{Kind: TransferPart, NewID: transferredFit, InstallationID: replacementFit, PartID: spare,
		HostID: otherCar, PositionID: otherPosition, ExpectedRevision: 1, At: mountPoint("10", "14:00", 1)}
	transfer, err := PlanInstallationBatch(installed, []InstallationAction{fit}, installationToday)
	require.NoError(t, err)
	require.Equal(t, transfer[0].After.End, &transfer[1].After.Start)
	installed = []Installation{installed[0], transfer[0].After, transfer[1].After}
	_, err = PlanInstallationBatch(installed, []InstallationAction{fit}, installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)
	undo, err := PlanInstallationUndo(installed, transfer, installationToday)
	require.NoError(t, err)
	require.Nil(t, undo[0].After.End)
	require.True(t, undo[1].After.Voided)
	_, err = PlanInstallationUndo([]Installation{installed[0], undo[0].After, undo[1].After}, transfer, installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)

	blockAt := mountPoint("11", "", 1)
	blocked := append(slices.Clone(installed), Installation{ID: uuid.New(), PartID: factory, HostID: car, PositionID: position, Start: blockAt, Revision: 1})
	require.NoError(t, ValidateInstallations(blocked, installationToday))
	_, err = PlanInstallationUndo(blocked, transfer, installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)
}

func TestInstallationTemporalCyclesAndLocalClock(t *testing.T) {
	hub, wheel, bike := uuid.New(), uuid.New(), uuid.New()
	installed := []Installation{
		{ID: uuid.New(), PartID: hub, HostID: wheel, Start: mountPoint("05", "", 1), Revision: 1},
		{ID: uuid.New(), PartID: wheel, HostID: bike, Start: mountPoint("06", "", 1), Revision: 1},
	}
	require.NoError(t, ValidateInstallations(installed, installationToday))
	oldEnd := mountPoint("04", "", 1)
	oldFit := InstallationAction{Kind: FitPart, NewID: uuid.New(), PartID: bike, HostID: hub,
		At: mountPoint("03", "", 1), End: &oldEnd}
	_, err := PlanInstallationBatch(installed, []InstallationAction{oldFit}, installationToday)
	require.NoError(t, err)
	overlap := mountPoint("07", "", 1)
	oldFit.End = &overlap
	_, err = PlanInstallationBatch(installed, []InstallationAction{oldFit}, installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)
	oldFit.HostID = bike
	_, err = PlanInstallationBatch(installed, []InstallationAction{oldFit}, installationToday)
	require.ErrorIs(t, err, ErrInstallationInput)

	first := installed[0]
	removed := mountPoint("10", "17:00", 1)
	first.End = &removed
	second := Installation{ID: uuid.New(), PartID: hub, HostID: bike,
		Start: mountPoint("10", "12:00", 2), Revision: 1}
	require.ErrorIs(t, ValidateInstallations([]Installation{second, first}, installationToday), ErrInstallationInput)
	second.Start.Time = "17:01"
	require.NoError(t, ValidateInstallations([]Installation{second, first}, installationToday))
	_, err = PlanInstallationBatch([]Installation{second, first}, []InstallationAction{{Kind: CorrectFit, InstallationID: first.ID,
		PartID: hub, ExpectedRevision: 1, At: first.Start}}, installationToday)
	require.ErrorIs(t, err, ErrInstallationConflict)
}
