package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestWheelMeasurementLinkageCorrection(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			checkWheelMeasurementLinkageCorrection(t, newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0))
		})
	}
}

func checkWheelMeasurementLinkageCorrection(t *testing.T, f garageFixture) {
	t.Helper()
	sc, car := usageFixture(t, f)
	g := f.svc.Garage
	registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
	const day, left, right = "2025-10-02", "front_left", "front_right"
	firstTire := wheelFixture(t, f, sc, "Left tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	actualTire := wheelFixture(t, f, sc, "Right tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	saveWheelFit(t, f, sc, wheelFit(firstTire.ItemID, car.ID, left, day, 1), wheelFit(actualTire.ItemID, car.ID, right, day, 1))
	createVisit := func(title string) repo.ServiceVisit {
		t.Helper()
		visit, err := g.SaveServiceVisit(sc, car.ID, uuid.Nil, repo.ServiceVisitInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Title: title, Date: day,
			ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown},
			Lines:       []repo.ServiceLineInput{serviceLine("tire.measure", nil)},
		}, false, usageTestNow)
		require.NoError(t, err)
		return visit
	}
	firstVisit := createVisit("Originally linked inspection")
	actualVisit := createVisit("Inspection that recorded the reading")
	reading := garage.WheelObservation{At: garage.UsagePoint{Date: day, Order: 2}, Kind: garage.WheelTread, Value: "3.25", Unit: "mm", Location: "inner"}
	before, err := g.SaveWheelMeasurement(sc, car.ID, uuid.Nil, repo.WheelMeasurementInput{
		ServiceCommand:   repo.ServiceCommand{RequestKey: uuid.NewString()},
		WheelObservation: reading, Position: left, TireID: &firstTire.ItemID, LineID: &firstVisit.Lines[0].ID,
	}, usageTestNow)
	require.NoError(t, err)
	const reason = "The reading belongs to the right tire and its inspection"
	after, err := g.SaveWheelMeasurement(sc, car.ID, before.ID, repo.WheelMeasurementInput{
		ServiceCommand:   repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: before.Revision},
		WheelObservation: reading, Position: right, TireID: &actualTire.ItemID, LineID: &actualVisit.Lines[0].ID, Reason: reason,
	}, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, before.RoleID, after.RoleID)
	require.NotEqual(t, before.TireID, after.TireID)
	require.NotEqual(t, before.LineID, after.LineID)
	require.Equal(t, before.WheelObservation, after.WheelObservation)
	audit, err := f.client.GarageCorrection.Query().Where(garagecorrection.EntityID(car.ID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, reason, audit.Reason)
	require.False(t, audit.Historical)
	checkWheelCorrectionSnapshot(t, audit.OldValue, before)
	checkWheelCorrectionSnapshot(t, audit.NewValue, after)

	// The old inspection can be removed without losing its historical identity.
	require.NoError(t, g.DeleteServiceVisit(sc, car.ID, firstVisit.ID, repo.ServiceCommand{
		RequestKey: uuid.NewString(), ExpectedRevision: firstVisit.Revision,
	}, usageTestNow))
	destination, err := f.repos.Groups.GroupCreate(sc, "Wheel corrections restore", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", result.Status, result.Error)
	restoredCar, err := f.client.Entity.Query().Where(entity.Name(car.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
	require.NoError(t, err)
	restoredAudit, err := f.client.GarageCorrection.Query().Where(garagecorrection.EntityID(restoredCar.ID)).Only(dest)
	require.NoError(t, err)
	require.NotEqual(t, audit.ID, restoredAudit.ID)
	require.True(t, restoredAudit.Historical)
	require.Nil(t, restoredAudit.ActorID)
	require.Equal(t, audit.OldValue, restoredAudit.OldValue)
	require.Equal(t, audit.NewValue, restoredAudit.NewValue)
	measurements, err := g.WheelMeasurements(dest, restoredCar.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, measurements.Measurements, 1)
	restored := measurements.Measurements[0]
	require.Equal(t, after.Position, restored.Position)
	require.Equal(t, after.WheelObservation, restored.WheelObservation)
	require.NotEqual(t, after.ID, restored.ID)
	require.NotNil(t, restored.RoleID)
	require.NotNil(t, restored.TireID)
	require.NotNil(t, restored.LineID)
	require.NotEqual(t, after.RoleID, restored.RoleID)
	require.NotEqual(t, after.TireID, restored.TireID)
	require.NotEqual(t, after.LineID, restored.LineID)
	_, err = g.WheelMeasurements(dest, car.ID, uuid.Nil, 10)
	require.Error(t, err)
}

func checkWheelCorrectionSnapshot(t *testing.T, raw string, want repo.WheelMeasurementView) {
	t.Helper()
	var snapshot struct {
		garage.WheelObservation
		MeasurementID uuid.UUID  `json:"measurementId"`
		RoleID        *uuid.UUID `json:"roleId"`
		Position      string     `json:"position"`
		TireID        *uuid.UUID `json:"tireId"`
		LineID        *uuid.UUID `json:"lineId"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &snapshot))
	require.Equal(t, want.WheelObservation, snapshot.WheelObservation)
	require.Equal(t, want.ID, snapshot.MeasurementID)
	require.Equal(t, want.RoleID, snapshot.RoleID)
	require.Equal(t, want.Position, snapshot.Position)
	require.Equal(t, want.TireID, snapshot.TireID)
	require.Equal(t, want.LineID, snapshot.LineID)
}

func TestHistoricalWheelLinkRestore(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, dates := range []garage.HistoricalDate{{Precision: "year", DateFrom: "2023-01-01", DateTo: "2023-12-31"}, {Precision: "unknown"}} {
				sc, item := usageFixture(t, f)
				g := f.svc.Garage
				registerWheelVehicle(t, f, sc, item.ID, wheelTestAutomobile)
				command := func(rev int) repo.ServiceCommand {
					return repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: rev}
				}
				in := repo.HistoricalServiceInput{ServiceCommand: command(0), Title: "Tire history", HistoricalDate: dates, Confidence: "reported", Provenance: testInvoiceSource, ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{serviceLine("tire.measure", nil)}}
				h, err := g.SaveHistoricalService(sc, item.ID, uuid.Nil, in, usageTestNow)
				require.NoError(t, err)
				const day = "2023-08-03"
				v, err := g.ReconcileHistoricalService(sc, item.ID, h.ID, repo.ReconcileServiceInput{ServiceCommand: command(h.Revision), Date: day}, usageTestNow)
				require.NoError(t, err)
				reading := repo.WheelMeasurementInput{ServiceCommand: command(0), WheelObservation: garage.WheelObservation{At: garage.UsagePoint{Date: day, Order: 2}, Kind: garage.WheelTread, Value: "3.25", Unit: "mm", Location: "inner"}, Position: "front_left", LineID: &v.Lines[0].ID}
				_, err = g.SaveWheelMeasurement(sc, item.ID, uuid.Nil, reading, usageTestNow)
				require.NoError(t, err)
				h, err = g.UndoServiceReconciliation(sc, item.ID, h.ID, command(h.Revision+1), usageTestNow)
				require.NoError(t, err)
				other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Other car", Quantity: 1})
				require.NoError(t, err)
				registerWheelVehicle(t, f, sc, other.ID, wheelTestAutomobile)
				reading.ServiceCommand = command(0)
				_, err = g.SaveWheelMeasurement(sc, other.ID, uuid.Nil, reading, usageTestNow)
				require.Error(t, err)
				_, err = g.ReconcileHistoricalService(sc, item.ID, h.ID, repo.ReconcileServiceInput{ServiceCommand: command(h.Revision), Date: "2023-08-04"}, usageTestNow)
				require.ErrorIs(t, err, garage.ErrInstallationConflict)
				in.ServiceCommand = command(h.Revision)
				in.Lines[0].LineID = reading.LineID
				in.HistoricalDate = garage.HistoricalDate{Precision: "year", DateFrom: "2022-01-01", DateTo: "2022-12-31"}
				_, err = g.SaveHistoricalService(sc, item.ID, h.ID, in, usageTestNow)
				require.ErrorIs(t, err, garage.ErrInstallationConflict)
				dst, err := f.repos.Groups.GroupCreate(sc, "History restore", sc.UID)
				require.NoError(t, err)
				dest := sc
				dest.GID = dst.ID
				result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
				require.Equal(t, "completed", result.Status, result.Error)
				restored, err := f.client.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(dst.ID)).WithLine().Only(sc)
				require.NoError(t, err)
				require.NotNil(t, restored.Edges.Line.HistoricalEventID)
			}
		})
	}
}
