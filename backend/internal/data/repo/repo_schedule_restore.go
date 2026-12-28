package repo

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecompletion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleconditionreport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
)

const archiveRuleOwner = `FROM schedule_rule_revisions r JOIN schedule_rules s ON s.id = r.rule_id
	JOIN schedule_plans p ON p.id = s.plan_id JOIN entities e ON e.id = p.entity_id `

var scheduleRestoreChecks = []serviceRestoreCheck{
	{"schedule owner", `SELECT count(*) FROM entities e JOIN entity_types t ON t.id = e.entity_type_entities
		WHERE e.group_entities = ? AND (e.quantity <> 1 OR t.is_location) AND (
		EXISTS (SELECT 1 FROM schedule_plans p WHERE p.entity_id = e.id) OR
		EXISTS (SELECT 1 FROM schedule_contexts c WHERE c.entity_id = e.id) OR
		EXISTS (SELECT 1 FROM schedule_condition_reports c WHERE c.entity_id = e.id))`},
	{"schedule revision target", `SELECT count(*) ` + archiveRuleOwner + `
		LEFT JOIN equipment_roles target ON target.id = r.role_id LEFT JOIN service_operation_revisions op ON op.id = r.operation_revision_id
		WHERE e.group_entities = ? AND ((target.id IS NOT NULL AND target.entity_id <> e.id) OR
		((op.id IS NULL) <> (r.operation_key NOT LIKE 'custom.%')) OR
		(op.id IS NOT NULL AND (op.group_id <> e.group_entities OR op.key <> r.operation_key OR op.revision <> r.operation_revision)))`},
	{"schedule meter or baseline reading", `SELECT count(*) ` + archiveRuleOwner + `
		JOIN schedule_rule_limits l ON l.schedule_revision_id = r.id LEFT JOIN usage_meters m ON m.id = l.meter_id
		LEFT JOIN usage_readings a ON a.id = l.baseline_reading_id WHERE e.group_entities = ? AND
		((m.id IS NOT NULL AND m.entity_id <> e.id) OR (a.id IS NOT NULL AND a.meter_id <> l.meter_id))`},
	{"schedule event series", `SELECT count(*) FROM schedule_contexts c JOIN entities e ON e.id = c.entity_id
		LEFT JOIN schedule_contexts parent ON parent.id = c.series_id WHERE e.group_entities = ? AND (
		(parent.id IS NULL AND c.occurrence <> 1) OR (parent.id IS NOT NULL AND
		(parent.entity_id <> c.entity_id OR parent.series_id IS NOT NULL OR parent.kind <> 'track' OR c.kind <> 'track')))`},
	{"schedule condition target or visit", `SELECT count(*) FROM schedule_condition_reports c JOIN entities e ON e.id = c.entity_id
		LEFT JOIN equipment_roles target ON target.id = c.role_id LEFT JOIN service_visits v ON v.id = c.visit_id
		WHERE e.group_entities = ? AND ((target.id IS NOT NULL AND target.entity_id <> e.id) OR (v.id IS NOT NULL AND v.entity_id <> e.id))`},
	{"schedule decision references", `SELECT count(*) ` + archiveRuleOwner + `
		JOIN schedule_decisions d ON d.schedule_revision_id = r.id LEFT JOIN schedule_contexts c ON c.id = d.context_id
		LEFT JOIN schedule_condition_reports o ON o.id = d.condition_report_id
		LEFT JOIN garage_wheel_measurements wheel ON wheel.id = d.wheel_measurement_id
		LEFT JOIN usage_meters m ON m.id = d.until_meter_id
		LEFT JOIN service_lines l ON l.id = d.baseline_line_id LEFT JOIN service_visits v ON v.id = l.visit_id
		LEFT JOIN historical_events h ON h.id = l.historical_event_id WHERE e.group_entities = ? AND (
		(` + restoredWheelConditionMismatch + `) OR
		(c.id IS NOT NULL AND c.entity_id <> e.id) OR (o.id IS NOT NULL AND o.entity_id <> e.id) OR (m.id IS NOT NULL AND m.entity_id <> e.id) OR
		(l.id IS NOT NULL AND (COALESCE(v.entity_id,h.entity_id) <> e.id OR l.operation_key <> r.operation_key OR l.effect <> r.effect OR
		(l.role_id IS NULL) <> (r.role_id IS NULL) OR l.role_id <> r.role_id)))`},
	{"schedule completion references", `SELECT count(*) ` + archiveRuleOwner + `
		JOIN schedule_completions l ON l.schedule_revision_id = r.id JOIN schedule_contexts c ON c.id = l.context_id
		JOIN service_lines work ON work.id = l.line_id LEFT JOIN service_visits v ON v.id = work.visit_id
		LEFT JOIN historical_events h ON h.id = work.historical_event_id WHERE e.group_entities = ? AND (
		c.entity_id <> e.id OR COALESCE(v.entity_id,h.entity_id) <> e.id OR work.operation_key <> r.operation_key OR work.effect <> r.effect OR
		(work.role_id IS NULL) <> (r.role_id IS NULL) OR work.role_id <> r.role_id OR
		(r.mode = 'pre_session' AND (l.session < 1 OR l.session > c.session_count)) OR (r.mode <> 'pre_session' AND l.session <> 0) OR
		(r.mode IN ('preparation','pre_session','post_event') AND c.kind <> 'track') OR
		(r.mode = 'pre_ride' AND c.kind <> 'ride') OR (r.mode IN ('storage_prep','storage_return') AND c.kind <> 'storage') OR
		r.mode NOT IN ('preparation','pre_session','post_event','pre_ride','storage_prep','storage_return'))`},
}

func ValidateRestoredSchedules(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	for _, check := range scheduleRestoreChecks {
		query := check.sql
		if dbDialect == dialect.Postgres {
			query = strings.ReplaceAll(query, "?", "$1")
		}
		var bad int
		if err := tx.QueryRowContext(ctx, query, gid).Scan(&bad); err != nil {
			return err
		}
		if bad != 0 {
			return fmt.Errorf("invalid %s", check.label)
		}
	}
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	budgets, err := scheduleBudgets(ctx, db, gid, nil)
	if err != nil {
		return err
	}
	for itemID, budget := range budgets {
		if budget.exceedsLimit() {
			return fmt.Errorf("item %s: %w", itemID, ErrScheduleProjectionLimit)
		}
		if budget.modes[""] > 0 {
			return fmt.Errorf("%w: restored schedule rule is missing its revision", garage.ErrServiceInterval)
		}
	}
	if err := validateRestoredSchedulePlans(ctx, db, gid); err != nil {
		return err
	}
	if err := validateRestoredScheduleContexts(ctx, db, gid); err != nil {
		return err
	}
	return validateRestoredScheduleActions(ctx, db, gid)
}

func validateRestoredSchedulePlans(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	plans, err := db.SchedulePlan.Query().Where(scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range plans {
		if err := planSettingsFromRow(row).schedule(row.ID).Validate(); err != nil {
			return err
		}
	}
	var counts []struct {
		PlanID uuid.UUID `json:"plan_id"`
		Count  int
	}
	err = db.ScheduleRule.Query().Where(schedulerule.HasPlanWith(
		scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid))))).
		GroupBy(schedulerule.FieldPlanID).Aggregate(ent.Count()).Scan(ctx, &counts)
	if err != nil {
		return err
	}
	for _, count := range counts {
		if count.Count > maxPlanScheduleRules {
			return ErrScheduleProjectionLimit
		}
	}
	rows, err := db.ScheduleRuleRevision.Query().Where(schedulerulerevision.HasRuleWith(schedulerule.HasPlanWith(
		scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid)))))).
		WithLimits(func(q *ent.ScheduleRuleLimitQuery) { q.WithMeter() }).WithRole().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		operation, err := storedScheduleOperation(ctx, db, gid, row)
		if err != nil {
			return err
		}
		if role := row.Edges.Role; role != nil && (role.Component != operation.Component ||
			(role.Position != "" && len(operation.Positions) > 0 && !slices.Contains(operation.Positions, role.Position))) {
			return fmt.Errorf("%w: operation and role do not match", garage.ErrServiceInterval)
		}
		def := scheduleDefinitionFromRow(row)
		if err := validateScheduleDefinition(row.RuleID, def, serviceRestoredLastDay); err != nil {
			return err
		}
		for _, value := range def.Limits {
			if err := validateRestoredScheduleLimit(value); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRestoredScheduleLimit(limit ScheduleLimitSettings) error {
	if limit.BaselineTotal != "" && !validRestoredScheduleQuantity(limit.BaselineTotal) {
		return garage.ErrServiceInterval
	}
	if limit.SourceAmount != "" {
		_, err := garage.NormalizeQuantity(limit.SourceAmount, limit.SourceUnit, limit.Dimension)
		return err
	}
	return nil
}

func validateRestoredScheduleContexts(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	owner := entity.HasGroupWith(group.ID(gid))
	contexts, err := db.ScheduleContext.Query().Where(schedulecontext.HasEntityWith(owner)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range contexts {
		settings := scheduleContextView(row).ScheduleContextSettings
		// Import retains dates even if the destination's collection date differs.
		location, err := time.LoadLocation(settings.TimeZone)
		if err != nil {
			return err
		}
		clock := time.Date(9999, time.December, 31, 12, 0, 0, 0, location)
		if err := validateScheduleContext(ctx, db, gid, row.EntityID, row.ID, settings, clock); err != nil {
			return err
		}
	}
	reports, err := db.ScheduleConditionReport.Query().Where(scheduleconditionreport.HasEntityWith(owner)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range reports {
		settings := scheduleConditionView(row).ScheduleConditionSettings
		if settings.VisitID == nil {
			settings.AfterService = false
		}
		if err := validateScheduleCondition(ctx, db, gid, row.EntityID, serviceRestoredLastDay, settings, false); err != nil {
			return err
		}
	}
	return nil
}

var restoredScheduleQuantity = regexp.MustCompile("^[0-9]+(/[1-9][0-9]*)?$")

func validRestoredScheduleQuantity(raw string) bool {
	if len(raw) > 128 || !restoredScheduleQuantity.MatchString(raw) {
		return false
	}
	quantity, ok := new(big.Rat).SetString(raw)
	return ok && quantity.RatString() == raw
}

func validateRestoredScheduleActions(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	scope := []predicate.ScheduleRuleRevision{schedulerulerevision.HasRuleWith(schedulerule.HasPlanWith(
		scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid)))))}
	completions, err := db.ScheduleCompletion.Query().Where(schedulecompletion.HasScheduleRevisionWith(scope...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range completions {
		if !validScheduleBaseline(garage.ServiceDateRange{Earliest: row.WindowFrom, Latest: row.WindowThrough}) {
			return fmt.Errorf("%w: invalid restored completion window", garage.ErrServiceInterval)
		}
	}
	decisions, err := db.ScheduleDecision.Query().Where(scheduledecision.HasScheduleRevisionWith(scope...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range decisions {
		if !validRestoredScheduleDecision(row) {
			return fmt.Errorf("%w: invalid restored decision", garage.ErrServiceInterval)
		}
	}
	return nil
}

func validRestoredScheduleDecision(row *ent.ScheduleDecision) bool {
	kind := garage.ServiceDecisionKind(row.Kind)
	if !garage.ServiceText(row.Reason, 800, kind == garage.ServiceSkip) {
		return false
	}
	switch kind {
	case garage.ServiceSkip, garage.ServiceClear:
		return row.UntilDate == "" && row.UntilMeterID == nil && row.UntilQuantity == "" && row.UntilContinuity == 0
	case garage.ServiceSnooze:
		_, validQuantity := parseScheduleSnoozeQuantity(row.UntilQuantity)
		return (row.UntilDate != "" || row.UntilMeterID != nil) &&
			(row.UntilDate == "" || garage.ValidServiceDay(row.UntilDate)) &&
			((row.UntilMeterID == nil && row.UntilQuantity == "" && row.UntilContinuity == 0) ||
				(row.UntilMeterID != nil && row.UntilContinuity >= 0 && validQuantity))
	default:
		return false
	}
}
