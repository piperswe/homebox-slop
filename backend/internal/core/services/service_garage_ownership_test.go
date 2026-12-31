package services

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const testFactoryCoverage = "factory"

const (
	reportedClaim      = "reported"
	unknownOriginality = "unknown"
)

func TestGarageOwnershipDeadlineUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			const priorMigration = 20261231000010
			var sc Context
			var deadlineID, destinationID uuid.UUID
			var ids []uuid.UUID
			token := uuid.New()
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), priorMigration, func(prior garageFixture) {
				var item repo.EntityOut
				sc, item = usageFixture(t, prior)
				previous := seedWheelUpgradeDeadlines(t, prior.client, sc, item.ID)[0]
				destination, err := prior.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
					Name: "Persisted destination", URL: "fixture", IsActive: true,
				})
				require.NoError(t, err)
				deadlineID, destinationID = uuid.New(), destination.ID
				q := rebindPlaceholders(`INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id,
					schedule_revision_id, slot, occurrence_key, quiet_through_stage) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, dialect)
				_, err = prior.client.Sql().ExecContext(sc, q, deadlineID, usageTestNow, usageTestNow, item.ID,
					*previous.ScheduleRevisionID, 1, "persisted M5 occurrence", "check_reading")
				require.NoError(t, err)
				q = rebindPlaceholders(`INSERT INTO garage_deliveries (id, created_at, updated_at, deadline_id,
					destination_id, stage, state, claim_token, attempts, next_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, dialect)
				for _, row := range []struct {
					stage, state string
					token        *uuid.UUID
					next         *time.Time
				}{
					{"check_reading", "delivered", nil, nil},
					{"approaching", "retry", nil, new(usageTestNow.Add(time.Minute))},
					{"due", "uncertain", &token, nil},
				} {
					id := uuid.New()
					ids = append(ids, id)
					_, err := prior.client.Sql().ExecContext(sc, q, id, usageTestNow, usageTestNow, deadlineID,
						destinationID, row.stage, row.state, row.token, 2, row.next)
					require.NoError(t, err)
				}
			})
			deadline, err := f.client.GarageDeadline.Get(sc, deadlineID)
			require.NoError(t, err)
			require.Equal(t, "persisted M5 occurrence", deadline.OccurrenceKey)
			require.Equal(t, "check_reading", deadline.QuietThroughStage)
			require.Nil(t, deadline.RenewalTermID)
			require.Nil(t, deadline.CoverageTermID)
			states := []garagedelivery.State{garagedelivery.StateDelivered, garagedelivery.StateRetry, garagedelivery.StateUncertain}
			for i, id := range ids {
				row, err := f.client.GarageDelivery.Get(sc, id)
				require.NoError(t, err)
				require.Equal(t, deadlineID, row.DeadlineID)
				require.Equal(t, destinationID, row.DestinationID)
				require.Equal(t, states[i], row.State)
				require.Equal(t, 2, row.Attempts)
				if row.State == garagedelivery.StateRetry {
					require.True(t, usageTestNow.Add(time.Minute).Equal(*row.NextAt))
				}
				if row.State == garagedelivery.StateUncertain {
					require.Equal(t, &token, row.ClaimToken)
				}
			}
		})
	}
}

func TestGarageOwnershipDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("overlapping warranties and statutory renewal", func(t *testing.T) { verifyGarageOwnershipTerms(t, f) })
			t.Run("renewed terms stay active and restore in order", func(t *testing.T) { verifyGarageRenewalChains(t, f) })
			t.Run("absolute warranty limits after counter replacement", func(t *testing.T) { verifyAbsoluteWarrantyAfterReplacement(t, f) })
			t.Run("indexed originals and restore", func(t *testing.T) { verifyGarageOwnershipDocuments(t, f) })
			t.Run("single reminder owner and destinations", func(t *testing.T) { verifyOwnershipReminders(t, f) })
			t.Run("ordinary items resume structured reminders", func(t *testing.T) { verifyStructuredOwnershipResumption(t, f) })
			t.Run("legacy corrections and concurrent renewal", func(t *testing.T) { verifyLegacyWarrantyRenewal(t, f) })
		})
	}
}

func verifyLegacyWarrantyRenewal(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.Local)
	edit := repo.EntityUpdate{ID: item.ID, Name: item.Name, Quantity: 1,
		EntityTypeID: item.EntityType.ID, WarrantyExpires: types.DateFromString("2027-02-14"), WarrantyDetails: "Earlier promise",
		NotifyWarrantyExpiration: true,
	}
	_, err := f.repos.Entities.UpdateByGroup(sc, sc.GID, edit)
	require.NoError(t, err)
	snapshot, err := g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	linked, err := g.EnrollGarageLegacy(sc, item.ID, repo.GarageLegacyEnrollment{
		RequestKey: "initial-enroll", ReviewKey: snapshot.Legacy.ReviewKey,
	}, now)
	require.NoError(t, err)
	snapshot, err = g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	require.Len(t, snapshot.Warranties, 1)
	original := snapshot.Warranties[0]
	prepared := repo.GarageCoverageUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "first-renewal", ExpectedRevision: original.Revision},
		PreviousID: &linked.ID, LegacyToken: original.LegacyToken, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "legacy", Name: "Renewed promise", Notes: "New details", Remind: true,
			WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2028-02-28"},
		},
	}
	store := f.repos.Garage.ReminderStore(false)
	require.NoError(t, store.RecordRun(sc, sc.GID, 0, now, now.AddDate(0, 0, 1), false))
	beforeEdit, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, beforeEdit)
	edit.WarrantyExpires = types.DateFromString("2027-02-20")
	edit.ConfirmGarageResume = true
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, edit)
	require.NoError(t, err)
	afterEdit, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, beforeEdit.DesiredGeneration+1, afterEdit.DesiredGeneration)
	_, err = g.SaveGarageCoverage(sc, item.ID, uuid.Nil, prepared, now)
	require.ErrorIs(t, err, repo.ErrOwnershipRevision)
	afterCorrection, err := g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	require.Equal(t, linked.ID, afterCorrection.Warranties[0].ID)
	require.Equal(t, "2027-02-20", afterCorrection.Warranties[0].ExpiresOn)
	prepared.LegacyToken = afterCorrection.Warranties[0].LegacyToken
	type renewalResult struct {
		id  uuid.UUID
		err error
	}
	outcomes := make(chan renewalResult, 2)
	var work sync.WaitGroup
	for _, key := range []string{"renew-a", "renew-b"} {
		input := prepared
		input.RequestKey = key
		work.Go(func() {
			result, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, input, now)
			outcomes <- renewalResult{id: result.ID, err: err}
		})
	}
	work.Wait()
	close(outcomes)
	var saved uuid.UUID
	for result := range outcomes {
		if result.err == nil {
			require.Equal(t, uuid.Nil, saved)
			saved = result.id
		} else {
			require.ErrorIs(t, result.err, repo.ErrOwnershipRevision)
		}
	}
	require.NotEqual(t, uuid.Nil, saved)
	afterRenewal, err := g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	require.Len(t, afterRenewal.Warranties, 2)
	for _, term := range afterRenewal.Warranties {
		if term.ID == linked.ID {
			require.True(t, term.Superseded)
			require.False(t, term.LegacyLinked)
			require.Equal(t, "Earlier promise", term.Notes)
			require.Equal(t, "2027-02-20", term.ExpiresOn)
		} else {
			require.Equal(t, saved, term.ID)
			require.False(t, term.Superseded)
			require.True(t, term.LegacyLinked)
			require.Equal(t, "New details", term.Notes)
			require.Equal(t, "2028-02-28", term.ExpiresOn)
			prepared.LegacyToken = term.LegacyToken
			prepared.ExpectedRevision = term.Revision
		}
	}
	root, err := f.client.GarageCoverageTerm.Get(sc, linked.ID)
	require.NoError(t, err)
	require.Nil(t, root.PreviousID)
	firstSuccessor, err := f.client.GarageCoverageTerm.Get(sc, saved)
	require.NoError(t, err)
	require.Equal(t, &linked.ID, firstSuccessor.PreviousID)
	prepared.PreviousID, prepared.RequestKey, prepared.ExpiresOn = &saved, "second-legacy-renewal", "2029-02-28"
	secondSuccessor, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, prepared, now)
	require.NoError(t, err)
	leaf, err := f.client.GarageCoverageTerm.Get(sc, secondSuccessor.ID)
	require.NoError(t, err)
	require.Equal(t, &saved, leaf.PreviousID)
	destination, err := f.repos.Groups.GroupCreate(sc, "Legacy warranty renewal recovery", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	restored := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", restored.Status, restored.Error)
	restoredItem, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
	require.NoError(t, err)
	restoredView, err := g.GarageOwnership(dest, restoredItem.ID, now)
	require.NoError(t, err)
	require.Len(t, restoredView.Warranties, 3)
	for _, term := range restoredView.Warranties {
		current := term.ExpiresOn == prepared.ExpiresOn
		require.Equal(t, current, term.LegacyLinked)
		require.Equal(t, !current, term.Superseded)
	}
	_, err = g.SaveSchedulePlan(sc, item.ID, uuid.Nil, repo.SchedulePlanUpdate{
		RequestKey:           "unprofiled-reminder-plan",
		SchedulePlanSettings: repo.SchedulePlanSettings{Name: "Independent stock item", Basis: garage.ServicePlanPreventive, Enabled: true},
	}, now)
	require.NoError(t, err)
	setupReleaseReminder(t, f, sc, item.ID)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
	beforeResume, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, beforeResume)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
	resumed, err := store.RunState(sc, sc.GID)
	require.NoError(t, err)
	require.NotNil(t, resumed)
	require.Equal(t, beforeResume.DesiredGeneration+1, resumed.DesiredGeneration)

	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	notifier, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Legacy renewal fixture", URL: "fixture-legacy-renewal", IsActive: true,
	})
	require.NoError(t, err)
	var sent []reminders.Key
	worker := BackgroundService{repos: f.repos}
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time {
		return time.Date(2029, 2, 20, 18, 0, 0, 0, time.UTC)
	}, func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		if dispatch.URL == notifier.URL {
			for _, source := range dispatch.Sources {
				sent = append(sent, source.Key)
			}
		}
		return reminders.Accepted
	}, false))
	require.Equal(t, []reminders.Key{{CoverageID: secondSuccessor.ID, Stage: reminders.Approaching}}, sent)
}

func verifyGarageOwnershipTerms(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "meter", MeterSettings: repo.MeterSettings{
		Name: "Rebuild hours", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h",
	}}, usageTestNow)
	require.NoError(t, err)
	baseline, err := g.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-12-01", "100", "h", "start"), usageTestNow)
	require.NoError(t, err)
	limit, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "relative"}, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "aftermarket", Name: "Engine rebuild", MeterID: &meter.ID, BaselineReadingID: &baseline.ID,
			WarrantyTerms: garage.WarrantyTerms{StartsOn: "2026-12-01", ExpiresOn: "2027-12-01", UsageLimit: "25",
				UsageMode: garage.UsageRelative, UsageSource: garage.UsageMeter, UsageUnit: "h"},
		},
	}, usageTestNow)
	require.NoError(t, err)
	lifetime, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "lifetime"}, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: testFactoryCoverage, Name: "Frame", WarrantyTerms: garage.WarrantyTerms{Lifetime: true},
		},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-12-24", "125", "h", "latest"), usageTestNow)
	require.NoError(t, err)
	before, err := g.GarageOwnership(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	states := map[uuid.UUID]string{}
	for _, term := range before.Warranties {
		states[term.ID] = term.Status.State
	}
	require.Equal(t, map[uuid.UUID]string{limit.ID: garage.CoverageExpired, lifetime.ID: garage.CoverageLifetime}, states)

	original, err := g.SaveGarageRenewal(sc, item.ID, uuid.Nil, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "registration-1"}, GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "registration", Jurisdiction: "TX", EffectiveOn: "2026-01-01", ExpiresOn: "2026-12-31",
		}, Plate: &repo.GaragePlateFields{Jurisdiction: "TX", Plate: "OLD PRIVATE PLATE", EffectiveOn: "2026-01-01"},
	}, usageTestNow)
	require.NoError(t, err)
	next, err := g.SaveGarageRenewal(sc, item.ID, uuid.Nil, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "registration-2", ExpectedRevision: 1}, PreviousID: &original.ID,
		GarageRenewalFields: repo.GarageRenewalFields{Kind: "registration", Jurisdiction: "TX",
			EffectiveOn: "2026-12-29", ExpiresOn: "2027-12-31"},
		Plate: &repo.GaragePlateFields{Jurisdiction: "TX", Plate: "NEW PRIVATE PLATE", EffectiveOn: "2026-12-29"},
	}, usageTestNow)
	require.NoError(t, err)
	before, err = g.GarageOwnership(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, before.Terms, 2)
	require.Equal(t, next.ID, before.Terms[0].ID)
	require.Equal(t, garage.CoverageFuture, before.Terms[0].State)
	require.Equal(t, garage.CoverageActive, before.Terms[1].State)
	require.True(t, before.Plates[1].Current)
	after, err := g.GarageOwnership(sc, item.ID, usageTestNow.AddDate(0, 0, 10))
	require.NoError(t, err)
	require.Equal(t, "superseded", after.Terms[1].State)
	require.True(t, after.Plates[0].Current)
}

func verifyGarageRenewalChains(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g, now := f.svc.Garage, usageTestNow
	const firstStart, nextStart, lastStart = "2025-01-01", "2026-01-01", "2027-01-01"
	inspection := repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "inspection-root"},
		GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "inspection", Jurisdiction: "TX", EffectiveOn: firstStart, ExpiresOn: "2025-12-31",
		},
	}
	warranty := repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "warranty-root"},
		GarageCoverageFields: repo.GarageCoverageFields{
			Kind: "extended", Name: "Renewable warranty",
			WarrantyTerms: garage.WarrantyTerms{StartsOn: firstStart, ExpiresOn: "2025-12-31"},
		},
	}
	originalInspection, err := g.SaveGarageRenewal(sc, item.ID, uuid.Nil, inspection, now)
	require.NoError(t, err)
	originalWarranty, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, warranty, now)
	require.NoError(t, err)
	inspection.PreviousID, inspection.ExpectedRevision, inspection.RequestKey = &originalInspection.ID, 1, "inspection-renewal"
	inspection.EffectiveOn, inspection.ExpiresOn, inspection.Remind = nextStart, "2026-12-31", true
	warranty.PreviousID, warranty.ExpectedRevision, warranty.RequestKey = &originalWarranty.ID, 1, "warranty-renewal"
	warranty.StartsOn, warranty.ExpiresOn, warranty.Remind = nextStart, "2026-12-31", true
	renewedInspection, err := g.SaveGarageRenewal(sc, item.ID, uuid.Nil, inspection, now)
	require.NoError(t, err)
	renewedWarranty, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, warranty, now)
	require.NoError(t, err)
	inspectionRoot, err := f.client.GarageRenewalTerm.Get(sc, originalInspection.ID)
	require.NoError(t, err)
	require.Nil(t, inspectionRoot.PreviousID)
	warrantyRoot, err := f.client.GarageCoverageTerm.Get(sc, originalWarranty.ID)
	require.NoError(t, err)
	require.Nil(t, warrantyRoot.PreviousID)
	overview, err := f.repos.Garage.GarageWarrantyOverview(sc, sc.GID, now)
	require.NoError(t, err)
	stored, err := f.client.Group.Get(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, stored.GarageTimeZone, overview.TimeZone)
	require.Len(t, overview.Warranties, 1)
	require.Equal(t, renewedWarranty.ID, overview.Warranties[0].ID)
	view, err := g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	for _, row := range view.Warranties {
		require.Equal(t, row.ID == originalWarranty.ID, row.Superseded)
	}

	inspection.PreviousID, inspection.RequestKey, inspection.Reference = nil, "inspection-edit", "New reference"
	warranty.PreviousID, warranty.RequestKey, warranty.Provider = nil, "warranty-edit", "New provider"
	_, err = g.SaveGarageRenewal(sc, item.ID, renewedInspection.ID, inspection, now)
	require.NoError(t, err)
	_, err = g.SaveGarageCoverage(sc, item.ID, renewedWarranty.ID, warranty, now)
	require.NoError(t, err)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	_, err = f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Renewal fixture", URL: "fixture-renewal", IsActive: true})
	require.NoError(t, err)
	var sent []reminders.Key
	worker := BackgroundService{repos: f.repos}
	fakeSend := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		for _, notice := range dispatch.Sources {
			sent = append(sent, notice.Key)
		}
		return reminders.Accepted
	}
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time { return now }, fakeSend, false))
	require.ElementsMatch(t, []reminders.Key{
		{CoverageID: renewedWarranty.ID, Stage: reminders.Approaching}, {RenewalID: renewedInspection.ID, Stage: reminders.Approaching},
	}, sent)

	inspection.PreviousID, inspection.ExpectedRevision, inspection.RequestKey = &renewedInspection.ID, 2, "inspection-second-renewal"
	inspection.EffectiveOn, inspection.ExpiresOn = lastStart, "2027-12-31"
	warranty.PreviousID, warranty.ExpectedRevision, warranty.RequestKey = &renewedWarranty.ID, 2, "warranty-second-renewal"
	warranty.StartsOn, warranty.ExpiresOn = lastStart, "2027-12-31"
	_, err = g.SaveGarageRenewal(sc, item.ID, uuid.Nil, inspection, now)
	require.NoError(t, err)
	_, err = g.SaveGarageCoverage(sc, item.ID, uuid.Nil, warranty, now)
	require.NoError(t, err)
	destination, err := f.repos.Groups.GroupCreate(sc, "Renewal chain recovery", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = destination.ID
	result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", result.Status, result.Error)
	restoredItem, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.GID))).Only(dest)
	require.NoError(t, err)
	restored, err := g.GarageOwnership(dest, restoredItem.ID, now.AddDate(0, 0, 10))
	require.NoError(t, err)
	require.Len(t, restored.Terms, 3)
	require.Len(t, restored.Warranties, 3)
	for index, row := range restored.Terms {
		if index == 2 {
			require.Nil(t, row.PreviousID)
		} else {
			require.Equal(t, &restored.Terms[index+1].ID, row.PreviousID)
		}
	}
	warranties := make(map[string]repo.GarageCoverageView)
	for _, row := range restored.Warranties {
		warranties[row.StartsOn] = row
	}
	require.Nil(t, warranties[firstStart].PreviousID)
	initial, current := warranties[firstStart], warranties[nextStart]
	require.Equal(t, &initial.ID, current.PreviousID)
	require.Equal(t, &current.ID, warranties[lastStart].PreviousID)
	require.False(t, warranties[lastStart].Superseded)
}

func verifyAbsoluteWarrantyAfterReplacement(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	meter, err := g.SaveMeter(sc, item.ID, uuid.Nil, repo.MeterUpdate{RequestKey: "odometer", MeterSettings: repo.MeterSettings{
		Name: testOdometerLabel, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "mi", PriorKnown: true,
	}}, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-12-01", "100", "mi", "original-odometer"), usageTestNow)
	require.NoError(t, err)
	replacement := testCounterReading(item.ID, meter.ID, "2026-12-02", "5", "mi", "replacement-odometer")
	replacement.Update.Transition = &garage.CounterTransition{Kind: garage.Replacement, Unit: "mi"}
	_, err = g.RecordReading(sc, replacement, usageTestNow)
	require.NoError(t, err)
	_, err = g.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-12-24", "15", "mi", "current-odometer"), usageTestNow)
	require.NoError(t, err)

	expected := make(map[uuid.UUID]string)
	var wantNotices []uuid.UUID
	for _, tc := range []struct {
		name      string
		limit     string
		inclusive bool
		want      string
	}{
		{"above limit before replacement", "95", true, garage.CoverageExpired},
		{"below limit", "115", false, garage.CoverageUncertain},
		{"equal inclusive", "110", true, garage.CoverageUncertain},
		{"equal exclusive", "110", false, garage.CoverageExpired},
	} {
		term, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, repo.GarageCoverageUpdate{
			ServiceCommand: repo.ServiceCommand{RequestKey: tc.name},
			GarageCoverageFields: repo.GarageCoverageFields{
				Kind: testFactoryCoverage, Name: tc.name, MeterID: &meter.ID, Remind: true,
				WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2027-01-05", UsageLimit: tc.limit,
					UsageMode: garage.UsageAbsolute, UsageSource: garage.UsageMeter, UsageUnit: "mi", UsageInclusive: tc.inclusive},
			},
		}, usageTestNow)
		require.NoError(t, err)
		expected[term.ID] = tc.want
		if tc.want == garage.CoverageUncertain {
			wantNotices = append(wantNotices, term.ID)
		}
	}
	view, err := g.GarageOwnership(sc, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Len(t, view.Warranties, len(expected))
	for _, term := range view.Warranties {
		require.Equal(t, expected[term.ID], term.Status.State, term.Name)
		require.Equal(t, "110", term.Status.KnownUsage)
		require.Equal(t, "2026-12-24", term.Status.MeasuredThrough)
		require.False(t, term.Status.UsageComplete)
	}

	setupReleaseReminder(t, f, sc, item.ID)
	var sent []uuid.UUID
	fakeSend := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		for _, source := range dispatch.Sources {
			sent = append(sent, source.CoverageID)
		}
		return reminders.Accepted
	}
	worker := BackgroundService{repos: f.repos}
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time { return usageTestNow }, fakeSend, false))
	require.ElementsMatch(t, wantNotices, sent)
}

func verifyGarageOwnershipDocuments(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	part, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Retained original", Quantity: 1, EntityTypeID: item.EntityType.ID})
	require.NoError(t, err)
	original, err := f.repos.Attachments.Create(sc, part.ID, repo.ItemCreateAttachment{
		Title: "Paint and identification plate", Content: strings.NewReader("fixture evidence"),
	}, attachment.TypePhoto, false)
	require.NoError(t, err)
	g := f.svc.Garage
	created, err := g.SaveGarageDocument(sc, item.ID, uuid.Nil, repo.GarageDocumentUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "index"}, GarageDocumentFields: repo.GarageDocumentFields{
			AttachmentID: original.ID, Category: "photo", Title: "As received",
		},
	}, usageTestNow)
	require.NoError(t, err)
	claim, err := g.SaveGarageProvenance(sc, item.ID, uuid.Nil, repo.GarageProvenanceUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "claim"}, GarageProvenanceFields: repo.GarageProvenanceFields{
			HistoricalDate: garage.HistoricalDate{Precision: "year", DateFrom: "1984-01-01", DateTo: "1984-12-31"},
			Kind:           "matching_numbers", Subject: "Engine number", Source: "Previous owner",
			Confidence: reportedClaim, Originality: unknownOriginality, PartID: &part.ID,
		},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.LinkGarageDocument(sc, item.ID, created.ID, repo.GarageDocumentLinkUpdate{
		RequestKey: "stale-link", Target: repo.GarageDocumentTarget{Kind: "provenance", ID: claim.ID},
	}, usageTestNow)
	require.ErrorIs(t, err, repo.ErrOwnershipRevision)
	_, err = g.LinkGarageDocument(sc, item.ID, created.ID, repo.GarageDocumentLinkUpdate{
		RequestKey: "link", Target: repo.GarageDocumentTarget{Kind: "provenance", ID: claim.ID, ExpectedRevision: 1},
	}, usageTestNow)
	require.NoError(t, err)
	index, err := g.GarageDocuments(sc, item.ID, uuid.Nil, "photo", "received", 30)
	require.NoError(t, err)
	require.Len(t, index.Documents, 1)
	require.Equal(t, part.ID, index.Documents[0].OriginalItemID)
	require.Equal(t, claim.ID, index.Documents[0].Links[0].TargetID)
	_, err = repo.ResolveGarageDocument(sc, f.client, sc.GID, part.ID, created.ID)
	require.True(t, ent.IsNotFound(err))
	preview, err := f.repos.Entities.DeletionPreview(sc, sc.GID, part.ID)
	require.NoError(t, err)
	require.Len(t, preview.GarageDocumentOwners, 1)
	require.Equal(t, item.ID, preview.GarageDocumentOwners[0].ID)
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, part.ID, true), repo.ErrAttachmentReferenced)

	destination, err := f.repos.Groups.GroupCreate(sc, "Ownership recovery", sc.UID)
	require.NoError(t, err)
	foreign := sc
	foreign.GID = destination.ID
	_, err = g.GarageDocuments(foreign, item.ID, uuid.Nil, "", "", 30)
	require.True(t, ent.IsNotFound(err))
	_, err = g.SaveGarageDocument(foreign, item.ID, uuid.Nil, repo.GarageDocumentUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "cross-collection"}, GarageDocumentFields: repo.GarageDocumentFields{
			AttachmentID: original.ID, Category: "photo", Title: "Cross-collection attempt",
		},
	}, usageTestNow)
	require.Error(t, err)
	export, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	path, _, err := f.svc.Exports.buildArtifact(sc, export.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(path))
	require.NoError(t, err)
	key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), raw, nil))
	job, err := f.repos.Exports.CreateImport(sc, destination.ID, key, int64(len(raw)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, destination.ID, sc.UID, job.ID)
	status, err := f.repos.Exports.Get(sc, destination.ID, job.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", status.Status, status.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(sc)
	require.NoError(t, err)
	remapped, err := g.GarageDocuments(foreign, restored.ID, uuid.Nil, "", "", 30)
	require.NoError(t, err)
	require.Len(t, remapped.Documents, 1)
	require.NotEqual(t, original.ID, remapped.Documents[0].AttachmentID)
	require.NotEqual(t, part.ID, remapped.Documents[0].OriginalItemID)
	require.NotEqual(t, claim.ID, remapped.Documents[0].Links[0].TargetID)
	file, err := f.repos.Attachments.GetForEntity(sc, destination.ID, remapped.Documents[0].OriginalItemID, remapped.Documents[0].AttachmentID)
	require.NoError(t, err)
	bytes, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(file.Path))
	require.NoError(t, err)
	require.Equal(t, "fixture evidence", string(bytes))
	_, err = f.repos.Entities.WipeInventory(sc, sc.GID, true, true, true)
	require.NoError(t, err)
}

func verifyStructuredOwnershipResumption(t *testing.T, f garageFixture) {
	t.Helper()
	sc, sold := usageFixture(t, f)
	other, healthy := usageFixture(t, f)
	part, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Covered replacement part", Quantity: 1})
	require.NoError(t, err)
	covered := func(scope Context, id uuid.UUID) uuid.UUID {
		t.Helper()
		term, err := f.svc.Garage.SaveGarageCoverage(scope, id, uuid.Nil, repo.GarageCoverageUpdate{
			ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()},
			GarageCoverageFields: repo.GarageCoverageFields{
				Kind: "extended", Name: "Cover through today", Remind: true,
				WarrantyTerms: garage.WarrantyTerms{ExpiresOn: appointmentDay},
			},
		}, usageTestNow)
		require.NoError(t, err)
		return term.ID
	}
	coverage := covered(sc, part.ID)
	healthyCoverage := covered(other, healthy.ID)
	renewal, err := f.svc.Garage.SaveGarageRenewal(sc, sold.ID, uuid.Nil, repo.GarageRenewalUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "resume-registration"},
		GarageRenewalFields: repo.GarageRenewalFields{
			Kind: "registration", Jurisdiction: "TX", EffectiveOn: appointmentEarlier, ExpiresOn: appointmentDay, Remind: true,
		},
	}, usageTestNow)
	require.NoError(t, err)
	issue, err := f.svc.Garage.SaveIssue(sc, sold.ID, uuid.Nil, repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "resume-ownership-issue"}, Title: "Investigate vibration", Severity: "low",
	}, usageTestNow)
	require.NoError(t, err)
	followup, err := f.svc.Garage.SaveIssueFollowup(sc, sold.ID, issue.ID, uuid.Nil, repo.IssueFollowupInput{
		IssueRequest: repo.IssueRequest{RequestKey: "resume-ownership-followup"}, Title: "Recheck vibration", DueDate: appointmentDay,
	}, usageTestNow)
	require.NoError(t, err)
	store, _ := setupReleaseReminder(t, f, sc, sold.ID)
	setupReleaseReminder(t, f, other, healthy.ID)
	change, err := sold.AsUpdate()
	require.NoError(t, err)
	change.SoldDate = types.DateFromString(appointmentEarlier)
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, change)
	require.NoError(t, err)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(true)}))

	var sent []reminders.Key
	fake := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		for _, source := range dispatch.Sources {
			sent = append(sent, source.Key)
		}
		return reminders.Accepted
	}
	worker := BackgroundService{repos: f.repos}
	now := func() time.Time { return usageTestNow }
	require.NoError(t, worker.sweepGarageReminders(sc, now, fake, true))
	healthyNotice := reminders.Key{CoverageID: healthyCoverage, Stage: reminders.Approaching}
	require.Equal(t, []reminders.Key{healthyNotice}, sent)
	state := func(scope Context) *ent.GarageReminderRun {
		t.Helper()
		run, err := store.RunState(scope, scope.GID)
		require.NoError(t, err)
		require.NotNil(t, run)
		return run
	}
	before, otherBefore := state(sc), state(other)
	require.NotNil(t, before.LastEvaluatedAt)
	require.NotNil(t, before.NextCalendarAt)
	require.True(t, before.NextCalendarAt.After(usageTestNow))
	require.Equal(t, before.DesiredGeneration, before.EvaluatedGeneration)

	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, sold.ID, repo.EntityPatch{Archived: new(false)}))
	require.Error(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(false), ParentID: part.ID}))
	require.Equal(t, before.DesiredGeneration, state(sc).DesiredGeneration)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(false)}))
	require.Equal(t, before.DesiredGeneration+1, state(sc).DesiredGeneration)
	change.SoldDate = types.Date{}
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, change)
	require.NoError(t, err)
	require.Equal(t, before.DesiredGeneration+2, state(sc).DesiredGeneration)
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, change)
	require.NoError(t, err)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(false)}))
	require.Equal(t, before.DesiredGeneration+2, state(sc).DesiredGeneration)

	require.NoError(t, worker.sweepGarageReminders(sc, now, fake, false))
	want := []reminders.Key{
		healthyNotice, {CoverageID: coverage, Stage: reminders.Approaching}, {RenewalID: renewal.ID, Stage: reminders.Approaching},
		{IssueFollowupID: followup.ID, Stage: reminders.Due},
	}
	require.ElementsMatch(t, want, sent)
	require.Equal(t, before.DesiredGeneration+2, state(sc).EvaluatedGeneration)
	require.Equal(t, otherBefore.DesiredGeneration, state(other).DesiredGeneration)
	require.Equal(t, otherBefore.EvaluatedGeneration, state(other).EvaluatedGeneration)
	require.NoError(t, worker.sweepGarageReminders(sc, now, fake, true))
	require.ElementsMatch(t, want, sent)

	for _, settings := range []*repo.GarageSettingsUpdate{{RemindersPaused: new(true)}, {Enabled: new(false), RemindersPaused: new(false)}} {
		collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
		require.NoError(t, err)
		_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: collection.Currency, Garage: settings})
		require.NoError(t, err)
		inactive := state(sc).DesiredGeneration
		require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(true)}))
		require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, part.ID, repo.EntityPatch{Archived: new(false)}))
		require.Equal(t, inactive, state(sc).DesiredGeneration)
	}
}

func verifyOwnershipReminders(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := usageFixture(t, f)
	g := f.svc.Garage
	now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.Local)
	expiry := types.DateFromString("2027-01-10")
	_, err := f.repos.Entities.UpdateByGroup(sc, sc.GID, repo.EntityUpdate{ID: item.ID, Name: item.Name, Quantity: 1,
		EntityTypeID: item.EntityType.ID, NotifyWarrantyExpiration: true, WarrantyExpires: expiry, WarrantyDetails: "Private legacy details",
	})
	require.NoError(t, err)
	legacy, err := f.repos.Entities.GetWarrantyExpiringOn(sc, sc.GID, expiry)
	require.NoError(t, err)
	require.Len(t, legacy, 1)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
	legacy, err = f.repos.Entities.GetWarrantyExpiringOn(sc, sc.GID, expiry)
	require.NoError(t, err)
	require.Empty(t, legacy)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
	legacy, err = f.repos.Entities.GetWarrantyExpiringOn(sc, sc.GID, expiry)
	require.NoError(t, err)
	require.Len(t, legacy, 1)
	snapshot, err := g.GarageOwnership(sc, item.ID, now)
	require.NoError(t, err)
	require.True(t, snapshot.Legacy.Quiet)
	linked, err := g.EnrollGarageLegacy(sc, item.ID, repo.GarageLegacyEnrollment{RequestKey: "link", ReviewKey: snapshot.Legacy.ReviewKey}, now)
	require.NoError(t, err)
	legacy, err = f.repos.Entities.GetWarrantyExpiringOn(sc, sc.GID, expiry)
	require.NoError(t, err)
	require.Empty(t, legacy)
	plain, err := g.SaveGarageCoverage(sc, item.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "regular"}, GarageCoverageFields: repo.GarageCoverageFields{
			Kind: testFactoryCoverage, Name: "Private contract title", ClaimContact: "Private contact", Remind: true,
			WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2027-01-05"},
		},
	}, now)
	require.NoError(t, err)
	first, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "First", URL: "fixture-first", IsActive: true})
	require.NoError(t, err)
	var delivered []reminders.Dispatch
	fakeSend := func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
		delivered = append(delivered, dispatch)
		return reminders.Accepted
	}
	worker := BackgroundService{repos: f.repos}
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time { return now }, fakeSend, false))
	require.Empty(t, delivered)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
		Name: collection.Name, Currency: collection.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
	})
	require.NoError(t, err)
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time { return now }, fakeSend, false))
	require.Len(t, delivered, 1)
	require.Equal(t, plain.ID, delivered[0].Sources[0].CoverageID)
	require.NotContains(t, garageReminderMessage(delivered[0]), "Private")
	second, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Second", URL: "fixture-second", IsActive: true})
	require.NoError(t, err)
	require.NoError(t, worker.sweepGarageReminders(sc, func() time.Time { return now }, fakeSend, false))
	require.Len(t, delivered, 2)
	require.Equal(t, first.URL, delivered[0].URL)
	require.Equal(t, second.URL, delivered[1].URL)
	require.Equal(t, plain.ID, delivered[1].Sources[0].CoverageID)
	require.NotEqual(t, linked.ID, delivered[1].Sources[0].CoverageID)
}
