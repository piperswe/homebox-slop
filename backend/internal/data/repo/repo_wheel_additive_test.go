package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

// Ent-created schemas (used by repository tests and tooling) must enforce
// the same resulting-value constraints as the deployed SQL migrations.
func TestGarageWheelItemUpdateRejectsInvalidAdditions(t *testing.T) {
	ctx := t.Context()
	items := useEntities(t, 2)
	first, err := tClient.GarageWheelItem.Create().SetItemID(items[0].ID).SetKind("tire").SetWarrantyMonths(12).SetRevision(2).Save(ctx)
	require.NoError(t, err)
	second, err := tClient.GarageWheelItem.Create().SetItemID(items[1].ID).SetKind("tire").SetWarrantyMonths(24).SetRevision(3).Save(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := tClient.GarageWheelItem.Delete().Where(garagewheelitem.IDIn(first.ID, second.ID)).Exec(context.Background())
		require.NoError(t, err)
	})
	assertValues := func(id uuid.UUID, warranty, revision int) {
		t.Helper()
		row, err := tClient.GarageWheelItem.Get(ctx, id)
		require.NoError(t, err)
		require.Equal(t, warranty, row.WarrantyMonths)
		require.Equal(t, revision, row.Revision)
	}
	// Both generated mutation builders bypass field validators for additive
	// changes. Invalid results must fail atomically, including bulk updates
	// where only one matching row would violate the constraint.
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-13).AddRevision(1).Exec(ctx))
	assertValues(first.ID, 12, 2)
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddRevision(-2).AddWarrantyMonths(1).Exec(ctx))
	assertValues(first.ID, 12, 2)
	require.Error(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddWarrantyMonths(-13).Exec(ctx))
	assertValues(first.ID, 12, 2)
	assertValues(second.ID, 24, 3)
	require.Error(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddRevision(-2).Exec(ctx))
	assertValues(first.ID, 12, 2)
	assertValues(second.ID, 24, 3)
	require.Error(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(1189).Exec(ctx))
	assertValues(first.ID, 12, 2)

	require.NoError(t, tClient.GarageWheelItem.UpdateOneID(first.ID).AddWarrantyMonths(-12).AddRevision(-1).Exec(ctx))
	assertValues(first.ID, 0, 1)
	require.NoError(t, tClient.GarageWheelItem.Update().Where(garagewheelitem.IDIn(first.ID, second.ID)).AddRevision(1).AddWarrantyMonths(1).Exec(ctx))
	assertValues(first.ID, 1, 2)
	assertValues(second.ID, 25, 4)
}

func TestWheelRotationRejectsTooFewOrClosedInstallations(t *testing.T) {
	host, leftID, rightID, leftRole, rightRole := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	point := garage.UsagePoint{Date: "2025-02-01", Order: 1}
	changes := []WheelFitmentChange{
		{InstallationChangeInput: InstallationChangeInput{Kind: garage.TransferPart, HostID: &host, InstallationID: &leftID, At: point}, Position: "rear_left"},
		{InstallationChangeInput: InstallationChangeInput{Kind: garage.TransferPart, HostID: &host, InstallationID: &rightID, At: point}, Position: "front_left"},
	}
	timeline := wheelTimeline{roles: map[uuid.UUID]*ent.EquipmentRole{
		leftRole:  {Position: "front_left", Component: garage.TireKind},
		rightRole: {Position: "rear_left", Component: garage.TireKind},
	}}
	left := installationState{Installation: garage.Installation{ID: leftID, HostID: host}, RoleID: &leftRole}
	right := installationState{Installation: garage.Installation{ID: rightID, HostID: host}, RoleID: &rightRole}
	states := map[uuid.UUID]installationState{leftID: left, rightID: right}
	require.ErrorIs(t, validateWheelRotation(nil, timeline, states), garage.ErrInstallationInput)
	require.ErrorIs(t, validateWheelRotation(changes[:1], timeline, states), garage.ErrInstallationInput)
	require.NoError(t, validateWheelRotation(changes, timeline, states))
	left.End = &point
	states[leftID] = left
	require.ErrorIs(t, validateWheelRotation(changes, timeline, states), garage.ErrInstallationInput)
	left.End, left.Voided = nil, true
	states[leftID] = left
	require.ErrorIs(t, validateWheelRotation(changes, timeline, states), garage.ErrInstallationInput)
}

func TestWheelServiceRoleMatchesChangeoverCoverage(t *testing.T) {
	roleID := uuid.New()
	line := &ent.ServiceLine{OperationKey: changeoverOperation, RoleID: &roleID}
	line.Edges.Role = &ent.EquipmentRole{Component: garage.WheelSetKind, Position: "assembly:front_left,front_right"}
	require.True(t, wheelServiceRoleMatches(line, "assembly:front_left,front_right", true, false))
	require.True(t, wheelServiceRoleMatches(line, "front_left", true, false))
	require.False(t, wheelServiceRoleMatches(line, "rear_left", true, false))
	require.True(t, wheelServiceRoleMatches(line, "rear_left", true, true))
	require.False(t, wheelServiceRoleMatches(line, garage.WheelNestedSlot, true, false))
	for _, invalid := range []string{"assembly:front_left,garbage", "assembly:front_left,front_left", "assembly:front_left,rear_right,front"} {
		line.Edges.Role.Position = invalid
		require.False(t, wheelServiceRoleMatches(line, "front_left", true, false))
	}
	require.True(t, wheelWholeAssemblyLine("inner_tube.replace"))
}

func TestWheelOdometersPreflightAllHostsBeforeRecording(t *testing.T) {
	ctx := t.Context()
	hosts := useEntities(t, 2)
	for _, host := range hosts {
		require.NoError(t, tClient.Entity.UpdateOneID(host.ID).SetQuantity(1).Exec(FixtureCtx(ctx)))
	}
	tx, err := tClient.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	at := garage.UsagePoint{Date: "2025-04-11", Order: 1}
	now := time.Date(2025, 4, 12, 12, 0, 0, 0, time.UTC)
	distance, err := tRepos.Garage.SaveUsageMeter(ctx, tx, tGroup.ID, hosts[0].ID, uuid.Nil,
		MeterUpdate{MeterSettings: MeterSettings{Dimension: garage.Distance, Mode: garage.Counter, Name: "Distance", DisplayUnit: "km"}}, now)
	require.NoError(t, err)
	duration, err := tRepos.Garage.SaveUsageMeter(ctx, tx, tGroup.ID, hosts[1].ID, uuid.Nil,
		MeterUpdate{MeterSettings: MeterSettings{Dimension: garage.Duration, Mode: garage.Counter, Name: "Runtime", DisplayUnit: "h"}}, now)
	require.NoError(t, err)
	measurement := VisitReading{MeterID: &duration, Observation: &garage.UsageObservation{At: at, RawValue: "4", Unit: "h"}}
	// Ordinary service visits can still record a non-distance counter.
	durationReading, err := visitReading(ctx, tx, tGroup.ID, hosts[1].ID, at.Date, &measurement, now)
	require.NoError(t, err)
	require.NotNil(t, durationReading)

	in := WheelFitmentInput{
		Changes: []WheelFitmentChange{
			{FitOdometerHost: &hosts[0].ID, InstallationChangeInput: InstallationChangeInput{At: at}},
			{FitOdometerHost: &hosts[1].ID, InstallationChangeInput: InstallationChangeInput{At: at}},
		},
		Odometers: []WheelOdometer{
			{HostID: hosts[0].ID, VisitReading: VisitReading{MeterID: &distance,
				Observation: &garage.UsageObservation{At: at, RawValue: "70", Unit: "km"}}},
			{HostID: hosts[1].ID, VisitReading: measurement},
		},
	}
	for _, invalid := range []VisitReading{measurement, {ReadingID: durationReading}, {
		MeterID: &distance, Observation: &garage.UsageObservation{At: at, RawValue: "70", Unit: "km"},
	}} {
		in.Odometers[1].VisitReading = invalid
		_, err := tRepos.Garage.wheelOdometers(ctx, tx, tGroup.ID, in, now)
		require.ErrorIs(t, err, garage.ErrInstallationInput)
		wroteDistance, err := tx.UsageReading.Query().Where(usagereading.MeterID(distance)).Exist(ctx)
		require.NoError(t, err)
		require.False(t, wroteDistance)
	}
	otherDistance, err := tRepos.Garage.SaveUsageMeter(ctx, tx, tGroup.ID, hosts[1].ID, uuid.Nil,
		MeterUpdate{MeterSettings: MeterSettings{Dimension: garage.Distance, Mode: garage.Counter, Name: "Second distance", DisplayUnit: "km"}}, now)
	require.NoError(t, err)
	in.Odometers[1].VisitReading = VisitReading{MeterID: &otherDistance,
		Observation: &garage.UsageObservation{At: garage.UsagePoint{Date: at.Date}, RawValue: "8", Unit: "km"}}
	_, err = tRepos.Garage.wheelOdometers(ctx, tx, tGroup.ID, in, now)
	require.ErrorIs(t, err, garage.ErrInstallationInput)
	wroteDistance, err := tx.UsageReading.Query().Where(usagereading.MeterID(distance)).Exist(ctx)
	require.NoError(t, err)
	require.False(t, wroteDistance)
	in.Odometers = in.Odometers[:1]
	got, err := tRepos.Garage.wheelOdometers(ctx, tx, tGroup.ID, in, now)
	require.NoError(t, err)
	require.Equal(t, distance, got[hosts[0].ID].MeterID)
	require.NotEqual(t, uuid.Nil, got[hosts[0].ID].ReadingID)
}
