package repo

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecompletion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

type ScheduleDecisionUpdate struct {
	garage.ServiceOccurrenceDecision
	RequestKey   string                 `json:"requestKey"`
	UntilReading *ScheduleSnoozeReading `json:"untilReading,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ScheduleSnoozeReading struct {
	MeterID  uuid.UUID `json:"meterId"`
	Quantity string    `json:"quantity"`
	Unit     string    `json:"unit"`
}

type ScheduleCompletionUpdate struct {
	Occurrence    garage.ServiceOccurrenceKey `json:"occurrence"`
	ServiceLineID uuid.UUID                   `json:"serviceLineId"`
	ExpectedLink  *uuid.UUID                  `json:"expectedLink,omitempty" extensions:"x-nullable,x-omitempty"`
	RequestKey    string                      `json:"requestKey"`
}

func scheduleDecisionFromRow(row *ent.ScheduleDecision) garage.ServiceOccurrenceDecision {
	key := garage.ServiceOccurrenceKey{
		RevisionID: row.ScheduleRevisionID, AnchorID: optionalScheduleID(row.BaselineLineID), Slot: row.Slot,
		ContextID: optionalScheduleID(row.ContextID), Phase: row.Phase, Session: row.Session,
	}
	if row.StartingBaseline {
		key.AnchorID = row.ScheduleRevisionID
	}
	if row.ConditionReportID != nil {
		key.ContextID = *row.ConditionReportID
	}
	if row.WheelMeasurementID != nil {
		key.ContextID = *row.WheelMeasurementID
	}
	decision := garage.ServiceOccurrenceDecision{Occurrence: key, Kind: garage.ServiceDecisionKind(row.Kind), Reason: row.Reason, UntilDate: row.UntilDate}
	if row.UntilMeterID != nil {
		decision.UntilUsage = &garage.ServiceSnoozeUsage{MeterID: *row.UntilMeterID, Quantity: row.UntilQuantity, Continuity: row.UntilContinuity}
	}
	return decision
}

func (r *GarageRepository) ApplyScheduleDecision(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in ScheduleDecisionUpdate, now time.Time) (uuid.UUID, error) {
	status, today, err := scheduleOccurrence(ctx, tx.Client(), gid, itemID, in.Occurrence, in.Kind == garage.ServiceClear, now)
	if err != nil {
		return uuid.Nil, err
	}
	if status.ApplicabilityReview {
		return uuid.Nil, fmt.Errorf("%w: confirm catalog applicability before changing this occurrence", garage.ErrServiceInterval)
	}
	if status.State == garage.ScheduleCompleted || status.State == garage.ScheduleCancelled {
		return uuid.Nil, fmt.Errorf("%w: choose a pending occurrence", garage.ErrServiceInterval)
	}
	if in.UntilReading != nil {
		if in.Kind != garage.ServiceSnooze || in.UntilUsage != nil {
			return uuid.Nil, garage.ErrServiceInterval
		}
		usage, err := snoozeReadingGoal(ctx, tx.Client(), gid, itemID, *in.UntilReading, today)
		if err != nil {
			return uuid.Nil, err
		}
		in.UntilUsage = &usage
	}
	if err := validateScheduleDecision(ctx, tx.Client(), gid, itemID, in.ServiceOccurrenceDecision, today); err != nil {
		return uuid.Nil, err
	}
	key := in.Occurrence
	id := uuid.New()
	created := now.Truncate(time.Millisecond)
	previous, err := tx.ScheduleDecision.Query().Where(scheduledecision.ScheduleRevisionID(key.RevisionID)).
		Order(ent.Desc(scheduledecision.FieldCreatedAt, scheduledecision.FieldID)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	if previous != nil && !previous.CreatedAt.Before(created) {
		created = previous.CreatedAt.Add(time.Millisecond)
	}
	write := tx.ScheduleDecision.Create().SetID(id).SetScheduleRevisionID(key.RevisionID).SetSlot(key.Slot).
		SetPhase(key.Phase).SetSession(key.Session).SetKind(string(in.Kind)).SetReason(in.Reason).SetUntilDate(in.UntilDate).
		SetCreatedAt(created).SetUpdatedAt(created)
	if key.AnchorID == key.RevisionID {
		write.SetStartingBaseline(true)
	} else if key.AnchorID != uuid.Nil {
		write.SetBaselineLineID(key.AnchorID)
	}
	if key.ContextID != uuid.Nil {
		if key.Phase == scheduleConditionMode {
			wheel, err := isWheelConditionReference(ctx, tx.Client(), gid, key.ContextID)
			if err != nil {
				return uuid.Nil, err
			}
			if wheel {
				write.SetWheelMeasurementID(key.ContextID)
			} else {
				write.SetConditionReportID(key.ContextID)
			}
		} else {
			write.SetContextID(key.ContextID)
		}
	}
	if in.UntilUsage != nil {
		write.SetUntilMeterID(in.UntilUsage.MeterID).SetUntilQuantity(in.UntilUsage.Quantity).SetUntilContinuity(in.UntilUsage.Continuity)
	}
	if err := write.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, checkScheduleBudget(ctx, tx.Client(), gid, itemID)
}

func latestSnoozeSample(history meterHistory, today string) (garage.UsageSample, error) {
	replay, err := history.replay()
	if err != nil {
		return garage.UsageSample{}, err
	}
	if err := history.validateStored(replay); err != nil {
		return garage.UsageSample{}, err
	}
	for i := len(replay.Samples) - 1; i >= 0; i-- {
		if replay.Samples[i].Date <= today {
			return replay.Samples[i], nil
		}
	}
	return garage.UsageSample{}, fmt.Errorf("%w: record a reading before snoozing by usage", garage.ErrServiceInterval)
}

func snoozeReadingGoal(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, in ScheduleSnoozeReading, today string) (garage.ServiceSnoozeUsage, error) {
	history, err := loadMeterHistory(ctx, usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(in.MeterID)))
	if err != nil {
		return garage.ServiceSnoozeUsage{}, err
	}
	dimension := garage.Dimension(history.meter.Dimension)
	quantity, err := garage.NormalizeQuantity(in.Quantity, in.Unit, dimension)
	if err != nil {
		return garage.ServiceSnoozeUsage{}, fmt.Errorf("%w: enter a valid total in the selected meter's units", garage.ErrServiceInterval)
	}
	latest, err := latestSnoozeSample(history, today)
	if err != nil {
		return garage.ServiceSnoozeUsage{}, err
	}
	observed, _ := new(big.Rat).SetString(latest.Known)
	until, _ := new(big.Rat).SetString(quantity)
	if until.Cmp(observed) <= 0 {
		return garage.ServiceSnoozeUsage{}, fmt.Errorf("%w: enter a total above the latest confirmed usage", garage.ErrServiceInterval)
	}
	return garage.ServiceSnoozeUsage{MeterID: in.MeterID, Quantity: quantity, Continuity: latest.Continuity}, nil
}

func scheduleOccurrence(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, key garage.ServiceOccurrenceKey, skippedAllowed bool, now time.Time) (garage.ServicePlanProgress, string, error) {
	item, err := checkedScheduleItem(ctx, db, gid, itemID)
	if err != nil {
		return garage.ServicePlanProgress{}, "", err
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return garage.ServicePlanProgress{}, "", err
	}
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return garage.ServicePlanProgress{}, "", err
	}
	data, err := loadScheduleDataForWheelRules(ctx, db, gid, []uuid.UUID{itemID}, today, func(revision *ent.ScheduleRuleRevision) bool {
		return key.Phase == scheduleConditionMode && key.RevisionID == revision.ID
	})
	if err != nil {
		return garage.ServicePlanProgress{}, "", err
	}
	snapshot, err := data.snapshot(item, collection, today, now, false)
	if err != nil {
		return garage.ServicePlanProgress{}, "", err
	}
	if snapshot.ProjectionLimited {
		return garage.ServicePlanProgress{}, "", ErrScheduleProjectionLimit
	}
	for _, status := range snapshot.Statuses {
		if status.Occurrence == key || (skippedAllowed && slices.Contains(status.Skipped, key)) {
			taskDay, err := scheduleOccurrenceDay(data.contexts[itemID], key, today, now)
			return status, taskDay, err
		}
	}
	return garage.ServicePlanProgress{}, "", fmt.Errorf("%w: service occurrence changed; reload the schedule", ErrServiceRevision)
}

func scheduleOccurrenceDay(contexts []*ent.ScheduleContext, key garage.ServiceOccurrenceKey, today string, now time.Time) (string, error) {
	for _, row := range contexts {
		if row.ID == key.ContextID && scheduleTaskUsesContext(garage.ServiceTaskPhase(key.Phase), row.Kind) &&
			(row.Kind == scheduleRide || row.Kind == scheduleTrack) {
			return serviceDay(row.TimeZone, now)
		}
	}
	return today, nil
}

func validateScheduleDecision(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, decision garage.ServiceOccurrenceDecision, today string) error {
	if !garage.ServiceText(decision.Reason, 800, decision.Kind == garage.ServiceSkip) {
		return garage.ErrServiceInterval
	}
	switch decision.Kind {
	case garage.ServiceSkip, garage.ServiceClear:
		if decision.UntilDate != "" || decision.UntilUsage != nil {
			return garage.ErrServiceInterval
		}
	case garage.ServiceSnooze:
		if decision.UntilDate == "" && decision.UntilUsage == nil {
			return fmt.Errorf("%w: choose when to resume the service prompt", garage.ErrServiceInterval)
		}
		if decision.UntilDate != "" {
			if _, err := time.Parse(time.DateOnly, decision.UntilDate); err != nil || decision.UntilDate <= today {
				return garage.ErrServiceInterval
			}
		}
		if decision.UntilUsage != nil {
			until := decision.UntilUsage
			value, ok := parseScheduleSnoozeQuantity(until.Quantity)
			if !ok || until.Continuity < 0 {
				return garage.ErrServiceInterval
			}
			history, err := loadMeterHistory(ctx, usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(until.MeterID)))
			if err != nil {
				return err
			}
			latest, err := latestSnoozeSample(history, today)
			if err != nil {
				return err
			}
			observed, _ := new(big.Rat).SetString(latest.Known)
			if until.Continuity != latest.Continuity || value.Cmp(observed) <= 0 {
				return fmt.Errorf("%w: enter a total above the latest confirmed usage on the current continuity", garage.ErrServiceInterval)
			}
		}
	default:
		return garage.ErrServiceInterval
	}
	return nil
}

func parseScheduleSnoozeQuantity(raw string) (*big.Rat, bool) {
	if len(raw) > 128 {
		return nil, false
	}
	value, ok := new(big.Rat).SetString(raw)
	return value, ok && value.Sign() >= 0
}

func (r *GarageRepository) LinkScheduleCompletion(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in ScheduleCompletionUpdate, now time.Time) (uuid.UUID, error) {
	key := in.Occurrence
	if key.ContextID == uuid.Nil || key.Phase == scheduleConditionMode {
		return uuid.Nil, fmt.Errorf("%w: choose a specific event, ride or storage task", garage.ErrServiceInterval)
	}
	status, today, err := scheduleOccurrence(ctx, tx.Client(), gid, itemID, key, false, now)
	if err != nil {
		return uuid.Nil, err
	}
	if status.State == garage.ScheduleWaiting || status.State == garage.ScheduleCancelled {
		return uuid.Nil, fmt.Errorf("%w: this task has no open completion window", garage.ErrServiceInterval)
	}
	if status.ChecklistLinkID != optionalScheduleID(in.ExpectedLink) {
		return uuid.Nil, ErrServiceRevision
	}
	contextRow, err := scheduleContextsForItem(tx.Client(), gid, itemID).Where(schedulecontext.ID(key.ContextID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	line, err := scheduleServiceLines(tx.Client(), gid, itemID).Where(serviceline.ID(in.ServiceLineID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	_, evidence := scheduleServiceEvidence(line)
	window, err := scheduleCompletionWindow(status, contextRow, evidence, today)
	if err != nil {
		return uuid.Nil, err
	}
	if status.ChecklistLinkID != uuid.Nil {
		if err := deleteSupersededChecklistLinks(ctx, tx, status); err != nil {
			return uuid.Nil, err
		}
	}
	id := uuid.New()
	err = tx.ScheduleCompletion.Create().SetID(id).SetScheduleRevisionID(key.RevisionID).SetContextID(key.ContextID).SetSession(key.Session).
		SetLineID(line.ID).SetWindowFrom(window.Earliest).SetWindowThrough(window.Latest).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
	if err == nil {
		err = checkScheduleBudget(ctx, tx.Client(), gid, itemID)
	}
	return id, err
}

func deleteSupersededChecklistLinks(ctx context.Context, tx *ent.Tx, status garage.ServicePlanProgress) error {
	key := status.Occurrence
	role := schedulerulerevision.RoleIDIsNil()
	if status.Target.RoleID != uuid.Nil {
		role = schedulerulerevision.RoleID(status.Target.RoleID)
	}
	// Remove the same task's associations from any revision so a previously
	// corrected link cannot resurface if the replacement line is deleted.
	_, err := tx.ScheduleCompletion.Delete().Where(schedulecompletion.ContextID(key.ContextID), schedulecompletion.Session(key.Session),
		schedulecompletion.HasScheduleRevisionWith(schedulerulerevision.RuleID(status.RuleID), schedulerulerevision.Mode(key.Phase),
			schedulerulerevision.OperationKey(status.Target.Operation), schedulerulerevision.Effect(status.Target.Effect), role)).Exec(ctx)
	return err
}

func scheduleCompletionWindow(status garage.ServicePlanProgress, row *ent.ScheduleContext, evidence garage.ServiceCompletion, today string) (garage.ServiceDateRange, error) {
	window := garage.ServiceDateRange{Earliest: row.Date, Latest: today}
	if status.Window != nil {
		window.Earliest = status.Window.Earliest
		if status.Occurrence.Phase == string(garage.ServiceEventPreparation) {
			window.Latest = status.Window.Latest
		}
	}
	observed := evidence.At.Dates
	if !evidence.Verified || evidence.Target != status.Target || observed.Earliest < window.Earliest || observed.Latest > window.Latest || observed.Latest > today {
		return garage.ServiceDateRange{}, fmt.Errorf("%w: select qualifying service in the task's effective window", garage.ErrServiceInterval)
	}
	return window, nil
}
