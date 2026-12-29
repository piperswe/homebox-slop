package services

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulelimit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	testCatalogSourceURL     = "https://example.test/local"
	testGarageFront          = "front"
	testGarageBrakePad       = "brake_pad"
	testCatalogObserved      = "observed"
	catalogPreviousMigration = 20261231000008
	catalogBaselineDay       = "2026-01-01"
	catalogRepeat            = "subsequent"
	catalogBicycle           = "bicycle"
	catalogAutomobile        = "automobile"
	catalogInspectionEffect  = "inspection_recorded"
)

func TestCatalogLimitValidationBeforeDatabase(t *testing.T) {
	// Both entry points reject malformed variants before acquiring storage.
	var service GarageService
	var repository repo.GarageRepository
	ctx := Context{Context: context.Background()}
	item, plan := uuid.New(), uuid.New()
	variants := []repo.CatalogLimitChoice{{Variant: "initial"}, {Variant: catalogRepeat}, {Variant: "severe_initial"}, {Variant: "severe_subsequent"}}
	valid := repo.CatalogAdoptionInput{Selections: []repo.CatalogSelection{{Limits: variants}}}
	require.NoError(t, valid.ValidateSelections())
	for _, limits := range [][]repo.CatalogLimitChoice{
		append(variants, variants[0]),
		{variants[0], variants[0]},
		{{Variant: "unexpected"}},
	} {
		in := repo.CatalogAdoptionInput{Selections: []repo.CatalogSelection{{Limits: limits}}}
		_, err := service.PreviewCatalog(ctx, item, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, catalog.ErrInput)
		_, err = service.AdoptCatalog(ctx, item, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, catalog.ErrInput)
		_, err = repository.PreviewCatalog(ctx, ctx.GID, item, plan, nil, in, usageTestNow)
		require.ErrorIs(t, err, garage.ErrServiceInterval)
		_, err = repository.AdoptCatalog(ctx, nil, ctx.GID, item, plan, nil, in, usageTestNow)
		require.ErrorIs(t, err, garage.ErrServiceInterval)
	}
}

func TestCatalogAdoptionProjectionBudget(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { testCatalogAdoptionBudget(t, dialect) })
	}
}

func testCatalogAdoptionBudget(t *testing.T, dialect string) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	sc, item := usageFixture(t, f)
	_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("Fixture Cycles").SetModelNumber("Road").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	_, err = f.svc.Garage.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "budget-profile",
		VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	bundle := catalog.Bundle{Schema: 1, Version: "1", Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}}
	var selections []repo.CatalogSelection
	for _, operation := range []string{scheduleInspectKey, "drivetrain.inspect"} {
		key := "local.budget." + operation
		bundle.Rules = append(bundle.Rules, catalog.Rule{Key: key, Revision: 1, Operation: operation, OperationRevision: 1, Effect: catalogInspectionEffect, Mode: string(garage.ServiceRolling),
			Applies: catalog.Scope{Kind: catalogBicycle, Make: "Fixture Cycles", Model: "Road", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
			Limits:  []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: "6", Unit: "month"}}}},
			Sources: []catalog.FactSource{{Publisher: "Fixture Shop", Document: "Budget test", Edition: "1", URL: "https://example.test/local", Locator: "Inspection"}}})
		selections = append(selections, repo.CatalogSelection{Key: key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay}})
	}
	g := New(f.repos, WithScheduleCatalog(loadTestCatalog(t, bundle))).Garage
	plan, err := g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{RequestKey: "budget-plan",
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Budget test", Basis: garage.ServicePlanTrack, Enabled: true}}, usageTestNow)
	require.NoError(t, err)
	const trackContext = "track"
	var lastContext uuid.UUID
	for _, sessions := range []int{100, 5} {
		key := fmt.Sprintf("event-%d", sessions)
		added, err := g.SaveScheduleContext(sc, item.ID, uuid.Nil, repo.ScheduleContextUpdate{RequestKey: key,
			ScheduleContextSettings: repo.ScheduleContextSettings{Kind: trackContext, Name: key, Date: scheduleEventDay, TimeZone: scheduleTestZone, SessionCount: sessions}}, usageTestNow)
		require.NoError(t, err)
		lastContext = added.ID
	}
	addRule := func(n int, mode garage.ServiceTaskPhase, limits []repo.ScheduleLimitSettings) {
		t.Helper()
		key := fmt.Sprintf("budget-rule-%d", n)
		_, err := g.SaveScheduleRule(sc, item.ID, plan.ID, uuid.Nil, repo.ScheduleRuleUpdate{RequestKey: key,
			ScheduleRuleDefinition: repo.ScheduleRuleDefinition{Name: key, Mode: string(mode), Target: garage.ServiceTarget{Operation: scheduleInspectKey, Effect: scheduleInspectEffect},
				OperationRevision: 1, Confirmed: true, Limits: limits}}, usageTestNow)
		require.NoError(t, err)
	}
	for n := range 19 {
		addRule(n, garage.ServiceEventPreSession, nil)
	}
	limits := []repo.ScheduleLimitSettings{{Variant: catalogRepeat, Months: 6}}
	for n := 19; n < 22; n++ {
		addRule(n, garage.ServiceTaskPhase(garage.ServiceRolling), limits)
	}
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	matched, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matched.CatalogHash, NewPlanName: "Catalog recommendations", RequestKey: "adopt-at-budget", Selections: selections}
	const evidenceKey = "catalog-budget-basis"
	const evidenceDay = "2026-06-01"
	historical, err := g.SaveHistoricalService(sc, item.ID, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: evidenceKey}, Title: "Original inspection record",
		HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: evidenceDay, DateTo: evidenceDay},
		ServiceCost:    garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
		Confidence:     verifiedServiceEvidence, Provenance: "service_book",
		Lines: []repo.ServiceLineInput{{OperationKey: scheduleInspectKey, OperationRevision: 1}},
	}, usageTestNow)
	require.NoError(t, err)
	preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Len(t, preview.Changes, 2)
	require.NoError(t, f.client.HistoricalEvent.UpdateOneID(historical.ID).SetTitle("Corrected inspection title").Exec(sc))
	retitled, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, preview.Token, retitled.Token)
	const correctedDay = "2026-06-02"
	require.NoError(t, f.client.HistoricalEvent.UpdateOneID(historical.ID).SetDateFrom(correctedDay).SetDateTo(correctedDay).Exec(sc))
	redated, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, preview.Token, redated.Token)
	preview = redated
	in.PreviewToken = preview.Token

	// Only one of the two selected rules would fit. Preview rolls back both the
	// provisional plan and the first rule, and the earlier token is stale.
	addRule(22, garage.ServiceTaskPhase(garage.ServiceRolling), limits)
	before, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, before.Statuses, 1999)
	_, err = g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	after, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, before.Plans, after.Plans)

	// Simulate a legacy item already beyond its aggregate budget.
	require.NoError(t, f.client.ScheduleContext.UpdateOneID(lastContext).SetSessionCount(6).Exec(sc))
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Empty(t, limited.Statuses)
	_, err = g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	sources, err := f.client.ScheduleCatalogSource.Query().Count(sc)
	require.NoError(t, err)
	require.Zero(t, sources)
}

func TestCatalogAdoptionDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var item repo.EntityOut
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), catalogPreviousMigration, func(f garageFixture) {
				sc, item = usageFixture(t, f)
				// Seed the prior schema before the physical-item guards are available.
				err := f.client.SchedulePlan.Create().SetEntityID(item.ID).SetName("Existing preventive plan").
					SetBasis(string(garage.ServicePlanPreventive)).SetEnabled(true).Exec(sc)
				require.NoError(t, err)
			})
			g := f.svc.Garage
			year := 2026
			update := repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: "catalog-profile", VehicleDescription: repo.VehicleDescription{
				ModelYear: &year, Market: "US", Trim: "base", Powertrain: "gasoline", Drivetrain: "RWD"}}
			_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("BMW").SetModelNumber("M3").Save(repo.FixtureCtx(sc))
			require.NoError(t, err)
			profile, err := g.SaveVehicle(sc, item.ID, update, usageTestNow)
			require.NoError(t, err)
			match := repo.CatalogMatchInput{Duty: catalog.Normal, Answers: map[string]string{"transmission": "manual"}}
			matches, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
			require.NoError(t, err)
			require.Len(t, matches.Matches, 3)
			require.Equal(t, "matched", matches.State)
			other := sc
			groupID, err := f.repos.Groups.GroupCreate(sc, "Other catalog household", sc.UID)
			require.NoError(t, err)
			other.GID = groupID.ID
			_, err = g.CatalogMatches(other, item.ID, uuid.Nil, match, usageTestNow)
			require.Error(t, err)
			meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "catalog-odometer", MeterSettings: repo.MeterSettings{
				Name: testOdometerLabel, Dimension: garage.Distance, DisplayUnit: "mi", Primary: true, Mode: garage.Counter, PriorKnown: true}}, usageTestNow)
			require.NoError(t, err)
			_, err = g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "actual-running-in"},
				Title: "Running-in oil", Date: "2026-05-12", ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
				Lines: []repo.ServiceLineInput{serviceLine("engine_oil.replace", nil)}}, false, usageTestNow)
			require.NoError(t, err)
			var selections []repo.CatalogSelection
			for _, match := range matches.Matches {
				if match.Rule.Operation == "engine_oil_filter.replace" {
					continue
				}
				selections = append(selections, repo.CatalogSelection{Key: match.Rule.Key, BaselinePhase: garage.ServicePhaseInitial,
					Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay}, Limits: []repo.CatalogLimitChoice{{Variant: catalogRepeat, MeterID: &meter.ID,
						BaselineLifetime: "0", Override: &repo.CatalogLimitOverride{Amount: "1100", Unit: "mi"}}}})
			}
			in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "BMW manufacturer", Selections: selections, RequestKey: "catalog-adopt"}
			preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
			require.NoError(t, err)
			require.Len(t, preview.Changes, 2)
			for _, change := range preview.Changes {
				require.Equal(t, "1200", change.New.Limits[0].SourceAmount)
				require.Equal(t, "1100", change.New.Limits[0].Amount)
			}
			before, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, before.Plans, 1)
			_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
			require.ErrorIs(t, err, repo.ErrServiceRevision)
			in.PreviewToken = preview.Token
			applied, err := g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
			require.NoError(t, err)
			otherCatalog := loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: "different", Namespace: "local", Rules: []catalog.Rule{}, Identities: []catalog.Identity{}})
			retry, err := New(f.repos, WithScheduleCatalog(otherCatalog)).Garage.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, applied, retry)
			assertRestoredCatalog(t, f, sc, item)
			update.RequestKey = "correct-profile-year"
			update.ExpectedRevision = profile.Profile.Revision
			update.Capabilities = &profile.Profile.Capabilities
			update.ModelYear = new(2025)
			_, err = g.SaveVehicle(sc, item.ID, update, usageTestNow)
			require.NoError(t, err)
			status, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
			require.NoError(t, err)
			require.Len(t, status.Upcoming, 2)
			for _, entry := range status.Upcoming {
				require.True(t, entry.Actionable)
				require.Empty(t, entry.EarliestDue)
				require.True(t, entry.Reasons[0].ApplicabilityReview)
			}
		})
	}
}

func loadTestCatalog(t *testing.T, bundle catalog.Bundle) *catalog.Catalog {
	t.Helper()
	data, err := json.Marshal(bundle)
	require.NoError(t, err)
	where := filepath.Join(t.TempDir(), "local-catalog.json")
	require.NoError(t, os.WriteFile(where, data, 0o600))
	index, err := catalog.Load(where)
	require.NoError(t, err)
	return index
}

func assertRestoredCatalog(t *testing.T, f garageFixture, sc Context, item repo.EntityOut) {
	t.Helper()
	sc, restored := restoreCatalogArchive(t, f, sc, item, ExportSchemaVersion)
	got, err := f.svc.Garage.ServiceSchedules(sc, restored.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, got.Statuses, 2)
	for _, status := range got.Statuses {
		if status.Target.Operation == "engine_oil.replace" {
			require.Equal(t, garage.ScheduleCompleted, status.State)
		}
	}
	for _, plan := range got.Plans {
		for _, rule := range plan.Rules {
			require.NotNil(t, rule.CatalogSource)
			require.Equal(t, "1100", rule.Limits[0].Amount)
			require.Equal(t, "1200", rule.Limits[0].SourceAmount)
		}
	}
}

func restoreCatalogArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, version int) (Context, *ent.Entity) {
	t.Helper()
	export, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, export.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	if version < ExportSchemaVersion {
		raw = garageArchiveForVersion(t, raw, version)
	}
	dst, err := f.repos.Groups.GroupCreate(sc, "Catalog archive destination", sc.UID)
	require.NoError(t, err)
	key := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), raw, nil))
	job, err := f.repos.Exports.CreateImport(sc, dst.ID, key, int64(len(raw)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, dst.ID, sc.UID, job.ID)
	imported, err := f.repos.Exports.Get(sc, dst.ID, job.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", imported.Status, imported.Error)
	_, err = f.repos.Exports.Delete(sc, sc.GID, export.ID)
	require.NoError(t, err)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	sc.GID = dst.ID
	return sc, restored
}

func TestCatalogReviewAndComponentReplacement(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) { testCatalogObservationReplay(t, dialect) })
	}
}

func testCatalogObservationReplay(t *testing.T, dialect string) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	sc, item := usageFixture(t, f)
	_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("Fixture Cycles").SetModelNumber("Road").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	_, err = f.svc.Garage.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "bike-profile", VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	operation := catalog.Rule{Key: "local.fixture-pad", Revision: 1, Operation: "brake_pad.replace", OperationRevision: 1, Effect: "component_replaced", Mode: "condition",
		Applies: catalog.Scope{Kind: catalogBicycle, Make: "Fixture Cycles", Model: "Road", Market: "US", Years: []int{2024},
			Component: &catalog.Component{Make: "Fixture Brake", Model: "CAL-1", Assembly: "brake_caliper", Positions: []string{testGarageFront, "rear"}}},
		Condition: &catalog.Condition{Signal: "friction material", Comparison: garage.ServiceConditionMinimum, Threshold: &catalog.Value{Amount: "0.5", Unit: "mm"}},
		Sources:   []catalog.FactSource{{Publisher: "Fixture Cycle Shop", Document: "Fixture note", Edition: "1", URL: testCatalogSourceURL, Locator: "Item 1"}}}
	bundle := catalog.Bundle{Schema: 1, Version: "1", Namespace: "local", Rules: []catalog.Rule{operation}, Identities: []catalog.Identity{}}
	g := New(f.repos, WithScheduleCatalog(loadTestCatalog(t, bundle))).Garage
	var selections []repo.CatalogSelection
	var assemblies []uuid.UUID
	for _, position := range []string{testGarageFront, "rear"} {
		assembly, err := g.SaveEquipmentRole(sc, item.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: position + "-assembly"},
			Component: "brake_caliper", Position: position, Name: position + " caliper"}, usageTestNow)
		require.NoError(t, err)
		pad, err := g.SaveEquipmentRole(sc, item.ID, uuid.Nil, repo.EquipmentRoleUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: position + "-pad"},
			Component: testGarageBrakePad, Position: position, Name: position + " pads"}, usageTestNow)
		require.NoError(t, err)
		observe := repo.CatalogObservationUpdate{ObservedOn: "2026-12-16", Make: "Fixture Brake", Model: "CAL-1", Confidence: testCatalogObserved, RequestKey: position + "-inspection"}
		_, err = g.SaveCatalogObservation(sc, item.ID, assembly.ID, observe, usageTestNow)
		require.NoError(t, err)
		assemblies = append(assemblies, assembly.ID)
		selections = append(selections, repo.CatalogSelection{Key: operation.Key, ObservationRoleID: &assembly.ID, RoleID: &pad.ID})
	}
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	matched, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "matched", matched.State)
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matched.CatalogHash, NewPlanName: "Pads", Selections: selections, RequestKey: "adopt-pads"}
	preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, matched.Matches[0].Rule.Limits)
	require.Len(t, preview.Changes, 2)
	for _, change := range preview.Changes {
		require.Empty(t, change.New.Limits)
		require.Equal(t, "0.5", change.New.ConditionThreshold)
	}
	in.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	const initialReplacementDay = "2026-12-17"
	const correctionDay = "2026-12-24"
	logReplacement := func(key, operation string, role *uuid.UUID) repo.ServiceVisit {
		t.Helper()
		visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: key},
			Title: key, Date: initialReplacementDay, ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost},
			Lines: []repo.ServiceLineInput{{OperationKey: operation, OperationRevision: 1, RoleID: role}}}, false, usageTestNow)
		require.NoError(t, err)
		return visit
	}
	assertReview := func(want int) {
		t.Helper()
		out, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		count := 0
		for _, status := range out.Statuses {
			if status.ApplicabilityReview {
				count++
				require.Nil(t, status.Calendar)
				require.Nil(t, status.Usage)
			}
		}
		require.Equal(t, want, count)
	}
	logReplacement("replace front pad", operation.Operation, selections[0].RoleID)
	assertReview(0)
	whole := logReplacement("replace calipers", "brake_caliper.replace", nil)
	front := logReplacement("replace front caliper again", "brake_caliper.replace", &assemblies[0])
	assertReview(2)
	confirm := func(i, revision int, day string, ids ...uuid.UUID) {
		t.Helper()
		_, err := g.SaveCatalogObservation(sc, item.ID, assemblies[i], repo.CatalogObservationUpdate{
			ObservedOn: day, Make: "Fixture Brake", Model: "CAL-1", Confidence: testCatalogObserved, AccountedLineIDs: ids,
			ExpectedRevision: revision, RequestKey: fmt.Sprintf("confirm-%d-%d", i, revision),
		}, usageTestNow)
		require.NoError(t, err)
	}
	assertCandidates := func(want ...repo.CatalogReplacementCandidate) {
		t.Helper()
		snapshot, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
		require.NoError(t, err)
		for _, observation := range snapshot.Observations {
			if observation.RoleID == assemblies[0] {
				require.ElementsMatch(t, want, observation.ConfirmableLines)
				return
			}
		}
		t.Fatal("front catalog observation missing")
	}
	confirm(0, 1, initialReplacementDay, whole.Lines[0].ID)
	assertReview(2)
	confirm(1, 1, initialReplacementDay, whole.Lines[0].ID)
	assertReview(1)
	confirm(0, 2, initialReplacementDay, whole.Lines[0].ID, front.Lines[0].ID)
	assertReview(0)
	wholeCandidate := repo.CatalogReplacementCandidate{LineID: whole.Lines[0].ID, LatestDate: initialReplacementDay}
	frontCandidate := repo.CatalogReplacementCandidate{LineID: front.Lines[0].ID, LatestDate: initialReplacementDay}
	assertCandidates(wholeCandidate, frontCandidate)
	later := logReplacement("same-day replacement recorded after confirmation", "brake_caliper.replace", &assemblies[0])
	assertReview(1)
	laterCandidate := repo.CatalogReplacementCandidate{LineID: later.Lines[0].ID, LatestDate: initialReplacementDay}
	assertCandidates(wholeCandidate, frontCandidate, laterCandidate)
	confirm(0, 3, initialReplacementDay, whole.Lines[0].ID, front.Lines[0].ID, later.Lines[0].ID)
	assertReview(0)
	_, err = g.SaveServiceVisit(sc, item.ID, whole.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "move-caliper-replacement", ExpectedRevision: whole.Revision},
		EditFields:     map[string]bool{"date": true}, Date: correctionDay,
	}, false, usageTestNow)
	require.NoError(t, err)
	assertReview(2)
	wholeCandidate.LatestDate = correctionDay
	assertCandidates(wholeCandidate, frontCandidate, laterCandidate)
	restoredCtx, restoredItem := restoreCatalogArchive(t, f, sc, item, catalogArchiveVersion)
	restored, err := g.ServiceSchedules(restoredCtx, restoredItem.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, restored.Statuses, 2)
	for _, status := range restored.Statuses {
		require.True(t, status.ApplicabilityReview)
	}
	observed, err := g.CatalogMatches(restoredCtx, restoredItem.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	require.Len(t, observed.Observations, 2)
	for _, row := range observed.Observations {
		require.False(t, row.Current)
		require.NotContains(t, row.AccountedLineIDs, whole.Lines[0].ID)
		require.NotEmpty(t, row.ReconfirmLineIDs)
		require.NotContains(t, row.ReconfirmLineIDs, whole.Lines[0].ID)
	}

	historical := repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "historical-caliper"},
		Title:          "Replacement recorded in service book",
		HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: correctionDay, DateTo: correctionDay},
		Confidence:     "verified", Provenance: "service_book",
		ServiceCost: garage.ServiceCost{Payer: "previous_owner", CostKind: scheduleTestCost},
		Lines:       []repo.ServiceLineInput{{RoleID: &assemblies[0], OperationKey: "brake_caliper.replace", OperationRevision: 1}},
	}
	history, err := g.SaveHistoricalService(sc, item.ID, uuid.Nil, historical, usageTestNow)
	require.NoError(t, err)
	confirm(0, 4, correctionDay, whole.Lines[0].ID, history.Lines[0].ID)
	confirm(1, 2, correctionDay, whole.Lines[0].ID)
	assertReview(0)
	historical.Confidence = "reported"
	historical.Lines[0].LineID = &history.Lines[0].ID
	historical.ServiceCommand = repo.ServiceCommand{RequestKey: "correct-confidence", ExpectedRevision: history.Revision}
	_, err = g.SaveHistoricalService(sc, item.ID, history.ID, historical, usageTestNow)
	require.NoError(t, err)
	assertReview(1)
	assertCandidates(wholeCandidate)
	restoredCtx, restoredItem = restoreCatalogArchive(t, f, sc, item, ExportSchemaVersion)
	restored, err = g.ServiceSchedules(restoredCtx, restoredItem.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, restored.Statuses, 2)
	restoredReview := 0
	for _, status := range restored.Statuses {
		if status.ApplicabilityReview {
			restoredReview++
		}
	}
	require.Equal(t, 1, restoredReview)
	confirm(0, 5, correctionDay, whole.Lines[0].ID)
	assertReview(0)

	// These replacement lines affect assembly applicability, even though the
	// schedule targets the pads and does not load them as completions.
	const extraReplacements = 4096 - 4
	replacement, err := f.client.ServiceLine.Get(sc, whole.Lines[0].ID)
	require.NoError(t, err)
	seedCatalogServiceLines(t, f.client, sc, whole.ID, replacement, replacement.Effect, extraReplacements)
	within, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.False(t, within.ProjectionLimited)
	logReplacement("replacement over the projection budget", "brake_caliper.replace", nil)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Independent condition schedule", Quantity: 1})
	require.NoError(t, err)
	seedBudgetConditionRule(t, g, sc, other.ID)
	_, err = g.SaveScheduleCondition(sc, other.ID, uuid.Nil, repo.ScheduleConditionUpdate{
		ScheduleConditionSettings: repo.ScheduleConditionSettings{Signal: budgetConditionSignal, Date: scheduleEventDay, Verified: true, IndicatedDue: true},
		RequestKey:                "independent-condition",
	}, usageTestNow)
	require.NoError(t, err)
	limited, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, limited.ProjectionLimited)
	require.Empty(t, limited.Statuses)
	page, err := g.ServiceUpcoming(sc, uuid.Nil, 5, usageTestNow)
	require.NoError(t, err)
	entries := make(map[uuid.UUID]repo.ServiceUpcomingItem)
	for _, entry := range page.Items {
		entries[entry.ItemID] = entry
	}
	require.True(t, entries[item.ID].ProjectionLimited)
	require.False(t, entries[other.ID].ProjectionLimited)
	require.Len(t, entries[other.ID].Upcoming, 1)
	_, err = g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
	_, err = g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
}

func seedCatalogServiceLines(t *testing.T, client *ent.Client, sc Context, visitID uuid.UUID, source *ent.ServiceLine, effect string, count int) {
	t.Helper()
	for offset := 0; offset < count; offset += 200 {
		batch := make([]*ent.ServiceLineCreate, 0, min(200, count-offset))
		for n := range cap(batch) {
			batch = append(batch, client.ServiceLine.Create().SetVisitID(visitID).SetLineOrder(source.LineOrder+1+offset+n).
				SetOperationKey(source.OperationKey).SetOperationRevision(source.OperationRevision).SetAction(source.Action).
				SetEffect(effect).SetCategory(source.Category).SetDefinition(source.Definition).SetAnswers(source.Answers))
		}
		require.NoError(t, client.ServiceLine.CreateBulk(batch...).Exec(sc))
	}
}

func TestCatalogPreviewsInvalidateWhenServiceEvidenceChanges(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, paused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/applicability_paused_%t", dialect, paused), func(t *testing.T) {
				testCatalogServiceEvidence(t, dialect, paused)
			})
		}
	}
}

func testCatalogServiceEvidence(t *testing.T, dialect string, paused bool) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	sc, item := usageFixture(t, f)
	_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("Fixture Cycles").SetModelNumber("Road").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	profile := repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "history-profile", VehicleDescription: repo.VehicleDescription{Market: "US", Trim: "Original trim", ModelYear: new(2024)}}
	vehicle, err := f.svc.Garage.SaveVehicle(sc, item.ID, profile, usageTestNow)
	require.NoError(t, err)
	rule := catalog.Rule{Key: "local.history-inspection", Revision: 1, Operation: "drivetrain.inspect", OperationRevision: 1,
		Effect: catalogInspectionEffect, Mode: string(garage.ServiceRolling), Applies: catalog.Scope{Kind: catalogBicycle, Make: "Fixture Cycles", Model: "Road", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
		Limits:  []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: "6", Unit: "month"}}}},
		Sources: []catalog.FactSource{{Publisher: "Fixture Shop", Document: "Local inspection", Edition: "1", URL: testCatalogSourceURL, Locator: "Inspection"}},
	}
	g := New(f.repos, WithScheduleCatalog(loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: "1", Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{rule}}))).Garage
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	matches, err := g.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "Tracked inspections", RequestKey: "adopt-inspection",
		Selections: []repo.CatalogSelection{{Key: rule.Key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay}}}}
	if paused {
		preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.NoError(t, err)
		in.PreviewToken = preview.Token
		_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.NoError(t, err)
		profile.Trim, profile.RequestKey = "Corrected trim", "correct-history-profile"
		profile.ExpectedRevision, profile.Capabilities = vehicle.Profile.Revision, &vehicle.Profile.Capabilities
		_, err = g.SaveVehicle(sc, item.ID, profile, usageTestNow)
		require.NoError(t, err)
		saved, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		require.True(t, saved.Statuses[0].ApplicabilityReview)
		for _, kind := range []garage.ServiceDecisionKind{garage.ServiceSkip, garage.ServiceSnooze, garage.ServiceClear} {
			decision := garage.ServiceOccurrenceDecision{Occurrence: saved.Statuses[0].Occurrence, Kind: kind, Reason: "Owner decision"}
			if kind == garage.ServiceSnooze {
				decision.UntilDate = "2027-01-31"
			}
			_, err := g.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{RequestKey: "reject-review-" + string(kind), ServiceOccurrenceDecision: decision}, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInterval)
		}
		plan, adopted := saved.Plans[0], saved.Plans[0].Rules[0]
		in.PlanID, in.ExpectedPlanRevision, in.NewPlanName = &plan.ID, plan.Revision, ""
		in.PreviewToken, in.RequestKey = "", "reconfirm-inspection"
		in.Selections[0] = repo.CatalogSelection{Key: rule.Key, RuleID: &adopted.ID, ExpectedRevision: adopted.Revision}
	}
	preview, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	before := preview.Changes[0].NewStatus[0]
	require.Equal(t, catalogBaselineDay, before.Baseline.Latest)
	completion := "2026-06-15"
	visit, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "completed-inspection"}, Title: "Drivetrain inspection", Date: completion,
		ServiceCost: garage.ServiceCost{Payer: scheduleTestPayer, CostKind: scheduleTestCost}, Lines: []repo.ServiceLineInput{serviceLine(rule.Operation, nil)},
	}, false, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = preview.Token
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	updated, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.NotEqual(t, preview.Token, updated.Token)
	require.Equal(t, completion, updated.Changes[0].NewStatus[0].Baseline.Latest)
	if !paused {
		source, err := f.client.ServiceLine.Get(sc, visit.Lines[0].ID)
		require.NoError(t, err)
		const extraLines = 4096
		seedCatalogServiceLines(t, f.client, sc, visit.ID, source, "other_effect", extraLines)
		unchanged, err := g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, updated.Token, unchanged.Token)
		lines := []predicate.ServiceLine{serviceline.VisitID(visit.ID), serviceline.IDNEQ(source.ID)}
		require.NoError(t, f.client.ServiceLine.Update().Where(lines...).SetEffect(source.Effect).Exec(sc))
		_, err = g.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
		in.PreviewToken = updated.Token
		_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
		stillEmpty, err := g.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		require.Empty(t, stillEmpty.Plans)
		_, err = f.client.ServiceLine.Delete().Where(lines...).Exec(sc)
		require.NoError(t, err)
	}
	in.PreviewToken = updated.Token
	_, err = g.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
}

func TestCatalogUpdateRequiresConsentAndPreservesOverride(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		for _, kind := range []garage.ServiceDecisionKind{garage.ServiceSkip, garage.ServiceSnooze} {
			t.Run(dialect+"/"+string(kind), func(t *testing.T) { testCatalogUpdateCarriesDecision(t, dialect, kind) })
		}
	}
}

func TestCatalogUpdatePreservesExactLifetime(t *testing.T) {
	const fixtureMake = "Fixture workshop"
	const operation = "drivetrain.inspect"
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			for _, tc := range []struct {
				dimension             garage.Dimension
				oldUnit, newUnit      string
				oldInput, echo, exact string
			}{
				{garage.Distance, "mi", "km", "1000", "1609.344", "201168/125"},
				{garage.Duration, "min", "h", "1", "0.016667", "1/60"},
			} {
				t.Run(string(tc.dimension), func(t *testing.T) {
					sc, item := usageFixture(t, f)
					_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer(fixtureMake).SetModelNumber("Road").Save(repo.FixtureCtx(sc))
					require.NoError(t, err)
					_, err = f.svc.Garage.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "lifetime-profile",
						VehicleDescription: repo.VehicleDescription{Market: "US", ModelYear: new(2024)}}, usageTestNow)
					require.NoError(t, err)
					meter, err := f.svc.Garage.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "lifetime-meter", MeterSettings: repo.MeterSettings{
						Name: "Lifetime", Dimension: tc.dimension, DisplayUnit: tc.oldUnit, Mode: garage.Counter, PriorKnown: true}}, usageTestNow)
					require.NoError(t, err)
					makeService := func(revision int, unit string) *GarageService {
						index := loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: unit, Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{{
							Key: "local.lifetime", Revision: revision, Operation: operation, OperationRevision: 1, Effect: catalogInspectionEffect, Mode: string(garage.ServiceRolling),
							Applies: catalog.Scope{Kind: catalogBicycle, Make: fixtureMake, Model: "Road", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
							Limits:  []catalog.Limit{{Variant: catalogRepeat, Dimension: tc.dimension, Usage: []catalog.Value{{Amount: "2000", Unit: unit}}}},
							Sources: []catalog.FactSource{{Publisher: "Fixture Shop", Document: "Local inspection", Edition: unit, URL: testCatalogSourceURL, Locator: "Lifetime"}},
						}}})
						return New(f.repos, WithScheduleCatalog(index)).Garage
					}
					old, updated := makeService(1, tc.oldUnit), makeService(2, tc.newUnit)
					match := repo.CatalogMatchInput{Duty: catalog.Normal}
					matches, err := old.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
					require.NoError(t, err)
					in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "Lifetime service", RequestKey: "lifetime-adopt",
						Selections: []repo.CatalogSelection{{Key: "local.lifetime", Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay},
							Limits: []repo.CatalogLimitChoice{{Variant: catalogRepeat, MeterID: &meter.ID, BaselineLifetime: tc.oldInput}}}}}
					preview, err := old.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.NoError(t, err)
					in.PreviewToken = preview.Token
					saved, err := old.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.NoError(t, err)
					later, err := updated.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
					require.NoError(t, err)
					current, err := old.ServiceSchedules(sc, item.ID, usageTestNow)
					require.NoError(t, err)
					plan := current.Plans[0]
					rule := plan.Rules[0]
					in = repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: later.CatalogHash, PlanID: &saved.ID, ExpectedPlanRevision: plan.Revision,
						RequestKey: "lifetime-update", Selections: []repo.CatalogSelection{{Key: "local.lifetime", RuleID: &rule.ID, ExpectedRevision: rule.Revision,
							Limits: []repo.CatalogLimitChoice{{Variant: catalogRepeat}}}}}
					preview, err = updated.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.NoError(t, err)
					require.Equal(t, tc.echo, preview.Changes[0].New.Limits[0].BaselineTotal)
					in.PreviewToken = preview.Token
					in.Selections[0].Limits[0].BaselineLifetime = tc.echo
					_, err = updated.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.ErrorIs(t, err, repo.ErrServiceRevision)
					echoPreview, err := updated.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.NoError(t, err)
					change := "1609.345"
					if tc.dimension == garage.Duration {
						change = "0.02"
					}
					in.Selections[0].Limits[0].BaselineLifetime = change
					_, err = updated.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.ErrorIs(t, err, catalog.ErrInput)
					in.Selections[0].Limits[0].BaselineLifetime, in.PreviewToken = tc.echo, echoPreview.Token
					saved, err = updated.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
					require.NoError(t, err)
					assertBaseline := func(ctx Context, got repo.ScheduleRuleView) {
						t.Helper()
						stored, err := f.client.ScheduleRuleLimit.Query().Where(schedulerulelimit.ScheduleRevisionID(got.RevisionID)).Only(ctx)
						require.NoError(t, err)
						require.Equal(t, tc.exact, stored.BaselineLifetime)
						require.Equal(t, tc.echo, got.Limits[0].BaselineTotal)
					}
					revisions, err := updated.ScheduleRuleRevisions(sc, item.ID, saved.ID, rule.ID, 0, 10)
					require.NoError(t, err)
					assertBaseline(sc, revisions.Rules[0])
					dest, restoredItem := restoreCatalogArchive(t, f, sc, item, ExportSchemaVersion)
					restored, err := updated.ServiceSchedules(dest, restoredItem.ID, usageTestNow)
					require.NoError(t, err)
					assertBaseline(dest, restored.Plans[0].Rules[0])
				})
			}
		})
	}
}

func testCatalogUpdateCarriesDecision(t *testing.T, dialect string, kind garage.ServiceDecisionKind) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	sc, item := usageFixture(t, f)
	_, err := f.client.Entity.UpdateOneID(item.ID).SetManufacturer("Fixture Cycles").SetModelNumber("Road").Save(repo.FixtureCtx(sc))
	require.NoError(t, err)
	profile, err := f.svc.Garage.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "update-profile", VehicleDescription: repo.VehicleDescription{Market: "US", Trim: "Original trim label", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	index := func(revision int, threshold string) *catalog.Catalog {
		return loadTestCatalog(t, catalog.Bundle{Schema: 1, Version: threshold, Namespace: catalog.LocalNamespace, Identities: []catalog.Identity{}, Rules: []catalog.Rule{{
			Key: "local.first-inspection", Revision: revision, Operation: "drivetrain.inspect", OperationRevision: 1, Effect: catalogInspectionEffect, Mode: "once",
			Applies: catalog.Scope{Kind: catalogBicycle, Make: "Fixture Cycles", Model: "Road", Market: "US", Years: []int{2024}, Duty: catalog.Normal},
			Limits:  []catalog.Limit{{Variant: catalogRepeat, Calendar: []catalog.Value{{Amount: threshold, Unit: "month"}}}},
			Sources: []catalog.FactSource{{Publisher: "Fixture Shop", Document: "Local inspection", Edition: threshold, URL: testCatalogSourceURL, Locator: "First inspection"}},
		}}})
	}
	old := New(f.repos, WithScheduleCatalog(index(1, "2"))).Garage
	newService := New(f.repos, WithScheduleCatalog(index(2, "4"))).Garage
	match := repo.CatalogMatchInput{Duty: catalog.Normal}
	matches, err := old.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	in := repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: matches.CatalogHash, NewPlanName: "First inspection", RequestKey: "first-inspection",
		Selections: []repo.CatalogSelection{{Key: matches.Matches[0].Rule.Key, Baseline: garage.ServiceDateRange{Earliest: catalogBaselineDay, Latest: catalogBaselineDay},
			BaselinePhase: garage.ServicePhaseInitial, Limits: []repo.CatalogLimitChoice{{Variant: catalogRepeat, Override: &repo.CatalogLimitOverride{Months: 3}}}}}}
	preview, err := old.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = preview.Token
	saved, err := old.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	current, err := old.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	decision := garage.ServiceOccurrenceDecision{Occurrence: current.Statuses[0].Occurrence, Kind: kind, Reason: "Owner decision"}
	if kind == garage.ServiceSnooze {
		decision.UntilDate = "2027-01-31"
	}
	_, err = old.ApplyScheduleDecision(sc, item.ID, repo.ScheduleDecisionUpdate{RequestKey: "defer-first", ServiceOccurrenceDecision: decision}, usageTestNow)
	require.NoError(t, err)
	_, err = old.SaveVehicle(sc, item.ID, repo.VehicleUpdate{Kind: catalogBicycle, RequestKey: "correct-trim", ExpectedRevision: profile.Profile.Revision, Capabilities: &profile.Profile.Capabilities,
		VehicleDescription: repo.VehicleDescription{Market: "US", Trim: "Corrected trim label", ModelYear: new(2024)}}, usageTestNow)
	require.NoError(t, err)
	review, err := old.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.True(t, review.Statuses[0].ApplicabilityReview)
	later, err := newService.CatalogMatches(sc, item.ID, uuid.Nil, match, usageTestNow)
	require.NoError(t, err)
	previous := current.Plans[0].Rules[0]
	in = repo.CatalogAdoptionInput{CatalogMatchInput: match, CatalogHash: later.CatalogHash, PlanID: &saved.ID, ExpectedPlanRevision: current.Plans[0].Revision, RequestKey: "apply-update",
		Selections: []repo.CatalogSelection{{Key: previous.CatalogSource.Rule.Key, RuleID: &previous.ID, ExpectedRevision: previous.Revision}}}
	diff, err := newService.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.True(t, diff.Changes[0].NeedsDecisionChoice)
	require.Equal(t, kind, diff.Changes[0].OldStatus[0].Decision.Kind)
	require.Equal(t, 2, diff.Changes[0].Old.Limits[0].SourceMonths)
	require.Equal(t, 4, diff.Changes[0].New.Limits[0].SourceMonths)
	require.Equal(t, 3, diff.Changes[0].New.Limits[0].Months)
	in.PreviewToken = diff.Token
	_, err = newService.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.ErrorIs(t, err, catalog.ErrInput)
	in.Selections[0].DecisionChoice = "carry"
	diff, err = newService.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	in.PreviewToken = diff.Token
	t.Run("decision budget", func(t *testing.T) {
		const budget = 4096
		key := decision.Occurrence
		historicalSlot := key.Slot + 1
		for remaining := budget - 1; remaining > 0; remaining -= 200 {
			batch := make([]*ent.ScheduleDecisionCreate, 0, min(remaining, 200))
			for range cap(batch) {
				batch = append(batch, f.client.ScheduleDecision.Create().SetScheduleRevisionID(key.RevisionID).
					SetSlot(historicalSlot).SetPhase(key.Phase).SetKind(string(garage.ServiceClear)))
			}
			require.NoError(t, f.client.ScheduleDecision.CreateBulk(batch...).Exec(sc))
		}
		defer func() {
			_, err := f.client.ScheduleDecision.Delete().Where(scheduledecision.ScheduleRevisionID(key.RevisionID), scheduledecision.Slot(historicalSlot)).Exec(sc)
			require.NoError(t, err)
		}()
		_, err := newService.PreviewCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
		_, err = newService.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
		require.ErrorIs(t, err, repo.ErrScheduleProjectionLimit)
		count, err := f.client.ScheduleDecision.Query().Count(sc)
		require.NoError(t, err)
		require.Equal(t, budget, count)
		after, err := old.ServiceSchedules(sc, item.ID, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, review, after)
	})
	_, err = newService.AdoptCatalog(sc, item.ID, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	current, err = newService.ServiceSchedules(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, previous.ID, current.Plans[0].Rules[0].ID)
	require.Equal(t, kind, current.Statuses[0].Decision.Kind)
	require.Equal(t, decision.UntilDate, current.Statuses[0].Decision.UntilDate)
	if kind == garage.ServiceSkip {
		require.Empty(t, current.Upcoming)
	}
	oldRevisions, err := newService.ScheduleRuleRevisions(sc, item.ID, saved.ID, previous.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, oldRevisions.Rules, 2)
	require.Equal(t, 1, oldRevisions.Rules[1].CatalogSource.Rule.Revision)
	currentRule := current.Plans[0].Rules[0]
	edit := repo.ScheduleRuleUpdate{ScheduleRuleDefinition: currentRule.ScheduleRuleDefinition, ExpectedRevision: currentRule.Revision, RequestKey: "retire", Retired: true}
	_, err = newService.SaveScheduleRule(sc, item.ID, saved.ID, currentRule.ID, edit, usageTestNow)
	require.NoError(t, err)
	_, err = newService.SaveSchedulePlan(sc, item.ID, saved.ID, repo.SchedulePlanUpdate{RequestKey: "switch-duty", ExpectedRevision: current.Plans[0].Revision + 1,
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Changed duty", Basis: garage.ServicePlanManufacturer, Enabled: true, SevereDuty: true}}, usageTestNow)
	require.NoError(t, err)
	edit.ExpectedRevision++
	edit.Retired = false
	edit.RequestKey = "reactivate"
	_, err = newService.SaveScheduleRule(sc, item.ID, saved.ID, currentRule.ID, edit, usageTestNow)
	require.ErrorIs(t, err, catalog.ErrInput)
}
