package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

type AppointmentPerformedWork struct {
	TargetID     uuid.UUID  `json:"targetId"`
	LineIndex    int        `json:"lineIndex"`
	ExpectedLink *uuid.UUID `json:"expectedLink,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ServiceAppointmentCompletion struct {
	Visit            ServiceVisitInput          `json:"visit"`
	Performed        []AppointmentPerformedWork `json:"performed"`
	ExpectedRevision int                        `json:"expectedRevision"`
	RequestKey       string                     `json:"requestKey"`
}

func (r *GarageRepository) PreviewAppointmentCompletion(ctx context.Context, gid, itemID, id uuid.UUID, in ServiceAppointmentCompletion, exponent int, settings ServicePartSettings, now time.Time) (ServiceVisit, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ServiceVisit{}, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return ServiceVisit{}, err
	}
	if !collection.GarageEnabled {
		return ServiceVisit{}, ErrGarageDisabled
	}
	visit, err := r.ApplyAppointmentCompletion(ctx, tx, gid, itemID, id, in, exponent, settings, now)
	if err != nil {
		return ServiceVisit{}, err
	}
	return serviceVisitView(ctx, tx.Client(), gid, itemID, visit, true)
}

func (r *GarageRepository) ApplyAppointmentCompletion(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceAppointmentCompletion, exponent int, settings ServicePartSettings, now time.Time) (uuid.UUID, error) {
	if in.Visit.LegacyEntryID != nil || len(in.Performed) > maxAppointmentTargets || len(in.Visit.Lines) == 0 {
		return uuid.Nil, fmt.Errorf("%w: record at least one actual service line to complete an appointment", garage.ErrServiceInput)
	}
	appointment, err := pendingAppointment(ctx, tx.Client(), gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	w, err := r.planVisit(ctx, tx, gid, itemID, uuid.Nil, in.Visit, exponent, now, false)
	if err != nil {
		return uuid.Nil, err
	}
	if itemLifecycle(w.item) != garage.Active {
		return uuid.Nil, ErrVehicleIneligible
	}
	snapshot, err := appointmentSchedule(ctx, tx.Client(), w.group, w.item, now, false, true)
	if err != nil {
		return uuid.Nil, err
	}
	if snapshot.ProjectionLimited {
		return uuid.Nil, ErrScheduleProjectionLimit
	}
	if err := validateAppointmentCompletion(ctx, tx.Client(), appointment, in, w.readingID, appointmentStatuses(snapshot.Statuses)); err != nil {
		return uuid.Nil, err
	}
	w.appointmentEntry = appointment.EntryID
	effects := &serviceVisitEffects{settings: settings}
	visitID, err := writePlannedVisit(ctx, tx, gid, itemID, uuid.Nil, w, effects, now)
	if err != nil {
		return uuid.Nil, err
	}
	// Verify that the service line actually advances the occurrence. A review
	// triggered by a replacement can hide a still-unsatisfied occurrence.
	after, err := appointmentSchedule(ctx, tx.Client(), w.group, w.item, now, false, false)
	if err != nil {
		return uuid.Nil, err
	}
	if after.ProjectionLimited {
		return uuid.Nil, ErrScheduleProjectionLimit
	}
	if err := r.finishAppointmentTargets(ctx, tx, appointment, gid, itemID, visitID, in.Performed, appointmentStatuses(after.Statuses), now); err != nil {
		return uuid.Nil, err
	}
	if err := effects.apply(ctx, r, tx, gid, now); err != nil {
		return uuid.Nil, err
	}
	return visitID, tx.ServiceAppointment.UpdateOneID(appointment.ID).
		SetState(serviceappointment.StateCompleted).AddRevision(1).Exec(ctx)
}

func validateAppointmentCompletion(ctx context.Context, db *ent.Client, appointment *ent.ServiceAppointment, in ServiceAppointmentCompletion, readingID *uuid.UUID, statuses map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress) error {
	targets := make(map[uuid.UUID]*ent.ServiceAppointmentTarget, len(appointment.Edges.Targets))
	for _, target := range appointment.Edges.Targets {
		targets[target.ID] = target
	}
	used := make(map[uuid.UUID]bool, len(in.Performed))
	for _, performed := range in.Performed {
		target := targets[performed.TargetID]
		if target == nil || used[target.ID] || target.Outcome != serviceappointmenttarget.OutcomePending ||
			performed.LineIndex < 0 || performed.LineIndex >= len(in.Visit.Lines) {
			return fmt.Errorf("%w: link each performed target to a line in this visit", garage.ErrServiceInput)
		}
		used[target.ID] = true
		key, intact := appointmentOccurrence(target)
		status := statuses[key]
		if !intact || !appointmentStatusAvailable(status) || status.State == garage.ScheduleWaiting {
			return fmt.Errorf("%w: this booked occurrence is unavailable; refresh the appointment", ErrServiceRevision)
		}
		if status.Baseline != nil && in.Visit.Date < status.Baseline.Latest {
			return fmt.Errorf("%w: the performed work predates this service occurrence", garage.ErrServiceInput)
		}
		if status.Baseline != nil && in.Visit.Date == status.Baseline.Latest {
			if err := validateSameDayAppointmentEvidence(ctx, db, readingID, status.BaselineID, in.Visit.Date); err != nil {
				return err
			}
		}
		if optionalScheduleID(performed.ExpectedLink) != status.ChecklistLinkID {
			return fmt.Errorf("%w: the service completion link changed", ErrServiceRevision)
		}
		line := in.Visit.Lines[performed.LineIndex]
		if line.OperationKey != status.Target.Operation || optionalScheduleID(line.RoleID) != status.Target.RoleID {
			return fmt.Errorf("%w: the performed line must match the booked service and position", garage.ErrServiceInput)
		}
	}
	return nil
}

func validateSameDayAppointmentEvidence(ctx context.Context, db *ent.Client, readingID *uuid.UUID, baselineID uuid.UUID, day string) error {
	unordered := fmt.Errorf("%w: same-day work requires a reading later than the service baseline", garage.ErrServiceInput)
	if readingID == nil || baselineID == uuid.Nil {
		return unordered
	}
	baseline, err := db.ServiceLine.Query().Where(serviceline.ID(baselineID)).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry().WithReading() }).Only(ctx)
	if ent.IsNotFound(err) {
		return unordered
	}
	if err != nil {
		return err
	}
	reading, err := db.UsageReading.Get(ctx, *readingID)
	if err != nil {
		return err
	}
	_, evidence := scheduleServiceEvidence(baseline)
	point := garage.ServicePoint{
		Dates: garage.ServiceDateRange{Earliest: day, Latest: day},
		Order: reading.DayOrder, OrderMeter: reading.MeterID, LocalTime: reading.ObservedTime,
	}
	if reading.ObservedDate != day || !point.After(evidence.At) {
		return unordered
	}
	return nil
}

func appointmentOccurrenceStillAvailable(statuses map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress, key garage.ServiceOccurrenceKey) bool {
	if key.Phase != scheduleConditionMode {
		return appointmentStatusAvailable(statuses[key])
	}
	for occurrence, status := range statuses {
		occurrence.AnchorID = key.AnchorID
		if occurrence == key && appointmentStatusAvailable(status) {
			return true
		}
	}
	return false
}

func (r *GarageRepository) finishAppointmentTargets(ctx context.Context, tx *ent.Tx, appointment *ent.ServiceAppointment, gid, itemID, visitID uuid.UUID, performed []AppointmentPerformedWork, after map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress, now time.Time) error {
	rows, err := tx.ServiceLine.Query().Where(serviceline.VisitID(visitID)).Order(ent.Asc(serviceline.FieldLineOrder)).All(ctx)
	if err != nil {
		return err
	}
	selected := make(map[uuid.UUID]AppointmentPerformedWork, len(performed))
	for _, work := range performed {
		selected[work.TargetID] = work
	}
	for _, target := range appointment.Edges.Targets {
		if target.Outcome != serviceappointmenttarget.OutcomePending {
			continue
		}
		change := tx.ServiceAppointmentTarget.UpdateOneID(target.ID)
		if work, ok := selected[target.ID]; ok {
			line := rows[work.LineIndex]
			if line.Effect != target.Edges.ScheduleRevision.Effect {
				return fmt.Errorf("%w: the recorded effect does not satisfy the booked service", garage.ErrServiceInput)
			}
			key, _ := appointmentOccurrence(target)
			if key.ContextID != uuid.Nil && key.Phase != scheduleConditionMode {
				if _, err := r.LinkScheduleCompletion(ctx, tx, gid, itemID, ScheduleCompletionUpdate{
					Occurrence: key, ServiceLineID: line.ID, ExpectedLink: work.ExpectedLink,
				}, now); err != nil {
					return err
				}
			} else if appointmentOccurrenceStillAvailable(after, key) {
				return fmt.Errorf("%w: the performed line does not advance this occurrence; check the service date and reading", garage.ErrServiceInput)
			}
			change.SetOutcome(serviceappointmenttarget.OutcomePerformed).SetPerformedLineID(line.ID)
		} else {
			change.SetOutcome(serviceappointmenttarget.OutcomeDeferred)
		}
		if err := change.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
