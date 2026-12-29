package repo

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceoperationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

const (
	scheduleConditionMode    = "condition"
	scheduleInitial          = "initial"
	scheduleSubsequent       = "subsequent"
	scheduleSevereInitial    = "severe_initial"
	scheduleSevereRepeat     = "severe_subsequent"
	MaxScheduleLimitVariants = 4
)

type ScheduleLimitSettings struct {
	Variant         string           `json:"variant"`
	MeterID         *uuid.UUID       `json:"meterId,omitempty"           extensions:"x-nullable,x-omitempty"`
	BaselineReading *uuid.UUID       `json:"baselineReadingId,omitempty" extensions:"x-nullable,x-omitempty"`
	Dimension       garage.Dimension `json:"dimension,omitempty"`
	Months          int              `json:"months"`
	Days            int              `json:"days"`
	LeadDays        int              `json:"leadDays"`
	Amount          string           `json:"amount,omitempty"`
	Unit            string           `json:"unit,omitempty"`
	LeadUsage       string           `json:"leadUsage,omitempty"`
	BaselineTotal   string           `json:"baselineLifetime,omitempty"`
	SourceMonths    int              `json:"sourceMonths,omitempty"`
	SourceDays      int              `json:"sourceDays,omitempty"`
	SourceAmount    string           `json:"sourceAmount,omitempty"`
	SourceUnit      string           `json:"sourceUnit,omitempty"`
	catalogBaseline string
}

type ScheduleRuleDefinition struct {
	Name               string                            `json:"name"`
	Target             garage.ServiceTarget              `json:"target"`
	OperationRevision  int                               `json:"operationRevision"`
	Mode               string                            `json:"mode"`
	Confirmed          bool                              `json:"confirmed"`
	SourceName         string                            `json:"sourceName,omitempty"`
	SourceReference    string                            `json:"sourceReference,omitempty"`
	EffectiveFrom      string                            `json:"effectiveFrom,omitempty"`
	EligibleFrom       string                            `json:"eligibleFrom,omitempty"`
	Baseline           garage.ServiceDateRange           `json:"baseline"`
	BaselineOrder      int                               `json:"baselineOrder,omitempty"`
	BaselinePhase      garage.ServiceIntervalPhase       `json:"baselinePhase,omitempty"`
	FixedEarlyDays     int                               `json:"fixedEarlyDays,omitempty"`
	FixedEarlyUsage    string                            `json:"fixedEarlyUsage,omitempty"`
	ConditionSignal    string                            `json:"conditionSignal,omitempty"`
	ConditionCompare   garage.ServiceConditionComparison `json:"conditionComparison,omitempty"`
	ConditionThreshold string                            `json:"conditionThreshold,omitempty"`
	ConditionUnit      string                            `json:"conditionUnit,omitempty"`
	TaskDays           int                               `json:"taskDays,omitempty"`
	RidingOnly         bool                              `json:"ridingOnly"`
	Limits             []ScheduleLimitSettings           `json:"limits"`
}

type ScheduleRuleUpdate struct {
	ScheduleRuleDefinition
	Retired          bool   `json:"retired"`
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

// ValidateLimitVariants checks the bounded interval list without database access.
func (def ScheduleRuleDefinition) ValidateLimitVariants() error {
	return validateScheduleLimitVariants(def.Limits, func(limit ScheduleLimitSettings) string { return limit.Variant })
}

func validateScheduleLimitVariants[T any](limits []T, variantOf func(T) string) error {
	if len(limits) > MaxScheduleLimitVariants {
		return fmt.Errorf("%w: use at most %d interval variants", garage.ErrServiceInterval, MaxScheduleLimitVariants)
	}
	seen := make(map[string]bool, len(limits))
	for _, limit := range limits {
		variant := variantOf(limit)
		switch variant {
		case scheduleInitial, scheduleSubsequent, scheduleSevereInitial, scheduleSevereRepeat:
		default:
			return garage.ErrServiceInterval
		}
		if seen[variant] {
			return fmt.Errorf("%w: interval variants must be unique", garage.ErrServiceInterval)
		}
		seen[variant] = true
	}
	return nil
}

type ScheduleRuleView struct {
	ScheduleRuleDefinition
	ID             uuid.UUID         `json:"id"`
	PlanID         uuid.UUID         `json:"planId"`
	RevisionID     uuid.UUID         `json:"revisionId"`
	Revision       int               `json:"revision"`
	Retired        bool              `json:"retired"`
	FixedFirstSlot int               `json:"fixedFirstSlot,omitempty"`
	CatalogSource  *catalog.Snapshot `json:"catalogSource,omitempty"  extensions:"x-nullable,x-omitempty"`
}

type ScheduleRuleRevisions struct {
	Rules      []ScheduleRuleView `json:"rules"`
	NextBefore int                `json:"nextBefore,omitempty"`
}

func (r *GarageRepository) ScheduleRuleRevisions(ctx context.Context, gid, itemID, planID, id uuid.UUID, before, limit int) (ScheduleRuleRevisions, error) {
	out := ScheduleRuleRevisions{Rules: []ScheduleRuleView{}}
	if _, err := schedulePlansForItem(r.db, gid, itemID).Where(scheduleplan.ID(planID)).OnlyID(ctx); err != nil {
		return out, err
	}
	rule, err := scheduleRuleInPlan(ctx, r.db, planID, id)
	if err != nil {
		return out, err
	}
	query := r.db.ScheduleRuleRevision.Query().Where(schedulerulerevision.RuleID(id)).
		Order(ent.Desc(schedulerulerevision.FieldRevision)).WithLimits(func(q *ent.ScheduleRuleLimitQuery) { q.WithMeter() }).WithCatalogSources(withCatalogSource).Limit(limit + 1)
	if before > 0 {
		query.Where(schedulerulerevision.RevisionLT(before))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextBefore = rows[limit-1].Revision
	}
	for _, row := range rows {
		view, err := scheduleRuleView(rule, row, scheduleDefinitionFromRow(row))
		if err != nil {
			return out, err
		}
		out.Rules = append(out.Rules, view)
	}
	return out, nil
}

func (r *GarageRepository) PreviewScheduleRule(ctx context.Context, gid, itemID, planID, id uuid.UUID, in ScheduleRuleUpdate, now time.Time) (ServiceScheduleSnapshot, error) {
	if err := in.ValidateLimitVariants(); err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	if !collection.GarageEnabled {
		return ServiceScheduleSnapshot{}, ErrGarageDisabled
	}
	previewID, err := r.SaveScheduleRule(ctx, tx, gid, itemID, planID, id, in, now)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	item, err := serviceItem(ctx, tx.Client(), gid, itemID)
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
	if data.limited[itemID] {
		return ServiceScheduleSnapshot{}, ErrScheduleProjectionLimit
	}
	snapshot, err := data.snapshot(item, collection, today, now, false)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	snapshot.PreviewRuleID = &previewID
	return snapshot, nil
}

func scheduleRuleInPlan(ctx context.Context, db *ent.Client, planID, ruleID uuid.UUID) (*ent.ScheduleRule, error) {
	return db.ScheduleRule.Query().Where(schedulerule.ID(ruleID), schedulerule.PlanID(planID)).Only(ctx)
}

func (r *GarageRepository) SaveScheduleRule(ctx context.Context, tx *ent.Tx, gid, itemID, planID, ruleID uuid.UUID, in ScheduleRuleUpdate, now time.Time) (uuid.UUID, error) {
	return r.saveScheduleRule(ctx, tx, gid, itemID, planID, ruleID, in, nil, now)
}

func (r *GarageRepository) saveScheduleRule(ctx context.Context, tx *ent.Tx, gid, itemID, planID, ruleID uuid.UUID, in ScheduleRuleUpdate, proposedSource *ent.ScheduleCatalogSource, now time.Time) (uuid.UUID, error) {
	if err := in.ValidateLimitVariants(); err != nil {
		return uuid.Nil, err
	}
	item, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	plan, err := schedulePlansForItem(tx.Client(), gid, itemID).Where(scheduleplan.ID(planID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	ruleID, previous, err := prepareScheduleRule(ctx, tx, plan, ruleID, in, now)
	if err != nil {
		return uuid.Nil, err
	}
	def := in.ScheduleRuleDefinition
	def.Limits = slices.Clone(def.Limits)
	def.Name = strings.TrimSpace(def.Name)
	var previousMode string
	if previous != nil {
		previousMode = previous.Mode
	}
	if err := checkScheduleRuleChange(ctx, tx.Client(), gid, itemID, previousMode, def.Mode); err != nil {
		return uuid.Nil, err
	}
	source := proposedSource
	if source == nil {
		source = catalogSource(previous)
		if source != nil {
			snapshot, err := sourceSnapshot(source)
			if err != nil {
				return uuid.Nil, err
			}
			if def.Target != scheduleTargetFromRow(previous) || def.Mode != previous.Mode || def.OperationRevision != previous.OperationRevision {
				return uuid.Nil, fmt.Errorf("%w: create a separate manual rule to use a different target or mode", catalog.ErrInput)
			}
			preserveCatalogSource(&def, snapshot, previous)
		}
	}
	if !in.Retired {
		if err := checkCatalogSchedule(ctx, tx.Client(), gid, item, plan, source, def); err != nil {
			return uuid.Nil, err
		}
	}
	roleID, operationID, err := resolveScheduleTarget(ctx, tx.Client(), gid, itemID, def, previous)
	if err != nil {
		return uuid.Nil, err
	}
	readingDays := map[string]bool{}
	for ix := range def.Limits {
		readingDay, err := resolveScheduleLimit(ctx, tx.Client(), gid, itemID, def.Baseline, &def.Limits[ix])
		if err != nil {
			return uuid.Nil, err
		}
		if readingDay != "" {
			readingDays[readingDay] = true
		}
	}
	if def.Baseline == (garage.ServiceDateRange{}) && len(readingDays) == 1 {
		for day := range readingDays {
			def.Baseline = garage.ServiceDateRange{Earliest: day, Latest: day}
		}
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateScheduleDefinition(ruleID, def, today); err != nil {
		return uuid.Nil, err
	}
	firstSlot, err := fixedAdoptionSlot(ctx, tx.Client(), gid, itemID, ruleID, def, plan.SevereDuty, today, previous)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := insertScheduleRevision(ctx, tx, ruleID, in.ExpectedRevision+1, def, roleID, operationID, firstSlot, source, now); err != nil {
		return uuid.Nil, err
	}
	return ruleID, tx.SchedulePlan.UpdateOneID(plan.ID).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
}

func prepareScheduleRule(ctx context.Context, tx *ent.Tx, plan *ent.SchedulePlan, ruleID uuid.UUID, in ScheduleRuleUpdate, now time.Time) (uuid.UUID, *ent.ScheduleRuleRevision, error) {
	if ruleID == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, nil, err
		}
		count, err := plan.QueryRules().Count(ctx)
		if err != nil {
			return uuid.Nil, nil, err
		}
		if count >= maxPlanScheduleRules {
			return uuid.Nil, nil, fmt.Errorf("%w: use at most %d rules in a plan", garage.ErrServiceInterval, maxPlanScheduleRules)
		}
		id := uuid.New()
		err = tx.ScheduleRule.Create().SetID(id).SetPlanID(plan.ID).SetRetired(in.Retired).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		return id, nil, err
	}
	if _, err := scheduleRuleInPlan(ctx, tx.Client(), plan.ID, ruleID); err != nil {
		return uuid.Nil, nil, err
	}
	previous, err := currentScheduleRevision(ctx, tx.Client(), ruleID)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if err := checkServiceRevision(previous.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, nil, err
	}
	err = tx.ScheduleRule.UpdateOneID(ruleID).SetRetired(in.Retired).SetUpdatedAt(now).Exec(ctx)
	return ruleID, previous, err
}

func resolveScheduleTarget(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, rule ScheduleRuleDefinition, previous *ent.ScheduleRuleRevision) (*uuid.UUID, *uuid.UUID, error) {
	if garage.IsReceiptDetail(rule.Target.Operation) {
		return nil, nil, garage.ErrServiceInterval
	}
	if previous != nil && previous.OperationKey == rule.Target.Operation && previous.OperationRevision == rule.OperationRevision &&
		previous.Effect == rule.Target.Effect && optionalScheduleID(previous.RoleID) == rule.Target.RoleID {
		return previous.RoleID, previous.OperationRevisionID, nil
	}
	definition, customID, _, err := serviceOperationForLine(ctx, db, gid, ServiceLineInput{
		OperationKey: rule.Target.Operation, OperationRevision: rule.OperationRevision,
	}, nil)
	if err != nil {
		return nil, nil, err
	}
	if definition.Effect != rule.Target.Effect {
		return nil, nil, fmt.Errorf("%w: effect must match the selected operation revision", garage.ErrServiceInterval)
	}
	var roleID *uuid.UUID
	if rule.Target.RoleID != uuid.Nil {
		role := rule.Target.RoleID
		roleID = &role
	}
	return roleID, customID, checkServiceRole(ctx, db, itemID, definition, roleID, nil, nil)
}

func optionalScheduleID(value *uuid.UUID) uuid.UUID {
	if value == nil {
		return uuid.Nil
	}
	return *value
}

func resolveScheduleLimit(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, baseline garage.ServiceDateRange, limit *ScheduleLimitSettings) (string, error) {
	if limit.MeterID == nil {
		if limit.Amount != "" || limit.Unit != "" || limit.LeadUsage != "" || limit.BaselineReading != nil || limit.BaselineTotal != "" || limit.catalogBaseline != "" || limit.SourceAmount != "" || limit.SourceUnit != "" {
			return "", fmt.Errorf("%w: usage thresholds and baselines require a meter", garage.ErrServiceInterval)
		}
		return "", nil
	}
	meter, err := usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(*limit.MeterID)).Only(ctx)
	if err != nil {
		return "", err
	}
	limit.Dimension = garage.Dimension(meter.Dimension)
	readingDay := ""
	if limit.BaselineReading != nil {
		if limit.BaselineTotal != "" {
			return "", fmt.Errorf("%w: choose a baseline reading or a verified lifetime total", garage.ErrServiceInterval)
		}
		reading, err := db.UsageReading.Query().Where(usagereading.ID(*limit.BaselineReading), usagereading.MeterID(meter.ID)).Only(ctx)
		if err != nil {
			return "", err
		}
		if baseline.Earliest != "" && (reading.ObservedDate < baseline.Earliest || reading.ObservedDate > baseline.Latest) {
			return "", fmt.Errorf("%w: verified reading does not fall within the starting baseline dates", garage.ErrServiceInterval)
		}
		readingDay = reading.ObservedDate
	}
	if limit.catalogBaseline != "" {
		if limit.BaselineReading != nil || !validRestoredScheduleQuantity(limit.catalogBaseline) {
			return "", garage.ErrServiceInterval
		}
		limit.BaselineTotal = limit.catalogBaseline
	} else if limit.BaselineTotal != "" {
		value, err := garage.NormalizeQuantity(limit.BaselineTotal, limit.Unit, limit.Dimension)
		if err != nil {
			return "", err
		}
		limit.BaselineTotal = value
	}
	if limit.SourceAmount != "" || limit.SourceUnit != "" {
		_, err := garage.NormalizeQuantity(limit.SourceAmount, limit.SourceUnit, limit.Dimension)
		return readingDay, err
	}
	return readingDay, nil
}

func validScheduleBaseline(date garage.ServiceDateRange) bool {
	return date == (garage.ServiceDateRange{}) ||
		(garage.ValidServiceDay(date.Earliest) && garage.ValidServiceDay(date.Latest) && date.Earliest <= date.Latest)
}

func validateScheduleDefinition(id uuid.UUID, def ScheduleRuleDefinition, today string) error {
	if !garage.ServiceText(def.Name, 200, true) || !garage.ServiceText(def.SourceName, 255, false) || !garage.ServiceText(def.SourceReference, 500, false) ||
		def.TaskDays < 0 || def.TaskDays > 36600 || def.BaselineOrder < 0 || def.BaselineOrder > 1_000_000 || def.Baseline.Latest > today {
		return garage.ErrServiceInterval
	}
	if !validScheduleBaseline(def.Baseline) {
		return garage.ErrServiceInterval
	}
	if def.EffectiveFrom != "" {
		if date, err := time.Parse(time.DateOnly, def.EffectiveFrom); err != nil || date.Year() < 1800 {
			return garage.ErrServiceInterval
		}
	}
	if err := def.ValidateLimitVariants(); err != nil {
		return err
	}
	for _, limit := range def.Limits {
		if limit.SourceMonths < 0 || limit.SourceMonths > 1200 || limit.SourceDays < 0 || limit.SourceDays > 36600 {
			return garage.ErrServiceInterval
		}
	}
	switch def.Mode {
	case string(garage.ServiceRolling), string(garage.ServiceOnce), string(garage.ServiceFixed):
		for _, severe := range []bool{false, true} {
			rule := def.interval(id, id, severe, 0)
			if _, err := garage.EvaluateServiceInterval(rule, garage.ServiceIntervalInputs{Today: today}); err != nil {
				return err
			}
		}
	case scheduleConditionMode:
		if len(def.Limits) != 0 || !garage.ServiceText(def.ConditionSignal, 120, true) ||
			!garage.ServiceText(def.ConditionUnit, 30, false) {
			return garage.ErrServiceInterval
		}
		return def.condition(id, id).Validate()
	case string(garage.ServicePreRide), string(garage.ServiceEventPreparation), string(garage.ServiceEventPreSession), string(garage.ServiceEventPost), string(garage.ServiceStoragePrep), string(garage.ServiceStorageReturn):
		if len(def.Limits) != 0 {
			return garage.ErrServiceInterval
		}
	default:
		return fmt.Errorf("%w: unsupported service rule mode", garage.ErrServiceInterval)
	}
	return nil
}

func fixedAdoptionSlot(ctx context.Context, db *ent.Client, gid, itemID, ruleID uuid.UUID, def ScheduleRuleDefinition, severe bool, today string, previous *ent.ScheduleRuleRevision) (int, error) {
	if def.Mode != string(garage.ServiceFixed) || !def.Confirmed {
		return 0, nil
	}
	rule := def.interval(ruleID, ruleID, severe, 0)
	if previous != nil && previous.FixedFirstSlot != 0 && reflect.DeepEqual(rule, scheduleDefinitionFromRow(previous).interval(ruleID, ruleID, severe, 0)) {
		return previous.FixedFirstSlot, nil
	}
	ids := make(map[uuid.UUID]bool)
	for _, limit := range def.Limits {
		if limit.MeterID != nil {
			ids[*limit.MeterID] = true
		}
	}
	meters, err := loadScheduleMeters(ctx, db, gid, []uuid.UUID{itemID}, ids, today)
	if err != nil {
		return 0, err
	}
	return garage.FirstLiveServiceSlot(rule, garage.ServiceIntervalInputs{Today: today, Meters: meters})
}

func storedScheduleOperation(ctx context.Context, db *ent.Client, gid uuid.UUID, row *ent.ScheduleRuleRevision) (garage.OperationDefinition, error) {
	if row.OperationRevisionID == nil {
		operation, ok := garage.BuiltinOperation(row.OperationKey)
		if !ok || operation.Revision != row.OperationRevision || operation.Effect != row.Effect {
			return garage.OperationDefinition{}, garage.ErrServiceInterval
		}
		return operation, nil
	}
	custom, err := operationRevisions(db, gid).Where(serviceoperationrevision.ID(*row.OperationRevisionID),
		serviceoperationrevision.Key(row.OperationKey), serviceoperationrevision.Revision(row.OperationRevision)).Only(ctx)
	if err != nil {
		return garage.OperationDefinition{}, err
	}
	operation, err := decodeServiceDefinition(custom.Definition)
	if err == nil && operation.Effect != row.Effect {
		err = garage.ErrServiceInterval
	}
	return operation, err
}
