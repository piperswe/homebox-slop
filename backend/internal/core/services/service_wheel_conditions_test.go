package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	wheelConditionTestMode   = "condition"
	wheelConditionTestEffect = "component_replaced"
	wheelConditionTestShop   = "Fixture Shop"
)

func TestWheelConditionEvidenceFollowsPhysicalTire(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, car := usageFixture(t, f)
			registerWheelVehicle(t, f, ctx, car.ID, wheelTestAutomobile)
			checkWheelConditionEvidence(t, f, ctx, car.ID)
			scheduleScope, scheduleCar := usageFixture(t, f)
			registerWheelVehicle(t, f, scheduleScope, scheduleCar.ID, wheelTestAutomobile)
			checkWheelConditionSchedule(t, f, scheduleScope, scheduleCar)
			checkMountedCornerCondition(t, f)
			checkCorrectedWheelConditionRestore(t, f)
		})
	}
}

func TestWheelConditionScheduleEvidenceBudget(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			checkWheelConditionScheduleBudget(t, newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0))
		})
	}
}

func TestPausedWheelCatalogDecisionConsent(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, choice := range []string{"carry", "clear"} {
				t.Run(choice, func(t *testing.T) { checkPausedWheelCatalogDecision(t, f, choice) })
			}
		})
	}
}

func checkPausedWheelCatalogDecision(t *testing.T, f garageFixture, choice string) {
	t.Helper()
	sc, car := usageFixture(t, f)
	const position, ruleKey = "front_left", "local.paused-tread"
	_, err := f.client.Entity.UpdateOneID(car.ID).SetManufacturer("Fixture Auto").SetModelNumber("Touring").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	_, err = f.svc.Garage.SaveVehicle(sc, car.ID, repo.VehicleUpdate{Kind: wheelTestAutomobile, RequestKey: uuid.NewString(),
		VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	measurement := saveConditionWheelReading(t, f, sc, car.ID, position, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2025-10-02", Order: 1}, Kind: garage.WheelTread, Value: "2", Unit: "mm",
	})
	index := func(revision int, threshold string) *catalog.Catalog {
		rule := catalog.Rule{
			Key: ruleKey, Revision: revision, Mode: wheelConditionTestMode, Operation: "tire.replace", OperationRevision: 1, Effect: wheelConditionTestEffect,
			Applies: catalog.Scope{Kind: wheelTestAutomobile, Make: "Fixture Auto", Model: "Touring", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
			Condition: &catalog.Condition{Signal: garage.WheelTread, Comparison: garage.ServiceConditionMinimum,
				Threshold: &catalog.Value{Amount: threshold, Unit: "mm"}},
			Sources: []catalog.FactSource{{Publisher: wheelConditionTestShop, Document: "Tires", Edition: threshold, URL: testCatalogSourceURL, Locator: "Tread"}},
		}
		return loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: threshold, Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{rule}})
	}
	firstIndex, nextIndex := index(1, "3"), index(2, "3.1")
	g := New(f.repos, WithScheduleCatalog(firstIndex)).Garage
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: firstIndex.Digest(), NewPlanName: "Tire inspection",
		RequestKey: uuid.NewString(), Selections: []repo.CatalogSelection{{Key: ruleKey, RoleID: measurement.RoleID}}}
	preview, err := g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = preview.Token
	saved, err := g.AdoptCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	current, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	key := current.Statuses[0].Occurrence
	require.Equal(t, measurement.ID, key.ContextID)
	_, err = g.ApplyScheduleDecision(sc, car.ID, repo.ScheduleDecisionUpdate{RequestKey: uuid.NewString(),
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceSkip, Reason: "Owner skipped this measurement"},
	}, usageTestNow)
	require.NoError(t, err)
	plan := current.Plans[0]
	settings := plan.SchedulePlanSettings
	settings.Enabled = false
	_, err = g.SaveSchedulePlan(sc, car.ID, plan.ID, repo.SchedulePlanUpdate{ExpectedRevision: plan.Revision,
		RequestKey: uuid.NewString(), SchedulePlanSettings: settings}, usageTestNow)
	require.NoError(t, err)

	g = New(f.repos, WithScheduleCatalog(nextIndex)).Garage
	oldRule := plan.Rules[0]
	in = repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: nextIndex.Digest(), PlanID: &saved.ID,
		ExpectedPlanRevision: plan.Revision + 1, RequestKey: uuid.NewString(),
		Selections: []repo.CatalogSelection{{Key: ruleKey, RoleID: measurement.RoleID, RuleID: &oldRule.ID, ExpectedRevision: oldRule.Revision}}}
	preview, err = g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.True(t, preview.Changes[0].NeedsDecisionChoice)
	require.Equal(t, key, preview.Changes[0].OldStatus[0].Decision.Occurrence)
	in.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, catalog.ErrInput)
	in.Selections[0].DecisionChoice = choice
	preview, err = g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)

	paused, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	settings.Enabled = true
	_, err = g.SaveSchedulePlan(sc, car.ID, plan.ID, repo.SchedulePlanUpdate{ExpectedRevision: paused.Plans[0].Revision,
		RequestKey: uuid.NewString(), SchedulePlanSettings: settings}, usageTestNow)
	require.NoError(t, err)
	resumed, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	status := resumed.Statuses[0]
	require.Equal(t, measurement.ID, status.Occurrence.ContextID)
	if choice == "carry" {
		require.NotNil(t, status.Decision)
		require.Equal(t, garage.ServiceSkip, status.Decision.Kind)
		require.Equal(t, status.Occurrence, status.Decision.Occurrence)
	} else {
		require.Nil(t, status.Decision)
	}
}

func TestPositionOnlyEvidenceExpiresAfterUntypedTireFitment(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, car := usageFixture(t, f)
			const position = "front_right"
			registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
			addWheelConditionRule(t, f, sc, car.ID, position, garage.WheelTread, "3", "mm")
			reading := saveConditionWheelReading(t, f, sc, car.ID, position, garage.WheelObservation{
				At: garage.UsagePoint{Date: "2025-10-02", Order: 1}, Kind: garage.WheelTread, Value: "2", Unit: "mm",
			})
			before, err := f.svc.Garage.ServiceSchedules(sc, car.ID, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, reading.ID, before.Statuses[0].Occurrence.ContextID)
			tire := newGaragePartItem(t, f, sc, "Untyped spare tire", 1)
			_, err = f.svc.Garage.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: uuid.NewString(), Changes: []repo.InstallationChangeInput{{
				Kind: garage.FitPart, PartID: tire.ID, HostID: &car.ID, RoleID: reading.RoleID, At: garage.UsagePoint{Date: "2025-11-01", Order: 1},
			}}}, false, usageTestNow)
			require.NoError(t, err)
			require.Zero(t, f.client.GarageWheelItem.Query().CountX(sc))
			after, err := f.svc.Garage.ServiceSchedules(sc, car.ID, usageTestNow)
			require.NoError(t, err)
			require.Nil(t, after.Statuses[0].Condition)
			require.Contains(t, after.Statuses[0].Reasons, "unmeasured_condition")
		})
	}
}

func checkWheelConditionScheduleBudget(t *testing.T, f garageFixture) {
	t.Helper()
	sc, car := usageFixture(t, f)
	const corner = "front_left"
	_, err := f.client.Entity.UpdateOneID(car.ID).SetManufacturer("Fixture Auto").SetModelNumber("Touring").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	_, err = f.svc.Garage.SaveVehicle(sc, car.ID, repo.VehicleUpdate{Kind: wheelTestAutomobile, RequestKey: "wheel-budget-profile",
		VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	rule := catalog.Rule{
		Key: "local.tire-budget", Revision: 1, Mode: wheelConditionTestMode, Operation: "tire.replace", OperationRevision: 1, Effect: wheelConditionTestEffect,
		Applies: catalog.Scope{Kind: wheelTestAutomobile, Make: "Fixture Auto", Model: "Touring", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
		Condition: &catalog.Condition{Signal: garage.WheelTread, Comparison: garage.ServiceConditionMinimum,
			Threshold: &catalog.Value{Amount: "3", Unit: "mm"}},
		Sources: []catalog.FactSource{{Publisher: wheelConditionTestShop, Document: "Tires", Edition: "1", URL: testCatalogSourceURL, Locator: "Tread"}},
	}
	index := loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: "1", Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{rule}})
	g := New(f.repos, WithScheduleCatalog(index)).Garage
	role, err := g.SaveEquipmentRole(sc, car.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "wheel-budget-role"}, Name: "Front left tire", Component: garage.TireKind, Position: corner,
	}, usageTestNow)
	require.NoError(t, err)
	tire := wheelFixture(t, f, sc, "Budget test tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	saveWheelFit(t, f, sc, wheelFit(tire.ItemID, car.ID, corner, "2026-12-21", 1))
	seedIrrelevantWheelConditionEvidence(t, f, sc, car.ID, role.ID)
	in := repo.CatalogAdoptionInput{CatalogMatchInput: repo.CatalogMatchInput{Duty: catalog.Normal}, CatalogHash: index.Digest(),
		NewPlanName: "Tire inspection", RequestKey: "wheel-budget-adoption", Selections: []repo.CatalogSelection{{Key: rule.Key, RoleID: &role.ID}}}
	latest := saveConditionWheelReading(t, f, sc, car.ID, corner, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2026-12-24", Order: 1}, Kind: garage.WheelTread, Value: "2", Unit: "mm",
	})
	preview, err := g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, latest.ID, *preview.Changes[0].NewStatus[0].Condition.WheelMeasurementID)
	in.PreviewToken = preview.Token
	saveConditionWheelReading(t, f, sc, car.ID, corner, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2026-12-23", Order: 1}, Kind: garage.WheelTread, Value: "4", Unit: "mm",
	})
	_, err = g.AdoptCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)

	const nativeReports = 499
	rows := make([]*ent.ScheduleConditionReportCreate, 0, nativeReports)
	for range nativeReports {
		rows = append(rows, f.client.ScheduleConditionReport.Create().SetEntityID(car.ID).SetSignal("unrelated signal").SetDate(scheduleEventDay))
	}
	native, err := f.client.ScheduleConditionReport.CreateBulk(rows...).Save(sc)
	require.NoError(t, err)
	_, err = g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	require.NoError(t, f.client.ScheduleConditionReport.DeleteOneID(native[0].ID).Exec(sc))
	preview, err = g.PreviewCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, car.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)

	require.NoError(t, f.client.ScheduleConditionReport.DeleteOneID(native[1].ID).Exec(sc))
	report, err := g.SaveScheduleCondition(sc, car.ID, uuid.Nil, repo.ScheduleConditionUpdate{RequestKey: "wheel-budget-native-latest",
		ScheduleConditionSettings: repo.ScheduleConditionSettings{RoleID: &role.ID, Signal: garage.WheelTread,
			Date: "2026-12-25", Value: "2.5", Unit: "mm", Verified: true},
	}, usageTestNow)
	require.NoError(t, err)
	exact, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, exact.ProjectionLimited)
	require.Equal(t, report.ID, exact.Statuses[0].Occurrence.ContextID)
	booking, err := g.SaveServiceAppointment(sc, car.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		RequestKey: "wheel-budget-booking", Name: "Booked tread service", ScheduledDate: "2027-01-04",
		Targets: []garage.ServiceOccurrenceKey{exact.Statuses[0].Occurrence},
	}, usageTestNow)
	require.NoError(t, err)

	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Independent schedule", Quantity: 1})
	require.NoError(t, err)
	seedBudgetConditionRule(t, g, sc, other.ID)
	saveConditionWheelReading(t, f, sc, car.ID, corner, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2026-12-22", Order: 1}, Kind: garage.WheelTread, Value: "4", Unit: "mm",
	})
	limited, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Empty(t, limited.Statuses)
	require.Len(t, limited.Conditions, 50)
	page, err := g.ServiceUpcoming(sc, uuid.Nil, 5, usageTestNow)
	require.NoError(t, err)
	items := make(map[uuid.UUID]repo.ServiceUpcomingItem)
	for _, item := range page.Items {
		items[item.ItemID] = item
	}
	require.Len(t, items, 2)
	require.True(t, items[car.ID].ProjectionLimited)
	require.False(t, items[other.ID].ProjectionLimited)
	require.Len(t, items[other.ID].Upcoming, 1)

	require.Len(t, limited.Plans, 1)
	plan := limited.Plans[0]
	_, err = g.DeleteSchedulePlan(sc, car.ID, plan.ID, repo.ScheduleDelete{ExpectedRevision: plan.Revision,
		RequestKey: "wheel-budget-delete-booked-plan"}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	settings := plan.SchedulePlanSettings
	settings.Enabled = false
	_, err = g.SaveSchedulePlan(sc, car.ID, plan.ID, repo.SchedulePlanUpdate{ExpectedRevision: plan.Revision,
		RequestKey: "wheel-budget-pause-plan", SchedulePlanSettings: settings}, usageTestNow)
	require.NoError(t, err)
	recovered, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, recovered.ProjectionLimited)
	require.False(t, recovered.Plans[0].Enabled)
	require.Len(t, recovered.Plans[0].Rules, 1)
	history, err := g.ServiceAppointment(sc, car.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, history.Targets, 1)
	require.Equal(t, booking.Targets[0].Occurrence, history.Targets[0].Occurrence)

	currentRule := recovered.Plans[0].Rules[0]
	_, err = g.SaveScheduleRule(sc, car.ID, plan.ID, currentRule.ID, repo.ScheduleRuleUpdate{
		RequestKey: "wheel-budget-retire-rule", ExpectedRevision: currentRule.Revision,
		Retired: true, ScheduleRuleDefinition: currentRule.ScheduleRuleDefinition,
	}, usageTestNow)
	require.NoError(t, err)
	updated, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	settings.Enabled = true
	_, err = g.SaveSchedulePlan(sc, car.ID, plan.ID, repo.SchedulePlanUpdate{ExpectedRevision: updated.Plans[0].Revision,
		RequestKey: "wheel-budget-resume-plan", SchedulePlanSettings: settings}, usageTestNow)
	require.NoError(t, err)
	resumed, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, resumed.ProjectionLimited)
	require.True(t, resumed.Plans[0].Enabled)
	require.True(t, resumed.Plans[0].Rules[0].Retired)
}

func seedIrrelevantWheelConditionEvidence(t *testing.T, f garageFixture, sc Context, car, role uuid.UUID) {
	t.Helper()
	for _, fixture := range []struct{ kind, date, unit, basis string }{
		{garage.WheelTread, "2026-12-20", "mm", ""},
		{garage.WheelPressure, "2026-12-25", "psi", "cold"},
	} {
		for _, batch := range []int{200, 200, 101} {
			rows := make([]*ent.GarageWheelMeasurementCreate, 0, batch)
			for range batch {
				rows = append(rows, f.client.GarageWheelMeasurement.Create().SetGroupID(sc.GID).SetItemID(car).SetRoleID(role).
					SetKind(fixture.kind).SetObservedDate(fixture.date).SetObservedOrder(1).SetRawValue("4").SetRawUnit(fixture.unit).SetBasis(fixture.basis))
			}
			require.NoError(t, f.client.GarageWheelMeasurement.CreateBulk(rows...).Exec(sc))
		}
	}
}

func checkWheelConditionSchedule(t *testing.T, f garageFixture, sc Context, car repo.EntityOut) {
	t.Helper()
	const from, to = "front_right", "rear_right"
	g := f.svc.Garage
	tire := wheelFixture(t, f, sc, "Tire with wear history", garage.WheelSpec{Kind: garage.TireKind}, nil)
	set := wheelFixture(t, f, sc, "Partial set with wear history", garage.WheelSpec{
		Kind: garage.WheelSetKind, Layout: "four", Positions: []string{from, to},
	}, nil)
	mounted := saveWheelFit(t, f, sc, wheelFit(set.ItemID, car.ID, "", "2025-10-01", 1),
		wheelFit(tire.ItemID, set.ItemID, from, "2025-10-01", 1))
	rotated := saveWheelFit(t, f, sc, wheelTransfer(wheelActionPart(t, mounted, tire.ItemID), set.ItemID, to, "2025-10-05", 1))
	addWheelConditionRule(t, f, sc, car.ID, to, garage.WheelTread, "3.175", "mm")
	unmeasured, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, unmeasured.Statuses, 1)
	require.Nil(t, unmeasured.Statuses[0].Condition)
	measurement := saveConditionWheelReading(t, f, sc, car.ID, from, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2025-10-02", Order: 1}, Kind: garage.WheelTread, Value: "4", Unit: "in_32",
	})
	current, err := g.ServiceSchedules(sc, car.ID, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, current.Conditions)
	status := current.Statuses[0]
	require.Equal(t, garage.ScheduleDue, status.State)
	require.Equal(t, measurement.ID, *status.Condition.WheelMeasurementID)
	require.Equal(t, "in_32", status.Condition.Unit)
	require.Equal(t, "mm", status.ConditionUnit)
	require.Equal(t, measurement.ID, status.Occurrence.ContextID)
	claim := claimWheelCondition(t, f, sc, car.ID, measurement.ID)
	for _, kind := range []garage.ServiceDecisionKind{garage.ServiceSnooze, garage.ServiceSkip, garage.ServiceClear} {
		decision := garage.ServiceOccurrenceDecision{Occurrence: status.Occurrence, Kind: kind, Reason: "Fixture decision"}
		if kind == garage.ServiceSnooze {
			decision.UntilDate = "2027-01-01"
		}
		_, err = g.ApplyScheduleDecision(sc, car.ID, repo.ScheduleDecisionUpdate{RequestKey: uuid.NewString(),
			ServiceOccurrenceDecision: decision}, usageTestNow)
		require.NoError(t, err)
	}
	rows, err := f.client.ScheduleDecision.Query().Where(scheduledecision.WheelMeasurementID(measurement.ID)).All(sc)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	booking, err := g.SaveServiceAppointment(sc, car.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		RequestKey: uuid.NewString(), Name: "Replace worn tire", ScheduledDate: "2027-01-04",
		Targets: []garage.ServiceOccurrenceKey{status.Occurrence},
	}, usageTestNow)
	require.NoError(t, err)
	target, err := f.client.ServiceAppointmentTarget.Query().Where(serviceappointmenttarget.AppointmentID(booking.ID)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, &measurement.ID, target.WheelMeasurementID)
	require.Nil(t, target.ConditionReportID)
	preview, err := g.ChangeWheelFitment(sc, repo.WheelFitmentInput{
		RequestKey: uuid.NewString(),
		Changes:    []repo.WheelFitmentChange{wheelRemove(wheelActionPart(t, rotated, tire.ItemID), "2025-10-06", 1)},
	}, true, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, preview.ID)
	require.Len(t, preview.ScheduleImpact, 1)
	impact := preview.ScheduleImpact[0]
	require.Equal(t, car.ID, impact.ItemID)
	require.NotEmpty(t, impact.Deadlines)
	require.Len(t, impact.Appointments, 1)
	require.Equal(t, target.ID, impact.Appointments[0].TargetID)
	require.True(t, impact.Appointments[0].WasAvailable)
	require.False(t, impact.Appointments[0].Available)
	checkWheelConditionRestore(t, f, sc, car, measurement.ID)

	require.NoError(t, f.client.GarageWheelMeasurement.DeleteOneID(measurement.ID).Exec(sc))
	claimExists, err := f.client.GarageDelivery.Query().Where(garagedelivery.ClaimToken(claim)).Exist(sc)
	require.NoError(t, err)
	require.False(t, claimExists)
	target, err = f.client.ServiceAppointmentTarget.Get(sc, target.ID)
	require.NoError(t, err)
	require.Nil(t, target.WheelMeasurementID)
}

func addWheelConditionRule(t *testing.T, f garageFixture, sc Context, car uuid.UUID, position, signal, threshold, unit string) {
	t.Helper()
	g := f.svc.Garage
	var roleID uuid.UUID
	if position != "" {
		role, err := g.SaveEquipmentRole(sc, car, uuid.Nil, repo.EquipmentRoleUpdate{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Name: "Measured corner", Component: garage.TireKind, Position: position,
		}, usageTestNow)
		require.NoError(t, err)
		roleID = role.ID
	}
	plan, err := g.SaveSchedulePlan(sc, car, uuid.Nil, repo.SchedulePlanUpdate{RequestKey: uuid.NewString(),
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Tire condition", Basis: garage.ServicePlanPreventive, Enabled: true}}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleRule(sc, car, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{RequestKey: uuid.NewString(),
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{
			Name: "Check measured tire", Target: garage.ServiceTarget{Operation: "tire.replace", RoleID: roleID, Effect: wheelConditionTestEffect},
			OperationRevision: 1, Mode: wheelConditionTestMode, Confirmed: true, SourceName: "Fixture",
			ConditionSignal: signal, ConditionCompare: garage.ServiceConditionMinimum, ConditionThreshold: threshold, ConditionUnit: unit,
		}}, usageTestNow)
	require.NoError(t, err)
}

func checkMountedCornerCondition(t *testing.T, f garageFixture) {
	t.Helper()
	sc, car := usageFixture(t, f)
	registerWheelVehicle(t, f, sc, car.ID, wheelTestAutomobile)
	const corner, other, unit = "front_left", "rear_left", "mm"
	wheel := wheelFixture(t, f, sc, "Wheel with a tracked tire", garage.WheelSpec{Kind: garage.WheelKind}, nil)
	first := wheelFixture(t, f, sc, "Original tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	second := wheelFixture(t, f, sc, "Replacement tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	mounted := saveWheelFit(t, f, sc, wheelFit(wheel.ItemID, car.ID, corner, "2025-10-01", 1),
		wheelFit(first.ItemID, wheel.ItemID, garage.WheelNestedSlot, "2025-10-01", 1))
	addWheelConditionRule(t, f, sc, car.ID, corner, garage.WheelTread, "3", unit)
	addWheelConditionRule(t, f, sc, first.ItemID, "", garage.WheelTread, "3", unit)
	g := f.svc.Garage
	save := func(position, day, value string, positionOnly bool) repo.WheelMeasurementView {
		t.Helper()
		reading, err := g.SaveWheelMeasurement(sc, car.ID, uuid.Nil, repo.WheelMeasurementInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Position: position, PositionOnly: positionOnly,
			WheelObservation: garage.WheelObservation{At: garage.UsagePoint{Date: day, Order: 1},
				Kind: garage.WheelTread, Value: value, Unit: unit},
		}, usageTestNow)
		require.NoError(t, err)
		return reading
	}
	status := func(item uuid.UUID) garage.ServicePlanProgress {
		t.Helper()
		snapshot, err := g.ServiceSchedules(sc, item, usageTestNow)
		require.NoError(t, err)
		require.Len(t, snapshot.Statuses, 1)
		return snapshot.Statuses[0]
	}
	linked := save(corner, "2025-10-02", "4", false)
	require.Equal(t, &first.ItemID, linked.TireID)
	require.Equal(t, linked.ID, status(car.ID).Occurrence.ContextID)
	unconfirmed := save(corner, "2025-10-03", "2", true)
	require.Nil(t, unconfirmed.TireID)
	save(other, "2025-10-04", "5", true)
	onCorner := status(car.ID)
	require.Equal(t, garage.ScheduleOverdue, onCorner.State)
	require.Equal(t, unconfirmed.ID, onCorner.Occurrence.ContextID)
	require.Equal(t, linked.ID, status(first.ItemID).Occurrence.ContextID)
	history, err := g.WheelMeasurements(sc, first.ItemID, uuid.Nil, 20)
	require.NoError(t, err)
	require.Len(t, history.Measurements, 1)
	require.Equal(t, linked.ID, history.Measurements[0].ID)

	saveWheelFit(t, f, sc, wheelRemove(wheelActionPart(t, mounted, first.ItemID), "2025-10-05", 1),
		wheelFit(second.ItemID, wheel.ItemID, garage.WheelNestedSlot, "2025-10-05", 1))
	require.Nil(t, status(car.ID).Condition)
	require.Equal(t, linked.ID, status(first.ItemID).Occurrence.ContextID)
	replacementCorner := save(corner, "2025-10-06", "3", true)
	onCorner = status(car.ID)
	require.Equal(t, garage.ScheduleDue, onCorner.State)
	require.Equal(t, replacementCorner.ID, onCorner.Occurrence.ContextID)
	linkedReplacement := save(corner, "2025-10-07", "5", false)
	require.Equal(t, &second.ItemID, linkedReplacement.TireID)
	require.Equal(t, linkedReplacement.ID, status(car.ID).Occurrence.ContextID)
}

func checkCorrectedWheelConditionRestore(t *testing.T, f garageFixture) {
	t.Helper()
	sc, origin := usageFixture(t, f)
	destination := newGaragePartItem(t, f, sc, "Vehicle receiving measured tire", 1)
	registerWheelVehicle(t, f, sc, origin.ID, wheelTestAutomobile)
	registerWheelVehicle(t, f, sc, destination.ID, wheelTestAutomobile)
	const position, signal = "front_left", "cold_pressure"
	tire := wheelFixture(t, f, sc, "Transferred tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	fitted := saveWheelFit(t, f, sc, wheelFit(tire.ItemID, origin.ID, position, "2025-10-01", 1))
	measurement := saveConditionWheelReading(t, f, sc, origin.ID, position, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2025-10-02", Order: 1}, Kind: garage.WheelPressure, Basis: "cold", Value: "30", Unit: "psi",
	})
	require.Equal(t, &tire.ItemID, measurement.TireID)
	saveWheelFit(t, f, sc, wheelTransfer(wheelActionPart(t, fitted, tire.ItemID), destination.ID, position, "2025-10-03", 1))
	addWheelConditionRule(t, f, sc, destination.ID, position, signal, "30", "psi")
	g := f.svc.Garage
	snapshot, err := g.ServiceSchedules(sc, destination.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, snapshot.Statuses, 1)
	key := snapshot.Statuses[0].Occurrence
	require.Equal(t, measurement.ID, key.ContextID)
	booking, err := g.SaveServiceAppointment(sc, destination.ID, uuid.Nil, repo.ServiceAppointmentUpdate{
		RequestKey: uuid.NewString(), Name: "Check transferred tire", ScheduledDate: "2027-01-04", Targets: []garage.ServiceOccurrenceKey{key},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.ApplyScheduleDecision(sc, destination.ID, repo.ScheduleDecisionUpdate{RequestKey: uuid.NewString(),
		ServiceOccurrenceDecision: garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceSkip, Reason: "Fixture decision"}}, usageTestNow)
	require.NoError(t, err)

	obs := measurement.WheelObservation
	obs.Basis = "hot"
	updated, err := g.SaveWheelMeasurement(sc, origin.ID, measurement.ID, repo.WheelMeasurementInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: measurement.Revision},
		Position:       position, PositionOnly: true, Reason: "The original reading was taken warm at the corner", WheelObservation: obs,
	}, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, updated.TireID)
	booked, err := g.ServiceAppointment(sc, destination.ID, booking.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, booked.Targets[0].Available)

	dest := sc
	restoredGroup, err := f.repos.Groups.GroupCreate(sc, "Corrected condition restore", sc.UID)
	require.NoError(t, err)
	dest.GID = restoredGroup.ID
	result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", result.Status, result.Error)
	copyOfDestination, err := f.client.Entity.Query().Where(entity.Name(destination.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
	require.NoError(t, err)
	bookings, err := g.ServiceAppointments(dest, copyOfDestination.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Len(t, bookings.Items, 1)
	restored := bookings.Items[0].Targets[0]
	require.False(t, restored.Available)
	require.NotEqual(t, uuid.Nil, restored.Occurrence.ContextID)
	require.NotEqual(t, key.ContextID, restored.Occurrence.ContextID)
	restoredReading, err := f.client.GarageWheelMeasurement.Get(dest, restored.Occurrence.ContextID)
	require.NoError(t, err)
	require.Equal(t, dest.GID, restoredReading.GroupID)
	require.Equal(t, obs.Basis, restoredReading.Basis)
	require.Nil(t, restoredReading.TireID)
	decisions, err := f.client.ScheduleDecision.Query().Where(scheduledecision.WheelMeasurementID(restoredReading.ID)).Count(dest)
	require.NoError(t, err)
	require.Equal(t, 1, decisions)
}

func claimWheelCondition(t *testing.T, f garageFixture, sc Context, item, measurement uuid.UUID) uuid.UUID {
	t.Helper()
	store, scope := setupReleaseReminder(t, f, sc, item)
	page, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Len(t, page[0].Notices, 1)
	dispatch, err := store.Claim(sc, scope, page[0].Notices[0].Selector, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, dispatch.Token)
	deadline, err := f.client.GarageDeadline.Query().Where(garagedeadline.EntityID(item)).Only(sc)
	require.NoError(t, err)
	require.Equal(t, &measurement, deadline.WheelMeasurementID)
	require.Nil(t, deadline.ConditionReportID)
	return dispatch.Token
}

func checkWheelConditionRestore(t *testing.T, f garageFixture, sc Context, car repo.EntityOut, measurement uuid.UUID) {
	t.Helper()
	require.GreaterOrEqual(t, ExportSchemaVersion, wheelsArchiveVersion)
	destination, err := f.repos.Groups.GroupCreate(sc, "Restored wheel condition", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", result.Status, result.Error)
	copyOfCar, err := f.client.Entity.Query().Where(entity.Name(car.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
	require.NoError(t, err)
	schedule, err := f.svc.Garage.ServiceSchedules(dest, copyOfCar.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, schedule.Statuses, 1)
	restored := schedule.Statuses[0].Condition.WheelMeasurementID
	require.NotNil(t, restored)
	require.NotEqual(t, measurement, *restored)
	bookings, err := f.svc.Garage.ServiceAppointments(dest, copyOfCar.ID, uuid.Nil, 30, usageTestNow)
	require.NoError(t, err)
	require.Len(t, bookings.Items, 1)
	require.Equal(t, *restored, bookings.Items[0].Targets[0].Occurrence.ContextID)
	decisions, err := f.client.ScheduleDecision.Query().Where(scheduledecision.WheelMeasurementID(*restored)).Count(dest)
	require.NoError(t, err)
	require.Equal(t, 3, decisions)
	deadline, err := f.client.GarageDeadline.Query().Where(garagedeadline.EntityID(copyOfCar.ID)).Exist(dest)
	require.NoError(t, err)
	require.False(t, deadline)
}

func checkWheelConditionEvidence(t *testing.T, f garageFixture, ctx Context, car uuid.UUID) {
	t.Helper()
	const front, rear, coldPressure = "front_left", "rear_left", "cold_pressure"
	first := wheelFixture(t, f, ctx, "Measured front tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	second := wheelFixture(t, f, ctx, "Unmeasured rear tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	action := saveWheelFit(t, f, ctx, wheelFit(first.ItemID, car, front, "2025-08-01", 1),
		wheelFit(second.ItemID, car, rear, "2025-08-01", 1))
	point := garage.UsagePoint{Date: "2025-08-02", Order: 14, Time: "10:00"}
	outer := saveConditionWheelReading(t, f, ctx, car, front, garage.WheelObservation{
		At: point, Kind: garage.WheelTread, Value: "6", Unit: "mm", Location: "outer",
	})
	inner := saveConditionWheelReading(t, f, ctx, car, front, garage.WheelObservation{
		At: point, Kind: garage.WheelTread, Value: "4", Unit: "in_32", Location: "inner",
	})
	require.NotEqual(t, outer.ID, inner.ID)
	day := garage.UsagePoint{Date: "2025-08-02", Order: 100}
	result, err := f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, car, front, garage.WheelTread, "mm", day)
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, inner.ID, result[0].Measurement.ID)
	require.Equal(t, "127/40", result[0].Value)
	pressure := saveConditionWheelReading(t, f, ctx, car, front, garage.WheelObservation{
		At: point, Kind: garage.WheelPressure, Value: "30", Unit: "psi", Basis: "cold",
	})
	saveConditionWheelReading(t, f, ctx, car, front, garage.WheelObservation{
		At: garage.UsagePoint{Date: "2025-08-02", Order: 15, Time: "12:00"}, Kind: garage.WheelPressure, Value: "31", Unit: "psi", Basis: "hot",
	})
	saveWheelFit(t, f, ctx, wheelTransfer(wheelActionPart(t, action, first.ItemID), car, rear, "2025-08-03", 1),
		wheelTransfer(wheelActionPart(t, action, second.ItemID), car, front, "2025-08-03", 1))
	day.Date = "2025-08-04"
	oldCorner, err := f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, car, front, garage.WheelTread, "mm", day)
	require.NoError(t, err)
	require.Empty(t, oldCorner)
	newCorner, err := f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, car, rear, garage.WheelTread, "in_32", day)
	require.NoError(t, err)
	require.Len(t, newCorner, 1)
	require.Equal(t, inner.ID, newCorner[0].Measurement.ID)
	require.Equal(t, "4", newCorner[0].Value)
	converted, err := f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, car, rear, coldPressure, "kPa", day)
	require.NoError(t, err)
	require.Len(t, converted, 1)
	require.Equal(t, pressure.ID, converted[0].Measurement.ID)
	expected, _, err := garage.NormalizeWheelQuantity(garage.WheelPressure, "30", "psi")
	require.NoError(t, err)
	require.Equal(t, expected, converted[0].Value)
	checkPositionOnlyConditionWindow(t, f, ctx, car)
	other, _ := usageFixture(t, f)
	_, err = f.repos.Garage.WheelConditionObservations(other, other.GID, car, rear, coldPressure, "psi", day)
	require.Error(t, err)
}

func checkPositionOnlyConditionWindow(t *testing.T, f garageFixture, ctx Context, vehicle uuid.UUID) {
	t.Helper()
	const position = "front_right"
	priorDay := garage.UsagePoint{Date: "2025-08-04", Order: 1}
	reading := saveConditionWheelReading(t, f, ctx, vehicle, position, garage.WheelObservation{
		At: priorDay, Kind: garage.WheelTread, Value: "6", Unit: "mm",
	})
	require.Nil(t, reading.TireID)
	observations, err := f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, vehicle, position, garage.WheelTread, "mm", priorDay)
	require.NoError(t, err)
	require.Len(t, observations, 1)
	wheel := wheelFixture(t, f, ctx, "Replacement wheel with untracked tire", garage.WheelSpec{Kind: garage.WheelKind}, nil)
	fitted := saveWheelFit(t, f, ctx, wheelFit(wheel.ItemID, vehicle, position, "2025-08-05", 1))
	after := garage.UsagePoint{Date: "2025-08-06", Order: 1}
	observations, err = f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, vehicle, position, garage.WheelTread, "mm", after)
	require.NoError(t, err)
	require.Empty(t, observations)
	saveConditionWheelReading(t, f, ctx, vehicle, position, garage.WheelObservation{
		At: after, Kind: garage.WheelTread, Value: "5", Unit: "mm",
	})
	tire := wheelFixture(t, f, ctx, "Temporary nested tire", garage.WheelSpec{Kind: garage.TireKind}, nil)
	mounted := saveWheelFit(t, f, ctx, wheelFit(tire.ItemID, wheel.ItemID, garage.WheelNestedSlot, "2025-08-07", 1))
	saveWheelFit(t, f, ctx, wheelRemove(wheelActionPart(t, mounted, tire.ItemID), "2025-08-08", 1))
	after.Date = "2025-08-09"
	observations, err = f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, vehicle, position, garage.WheelTread, "mm", after)
	require.NoError(t, err)
	require.Empty(t, observations)
	saveWheelFit(t, f, ctx, wheelRemove(wheelActionPart(t, fitted, wheel.ItemID), "2025-08-10", 1))
	after.Date = "2025-08-11"
	observations, err = f.repos.Garage.WheelConditionObservations(ctx, ctx.GID, vehicle, position, garage.WheelTread, "mm", after)
	require.NoError(t, err)
	require.Empty(t, observations)
}

func saveConditionWheelReading(t *testing.T, f garageFixture, ctx Context, item uuid.UUID, position string, observation garage.WheelObservation) repo.WheelMeasurementView {
	t.Helper()
	view, err := f.svc.Garage.SaveWheelMeasurement(ctx, item, uuid.Nil, repo.WheelMeasurementInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Position: position, WheelObservation: observation,
	}, usageTestNow)
	require.NoError(t, err)
	return view
}
