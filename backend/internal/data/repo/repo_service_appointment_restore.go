package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var appointmentRestoreChecks = []serviceRestoreCheck{
	{"appointment entry ownership", `SELECT count(*) FROM service_appointments a
		JOIN entities e ON e.id = a.entity_id JOIN entity_types t ON t.id = e.entity_type_entities
		JOIN maintenance_entries m ON m.id = a.entry_id LEFT JOIN service_visits v ON v.entry_id = m.id
		WHERE e.group_entities = ? AND (m.entity_id <> e.id OR e.quantity <> 1 OR t.is_location OR
		(a.state = 'completed') <> (v.id IS NOT NULL) OR
		(v.id IS NOT NULL AND (v.entity_id <> e.id OR v.group_id <> e.group_entities)))`},
	{"appointment target references", `SELECT count(*) FROM service_appointment_targets w
		JOIN service_appointments a ON a.id = w.appointment_id JOIN entities e ON e.id = a.entity_id
		JOIN schedule_rule_revisions r ON r.id = w.schedule_revision_id JOIN schedule_rules q ON q.id = r.rule_id
		JOIN schedule_plans p ON p.id = q.plan_id
		LEFT JOIN schedule_contexts c ON c.id = w.context_id
		LEFT JOIN schedule_condition_reports o ON o.id = w.condition_report_id
		LEFT JOIN garage_wheel_measurements wheel ON wheel.id = w.wheel_measurement_id
		LEFT JOIN service_lines b ON b.id = w.baseline_line_id LEFT JOIN service_visits bv ON bv.id = b.visit_id
		LEFT JOIN historical_events bh ON bh.id = b.historical_event_id
		LEFT JOIN service_lines l ON l.id = w.performed_line_id LEFT JOIN service_visits v ON v.id = l.visit_id
		WHERE e.group_entities = ? AND (
			p.entity_id <> e.id OR (c.id IS NOT NULL AND c.entity_id <> e.id) OR (o.id IS NOT NULL AND o.entity_id <> e.id) OR
			(` + restoredWheelConditionMismatch + `) OR
			NOT (
				(w.phase IN ('','interval_review') AND w.context_id IS NULL AND w.condition_report_id IS NULL
					AND w.wheel_measurement_id IS NULL AND (r.mode IN ('fixed','rolling','once') OR (w.phase = '' AND r.mode = 'condition')))
				OR (w.phase = r.mode AND r.mode NOT IN ('fixed','rolling','once'))
			) OR
			(w.phase = 'pre_session') <> (w.session > 0) OR
			(b.id IS NOT NULL AND (COALESCE(bv.entity_id,bh.entity_id) <> e.id OR b.operation_key <> r.operation_key OR
				b.effect <> r.effect OR (b.role_id IS NULL) <> (r.role_id IS NULL) OR b.role_id <> r.role_id)) OR
			(l.id IS NOT NULL AND (v.id IS NULL OR v.entry_id <> a.entry_id OR l.operation_key <> r.operation_key OR
				l.effect <> r.effect OR (l.role_id IS NULL) <> (r.role_id IS NULL) OR l.role_id <> r.role_id)) OR
			(w.outcome = 'pending' AND a.state <> 'pending') OR
			(w.outcome IN ('deferred','performed') AND a.state <> 'completed')
		)`},
}

func ValidateRestoredAppointments(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	for _, check := range appointmentRestoreChecks {
		query := check.sql
		if dialect == "postgres" {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var invalid int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&invalid); err != nil {
			return err
		}
		if invalid != 0 {
			return fmt.Errorf("invalid %s", check.label)
		}
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dialect, "3"), entsql.Conn{ExecQuerier: tx})))
	rows, err := db.ServiceAppointment.Query().Where(serviceappointment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		WithEntry().All(ctx)
	if err != nil {
		return err
	}
	for _, appointment := range rows {
		entry := appointment.Edges.Entry
		if !garage.ValidServiceDay(types.DateFromDBTime(entry.ScheduledDate).String()) ||
			(appointment.State == serviceappointment.StateCompleted) != garage.HasInventoryDate(entry.Date) {
			return fmt.Errorf("%w: appointment dates and state do not agree", garage.ErrServiceInput)
		}
	}
	return nil
}

// MarkRestoredReminderReview resets local worker state inside the import
// transaction. The owner sees due work while external effects stay paused.
func MarkRestoredReminderReview(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID, now time.Time) error {
	query := `INSERT INTO garage_reminder_runs
		(id, group_id, created_at, updated_at, restore_review) VALUES (?, ?, ?, ?, true)
		ON CONFLICT (group_id) DO UPDATE SET updated_at = excluded.updated_at, restore_review = true,
		last_evaluated_at = NULL, next_calendar_at = NULL, last_failure_at = NULL, desired_generation = 0, evaluated_generation = 0`
	if dialect == "postgres" {
		for _, placeholder := range []string{"$1", "$2", "$3", "$4"} {
			query = strings.Replace(query, "?", placeholder, 1)
		}
	}
	_, err := tx.ExecContext(ctx, query, uuid.New(), gid, now, now)
	return err
}
