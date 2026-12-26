package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

const (
	m13SecondBicycle  = "Fixture spare-frame bicycle"
	m13WinterBike     = "Fixture winter motorcycle"
	m13RidingHours    = "Confirmed riding time"
	m13EngineChassis  = "Fixture engine-swap chassis"
	m13EngineShelf    = "Fixture shelf for original parts"
	m13OldEngine      = "Fixture original engine"
	m13NewEngine      = "Fixture replacement engine"
	m13OriginalHub    = "Fixture original rear hub"
	m13ReplacementHub = "Fixture replacement rear hub"
	m13HubEvidence    = "Photo of stored hub"
	m13HubBytes       = "disposable original hub attachment"
	m13Storage        = "storage"
	m13StorageEnd     = "2025-04-01"
)

func seedM13WinterMotorcycle(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	bike := newGaragePartItem(t, f, sc, m13WinterBike, 1)
	registerWheelVehicle(t, f, sc, bike.ID, "motorcycle")
	visit := ownershipVisit("Combined motorcycle work", "usd", 125_000)
	visit.Date, visit.RequestKey = "2024-10-05", "m13-winter-combined"
	visit.Lines = []repo.ServiceLineInput{
		serviceLine("valve_clearance.inspect", nil),
		serviceLine("carburetor.synchronize", nil),
		serviceLine("carburetor.rebuild", nil),
	}
	_, err := g.SaveServiceVisit(sc, bike.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	plan, err := g.SaveSchedulePlan(sc, bike.ID, uuid.Nil, repo.SchedulePlanUpdate{
		RequestKey:           "m13-winter-plan",
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Post-storage maintenance", Basis: garage.ServicePlanPreventive, Enabled: true},
	}, usageTestNow)
	require.NoError(t, err)
	definition, ok := garage.BuiltinOperation("carburetor.rebuild")
	require.True(t, ok)
	_, err = g.SaveScheduleRule(sc, bike.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "m13-winter-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "Seasonal carburetor service", Confirmed: true,
			Target: garage.ServiceTarget{Operation: definition.Key, Effect: definition.Effect},
			Mode:   string(garage.ServiceRolling), OperationRevision: definition.Revision, RidingOnly: true,
			Limits: []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Months: 2}},
		},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveScheduleContext(sc, bike.ID, uuid.Nil, repo.ScheduleContextUpdate{
		RequestKey:              "m13-winter-storage",
		ScheduleContextSettings: repo.ScheduleContextSettings{Kind: m13Storage, Name: "Winter storage", Date: "2024-11-01", FinishDate: m13StorageEnd, TimeZone: "UTC"},
	}, usageTestNow)
	require.NoError(t, err)

	store, scope := setupReleaseReminder(t, f, sc, bike.ID)
	thaw := time.Date(2025, 4, 2, 15, 0, 0, 0, time.UTC)
	active, err := g.ServiceSchedules(sc, bike.ID, thaw)
	require.NoError(t, err)
	notices := reminders.Notices(active.Today, active.Statuses, nil)
	require.Len(t, notices, 1)
	sent := 0
	engine := reminders.Engine{Store: store, Now: func() time.Time { return thaw }, Send: func(context.Context, reminders.Dispatch) reminders.Result {
		sent++
		return reminders.Accepted
	}}
	for range 2 {
		require.NoError(t, engine.Deliver(sc, sc.GID, bike.ID, notices, []uuid.UUID{scope.DestinationID}))
	}
	require.Equal(t, 1, sent)
}

func seedM13EngineSwap(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	chassis := newGaragePartItem(t, f, sc, m13EngineChassis, 1)
	registerWheelVehicle(t, f, sc, chassis.ID, catalogAutomobile)
	locationType, err := f.repos.EntityTypes.GetDefault(sc, sc.GID, true)
	require.NoError(t, err)
	shelf, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: m13EngineShelf, EntityTypeID: locationType.ID, Quantity: 1})
	require.NoError(t, err)
	old, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: m13OldEngine, ParentID: shelf.ID, Quantity: 1})
	require.NoError(t, err)
	replacement := newGaragePartItem(t, f, sc, m13NewEngine, 1)
	_, err = g.SaveComponent(sc, old.ID, repo.ComponentInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-original-engine"}, Kind: "part", Origin: garage.OriginFactory,
		OriginalHostID: &chassis.ID, Source: "Fixture prior-owner report", Confidence: reportedClaim,
		PriorUsage: []repo.ComponentPriorUsage{{Measure: "Estimated engine time", Dimension: garage.Duration, Value: "200", Unit: "h"}},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveComponent(sc, replacement.ID, repo.ComponentInput{ServiceCommand: repo.ServiceCommand{RequestKey: "m13-replacement-engine"},
		Kind: "part", Origin: garage.OriginReplacement, Confidence: testServiceUnknown}, usageTestNow)
	require.NoError(t, err)
	role, err := g.SaveEquipmentRole(sc, chassis.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "m13-engine-role"},
		Name: "Installed engine", Component: "engine"}, usageTestNow)
	require.NoError(t, err)
	meter := wheelCounter(t, f, sc, chassis.ID, "mi")
	reading := wheelOdometer(t, f, sc, chassis.ID, meter, "2024-09-01", "99980")
	fit, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-observe-old-engine", Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: old.ID, HostID: &chassis.ID, RoleID: &role.ID, Observed: true,
			At: garage.UsagePoint{Date: "2024-09-01", Order: 1}, FitReadings: []repo.InstallationReadingInput{reading}},
	}}, false, usageTestNow)
	require.NoError(t, err)
	roll := testCounterReading(chassis.ID, meter.ID, "2025-01-02", "25", "mi", "m13-swap-chassis-rollover")
	roll.Update.Transition = &garage.CounterTransition{Kind: garage.Rollover, Capacity: "100000", Unit: "mi"}
	chassisReading, err := g.RecordReading(sc, roll, usageTestNow)
	require.NoError(t, err)
	boundary := []repo.InstallationReadingInput{{MeterID: meter.ID, ReadingID: chassisReading.ID}}
	at := garage.UsagePoint{Date: "2025-01-02", Order: 1}
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-swap-engine", Changes: []repo.InstallationChangeInput{
		{Kind: garage.RemovePart, PartID: old.ID, InstallationID: &fit.Changes[0].ID, ExpectedRevision: fit.Changes[0].Revision, At: at, RemovalReadings: boundary},
		{Kind: garage.FitPart, PartID: replacement.ID, HostID: &chassis.ID, RoleID: &role.ID, At: at, FitReadings: boundary},
	}}, false, usageTestNow)
	require.NoError(t, err)
}

func verifyM13EngineSwap(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	chassis := releaseFindItem(t, f, sc, m13EngineChassis)
	parts, err := g.Components(sc, chassis, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, parts.Components, 1)
	original := parts.Components[0]
	require.Equal(t, m13OldEngine, original.Name)
	require.Equal(t, garage.OriginFactory, original.Origin)
	require.Equal(t, reportedClaim, original.Confidence)
	require.Equal(t, &chassis, original.OriginalHostID)
	require.Nil(t, original.CurrentHostID)
	require.NotNil(t, original.Location)
	require.Equal(t, m13EngineShelf, original.Location.Name)
	require.Len(t, original.PriorUsage, 1)
	require.False(t, original.PriorUsage[0].Complete)
	require.Equal(t, "200", original.PriorUsage[0].Value)
	replacement := releaseFindItem(t, f, sc, m13NewEngine)
	current, err := f.repos.Garage.Component(sc, sc.GID, replacement)
	require.NoError(t, err)
	require.Equal(t, &chassis, current.CurrentHostID)
	meters, err := g.Meters(sc, chassis, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, meters.Meters, 1)
	mileage, err := g.MeterHistory(sc, chassis, meters.Meters[0].ID, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, mileage.Latest)
	require.Equal(t, "45", mileage.Latest.Known)
}

func verifyM13WinterMotorcycle(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	bike := releaseFindItem(t, f, sc, m13WinterBike)
	g := f.svc.Garage
	visits, err := g.ServiceHistory(sc, bike, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, visits.Visits, 1)
	require.Equal(t, int64(125_000), *visits.Visits[0].TotalMinor)
	lines := visits.Visits[0].Lines
	require.Len(t, lines, 3)
	require.Equal(t, "inspection_recorded", lines[0].Definition.Effect)
	require.Equal(t, "adjustment_completed", lines[1].Definition.Effect)
	require.Equal(t, "component_rebuilt", lines[2].Definition.Effect)
	for _, period := range []struct {
		now         time.Time
		suppression string
	}{
		{time.Date(2025, 2, 1, 15, 0, 0, 0, time.UTC), "in_storage"},
		{time.Date(2025, 4, 2, 15, 0, 0, 0, time.UTC), ""},
	} {
		snapshot, err := g.ServiceSchedules(sc, bike, period.now)
		require.NoError(t, err)
		require.Len(t, snapshot.Statuses, 1)
		status := snapshot.Statuses[0]
		require.Equal(t, period.suppression, status.Suppression)
		require.Equal(t, garage.ScheduleOverdue, status.Calendar.State)
		require.Equal(t, "2024-12-05", status.Calendar.Due.Earliest)
	}
}

func seedM13ForkHours(t *testing.T, f garageFixture, sc Context, first, second uuid.UUID) ([]repo.InstallationReadingInput, []repo.InstallationReadingInput, []repo.InstallationReadingInput) {
	t.Helper()
	settings := repo.MeterSettings{Name: m13RidingHours, Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h"}
	newMeter := func(host uuid.UUID) repo.MeterSummary {
		meter, err := f.svc.Garage.SaveMeter(sc, host, uuid.Nil, repo.MeterUpdate{RequestKey: uuid.NewString(), MeterSettings: settings}, usageTestNow)
		require.NoError(t, err)
		return meter
	}
	firstMeter, secondMeter := newMeter(first), newMeter(second)
	fit := wheelOdometer(t, f, sc, first, firstMeter, "2024-07-01", "100")
	remove := wheelOdometer(t, f, sc, first, firstMeter, "2025-07-01", "130")
	refit := wheelOdometer(t, f, sc, second, secondMeter, "2025-07-01", "200")
	wheelOdometer(t, f, sc, second, secondMeter, "2025-07-15", "212")
	return []repo.InstallationReadingInput{fit}, []repo.InstallationReadingInput{remove}, []repo.InstallationReadingInput{refit}
}

func seedM13ForkService(t *testing.T, f garageFixture, sc Context, part, host, role uuid.UUID, transfer repo.InstallationActionView) {
	t.Helper()
	g := f.svc.Garage
	var fitted uuid.UUID
	for _, install := range transfer.Changes {
		if install.HostID == host && install.End == nil {
			fitted = install.ID
		}
	}
	require.NotEqual(t, uuid.Nil, fitted)
	const operation = "suspension_fork.service"
	line := serviceLine(operation, nil)
	line.RoleID = &role
	line.PhysicalTarget = &repo.ServiceComponentTarget{PartID: part, InstallationID: &fitted}
	visit := ownershipVisit("Service transferred fork", "usd", 9500)
	visit.Date, visit.RequestKey, visit.Lines = "2025-07-16", "m13-service-fork", []repo.ServiceLineInput{line}
	_, err := g.SaveServiceVisit(sc, host, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
}

func seedM13StoredHub(t *testing.T, f garageFixture, sc Context, bike uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	wheel := releaseFindItem(t, f, sc, "Gravel rear wheel")
	shelf := releaseFindItem(t, f, sc, m13EngineShelf)
	original, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: m13OriginalHub, ParentID: shelf, Quantity: 1})
	require.NoError(t, err)
	replacement := newGaragePartItem(t, f, sc, m13ReplacementHub, 1)
	role, err := g.SaveEquipmentRole(sc, wheel, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-hub-role"},
		Name:           "Rear hub", Component: "wheel_hub", Position: "rear",
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveComponent(sc, original.ID, repo.ComponentInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-original-hub"}, Kind: "part", Origin: garage.OriginFactory,
		OriginalHostID: &bike, Confidence: reportedClaim, Source: "Fixture build notes",
	}, usageTestNow)
	require.NoError(t, err)
	first, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-fit-hub", Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: original.ID, HostID: &wheel, RoleID: &role.ID, At: garage.UsagePoint{Date: "2025-03-01", Order: 1}},
	}}, false, usageTestNow)
	require.NoError(t, err)
	start := first.Changes[0]
	replaceAt := garage.UsagePoint{Date: "2025-03-02", Order: 2}
	replaced, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-replace-hub", Changes: []repo.InstallationChangeInput{
		{Kind: garage.RemovePart, PartID: original.ID, InstallationID: &start.ID, ExpectedRevision: start.Revision, At: replaceAt},
		{Kind: garage.FitPart, PartID: replacement.ID, HostID: &wheel, RoleID: &role.ID, At: replaceAt},
	}}, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, replaced.Changes, 2)
	var active repo.InstallationView
	for _, change := range replaced.Changes {
		if change.PartID == replacement.ID && change.End == nil {
			active = change
		}
	}
	require.NotEqual(t, uuid.Nil, active.ID)
	alternate := releaseFindItem(t, f, sc, "Alternate bicycle wheels")
	move := repo.InstallationChangeInput{Kind: garage.FitPart, PartID: replacement.ID, HostID: &alternate, At: garage.UsagePoint{Date: "2025-03-06", Order: 1}}
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-overlap-hub", Changes: []repo.InstallationChangeInput{move}}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
	move.Kind, move.InstallationID, move.ExpectedRevision = garage.TransferPart, &active.ID, active.Revision
	mistake, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-mistaken-hub", Changes: []repo.InstallationChangeInput{move}}, false, usageTestNow)
	require.NoError(t, err)
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "m13-undo-hub", UndoOfID: mistake.ID, Reason: "Fixture corrected host"}, false, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveCompatibility(sc, replacement.ID, uuid.Nil, repo.CompatibilityInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-unresolved-standard"}, HostID: wheel, RoleID: role.ID,
		State: garage.FitUnknown, Source: "owner", Reference: "Conflicting donor notes", Constraints: "Axle spacing is unverified",
	}, usageTestNow)
	require.NoError(t, err)
	project, err := g.SaveRestorationProject(sc, bike, uuid.Nil, repo.RestorationProjectInput{
		IssueRequest: repo.IssueRequest{RequestKey: "m13-mixed-bicycle"}, Name: "Restore mixed-build bicycle", Status: "active",
		PrivateNotes: m13PrivateNote, BudgetMinor: new(int64(22_000)),
	}, usageTestNow)
	require.NoError(t, err)
	file, err := f.repos.Attachments.Create(sc, original.ID, repo.ItemCreateAttachment{
		Title: m13HubEvidence, Content: strings.NewReader(m13HubBytes),
	}, attachment.TypePhoto, false)
	require.NoError(t, err)
	_, err = g.SaveRestorationTask(sc, bike, project.ID, uuid.Nil, repo.RestorationTaskInput{
		IssueRequest: repo.IssueRequest{RequestKey: "m13-preserve-hub"}, Name: "Store original rear hub",
		Position: 1, Phase: m13Storage, Status: "completed", Progress: 100, PartID: &original.ID, LocationID: &shelf,
		Reversal: "Refit the identified original if needed", Evidence: []repo.EvidenceLink{{AttachmentID: file.ID, Kind: "before"}},
	}, usageTestNow)
	require.NoError(t, err)
}

func verifyM13StoredHub(t *testing.T, f garageFixture, sc Context, bike uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	profile, err := g.Vehicle(sc, bike, false, false)
	require.NoError(t, err)
	require.Nil(t, profile.ModelYear)
	wheel := releaseFindItem(t, f, sc, "Gravel rear wheel")
	original := releaseFindItem(t, f, sc, m13OriginalHub)
	replacement := releaseFindItem(t, f, sc, m13ReplacementHub)
	history, err := g.Installations(sc, original, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, history.Installations, 1)
	removed := history.Installations[0]
	require.Equal(t, wheel, removed.HostID)
	require.NotNil(t, removed.End)
	require.Equal(t, "2025-03-02", removed.End.Date)
	history, err = g.Installations(sc, replacement, uuid.Nil, 10)
	require.NoError(t, err)
	active := 0
	undone := 0
	for _, row := range history.Installations {
		switch {
		case row.Voided:
			undone++
		case row.End == nil:
			active++
			require.Equal(t, wheel, row.HostID)
			require.Equal(t, removed.RoleID, row.RoleID)
		}
	}
	require.Equal(t, 1, active)
	require.Equal(t, 1, undone)
	compatibility, err := g.ComponentCompatibility(sc, replacement, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, compatibility.Evidence, 1)
	require.Equal(t, garage.FitUnknown, compatibility.Evidence[0].State)
	require.Equal(t, removed.RoleID, &compatibility.Evidence[0].RoleID)

	projects, err := g.RestorationProjects(sc, bike, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, projects.Projects, 1)
	project, err := g.RestorationProject(sc, bike, projects.Projects[0].ID)
	require.NoError(t, err)
	require.Equal(t, int64(22_000), *project.BudgetMinor)
	require.Len(t, project.Tasks, 1)
	task := project.Tasks[0]
	require.Equal(t, &original, task.PartID)
	shelf := releaseFindItem(t, f, sc, m13EngineShelf)
	require.Equal(t, &shelf, task.LocationID)
	require.Len(t, task.Evidence, 1)
	file, err := f.client.Attachment.Get(sc, task.Evidence[0].AttachmentID)
	require.NoError(t, err)
	require.Equal(t, m13HubEvidence, file.Title)
	path, err := f.repos.Attachments.AttachmentBlobKey(sc.GID, file.Path, file.MimeType)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = bucket.Close() })
	data, err := bucket.ReadAll(sc, path)
	require.NoError(t, err)
	require.Equal(t, m13HubBytes, string(data))
}

func seedM13ForkInterval(t *testing.T, f garageFixture, sc Context, part uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	mounted, err := g.ComponentUsage(sc, part, garage.Duration, m13RidingHours, "h", usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "42", mounted.Known)
	require.Nil(t, mounted.Prior)

	// Schedules can use a direct component meter. Record the confirmed
	// installed usage since the first fit as a separate owner observation.
	meter, err := g.SaveMeter(sc, part, uuid.Nil, repo.MeterUpdate{
		RequestKey: "m13-fork-maintenance-meter",
		MeterSettings: repo.MeterSettings{Name: "Confirmed hours since first observed fit", Dimension: garage.Duration,
			Mode: garage.Counter, DisplayUnit: "h", PriorKnown: true},
	}, usageTestNow)
	require.NoError(t, err)
	const firstFit = "2024-07-01"
	baseline, err := g.RecordReading(sc, testCounterReading(part, meter.ID, firstFit, "0", "h", "m13-fork-meter-start"), usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(part, meter.ID, "2025-07-15", mounted.Known, "h", "m13-fork-confirm-usage"), usageTestNow)
	require.NoError(t, err)
	plan, err := g.SaveSchedulePlan(sc, part, uuid.Nil, repo.SchedulePlanUpdate{
		RequestKey: "m13-fork-plan", SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Fork service", Basis: garage.ServicePlanPreventive, Enabled: true},
	}, usageTestNow)
	require.NoError(t, err)
	definition, ok := garage.BuiltinOperation("suspension_fork.service")
	require.True(t, ok)
	_, err = g.SaveScheduleRule(sc, part, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{
		RequestKey: "m13-fork-rule",
		ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: "50-hour fork service", Confirmed: true, OperationRevision: definition.Revision,
			Target: garage.ServiceTarget{Operation: definition.Key, Effect: definition.Effect}, Mode: string(garage.ServiceRolling),
			Baseline: garage.ServiceDateRange{Earliest: firstFit, Latest: firstFit},
			Limits:   []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Amount: "50", Unit: "h", MeterID: &meter.ID, BaselineReading: &baseline.ID}},
		},
	}, usageTestNow)
	require.NoError(t, err)
}

const (
	m13SeasonalCar      = "Fixture insured automobile"
	m13SeasonalTire     = "Fixture seasonal tire"
	m13SeasonalFirstFit = "2025-01-01"
	m13InsuredValue     = 4800.0
)

func seedM13SeasonalTires(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	car := newGaragePartItem(t, f, sc, m13SeasonalCar, 1)
	_, err := f.repos.Entities.UpdateByGroup(sc, sc.GID, repo.EntityUpdate{
		ID: car.ID, Name: car.Name, Quantity: 1, PurchasePrice: 6000, EstimatedMarketValue: new(m13InsuredValue), Insured: true,
	})
	require.NoError(t, err)
	registerWheelVehicle(t, f, sc, car.ID, catalogAutomobile)
	_, err = g.SaveGarageCoverage(sc, car.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m13-active-warranty"},
		GarageCoverageFields: repo.GarageCoverageFields{Name: "Fixture active car warranty", Kind: "extended",
			WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2027-02-05"}},
	}, usageTestNow)
	require.NoError(t, err)
	set := wheelFixture(t, f, sc, "Fixture winter set", garage.WheelSpec{Kind: garage.WheelSetKind, Layout: "four"}, nil)
	tire := wheelFixture(t, f, sc, m13SeasonalTire, garage.WheelSpec{Kind: garage.TireKind, Size: "Fixture size"}, nil)
	meter := wheelCounter(t, f, sc, car.ID, "mi")
	fit := wheelFit(set.ItemID, car.ID, "", m13SeasonalFirstFit, 1)
	fit.FitReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, sc, car.ID, meter, fit.At.Date, "10000")}
	first := saveWheelFit(t, f, sc, fit, wheelFit(tire.ItemID, set.ItemID, "rear_left", fit.At.Date, 1))
	remove := wheelRemove(wheelActionPart(t, first, set.ItemID), "2025-03-01", 1)
	remove.RemovalReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, sc, car.ID, meter, remove.At.Date, "13000")}
	saveWheelFit(t, f, sc, remove)
	refit := wheelFit(set.ItemID, car.ID, "", "2025-11-01", 1)
	refit.FitReadings = []repo.InstallationReadingInput{wheelOdometer(t, f, sc, car.ID, meter, refit.At.Date, "20000")}
	saveWheelFit(t, f, sc, refit)
	wheelOdometer(t, f, sc, car.ID, meter, "2025-12-01", "21000")
}

func seedM13CatalogRevision(t *testing.T, f garageFixture, sc Context, bike uuid.UUID) {
	t.Helper()
	const makeName, model, generation, key = "Fixture Cycles", "Gravel", "Mixed-build frame", "local.fixture-frame-inspection"
	_, err := f.repos.Entities.UpdateByGroup(sc, sc.GID, repo.EntityUpdate{
		ID: bike, Name: m13Bicycle, Quantity: 1, Manufacturer: makeName, ModelNumber: model,
	})
	require.NoError(t, err)
	initial, err := f.svc.Garage.Vehicle(sc, bike, false, false)
	require.NoError(t, err)
	require.NotNil(t, initial.Profile)
	_, err = f.svc.Garage.SaveVehicle(sc, bike, repo.VehicleUpdate{
		Kind: catalogBicycle, RequestKey: "m13-confirm-frame", ExpectedRevision: initial.Profile.Revision,
		VehicleDescription: repo.VehicleDescription{Market: "US", Generation: generation}, Capabilities: &initial.Profile.Capabilities,
	}, usageTestNow)
	require.NoError(t, err)
	localCatalog := func(revision int, months string) *GarageService {
		const unit = "month"
		source := catalog.Rule{
			Key: key, Revision: revision, Operation: "drivetrain.inspect", OperationRevision: 1,
			Effect: catalogInspectionEffect, Mode: string(garage.ServiceRolling),
			Applies: catalog.Scope{Kind: catalogBicycle, Make: makeName, Model: model, Market: "US",
				Profile: map[string]string{"generation": generation}},
			Limits: []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: months, Unit: unit}}}},
			Sources: []catalog.FactSource{{Publisher: "Fixture shop", Document: "Frame inspection", Edition: months,
				URL: testCatalogSourceURL, Locator: "Frame identification and inspection"}},
		}
		bundle := catalog.Bundle{Schema: 1, Version: months, Namespace: catalog.LocalNamespace, Rules: []catalog.Rule{source}, Identities: []catalog.Identity{}}
		return New(f.repos, WithScheduleCatalog(loadTestCatalog(t, bundle))).Garage
	}
	first := localCatalog(1, "2")
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	candidates, err := first.CatalogMatches(sc, bike, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	require.Len(t, candidates.Matches, 1)
	adopt := repo.CatalogAdoptionInput{
		CatalogMatchInput: match, CatalogHash: candidates.CatalogHash, NewPlanName: "Confirmed frame inspection", RequestKey: "m13-attach-frame-catalog",
		Selections: []repo.CatalogSelection{{Key: key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay},
			Limits: []repo.CatalogLimitChoice{{Variant: catalogRepeat, Override: &repo.CatalogLimitOverride{Months: 3}}}}},
	}
	preview, err := first.PreviewCatalog(sc, bike, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	adopt.PreviewToken = preview.Token
	_, err = first.AdoptCatalog(sc, bike, uuid.Nil, adopt, usageTestNow)
	require.NoError(t, err)
	current, err := first.ServiceSchedules(sc, bike, usageTestNow)
	require.NoError(t, err)
	require.Len(t, current.Plans, 1)
	require.Len(t, current.Plans[0].Rules, 1)
	plan, rule := current.Plans[0], current.Plans[0].Rules[0]
	second := localCatalog(2, "4")
	candidates, err = second.CatalogMatches(sc, bike, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	update := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: candidates.CatalogHash, PlanID: &plan.ID,
		ExpectedPlanRevision: plan.Revision, RequestKey: "m13-update-frame-catalog",
		Selections: []repo.CatalogSelection{{Key: key, RuleID: &rule.ID, ExpectedRevision: rule.Revision}},
	}
	preview, err = second.PreviewCatalog(sc, bike, uuid.Nil, update, usageTestNow)
	require.NoError(t, err)
	update.PreviewToken = preview.Token
	_, err = second.AdoptCatalog(sc, bike, uuid.Nil, update, usageTestNow)
	require.NoError(t, err)
}

func verifyM13CatalogRevision(t *testing.T, f garageFixture, sc Context, bike uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	schedules, err := g.ServiceSchedules(sc, bike, usageTestNow)
	require.NoError(t, err)
	require.Len(t, schedules.Plans, 1)
	plan := schedules.Plans[0]
	require.Len(t, plan.Rules, 1)
	rule := plan.Rules[0]
	require.NotNil(t, rule.CatalogSource)
	require.Equal(t, 2, rule.CatalogSource.Rule.Revision)
	require.Equal(t, 4, rule.Limits[0].SourceMonths)
	require.Equal(t, 3, rule.Limits[0].Months)
	revisions, err := g.ScheduleRuleRevisions(sc, bike, plan.ID, rule.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, revisions.Rules, 2)
	require.Equal(t, 1, revisions.Rules[1].CatalogSource.Rule.Revision)
}
