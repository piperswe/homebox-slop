package repo

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func insertScheduleRevision(ctx context.Context, tx *ent.Tx, ruleID uuid.UUID, revision int, def ScheduleRuleDefinition, roleID, operationID *uuid.UUID, firstSlot int, source *ent.ScheduleCatalogSource, now time.Time) (uuid.UUID, error) {
	id := uuid.New()
	if err := tx.ScheduleRuleRevision.Create().SetID(id).SetRuleID(ruleID).SetRevision(revision).
		SetNillableRoleID(roleID).SetNillableOperationRevisionID(operationID).SetName(def.Name).
		SetOperationKey(def.Target.Operation).SetOperationRevision(def.OperationRevision).SetEffect(def.Target.Effect).
		SetMode(def.Mode).SetConfirmed(def.Confirmed).SetSourceName(def.SourceName).SetSourceReference(def.SourceReference).
		SetEffectiveFrom(def.EffectiveFrom).SetEligibleFrom(def.EligibleFrom).
		SetBaselineFrom(def.Baseline.Earliest).SetBaselineThrough(def.Baseline.Latest).SetBaselineOrder(def.BaselineOrder).SetBaselinePhase(string(def.BaselinePhase)).
		SetFixedFirstSlot(firstSlot).SetFixedEarlyDays(def.FixedEarlyDays).SetFixedEarlyUsage(def.FixedEarlyUsage).
		SetConditionSignal(def.ConditionSignal).SetConditionComparison(string(def.ConditionCompare)).
		SetConditionThreshold(def.ConditionThreshold).SetConditionUnit(def.ConditionUnit).SetTaskDays(def.TaskDays).SetRidingOnly(def.RidingOnly).
		SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	for _, limit := range def.Limits {
		if err := tx.ScheduleRuleLimit.Create().SetScheduleRevisionID(id).SetNillableMeterID(limit.MeterID).
			SetNillableBaselineReadingID(limit.BaselineReading).SetVariant(limit.Variant).SetMonths(limit.Months).SetDays(limit.Days).
			SetLeadDays(limit.LeadDays).SetAmount(limit.Amount).SetUnit(limit.Unit).SetLeadUsage(limit.LeadUsage).
			SetBaselineLifetime(limit.BaselineTotal).SetSourceMonths(limit.SourceMonths).SetSourceDays(limit.SourceDays).
			SetSourceAmount(limit.SourceAmount).SetSourceUnit(limit.SourceUnit).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	return id, insertCatalogSource(ctx, tx, id, source, now)
}

func scheduleTargetFromRow(row *ent.ScheduleRuleRevision) garage.ServiceTarget {
	return garage.ServiceTarget{RoleID: optionalScheduleID(row.RoleID), Operation: row.OperationKey, Effect: row.Effect}
}

func scheduleDefinitionFromRow(row *ent.ScheduleRuleRevision) ScheduleRuleDefinition {
	def := ScheduleRuleDefinition{
		Name: row.Name, Target: scheduleTargetFromRow(row), OperationRevision: row.OperationRevision, Mode: row.Mode,
		Confirmed: row.Confirmed, SourceName: row.SourceName, SourceReference: row.SourceReference,
		EffectiveFrom: row.EffectiveFrom, EligibleFrom: row.EligibleFrom,
		Baseline:      garage.ServiceDateRange{Earliest: row.BaselineFrom, Latest: row.BaselineThrough},
		BaselineOrder: row.BaselineOrder, BaselinePhase: garage.ServiceIntervalPhase(row.BaselinePhase),
		FixedEarlyDays: row.FixedEarlyDays, FixedEarlyUsage: row.FixedEarlyUsage,
		ConditionSignal: row.ConditionSignal, ConditionCompare: garage.ServiceConditionComparison(row.ConditionComparison),
		ConditionThreshold: row.ConditionThreshold, ConditionUnit: row.ConditionUnit,
		TaskDays: row.TaskDays, RidingOnly: row.RidingOnly, Limits: []ScheduleLimitSettings{},
	}
	for _, limit := range row.Edges.Limits {
		stored := ScheduleLimitSettings{
			Variant: limit.Variant, MeterID: limit.MeterID, BaselineReading: limit.BaselineReadingID,
			Months: limit.Months, Days: limit.Days, LeadDays: limit.LeadDays, Amount: limit.Amount, Unit: limit.Unit,
			LeadUsage: limit.LeadUsage, BaselineTotal: limit.BaselineLifetime, SourceMonths: limit.SourceMonths,
			SourceDays: limit.SourceDays, SourceAmount: limit.SourceAmount, SourceUnit: limit.SourceUnit,
		}
		if limit.Edges.Meter != nil {
			stored.Dimension = garage.Dimension(limit.Edges.Meter.Dimension)
		}
		def.Limits = append(def.Limits, stored)
	}
	return def
}

func scheduleRuleView(rule *ent.ScheduleRule, row *ent.ScheduleRuleRevision, def ScheduleRuleDefinition) (ScheduleRuleView, error) {
	def.Limits = slices.Clone(def.Limits)
	for ix := range def.Limits {
		limit := &def.Limits[ix]
		if limit.BaselineTotal != "" {
			value, err := garage.DisplayQuantity(limit.BaselineTotal, limit.Unit, limit.Dimension)
			if err != nil {
				return ScheduleRuleView{}, err
			}
			limit.BaselineTotal = value
		}
	}
	snapshot, err := sourceSnapshot(catalogSource(row))
	if err != nil {
		return ScheduleRuleView{}, err
	}
	return ScheduleRuleView{
		CatalogSource: snapshot, ScheduleRuleDefinition: def, ID: rule.ID, PlanID: rule.PlanID, RevisionID: row.ID, Revision: row.Revision,
		Retired: rule.Retired, FixedFirstSlot: row.FixedFirstSlot,
	}, nil
}

func (def ScheduleRuleDefinition) interval(id, revisionID uuid.UUID, severe bool, firstSlot int) garage.ServiceIntervalRule {
	limits := make(map[string]ScheduleLimitSettings, len(def.Limits))
	for _, limit := range def.Limits {
		limits[limit.Variant] = limit
	}
	initial, next := limits[scheduleInitial], limits[scheduleSubsequent]
	if severe {
		if limit, ok := limits[scheduleSevereInitial]; ok {
			initial = limit
		}
		if limit, ok := limits[scheduleSevereRepeat]; ok {
			next = limit
		}
	}
	rule := garage.ServiceIntervalRule{
		ID: id, RevisionID: revisionID, Target: def.Target, Mode: garage.ServiceIntervalMode(def.Mode),
		Subsequent: next.limit(), EligibleFrom: def.EligibleFrom, FixedFirstSlot: firstSlot,
		FixedEarlyDays: def.FixedEarlyDays, FixedEarlyUse: def.FixedEarlyUsage,
	}
	if initial.Variant != "" {
		limit := initial.limit()
		rule.Initial = &limit
	}
	usage := map[uuid.UUID]garage.ServiceUsageAnchor{}
	for _, limit := range []ScheduleLimitSettings{next, initial} {
		if limit.MeterID != nil && (limit.BaselineReading != nil || limit.BaselineTotal != "") {
			usage[*limit.MeterID] = garage.ServiceUsageAnchor{ReadingID: optionalScheduleID(limit.BaselineReading), Lifetime: limit.BaselineTotal}
		}
	}
	if def.Baseline.Earliest != "" || def.Baseline.Latest != "" || def.BaselinePhase != "" || def.BaselineOrder != 0 || len(usage) > 0 {
		rule.Start = &garage.ServiceStartingBaseline{ID: revisionID, At: garage.ServicePoint{Dates: def.Baseline, Order: def.BaselineOrder}, Phase: def.BaselinePhase, Usage: usage}
	}
	return rule
}

func (settings ScheduleLimitSettings) limit() garage.ServiceIntervalLimit {
	limit := garage.ServiceIntervalLimit{LeadDays: settings.LeadDays}
	if settings.Days != 0 || settings.Months != 0 {
		limit.Calendar = &garage.ServiceCalendarInterval{Months: settings.Months, Days: settings.Days}
	}
	if settings.MeterID != nil {
		limit.Usage = &garage.ServiceUsageLimit{
			MeterID: *settings.MeterID, Dimension: settings.Dimension, Unit: settings.Unit, Amount: settings.Amount, Lead: settings.LeadUsage,
		}
	}
	return limit
}

func (def ScheduleRuleDefinition) condition(id, revisionID uuid.UUID) garage.ServiceConditionRule {
	return garage.ServiceConditionRule{
		ID: id, RevisionID: revisionID, Target: def.Target, Signal: def.ConditionSignal, Comparison: def.ConditionCompare,
		Threshold: def.ConditionThreshold, Unit: def.ConditionUnit,
	}
}

func (def ScheduleRuleDefinition) task(id, revisionID uuid.UUID, session int) garage.ServiceContextTask {
	return garage.ServiceContextTask{
		RuleID: id, RevisionID: revisionID, Target: def.Target, Phase: garage.ServiceTaskPhase(def.Mode), Days: def.TaskDays, Session: session,
	}
}
