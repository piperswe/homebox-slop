package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

func catalogScheduleDraft(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, snapshot catalog.Snapshot, in CatalogSelection, previous *ScheduleRuleView, storedLimits []ScheduleLimitSettings) (ScheduleRuleUpdate, error) {
	rule := snapshot.Rule
	op, _ := garage.BuiltinOperation(rule.Operation)
	def := ScheduleRuleDefinition{Name: strings.TrimSpace(in.Name), Mode: rule.Mode, OperationRevision: rule.OperationRevision, Confirmed: true,
		Target:   garage.ServiceTarget{Operation: rule.Operation, Effect: rule.Effect, RoleID: optionalScheduleID(in.RoleID)},
		Baseline: in.Baseline, BaselinePhase: in.BaselinePhase, Limits: []ScheduleLimitSettings{}}
	if def.Name == "" && previous == nil {
		kind, err := serviceVehicleKind(ctx, db, gid, itemID)
		if err != nil {
			return ScheduleRuleUpdate{}, err
		}
		def.Name = op.Label
		if label := serviceOperationLabel(op.Key, op.Revision, kind).DisplayLabel; label != "" {
			def.Name = label
		}
	}
	if err := preserveCatalogDraftSettings(&def, in, previous); err != nil {
		return ScheduleRuleUpdate{}, err
	}
	if condition := rule.Condition; condition != nil {
		def.ConditionSignal, def.ConditionCompare = condition.Signal, condition.Comparison
		if condition.Threshold != nil {
			def.ConditionThreshold, def.ConditionUnit = condition.Threshold.Amount, condition.Threshold.Unit
		}
		if condition.Threshold != nil && previous != nil && previous.CatalogSource.Rule.Condition != nil {
			old := previous.CatalogSource.Rule.Condition.Threshold
			if old != nil && (previous.ConditionThreshold != old.Amount || previous.ConditionUnit != old.Unit) {
				def.ConditionThreshold, def.ConditionUnit = previous.ConditionThreshold, previous.ConditionUnit
			}
		}
	}
	choices := map[string]CatalogLimitChoice{}
	for _, choice := range in.Limits {
		if !slices.ContainsFunc(rule.Limits, func(limit catalog.Limit) bool { return limit.Variant == choice.Variant }) {
			return ScheduleRuleUpdate{}, fmt.Errorf("%w: choose a published interval variant for this rule", catalog.ErrInput)
		}
		choices[choice.Variant] = choice
	}
	if previous != nil && len(rule.Limits) != len(previous.Limits) {
		return ScheduleRuleUpdate{}, fmt.Errorf("%w: the source changed the interval phases; review it as a separate rule", catalog.ErrInput)
	}
	for _, limit := range rule.Limits {
		var old *ScheduleLimitSettings
		var exactBaseline string
		if previous != nil {
			ix := slices.IndexFunc(previous.Limits, func(line ScheduleLimitSettings) bool { return line.Variant == limit.Variant })
			if ix < 0 {
				return ScheduleRuleUpdate{}, fmt.Errorf("%w: the source changed an interval phase", catalog.ErrInput)
			}
			old = &previous.Limits[ix]
			exactBaseline = catalogStoredBaseline(storedLimits, limit.Variant)
		}
		settings, err := catalogScheduleLimit(ctx, db, gid, itemID, limit, choices[limit.Variant], old, exactBaseline)
		if err != nil {
			return ScheduleRuleUpdate{}, err
		}
		def.Limits = append(def.Limits, settings)
	}
	if err := preserveCatalogFixedEarlyUsage(&def, previous); err != nil {
		return ScheduleRuleUpdate{}, err
	}
	preserveCatalogSource(&def, &snapshot, nil)
	return ScheduleRuleUpdate{ScheduleRuleDefinition: def, ExpectedRevision: in.ExpectedRevision}, nil
}

func catalogStoredBaseline(limits []ScheduleLimitSettings, variant string) string {
	for _, limit := range limits {
		if limit.Variant == variant {
			return limit.BaselineTotal
		}
	}
	return ""
}

func preserveCatalogDraftSettings(def *ScheduleRuleDefinition, in CatalogSelection, previous *ScheduleRuleView) error {
	if previous == nil {
		return nil
	}
	if previous.Target != def.Target || previous.Mode != def.Mode || previous.OperationRevision != def.OperationRevision {
		return fmt.Errorf("%w: the source changed the task or trigger type; review it as a separate rule", catalog.ErrInput)
	}
	if in.Baseline != (garage.ServiceDateRange{}) && in.Baseline != previous.Baseline || in.BaselinePhase != "" && in.BaselinePhase != previous.BaselinePhase {
		return fmt.Errorf("%w: an update preserves the existing starting evidence", catalog.ErrInput)
	}
	if strings.TrimSpace(in.Name) == "" {
		def.Name = previous.Name
	}
	def.Baseline, def.BaselineOrder, def.BaselinePhase = previous.Baseline, previous.BaselineOrder, previous.BaselinePhase
	def.EligibleFrom, def.EffectiveFrom = previous.EligibleFrom, previous.EffectiveFrom
	def.FixedEarlyDays, def.FixedEarlyUsage = previous.FixedEarlyDays, previous.FixedEarlyUsage
	def.RidingOnly = previous.RidingOnly
	return nil
}

func catalogScheduleLimit(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, limit catalog.Limit, choice CatalogLimitChoice, old *ScheduleLimitSettings, exactBaseline string) (ScheduleLimitSettings, error) {
	out := ScheduleLimitSettings{Variant: limit.Variant, Dimension: limit.Dimension, MeterID: choice.MeterID,
		BaselineReading: choice.BaselineReadingID}
	months, days, err := limit.CalendarInterval()
	if err != nil {
		return out, err
	}
	out.Months, out.Days, out.SourceMonths, out.SourceDays = months, days, months, days
	if old != nil {
		if (choice.MeterID != nil && optionalScheduleID(choice.MeterID) != optionalScheduleID(old.MeterID)) ||
			(choice.BaselineReadingID != nil && optionalScheduleID(choice.BaselineReadingID) != optionalScheduleID(old.BaselineReading)) ||
			old.Dimension != limit.Dimension {
			return out, fmt.Errorf("%w: an update preserves the selected meter and baseline", catalog.ErrInput)
		}
		out.MeterID, out.BaselineReading, out.BaselineTotal = old.MeterID, old.BaselineReading, exactBaseline
		out.LeadUsage = old.LeadUsage
		preserveCatalogCalendarOverride(&out, old)
	}
	if len(limit.Usage) > 0 {
		meter, err := chooseCatalogMeter(ctx, db, gid, itemID, out.MeterID, limit.Dimension)
		if err != nil {
			return out, err
		}
		preferred := meter.DisplayUnit
		if old != nil && old.SourceUnit != "" {
			preferred = old.SourceUnit
		}
		original, _ := limit.SelectUsage(preferred)
		out.MeterID = &meter.ID
		out.Amount, out.Unit, out.SourceAmount, out.SourceUnit = original.Amount, original.Unit, original.Amount, original.Unit
		if old != nil && (old.Amount != old.SourceAmount || old.Unit != old.SourceUnit) {
			out.Amount, out.Unit = old.Amount, old.Unit
		}
	}
	if err := applyCatalogThresholdOverride(&out, choice.Override); err != nil {
		return out, err
	}
	if err := convertCatalogLeadUsage(&out, old); err != nil {
		return out, err
	}
	if old == nil {
		out.BaselineTotal = choice.BaselineLifetime
	} else {
		if !matchesCatalogBaseline(choice.BaselineLifetime, exactBaseline, out.Unit, out.Dimension) {
			return out, fmt.Errorf("%w: an update preserves the selected meter and baseline", catalog.ErrInput)
		}
		out.catalogBaseline = exactBaseline
	}
	return out, nil
}

func matchesCatalogBaseline(input, exact, unit string, dimension garage.Dimension) bool {
	if input == "" {
		return true
	}
	if exact == "" {
		return false
	}
	normalized, err := garage.NormalizeQuantity(input, unit, dimension)
	if err != nil {
		return false
	}
	if normalized == exact {
		return true
	}
	displayed, err := garage.DisplayQuantity(exact, unit, dimension)
	if err != nil {
		return false
	}
	rounded, err := garage.NormalizeQuantity(displayed, unit, dimension)
	return err == nil && normalized == rounded
}

func preserveCatalogCalendarOverride(out, old *ScheduleLimitSettings) {
	if out.SourceMonths == 0 && out.SourceDays == 0 {
		return
	}
	out.LeadDays = old.LeadDays
	if (old.SourceMonths > 0 || old.SourceDays > 0) && (old.Months != old.SourceMonths || old.Days != old.SourceDays) {
		out.Months, out.Days = old.Months, old.Days
	}
}

func convertCatalogLeadUsage(out, old *ScheduleLimitSettings) error {
	if old == nil || out.Unit == old.Unit || out.LeadUsage == "" {
		return nil
	}
	normalized, err := garage.NormalizeQuantity(out.LeadUsage, old.Unit, out.Dimension)
	if err != nil {
		return err
	}
	out.LeadUsage, err = garage.DisplayQuantity(normalized, out.Unit, out.Dimension)
	return err
}

func applyCatalogThresholdOverride(out *ScheduleLimitSettings, edit *CatalogLimitOverride) error {
	if edit == nil {
		return nil
	}
	if ((out.SourceMonths > 0 || out.SourceDays > 0) != (edit.Months > 0 || edit.Days > 0)) || (out.SourceAmount != "") != (edit.Amount != "") {
		return fmt.Errorf("%w: keep each published trigger when overriding its threshold", catalog.ErrInput)
	}
	if out.BaselineTotal != "" && edit.Unit != out.Unit {
		return fmt.Errorf("%w: keep the baseline unit when overriding this interval", catalog.ErrInput)
	}
	out.Months, out.Days, out.Amount, out.Unit = edit.Months, edit.Days, edit.Amount, edit.Unit
	return nil
}

func chooseCatalogMeter(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, selected *uuid.UUID, dimension garage.Dimension) (*ent.UsageMeter, error) {
	query := usageMetersForItem(db, gid, itemID).Where(usagemeter.DimensionEQ(usagemeter.Dimension(dimension)))
	if selected != nil {
		meter, err := query.Where(usagemeter.ID(*selected)).Only(ctx)
		if ent.IsNotFound(err) {
			return nil, fmt.Errorf("%w: choose a %s meter for this vehicle", catalog.ErrInput, dimension)
		}
		return meter, err
	}
	meters, err := query.Order(ent.Desc(usagemeter.FieldIsPrimary)).Limit(2).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(meters) == 1 || (len(meters) > 1 && meters[0].IsPrimary && !meters[1].IsPrimary) {
		return meters[0], nil
	}
	return nil, fmt.Errorf("%w: choose a %s meter for every published usage limit", catalog.ErrInput, dimension)
}
