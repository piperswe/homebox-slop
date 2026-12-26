package repo

import (
	"context"
	"errors"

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

const (
	maxItemScheduleContexts  = 250
	maxItemScheduleRules     = 300
	maxItemScheduleStatuses  = 2000
	maxItemScheduleReports   = 500
	maxItemScheduleDecisions = 4096
	maxItemScheduleLinks     = 4096
	// Keep the whole response bounded even when every item is at its limit.
	maxUpcomingItemsPerPage = 5
)

// ErrScheduleProjectionLimit reports that a schedule must be reduced before expanding it.
var ErrScheduleProjectionLimit = errors.New("service schedule exceeds the item budget")

type scheduleBudget struct {
	plans     int64
	track     int64
	ride      int64
	storage   int64
	sessions  int64
	reports   int64
	decisions int64
	links     int64
	modes     map[string]int64
}

func (b scheduleBudget) statusWeight(mode string) int64 {
	switch garage.ServiceTaskPhase(mode) {
	case "":
		// A new rule is counted before its first revision is inserted.
		return 0
	case garage.ServiceEventPreSession:
		return b.sessions
	case garage.ServiceEventPreparation, garage.ServiceEventPost:
		return b.track
	case garage.ServicePreRide:
		return b.ride
	case garage.ServiceStoragePrep, garage.ServiceStorageReturn:
		return b.storage
	default:
		return 1
	}
}

func (b scheduleBudget) exceedsLimit() bool {
	if b.plans > maxItemSchedulePlans || b.reports > maxItemScheduleReports || b.decisions > maxItemScheduleDecisions || b.links > maxItemScheduleLinks ||
		b.track > maxItemScheduleContexts || b.ride > maxItemScheduleContexts || b.storage > maxItemScheduleContexts ||
		b.track+b.ride+b.storage > maxItemScheduleContexts {
		return true
	}
	rules, statuses := int64(maxItemScheduleRules), int64(maxItemScheduleStatuses)
	for mode, count := range b.modes {
		if count > rules {
			return true
		}
		rules -= count
		weight := b.statusWeight(mode)
		if weight != 0 {
			if count > statuses/weight {
				return true
			}
			statuses -= count * weight
		}
	}
	return false
}

// scheduleBudgets contains only grouped counts. The upper bound deliberately
// includes paused, retired, cancelled, future and historical records, because
// the item view still shows their status. A nil item list scopes a restore.
func scheduleBudgets(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*scheduleBudget, error) {
	budgets := make(map[uuid.UUID]*scheduleBudget)
	get := func(id uuid.UUID) *scheduleBudget {
		if budgets[id] == nil {
			budgets[id] = &scheduleBudget{modes: make(map[string]int64)}
		}
		return budgets[id]
	}
	owner := []predicate.Entity{entity.HasGroupWith(group.ID(gid))}
	if ids != nil {
		owner = append(owner, entity.IDIn(ids...))
	}
	var plans []struct {
		Item  uuid.UUID `json:"entity_id"`
		Count int64
	}
	if err := db.SchedulePlan.Query().Where(scheduleplan.HasEntityWith(owner...)).
		GroupBy(scheduleplan.FieldEntityID).Aggregate(ent.Count()).Scan(ctx, &plans); err != nil {
		return nil, err
	}
	for _, row := range plans {
		get(row.Item).plans = row.Count
	}

	var contexts []struct {
		Item     uuid.UUID `json:"entity_id"`
		Kind     string
		Count    int64
		Sessions int64
	}
	if err := db.ScheduleContext.Query().Where(schedulecontext.HasEntityWith(owner...)).
		GroupBy(schedulecontext.FieldEntityID, schedulecontext.FieldKind).Aggregate(ent.Count(), func(sel *entsql.Selector) string {
		return entsql.As(entsql.Sum(sel.C(schedulecontext.FieldSessionCount)), "sessions")
	}).Scan(ctx, &contexts); err != nil {
		return nil, err
	}
	for _, row := range contexts {
		budget := get(row.Item)
		switch row.Kind {
		case scheduleTrack:
			budget.track, budget.sessions = row.Count, row.Sessions
		case scheduleRide:
			budget.ride = row.Count
		case scheduleStorage:
			budget.storage = row.Count
		}
	}
	if err := measureScheduleRules(ctx, db, owner, get); err != nil {
		return nil, err
	}
	if err := measureScheduleEvidence(ctx, db, owner, get); err != nil {
		return nil, err
	}
	return budgets, nil
}

type scheduleOwnerCount struct {
	Item  uuid.UUID `json:"entity_id"`
	Count int64
}

func measureScheduleEvidence(ctx context.Context, db *ent.Client, owner []predicate.Entity, get func(uuid.UUID) *scheduleBudget) error {
	var reports []scheduleOwnerCount
	if err := db.ScheduleConditionReport.Query().Where(scheduleconditionreport.HasEntityWith(owner...)).
		GroupBy(scheduleconditionreport.FieldEntityID).Aggregate(ent.Count()).Scan(ctx, &reports); err != nil {
		return err
	}
	for _, row := range reports {
		get(row.Item).reports = row.Count
	}
	decisions, err := countScheduleRevisionEvidence(ctx, db, owner, scheduledecision.Table, scheduledecision.FieldScheduleRevisionID)
	if err != nil {
		return err
	}
	for _, row := range decisions {
		get(row.Item).decisions = row.Count
	}
	links, err := countScheduleRevisionEvidence(ctx, db, owner, schedulecompletion.Table, schedulecompletion.FieldScheduleRevisionID)
	if err != nil {
		return err
	}
	for _, row := range links {
		get(row.Item).links = row.Count
	}
	return nil
}

func countScheduleRevisionEvidence(ctx context.Context, db *ent.Client, owner []predicate.Entity, table, revisionKey string) ([]scheduleOwnerCount, error) {
	var rows []scheduleOwnerCount
	err := db.SchedulePlan.Query().Where(scheduleplan.HasEntityWith(owner...)).
		GroupBy(scheduleplan.FieldEntityID).Aggregate(func(sel *entsql.Selector) string {
		rules := entsql.Table(schedulerule.Table)
		revisions := entsql.Table(schedulerulerevision.Table)
		evidence := entsql.Table(table)
		sel.Join(rules).On(sel.C(scheduleplan.FieldID), rules.C(schedulerule.FieldPlanID))
		sel.Join(revisions).On(rules.C(schedulerule.FieldID), revisions.C(schedulerulerevision.FieldRuleID))
		sel.Join(evidence).On(revisions.C(schedulerulerevision.FieldID), evidence.C(revisionKey))
		return ent.Count()(sel)
	}).Scan(ctx, &rows)
	return rows, err
}

func measureScheduleRules(ctx context.Context, db *ent.Client, owner []predicate.Entity, get func(uuid.UUID) *scheduleBudget) error {
	var rows []struct {
		Item  uuid.UUID `json:"entity_id"`
		Mode  *string
		Count int64
	}
	err := db.SchedulePlan.Query().Where(scheduleplan.HasEntityWith(owner...)).
		GroupBy(scheduleplan.FieldEntityID).Aggregate(ent.Count(), func(sel *entsql.Selector) string {
		rules := entsql.Table(schedulerule.Table)
		sel.Join(rules).On(sel.C(scheduleplan.FieldID), rules.C(schedulerule.FieldPlanID))
		current := entsql.Table(schedulerulerevision.Table).As("current_revision")
		revisions := entsql.Table(schedulerulerevision.Table).As("rule_revisions")
		latest := entsql.Select(revisions.C(schedulerulerevision.FieldID)).From(revisions).
			Where(entsql.ColumnsEQ(revisions.C(schedulerulerevision.FieldRuleID), rules.C(schedulerule.FieldID))).
			OrderBy(entsql.Desc(revisions.C(schedulerulerevision.FieldRevision))).Limit(1)
		sel.LeftJoin(current).OnP(entsql.P(func(b *entsql.Builder) {
			b.Ident(current.C(schedulerulerevision.FieldID)).WriteOp(entsql.OpEQ).Wrap(func(b *entsql.Builder) { b.Join(latest) })
		}))
		sel.GroupBy(current.C(schedulerulerevision.FieldMode))
		return entsql.As(current.C(schedulerulerevision.FieldMode), schedulerulerevision.FieldMode)
	}).Scan(ctx, &rows)
	if err != nil {
		return err
	}
	for _, row := range rows {
		mode := ""
		if row.Mode != nil {
			mode = *row.Mode
		}
		get(row.Item).modes[mode] = row.Count
	}
	return nil
}

func checkScheduleBudget(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) error {
	budgets, err := scheduleBudgets(ctx, db, gid, []uuid.UUID{itemID})
	if err != nil {
		return err
	}
	if budget := budgets[itemID]; budget != nil && budget.exceedsLimit() {
		return ErrScheduleProjectionLimit
	}
	return nil
}

func checkScheduleRuleChange(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, previousMode, proposedMode string) error {
	if previousMode == proposedMode {
		return nil
	}
	budgets, err := scheduleBudgets(ctx, db, gid, []uuid.UUID{itemID})
	if err != nil {
		return err
	}
	budget := budgets[itemID]
	if budget == nil {
		budget = &scheduleBudget{modes: make(map[string]int64)}
	}
	if previousMode != "" {
		// Let legacy oversized items reduce their cost incrementally.
		if budget.statusWeight(proposedMode) <= budget.statusWeight(previousMode) {
			return nil
		}
	}
	budget.modes[previousMode]--
	budget.modes[proposedMode]++
	if budget.exceedsLimit() {
		return ErrScheduleProjectionLimit
	}
	return nil
}
