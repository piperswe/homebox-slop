package repo

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecompletion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleconditionreport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

type ServiceScheduleSnapshot struct {
	PreviewRuleID     *uuid.UUID                    `json:"previewRuleId,omitempty"     extensions:"x-nullable,x-omitempty"`
	GroupID           uuid.UUID                     `json:"groupId"`
	ItemID            uuid.UUID                     `json:"itemId"`
	Today             string                        `json:"today"`
	TimeZone          string                        `json:"timeZone"`
	CanWrite          bool                          `json:"canWrite"`
	ProjectionLimited bool                          `json:"projectionLimited,omitempty"`
	Enabled           bool                          `json:"enabled"`
	Lifecycle         garage.Lifecycle              `json:"lifecycle"`
	Plans             []SchedulePlanView            `json:"plans"`
	Statuses          []garage.ServicePlanProgress  `json:"statuses"`
	Upcoming          []garage.ServiceUpcomingGroup `json:"upcoming"`
	Contexts          []ScheduleContextView         `json:"contexts"`
	Conditions        []ScheduleConditionView       `json:"conditions"`
}

type ServiceUpcomingItem struct {
	ItemID            uuid.UUID                     `json:"itemId"`
	Name              string                        `json:"name"`
	Upcoming          []garage.ServiceUpcomingGroup `json:"upcoming"`
	ProjectionLimited bool                          `json:"projectionLimited,omitempty"`
}

type ServiceUpcomingPage struct {
	GroupID    uuid.UUID             `json:"groupId"`
	Today      string                `json:"today"`
	Enabled    bool                  `json:"enabled"`
	Items      []ServiceUpcomingItem `json:"items"`
	NextCursor *uuid.UUID            `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type scheduleData struct {
	limited       map[uuid.UUID]bool
	plans         map[uuid.UUID][]*ent.SchedulePlan
	revisions     map[uuid.UUID]*ent.ScheduleRuleRevision
	contexts      map[uuid.UUID][]*ent.ScheduleContext
	conditions    map[uuid.UUID][]*ent.ScheduleConditionReport
	finish        map[garage.ServiceOccurrenceKey]*ent.ScheduleCompletion
	decisions     map[garage.ServiceOccurrenceKey]garage.ServiceOccurrenceDecision
	baselineLines map[uuid.UUID]*ent.ServiceLine
	byLine        map[uuid.UUID]garage.ServiceCompletion
	byItem        map[uuid.UUID][]garage.ServiceCompletion
	meters        map[uuid.UUID]garage.ServiceMeterHistory
	catalog       map[uuid.UUID]catalogStatusData
	wheels        map[uuid.UUID]wheelConditionSource
	wheelTimeline *wheelTimeline
}

func (r *GarageRepository) ServiceSchedules(ctx context.Context, gid, itemID uuid.UUID, now time.Time, paused bool) (ServiceScheduleSnapshot, error) {
	return r.scheduleItemSnapshot(ctx, gid, itemID, now, paused, false)
}

func (r *GarageRepository) ServiceSchedulesOnResume(ctx context.Context, gid, itemID uuid.UUID, now time.Time) (int, error) {
	snapshot, err := r.scheduleItemSnapshot(ctx, gid, itemID, now, false, true)
	if err != nil {
		return 0, err
	}
	if snapshot.ProjectionLimited {
		return 0, ErrScheduleProjectionLimit
	}
	pending := 0
	for _, group := range snapshot.Upcoming {
		if group.Actionable {
			pending++
		}
	}
	return pending, nil
}

func (r *GarageRepository) scheduleItemSnapshot(ctx context.Context, gid, itemID uuid.UUID, now time.Time, paused, resume bool) (ServiceScheduleSnapshot, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := serviceItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	data, err := loadScheduleData(ctx, tx.Client(), gid, []uuid.UUID{itemID}, today)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	if resume {
		copy := *item
		copy.Archived, copy.SoldDate, copy.GarageDispositionKind = false, time.Time{}, ""
		item = &copy
	}
	return data.snapshot(item, collection, today, now, paused)
}

func (r *GarageRepository) ServiceUpcoming(ctx context.Context, gid, cursor uuid.UUID, limit int, now time.Time, paused bool) (ServiceUpcomingPage, error) {
	limit = max(1, min(limit, maxUpcomingItemsPerPage))
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return ServiceUpcomingPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ServiceUpcomingPage{}, err
	}
	page := ServiceUpcomingPage{GroupID: gid, Enabled: collection.GarageEnabled, Items: []ServiceUpcomingItem{}}
	page.Today, err = serviceDay(collection.GarageTimeZone, now)
	if err != nil || !page.Enabled || paused {
		return page, err
	}
	items, err := scheduledCollectionItems(ctx, tx.Client(), gid, cursor, limit+1)
	if err != nil {
		return page, err
	}
	if len(items) > limit {
		items = items[:limit]
		page.NextCursor = &items[len(items)-1].ID
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	data, err := loadScheduleData(ctx, tx.Client(), gid, ids, page.Today)
	if err != nil {
		return page, err
	}
	for _, item := range items {
		status, err := data.snapshot(item, collection, page.Today, now, paused)
		if err != nil {
			return page, err
		}
		if len(status.Upcoming) != 0 || status.ProjectionLimited {
			page.Items = append(page.Items, ServiceUpcomingItem{
				ItemID: item.ID, Name: item.Name, Upcoming: status.Upcoming, ProjectionLimited: status.ProjectionLimited,
			})
		}
	}
	return page, nil
}

func scheduledCollectionItems(ctx context.Context, db *ent.Client, gid, cursor uuid.UUID, limit int) ([]*ent.Entity, error) {
	query := db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), vehicleActivePredicate(), hasEnabledSchedulePlan)
	if cursor != uuid.Nil {
		query.Where(entity.IDGT(cursor))
	}
	return query.Order(ent.Asc(entity.FieldID)).Limit(limit).All(ctx)
}

func hasEnabledSchedulePlan(sel *entsql.Selector) {
	plans := entsql.Table(scheduleplan.Table)
	sel.Where(entsql.Exists(entsql.Select(plans.C(scheduleplan.FieldID)).From(plans).Where(entsql.And(
		entsql.ColumnsEQ(plans.C(scheduleplan.FieldEntityID), sel.C(entity.FieldID)), entsql.EQ(plans.C(scheduleplan.FieldEnabled), true),
	))))
}

func loadScheduleData(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, today string) (scheduleData, error) {
	return loadScheduleDataForWheelRules(ctx, db, gid, ids, today, nil)
}

// Explicit decisions and catalog revisions need the selected rule's occurrence
// even when a paused plan omits it from the normal wheel evidence budget.
type scheduleWheelSelection func(*ent.ScheduleRuleRevision) bool

func loadScheduleDataForWheelRules(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, today string, selected scheduleWheelSelection) (scheduleData, error) {
	d := scheduleData{
		limited: make(map[uuid.UUID]bool),
		plans:   make(map[uuid.UUID][]*ent.SchedulePlan), revisions: make(map[uuid.UUID]*ent.ScheduleRuleRevision),
		contexts: make(map[uuid.UUID][]*ent.ScheduleContext), conditions: make(map[uuid.UUID][]*ent.ScheduleConditionReport),
		finish: make(map[garage.ServiceOccurrenceKey]*ent.ScheduleCompletion), decisions: make(map[garage.ServiceOccurrenceKey]garage.ServiceOccurrenceDecision),
		byLine: make(map[uuid.UUID]garage.ServiceCompletion), byItem: make(map[uuid.UUID][]garage.ServiceCompletion),
		meters: make(map[uuid.UUID]garage.ServiceMeterHistory), catalog: make(map[uuid.UUID]catalogStatusData),
		wheels: make(map[uuid.UUID]wheelConditionSource),
	}
	if len(ids) == 0 {
		return d, nil
	}
	budgets, err := scheduleBudgets(ctx, db, gid, ids)
	if err != nil {
		return d, err
	}
	readable := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if budget := budgets[id]; budget != nil && budget.exceedsLimit() {
			d.limited[id] = true
			continue
		}
		readable = append(readable, id)
	}
	if len(ids) == 1 && len(readable) == 0 {
		err = d.loadScheduleRecovery(ctx, db, gid, ids[0])
		return d, err
	}
	err = d.loadReadableSchedules(ctx, db, gid, readable, today, selected)
	return d, err
}

const recoveryConditionPage = 50

func (d *scheduleData) loadScheduleRecovery(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) error {
	plans, err := schedulePlansForItem(db, gid, itemID).Order(ent.Asc(scheduleplan.FieldName, scheduleplan.FieldID)).Limit(maxItemSchedulePlans).All(ctx)
	if err != nil {
		return err
	}
	contexts, err := scheduleContextsForItem(db, gid, itemID).Order(ent.Asc(schedulecontext.FieldDate, schedulecontext.FieldID)).Limit(maxItemScheduleContexts).All(ctx)
	if err != nil {
		return err
	}
	conditions, err := scheduleConditionsForItem(db, gid, itemID).
		Order(ent.Asc(scheduleconditionreport.FieldDate, scheduleconditionreport.FieldID)).Limit(recoveryConditionPage).All(ctx)
	if err != nil {
		return err
	}
	d.plans[itemID], d.contexts[itemID], d.conditions[itemID] = plans, contexts, conditions
	return nil
}

func (d *scheduleData) loadReadableSchedules(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, today string, selected scheduleWheelSelection) error {
	if len(ids) == 0 {
		return nil
	}
	plans, err := db.SchedulePlan.Query().Where(scheduleplan.EntityIDIn(ids...), scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		Order(ent.Asc(scheduleplan.FieldName, scheduleplan.FieldID)).WithRules(func(q *ent.ScheduleRuleQuery) { q.Order(ent.Asc(schedulerule.FieldID)) }).All(ctx)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		d.plans[plan.EntityID] = append(d.plans[plan.EntityID], plan)
	}
	contexts, err := db.ScheduleContext.Query().Where(schedulecontext.EntityIDIn(ids...),
		schedulecontext.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Order(ent.Asc(schedulecontext.FieldDate, schedulecontext.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range contexts {
		d.contexts[row.EntityID] = append(d.contexts[row.EntityID], row)
	}
	// scheduleBudgets already checked the report count for each item in this
	// read transaction. Load the reports and their visit evidence once per page.
	conditions, err := db.ScheduleConditionReport.Query().Where(scheduleconditionreport.EntityIDIn(ids...),
		scheduleconditionreport.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).
		Order(ent.Asc(scheduleconditionreport.FieldDate, scheduleconditionreport.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range conditions {
		d.conditions[row.EntityID] = append(d.conditions[row.EntityID], row)
	}
	return d.loadBoundedRuleEvidence(ctx, db, gid, ids, today, selected)
}

// Share the read budget across a page. Split a large page before loading more
// evidence than a single projection allows, and flag an oversized item alone.
func (d *scheduleData) loadBoundedRuleEvidence(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID, today string, selected scheduleWheelSelection) error {
	err := d.loadRuleEvidence(ctx, db, gid, ids, today, selected)
	if !errors.Is(err, ErrScheduleProjectionLimit) {
		return err
	}
	if len(ids) == 1 {
		d.limited[ids[0]] = true
		return nil
	}
	middle := len(ids) / 2
	if err := d.loadBoundedRuleEvidence(ctx, db, gid, ids[:middle], today, selected); err != nil {
		return err
	}
	return d.loadBoundedRuleEvidence(ctx, db, gid, ids[middle:], today, selected)
}

func latestScheduleRevisions(ctx context.Context, db *ent.Client, ruleIDs []uuid.UUID) ([]*ent.ScheduleRuleRevision, error) {
	return db.ScheduleRuleRevision.Query().Where(schedulerulerevision.RuleIDIn(ruleIDs...), func(sel *entsql.Selector) {
		newer := entsql.Table(schedulerulerevision.Table).As("newer_schedule_revision")
		sel.Where(entsql.NotExists(entsql.Select(newer.C(schedulerulerevision.FieldID)).From(newer).Where(entsql.And(
			entsql.ColumnsEQ(newer.C(schedulerulerevision.FieldRuleID), sel.C(schedulerulerevision.FieldRuleID)),
			entsql.ColumnsGT(newer.C(schedulerulerevision.FieldRevision), sel.C(schedulerulerevision.FieldRevision)),
		))))
	}).WithLimits(func(q *ent.ScheduleRuleLimitQuery) { q.WithMeter() }).WithRole().WithCatalogSources(withCatalogSource).All(ctx)
}

func (d *scheduleData) loadRuleEvidence(ctx context.Context, db *ent.Client, gid uuid.UUID, items []uuid.UUID, today string, selected scheduleWheelSelection) error {
	ruleOwners := make(map[uuid.UUID]uuid.UUID)
	activeRules := make(map[uuid.UUID]bool)
	for _, itemID := range items {
		for _, plan := range d.plans[itemID] {
			active := planSettingsFromRow(plan).schedule(plan.ID).Suppression(today) == ""
			for _, rule := range plan.Edges.Rules {
				ruleOwners[rule.ID] = itemID
				activeRules[rule.ID] = active && !rule.Retired
			}
		}
	}
	if len(ruleOwners) == 0 {
		return nil
	}
	// The target predicates use several parameters per rule. Cap their number
	// before constructing the SQL on either database.
	if len(ruleOwners) > maxItemScheduleRules {
		return ErrScheduleProjectionLimit
	}
	ruleIDs := slices.Collect(maps.Keys(ruleOwners))
	revisions, err := latestScheduleRevisions(ctx, db, ruleIDs)
	if err != nil {
		return err
	}
	meters := make(map[uuid.UUID]bool)
	targets := make(map[uuid.UUID]map[garage.ServiceTarget]bool)
	catalogOwners := make(map[uuid.UUID]bool)
	wheelTargets := make(map[uuid.UUID]map[wheelConditionTarget]bool)
	revisionIDs := make([]uuid.UUID, 0, len(revisions))
	for _, revision := range revisions {
		owner := ruleOwners[revision.RuleID]
		d.revisions[revision.RuleID] = revision
		revisionIDs = append(revisionIDs, revision.ID)
		active := activeRules[revision.RuleID] && revision.Confirmed && revision.EffectiveFrom <= today
		if (active || (selected != nil && selected(revision))) &&
			(revision.RoleID == nil || wheelConditionRole(revision.Edges.Role)) &&
			usesWheelConditions(revision.Mode, revision.ConditionSignal, revision.ConditionUnit) {
			if wheelTargets[owner] == nil {
				wheelTargets[owner] = make(map[wheelConditionTarget]bool)
			}
			addWheelConditionTarget(wheelTargets[owner], revision.Edges.Role, revision.Mode, revision.ConditionSignal, revision.ConditionUnit)
		}
		switch revision.Mode {
		case string(garage.ServiceRolling), string(garage.ServiceOnce), string(garage.ServiceFixed), scheduleConditionMode:
			if targets[owner] == nil {
				targets[owner] = make(map[garage.ServiceTarget]bool)
			}
			targets[owner][scheduleTargetFromRow(revision)] = true
		}
		for _, limit := range revision.Edges.Limits {
			if limit.MeterID != nil {
				meters[*limit.MeterID] = true
			}
		}
		if catalogSource(revision) != nil {
			catalogOwners[owner] = true
		}
	}

	decisions, err := db.ScheduleDecision.Query().Where(scheduledecision.ScheduleRevisionIDIn(revisionIDs...)).
		Order(ent.Asc(scheduledecision.FieldCreatedAt, scheduledecision.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range decisions {
		decision := scheduleDecisionFromRow(row)
		d.decisions[decision.Occurrence] = decision
		if row.UntilMeterID != nil {
			meters[*row.UntilMeterID] = true
		}
	}
	// Keep the meter selector bounded even when a page contains numerous
	// decisions tied to separate meters.
	if len(items) > 1 && len(meters) > maxItemScheduleRules {
		return ErrScheduleProjectionLimit
	}
	history, err := loadScheduleMeters(ctx, db, gid, items, meters, today)
	if err != nil {
		return err
	}
	maps.Copy(d.meters, history)

	if err := d.loadSpecializedRuleEvidence(ctx, db, gid, today, catalogOwners, wheelTargets); err != nil {
		return err
	}
	return d.loadScheduleCompletionEvidence(ctx, db, gid, items, ruleOwners, targets)
}

func (d *scheduleData) loadSpecializedRuleEvidence(ctx context.Context, db *ent.Client, gid uuid.UUID, today string,
	catalogOwners map[uuid.UUID]bool, wheelTargets map[uuid.UUID]map[wheelConditionTarget]bool) error {
	for owner := range catalogOwners {
		data, err := loadCatalogStatus(ctx, db, gid, owner)
		if err != nil {
			return err
		}
		d.catalog[owner] = data
	}
	for owner, targets := range wheelTargets {
		if err := d.loadScheduleWheelEvidence(ctx, db, gid, owner, today, targets); err != nil {
			return err
		}
	}
	return nil
}

func (d *scheduleData) loadScheduleCompletionEvidence(ctx context.Context, db *ent.Client, gid uuid.UUID, items []uuid.UUID,
	ruleOwners map[uuid.UUID]uuid.UUID, targets map[uuid.UUID]map[garage.ServiceTarget]bool) error {
	ruleIDs := slices.Collect(maps.Keys(ruleOwners))
	finished, err := db.ScheduleCompletion.Query().Where(schedulecompletion.HasScheduleRevisionWith(schedulerulerevision.RuleIDIn(ruleIDs...))).
		WithScheduleRevision().All(ctx)
	if err != nil {
		return err
	}
	// Stage these until the bounded service-line query succeeds so splitting
	// the page never leaves a completion without its evidence.
	best := make(map[garage.ServiceOccurrenceKey]*ent.ScheduleCompletion)
	for _, row := range finished {
		original := row.Edges.ScheduleRevision
		current := d.revisions[original.RuleID]
		if current == nil || current.Mode != original.Mode || scheduleTargetFromRow(current) != scheduleTargetFromRow(original) {
			continue
		}
		key := scheduleTaskKey(current.ID, row.ContextID, current.Mode, row.Session)
		if old := best[key]; old == nil || old.Edges.ScheduleRevision.Revision < original.Revision {
			best[key] = row
		}
	}
	linked := make(map[uuid.UUID]uuid.UUID, len(best))
	for _, row := range best {
		linked[row.LineID] = ruleOwners[row.Edges.ScheduleRevision.RuleID]
	}
	if err := d.loadScheduleServiceLines(ctx, db, gid, items, targets, linked); err != nil {
		return err
	}
	maps.Copy(d.finish, best)
	return nil
}

func (d *scheduleData) loadScheduleServiceLines(ctx context.Context, db *ent.Client, gid uuid.UUID, items []uuid.UUID,
	targets map[uuid.UUID]map[garage.ServiceTarget]bool, linked map[uuid.UUID]uuid.UUID) error {
	allTargets := make(map[garage.ServiceTarget]bool)
	for _, itemTargets := range targets {
		maps.Copy(allTargets, itemTargets)
	}
	if len(allTargets) == 0 && len(linked) == 0 {
		return nil
	}
	if len(items) > 1 && len(linked) > maxItemScheduleRules {
		return ErrScheduleProjectionLimit
	}
	matches := scheduleTargetLinePredicates(allTargets)
	if len(linked) > 0 {
		matches = append(matches, serviceline.IDIn(slices.Collect(maps.Keys(linked))...))
	}
	lines, err := boundedScheduleServiceLines(ctx, scheduleServiceLines(db, gid, items...).Where(serviceline.Or(matches...)))
	if err != nil {
		return err
	}
	historicalMeters, err := loadHistoricalScheduleMeters(ctx, db, lines, d.meters)
	if err != nil {
		return err
	}
	if d.baselineLines == nil {
		d.baselineLines = make(map[uuid.UUID]*ent.ServiceLine)
	}
	for _, line := range lines {
		owner, completion := scheduleEvidenceWithHistoricalUsage(line, historicalMeters, d.meters)
		matched := targets[owner][completion.Target]
		if matched || linked[line.ID] == owner && owner != uuid.Nil {
			d.byLine[line.ID] = completion
		}
		if matched {
			d.baselineLines[line.ID] = line
			d.byItem[owner] = append(d.byItem[owner], completion)
		}
	}
	return nil
}
