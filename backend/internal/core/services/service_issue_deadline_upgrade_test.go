package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type issueDeadlineSeed struct {
	id, destination, delivered, uncertain, retry, claim uuid.UUID
	appointment, revision, wheel, renewal, warranty     *uuid.UUID
	key, phase                                          string
	claimState                                          string
	slot                                                int
}

func TestGarageIssueDeadlineUpgradePreservesOtherSources(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var sc Context
			var entityID uuid.UUID
			var seeded []issueDeadlineSeed
			f := newGarageFixtureFrom(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000013, func(prior garageFixture) {
				var item repo.EntityOut
				sc, item = usageFixture(t, prior)
				entityID = item.ID
				seeded = seedIssueUpgradeDeadlines(t, prior, sc, item.ID, dialect)
			})
			verifyIssueDeadlineUpgradeRecords(t, f, sc, entityID, seeded)
			verifyIssueDeadlineIndexes(t, f, sc, dialect)

			issue, err := f.svc.Garage.SaveIssue(sc, entityID, uuid.Nil, repo.IssueEdit{
				IssueRequest: repo.IssueRequest{RequestKey: "migration-m9-issue"}, Title: "M9 rollback test", Severity: "low",
			}, usageTestNow)
			require.NoError(t, err)
			followup, err := f.svc.Garage.SaveIssueFollowup(sc, entityID, issue.ID, uuid.Nil, repo.IssueFollowupInput{
				IssueRequest: repo.IssueRequest{RequestKey: "migration-m9-followup"}, Title: "Retest", DueDate: issueDay,
			}, usageTestNow)
			require.NoError(t, err)
			added, err := f.client.GarageDeadline.Create().SetEntityID(entityID).SetOccurrenceKey("m9-only").SetIssueFollowupID(followup.ID).Save(sc)
			require.NoError(t, err)
			delivery, err := f.client.GarageDelivery.Create().SetDeadlineID(added.ID).SetDestinationID(seeded[0].destination).
				SetStage(garagedelivery.StageDue).SetState(garagedelivery.StateSending).SetAttempts(1).
				SetClaimToken(uuid.New()).SetNextAt(usageTestNow.Add(time.Minute)).Save(sc)
			require.NoError(t, err)

			db := f.client.Sql()
			fsys, err := migrations.Migrations(dialect)
			require.NoError(t, err)
			goose.SetBaseFS(fsys)
			require.NoError(t, goose.SetDialect(dialect))
			require.NoError(t, goose.DownTo(db, dialect, 20261231000013))
			for _, prior := range seeded {
				query := rebindPlaceholders("SELECT occurrence_key, wheel_measurement_id, renewal_term_id, coverage_term_id FROM garage_deadlines WHERE id = ?", dialect)
				var key string
				var wheel, renewal, coverage *uuid.UUID
				require.NoError(t, db.QueryRowContext(sc, query, prior.id).Scan(&key, &wheel, &renewal, &coverage))
				require.Equal(t, prior.key, key)
				require.Equal(t, prior.wheel, wheel)
				require.Equal(t, prior.renewal, renewal)
				require.Equal(t, prior.warranty, coverage)
				verifyIssueDeadlineDeliveries(t, f, sc, prior)
			}
			_, err = f.client.GarageDelivery.Get(sc, delivery.ID)
			require.True(t, ent.IsNotFound(err))
			require.NoError(t, goose.Up(db, dialect))
			verifyIssueDeadlineUpgradeRecords(t, f, sc, entityID, seeded)
			_, err = f.client.GarageDeadline.Get(sc, added.ID)
			require.True(t, ent.IsNotFound(err))

			wheel := seeded[2]
			owned := seeded[3]
			_, err = f.client.GarageDeadline.Create().SetEntityID(entityID).SetOccurrenceKey("wrong-measurement-phase").
				SetScheduleRevisionID(*wheel.revision).SetWheelMeasurementID(*wheel.wheel).SetSlot(1).Save(sc)
			require.True(t, ent.IsConstraintError(err))
			_, err = f.client.GarageDeadline.Create().SetEntityID(entityID).SetOccurrenceKey("too-many-ownership-sources").
				SetRenewalTermID(*owned.renewal).SetCoverageTermID(*seeded[4].warranty).Save(sc)
			require.True(t, ent.IsConstraintError(err))
			_, err = f.client.GarageDeadline.Create().SetEntityID(entityID).SetOccurrenceKey("no-deadline-source").Save(sc)
			require.True(t, ent.IsConstraintError(err))
			verifyIssueDeadlineIndexes(t, f, sc, dialect)
		})
	}
}

func verifyIssueDeadlineUpgradeRecords(t *testing.T, f garageFixture, sc Context, entityID uuid.UUID, seeded []issueDeadlineSeed) {
	t.Helper()
	for _, prior := range seeded {
		row, err := f.client.GarageDeadline.Get(sc, prior.id)
		require.NoError(t, err)
		require.Equal(t, prior.key, row.OccurrenceKey)
		require.Equal(t, entityID, row.EntityID)
		require.Equal(t, prior.phase, row.Phase)
		require.Equal(t, prior.slot, row.Slot)
		require.Equal(t, "check_reading", row.QuietThroughStage)
		require.Equal(t, prior.appointment, row.AppointmentID)
		require.Equal(t, prior.revision, row.ScheduleRevisionID)
		require.Equal(t, prior.wheel, row.WheelMeasurementID)
		require.Equal(t, prior.renewal, row.RenewalTermID)
		require.Equal(t, prior.warranty, row.CoverageTermID)
		require.Nil(t, row.IssueFollowupID)
		verifyIssueDeadlineDeliveries(t, f, sc, prior)
	}
}

func seedIssueUpgradeDeadlines(t *testing.T, f garageFixture, sc Context, entityID uuid.UUID, dialect string) []issueDeadlineSeed {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := f.client.Sql().ExecContext(sc, rebindPlaceholders(query, dialect), args...)
		require.NoError(t, err)
	}
	occurrence := appointmentScheduleFixture(t, f, sc, entityID, false)[0]
	booked, err := f.svc.Garage.SaveServiceAppointment(sc, entityID, uuid.Nil, repo.ServiceAppointmentUpdate{
		Name: "Migration fixture appointment", RequestKey: "migration-booking", ScheduledDate: issueDay,
		Targets: []garage.ServiceOccurrenceKey{occurrence},
	}, usageTestNow)
	require.NoError(t, err)
	dest, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{
		Name: "Migration fixture destination", URL: "fake-delivery", IsActive: true,
	})
	require.NoError(t, err)

	wheel, term, warranty := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO garage_wheel_measurements (id, created_at, updated_at, group_id, item_id, kind,
	    observed_date, observed_order, raw_value, raw_unit) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		wheel, usageTestNow, usageTestNow, sc.GID, entityID, "tread_depth", issueDay, 1, "4", "mm")
	exec(`INSERT INTO garage_renewal_terms (id, created_at, updated_at, entity_id, kind, jurisdiction, effective_on, expires_on)
	    VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, term, usageTestNow, usageTestNow, entityID, "inspection", "US fixture", issueDay, "2027-12-25")
	exec(`INSERT INTO garage_coverage_terms (id, created_at, updated_at, entity_id, kind, name, lifetime)
	    VALUES (?, ?, ?, ?, ?, ?, ?)`, warranty, usageTestNow, usageTestNow, entityID, testFactoryCoverage, "Fixture warranty", true)

	facts := []issueDeadlineSeed{
		{key: "appointment fixture", appointment: &booked.ID},
		{key: "schedule fixture", revision: &occurrence.RevisionID, slot: 1},
		{key: "measured wheel fixture", revision: &occurrence.RevisionID, wheel: &wheel, phase: "condition", slot: 2},
		{key: "renewal fixture", renewal: &term},
		{key: "coverage fixture", warranty: &warranty},
	}
	for i := range facts {
		row := &facts[i]
		row.id, row.destination = uuid.New(), dest.ID
		row.delivered, row.uncertain, row.retry, row.claim = uuid.New(), uuid.New(), uuid.New(), uuid.New()
		exec(`INSERT INTO garage_deadlines (id, created_at, updated_at, entity_id, appointment_id, schedule_revision_id,
			wheel_measurement_id, renewal_term_id, coverage_term_id, slot, phase, occurrence_key, quiet_through_stage)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.id, usageTestNow, usageTestNow, entityID, row.appointment, row.revision, row.wheel, row.renewal, row.warranty,
			row.slot, row.phase, row.key, "check_reading")
		const delivery = `INSERT INTO garage_deliveries (id, created_at, updated_at, deadline_id, destination_id,
			stage, state, claim_token, attempts, next_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		exec(delivery, row.delivered, usageTestNow, usageTestNow, row.id, dest.ID, "check_reading", "delivered", nil, 1, nil)
		row.claimState = "uncertain"
		var claimExpires *time.Time
		if i >= 2 {
			row.claimState = "sending"
			claimExpires = new(usageTestNow.Add(time.Minute))
		}
		exec(delivery, row.uncertain, usageTestNow, usageTestNow, row.id, dest.ID, "due", row.claimState, row.claim, 2, claimExpires)
		exec(delivery, row.retry, usageTestNow, usageTestNow, row.id, dest.ID, "approaching", "retry", nil, 3, usageTestNow.Add(time.Minute))
	}
	return facts
}

func verifyIssueDeadlineDeliveries(t *testing.T, f garageFixture, sc Context, prior issueDeadlineSeed) {
	t.Helper()
	delivered, err := f.client.GarageDelivery.Get(sc, prior.delivered)
	require.NoError(t, err)
	require.Equal(t, garagedelivery.StateDelivered, delivered.State)
	require.Equal(t, 1, delivered.Attempts)
	uncertain, err := f.client.GarageDelivery.Get(sc, prior.uncertain)
	require.NoError(t, err)
	require.Equal(t, garagedelivery.State(prior.claimState), uncertain.State)
	if prior.claimState == "sending" {
		require.NotNil(t, uncertain.NextAt)
		require.True(t, uncertain.NextAt.Equal(usageTestNow.Add(time.Minute)))
	}
	require.Equal(t, &prior.claim, uncertain.ClaimToken)
	require.Equal(t, 2, uncertain.Attempts)
	retry, err := f.client.GarageDelivery.Get(sc, prior.retry)
	require.NoError(t, err)
	require.Equal(t, garagedelivery.StateRetry, retry.State)
	require.NotNil(t, retry.NextAt)
	require.True(t, retry.NextAt.Equal(usageTestNow.Add(time.Minute)))
	require.Equal(t, 3, retry.Attempts)
	for _, delivery := range []*ent.GarageDelivery{delivered, uncertain, retry} {
		require.Equal(t, prior.destination, delivery.DestinationID)
		require.Equal(t, prior.id, delivery.DeadlineID)
	}
}

func verifyIssueDeadlineIndexes(t *testing.T, f garageFixture, sc Context, dialect string) {
	t.Helper()
	query := `SELECT name FROM pragma_index_list('garage_deadlines')
		UNION ALL SELECT name FROM pragma_index_list('garage_deliveries')`
	if dialect == config.DriverPostgres {
		query = `SELECT indexname FROM pg_indexes WHERE schemaname = current_schema() AND tablename IN ('garage_deadlines', 'garage_deliveries')`
	}
	rows, err := f.client.Sql().QueryContext(sc, query)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	indexes := make([]string, 0)
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		indexes = append(indexes, name)
	}
	require.NoError(t, rows.Err())
	for _, name := range []string{
		"garagedeadline_entity_id_occurrence_key", "garagedeadline_wheel_measurement_id", "garagedeadline_renewal_term_id",
		"garagedeadline_coverage_term_id", "garagedeadline_issue_followup_id", "garagedelivery_deadline_id_destination_id_stage",
		"garagedelivery_state_next_at", "garagedelivery_destination_id_claim_token",
	} {
		require.Contains(t, indexes, name)
	}
}
