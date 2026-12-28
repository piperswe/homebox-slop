package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var ErrBookedMaintenance = errors.New("open the Garage appointment to change this maintenance entry")

const maxAppointmentTargets = 50

type ServiceAppointmentView struct {
	ID            uuid.UUID                    `json:"id"`
	ItemID        uuid.UUID                    `json:"itemId"`
	EntryID       uuid.UUID                    `json:"entryId"`
	VisitID       *uuid.UUID                   `json:"visitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Name          string                       `json:"name"`
	Notes         string                       `json:"notes"`
	ScheduledDate string                       `json:"scheduledDate"`
	State         string                       `json:"state"`
	Revision      int                          `json:"revision"`
	Targets       []ServiceAppointmentWorkView `json:"targets"`
}

type ServiceAppointmentWorkView struct {
	ID            uuid.UUID                   `json:"id"`
	Occurrence    garage.ServiceOccurrenceKey `json:"occurrence"`
	Target        garage.ServiceTarget        `json:"target"`
	Name          string                      `json:"name"`
	Outcome       string                      `json:"outcome"`
	Available     bool                        `json:"available"`
	PerformedLine *uuid.UUID                  `json:"performedLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ExpectedLink  *uuid.UUID                  `json:"expectedLink,omitempty"    extensions:"x-nullable,x-omitempty"`
}

type ServiceAppointmentUpdate struct {
	Name             string                        `json:"name"`
	Notes            string                        `json:"notes"`
	ScheduledDate    string                        `json:"scheduledDate"`
	Targets          []garage.ServiceOccurrenceKey `json:"targets"`
	RequestKey       string                        `json:"requestKey"`
	ExpectedRevision int                           `json:"expectedRevision"`
}

// BookingTarget identifies an occurrence reserved by a pending appointment.
type BookingTarget struct {
	AppointmentID uuid.UUID                   `json:"appointmentId"`
	Occurrence    garage.ServiceOccurrenceKey `json:"occurrence"`
}

type ServiceAppointmentPage struct {
	BookedTargets []BookingTarget          `json:"bookedTargets,omitempty" extensions:"x-nullable,x-omitempty"`
	Items         []ServiceAppointmentView `json:"items"`
	NextCursor    *uuid.UUID               `json:"nextCursor,omitempty"    extensions:"x-nullable,x-omitempty"`
}

func appointmentsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.ServiceAppointmentQuery {
	return db.ServiceAppointment.Query().Where(serviceappointment.EntityID(itemID),
		serviceappointment.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func withoutAppointment(state serviceappointment.State) predicate.MaintenanceEntry {
	return func(selector *entsql.Selector) {
		appointments := entsql.Table(serviceappointment.Table)
		subquery := entsql.Select(appointments.C(serviceappointment.FieldID)).From(appointments).
			Where(entsql.ColumnsEQ(appointments.C(serviceappointment.FieldEntryID), selector.C(maintenanceentry.FieldID)))
		if state != "" {
			subquery.Where(entsql.EQ(appointments.C(serviceappointment.FieldState), state))
		}
		selector.Where(entsql.NotExists(subquery))
	}
}

func planHasAppointmentHistory(ctx context.Context, db *ent.Client, planID uuid.UUID) (bool, error) {
	return db.ServiceAppointmentTarget.Query().Where(serviceappointmenttarget.HasScheduleRevisionWith(
		schedulerulerevision.HasRuleWith(schedulerule.PlanID(planID)))).Exist(ctx)
}

func appointmentTargets(q *ent.ServiceAppointmentTargetQuery) {
	q.Order(ent.Asc(serviceappointmenttarget.FieldTargetOrder)).WithScheduleRevision()
}

func (r *GarageRepository) ServiceAppointments(ctx context.Context, gid, itemID, appointmentID, cursor uuid.UUID, limit int, now time.Time, paused bool) (ServiceAppointmentPage, error) {
	var page ServiceAppointmentPage
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := serviceItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return page, err
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return page, err
	}
	snapshot, err := appointmentSchedule(ctx, tx.Client(), collection, item, now, paused, true)
	if err != nil {
		return page, err
	}

	if appointmentID == uuid.Nil && cursor == uuid.Nil {
		targets, err := pendingAppointmentTargets(tx.Client(), gid, itemID, uuid.Nil).All(ctx)
		if err != nil {
			return page, err
		}
		for _, target := range targets {
			if key, intact := appointmentOccurrence(target); intact {
				page.BookedTargets = append(page.BookedTargets, BookingTarget{AppointmentID: target.AppointmentID, Occurrence: key})
			}
		}
	}

	query := appointmentsForItem(tx.Client(), gid, itemID).WithEntry().WithTargets(appointmentTargets)
	if appointmentID != uuid.Nil {
		query.Where(serviceappointment.ID(appointmentID))
	} else if cursor != uuid.Nil {
		after, err := appointmentsForItem(tx.Client(), gid, itemID).Where(serviceappointment.ID(cursor)).Only(ctx)
		if err != nil {
			return page, err
		}
		query.Where(serviceappointment.Or(serviceappointment.CreatedAtLT(after.CreatedAt),
			serviceappointment.And(serviceappointment.CreatedAtEQ(after.CreatedAt), serviceappointment.IDLT(after.ID))))
	}
	rows, err := query.Order(ent.Desc(serviceappointment.FieldCreatedAt, serviceappointment.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return page, err
	}
	if appointmentID != uuid.Nil && len(rows) == 0 {
		return page, &ent.NotFoundError{}
	}
	if len(rows) > limit {
		rows = rows[:limit]
		page.NextCursor = &rows[len(rows)-1].ID
	}
	entryIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		if row.State == serviceappointment.StateCompleted {
			entryIDs = append(entryIDs, row.EntryID)
		}
	}
	visits, err := tx.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(itemID), servicevisit.EntryIDIn(entryIDs...)).All(ctx)
	if err != nil {
		return page, err
	}
	byEntry := make(map[uuid.UUID]*uuid.UUID, len(visits))
	for _, visit := range visits {
		byEntry[visit.EntryID] = &visit.ID
	}
	statuses := appointmentStatuses(snapshot.Statuses)
	page.Items = make([]ServiceAppointmentView, 0, len(rows))
	for _, row := range rows {
		entry := row.Edges.Entry
		view := ServiceAppointmentView{
			ID: row.ID, ItemID: row.EntityID, EntryID: row.EntryID, VisitID: byEntry[row.EntryID],
			Name: entry.Name, Notes: entry.Description, ScheduledDate: types.DateFromDBTime(entry.ScheduledDate).String(),
			Revision: row.Revision, State: string(row.State), Targets: make([]ServiceAppointmentWorkView, 0, len(row.Edges.Targets)),
		}
		for _, target := range row.Edges.Targets {
			view.Targets = append(view.Targets, appointmentTargetView(target, statuses))
		}
		page.Items = append(page.Items, view)
	}
	return page, nil
}

func appointmentTargetView(row *ent.ServiceAppointmentTarget, statuses map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress) ServiceAppointmentWorkView {
	key, intact := appointmentOccurrence(row)
	status := statuses[key]
	revision := row.Edges.ScheduleRevision
	view := ServiceAppointmentWorkView{
		ID: row.ID, Occurrence: key, Name: revision.Name, Outcome: string(row.Outcome),
		Target:        garage.ServiceTarget{Operation: revision.OperationKey, Effect: revision.Effect, RoleID: optionalScheduleID(revision.RoleID)},
		Available:     intact && row.Outcome == serviceappointmenttarget.OutcomePending && appointmentStatusAvailable(status),
		PerformedLine: row.PerformedLineID,
	}
	if status.ChecklistLinkID != uuid.Nil {
		view.ExpectedLink = &status.ChecklistLinkID
	}
	return view
}

func appointmentOccurrence(row *ent.ServiceAppointmentTarget) (garage.ServiceOccurrenceKey, bool) {
	key := garage.ServiceOccurrenceKey{
		RevisionID: row.ScheduleRevisionID, Slot: row.Slot, Phase: row.Phase, Session: row.Session,
		AnchorID: optionalScheduleID(row.BaselineLineID), ContextID: optionalScheduleID(row.ContextID),
	}
	if row.BaselineKind == serviceappointmenttarget.BaselineKindStarting {
		key.AnchorID = row.ScheduleRevisionID
	}
	if row.Phase == scheduleConditionMode {
		key.ContextID = optionalScheduleID(row.ConditionReportID)
		if row.WheelMeasurementID != nil {
			key.ContextID = *row.WheelMeasurementID
		}
	}
	intact := (row.BaselineKind != serviceappointmenttarget.BaselineKindLine || key.AnchorID != uuid.Nil) &&
		(row.Phase == "" || row.Phase == "interval_review" || key.ContextID != uuid.Nil)
	return key, intact
}

func appointmentSchedule(ctx context.Context, db *ent.Client, collection *ent.Group, item *ent.Entity, now time.Time, paused, checkApplicability bool) (ServiceScheduleSnapshot, error) {
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	data, err := loadScheduleData(ctx, db, collection.ID, []uuid.UUID{item.ID}, today)
	if err != nil {
		return ServiceScheduleSnapshot{}, err
	}
	return data.projectSnapshot(item, collection, today, now, paused, checkApplicability)
}

func appointmentStatuses(statuses []garage.ServicePlanProgress) map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress {
	byKey := make(map[garage.ServiceOccurrenceKey]garage.ServicePlanProgress, len(statuses))
	for _, status := range statuses {
		byKey[status.Occurrence] = status
	}
	return byKey
}

func appointmentStatusAvailable(status garage.ServicePlanProgress) bool {
	return status.Occurrence.RevisionID != uuid.Nil && !status.ApplicabilityReview && status.Suppression == "" &&
		status.State != garage.ScheduleCompleted && status.State != garage.ScheduleCancelled &&
		(status.Decision == nil || status.Decision.Kind != garage.ServiceSkip)
}

func (r *GarageRepository) ApplyServiceAppointment(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceAppointmentUpdate, now time.Time) (uuid.UUID, error) {
	if !garage.ValidServiceDay(in.ScheduledDate) || !garage.ServiceText(in.Name, 255, true) ||
		!garage.ServiceText(in.Notes, 2500, false) || len(in.Targets) == 0 || len(in.Targets) > maxAppointmentTargets {
		return uuid.Nil, fmt.Errorf("%w: enter a date, title and 1 to %d schedule targets", garage.ErrServiceInput, maxAppointmentTargets)
	}
	item, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return uuid.Nil, err
	}
	snapshot, err := appointmentSchedule(ctx, tx.Client(), collection, item, now, false, true)
	if err != nil {
		return uuid.Nil, err
	}
	if snapshot.ProjectionLimited {
		return uuid.Nil, ErrScheduleProjectionLimit
	}
	available := appointmentStatuses(snapshot.Statuses)
	seen := make(map[garage.ServiceOccurrenceKey]bool, len(in.Targets))
	for _, key := range in.Targets {
		if seen[key] || !appointmentStatusAvailable(available[key]) {
			return uuid.Nil, fmt.Errorf("%w: choose distinct current service occurrences on this item", ErrServiceRevision)
		}
		seen[key] = true
	}

	if err := checkOtherAppointments(ctx, tx, gid, itemID, id, seen); err != nil {
		return uuid.Nil, err
	}
	appointment, err := writeAppointmentEntry(ctx, tx, gid, itemID, id, in)
	if err != nil {
		return uuid.Nil, err
	}
	if err := writeAppointmentTargets(ctx, tx, gid, appointment, in.Targets, seen); err != nil {
		return uuid.Nil, err
	}
	return appointment.ID, nil
}

func pendingAppointmentTargets(db *ent.Client, gid, itemID, exclude uuid.UUID) *ent.ServiceAppointmentTargetQuery {
	return appointmentsForItem(db, gid, itemID).
		Where(serviceappointment.IDNEQ(exclude), serviceappointment.StateEQ(serviceappointment.StatePending)).
		QueryTargets().Where(serviceappointmenttarget.OutcomeEQ(serviceappointmenttarget.OutcomePending)).
		Order(ent.Asc(serviceappointmenttarget.FieldAppointmentID, serviceappointmenttarget.FieldTargetOrder))
}

func checkOtherAppointments(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, targets map[garage.ServiceOccurrenceKey]bool) error {
	rows, err := pendingAppointmentTargets(tx.Client(), gid, itemID, id).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if key, intact := appointmentOccurrence(row); intact && targets[key] {
			return fmt.Errorf("%w: a target already has a pending appointment", ErrServiceRevision)
		}
	}
	return nil
}

func writeAppointmentEntry(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ServiceAppointmentUpdate) (*ent.ServiceAppointment, error) {
	day := types.DateFromString(in.ScheduledDate).Time()
	name, notes := strings.TrimSpace(in.Name), strings.TrimSpace(in.Notes)
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return nil, err
		}
		entry, err := tx.MaintenanceEntry.Create().SetEntityID(itemID).SetName(name).SetDescription(notes).SetScheduledDate(day).Save(ctx)
		if err != nil {
			return nil, err
		}
		return tx.ServiceAppointment.Create().SetEntityID(itemID).SetEntryID(entry.ID).Save(ctx)
	}
	row, err := pendingAppointment(ctx, tx.Client(), gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	if err := tx.MaintenanceEntry.UpdateOneID(row.EntryID).SetName(name).SetDescription(notes).SetScheduledDate(day).Exec(ctx); err != nil {
		return nil, err
	}
	return row, tx.ServiceAppointment.UpdateOneID(row.ID).AddRevision(1).Exec(ctx)
}

func pendingAppointment(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, revision int) (*ent.ServiceAppointment, error) {
	row, err := appointmentsForItem(db, gid, itemID).Where(serviceappointment.ID(id)).WithTargets(appointmentTargets).Only(ctx)
	if err != nil {
		return nil, err
	}
	if row.State != serviceappointment.StatePending {
		return nil, fmt.Errorf("%w: appointment is already closed", ErrServiceRevision)
	}
	return row, checkServiceRevision(row.Revision, revision)
}

func writeAppointmentTargets(ctx context.Context, tx *ent.Tx, gid uuid.UUID, appointment *ent.ServiceAppointment, keys []garage.ServiceOccurrenceKey, selected map[garage.ServiceOccurrenceKey]bool) error {
	kept := make(map[garage.ServiceOccurrenceKey]bool, len(keys))
	order := 0
	for _, row := range appointment.Edges.Targets {
		order = max(order, row.TargetOrder+1)
		if row.Outcome != serviceappointmenttarget.OutcomePending {
			continue
		}
		key, intact := appointmentOccurrence(row)
		if intact && selected[key] {
			kept[key] = true
			continue
		}
		if err := tx.ServiceAppointmentTarget.UpdateOneID(row.ID).SetOutcome(serviceappointmenttarget.OutcomeCancelled).Exec(ctx); err != nil {
			return err
		}
	}
	for _, key := range keys {
		if kept[key] {
			continue
		}
		write := tx.ServiceAppointmentTarget.Create().SetAppointmentID(appointment.ID).SetScheduleRevisionID(key.RevisionID).
			SetSlot(key.Slot).SetPhase(key.Phase).SetSession(key.Session).SetTargetOrder(order)
		switch key.AnchorID {
		case key.RevisionID:
			write.SetBaselineKind(serviceappointmenttarget.BaselineKindStarting)
		case uuid.Nil:
		default:
			write.SetBaselineKind(serviceappointmenttarget.BaselineKindLine).SetBaselineLineID(key.AnchorID)
		}
		if key.ContextID != uuid.Nil {
			if key.Phase == scheduleConditionMode {
				wheel, err := isWheelConditionReference(ctx, tx.Client(), gid, key.ContextID)
				if err != nil {
					return err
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
		if err := write.Exec(ctx); err != nil {
			return err
		}
		order++
	}
	return nil
}

func (r *GarageRepository) CancelServiceAppointment(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, revision int) (uuid.UUID, error) {
	row, err := pendingAppointment(ctx, tx.Client(), gid, itemID, id, revision)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.ServiceAppointmentTarget.Update().Where(serviceappointmenttarget.AppointmentID(row.ID),
		serviceappointmenttarget.OutcomeEQ(serviceappointmenttarget.OutcomePending)).SetOutcome(serviceappointmenttarget.OutcomeCancelled).Save(ctx); err != nil {
		return uuid.Nil, err
	}
	return row.ID, tx.ServiceAppointment.UpdateOneID(row.ID).SetState(serviceappointment.StateCancelled).AddRevision(1).Exec(ctx)
}
