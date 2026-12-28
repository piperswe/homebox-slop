package repo

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type GarageReminderStore struct {
	db            *ent.Client
	emergencyStop bool
}

func (r *GarageRepository) ReminderStore(emergencyStop bool) GarageReminderStore {
	return GarageReminderStore{db: r.db, emergencyStop: emergencyStop}
}

func (s GarageReminderStore) Claim(ctx context.Context, scope reminders.Scope, selector reminders.Selector, now time.Time) (dispatch reminders.Dispatch, err error) {
	if s.emergencyStop {
		return dispatch, nil
	}
	tx, err := beginStorageMutation(ctx, s.db)
	if err != nil {
		return dispatch, err
	}
	defer func() { _ = tx.Rollback() }()
	destination, err := currentReminderDestination(ctx, tx.Client(), scope)
	if destination == nil || err != nil {
		return dispatch, err
	}
	collection, err := tx.Group.Get(ctx, scope.GroupID)
	if err != nil || !collection.GarageEnabled || collection.GarageEffectsPaused {
		return dispatch, ent.MaskNotFound(err)
	}
	item, err := usageItem(ctx, tx.Client(), scope.GroupID, scope.ItemID)
	if err != nil {
		return dispatch, ent.MaskNotFound(err)
	}
	if !meterEligible(item) || itemLifecycle(item) != garage.Active {
		return dispatch, nil
	}
	snapshot, err := appointmentSchedule(ctx, tx.Client(), collection, item, now, false, true)
	if err != nil {
		return dispatch, err
	}
	ids := []uuid.UUID{scope.ItemID}
	appointments, err := pendingReminderAppointments(ctx, tx.Client(), scope.GroupID, ids)
	if err != nil {
		return dispatch, err
	}
	ownership, err := loadOwnershipReminderTerms(ctx, tx.Client(), scope.GroupID, ids)
	if err != nil {
		return dispatch, err
	}
	ownershipNotices, err := ownership.notices(ctx, tx.Client(), scope.GroupID, item, snapshot.Today)
	if err != nil {
		return dispatch, err
	}
	issueNotices, err := issueFollowupNotices(ctx, tx.Client(), scope.GroupID, ids, snapshot.Today)
	if err != nil {
		return dispatch, err
	}
	notices := append(itemReminderNotices(snapshot, appointments), ownershipNotices...)
	notices = append(notices, issueNotices[scope.ItemID]...)
	index := slices.IndexFunc(notices, func(notice reminders.Notice) bool { return notice.Selector == selector })
	if index < 0 {
		return dispatch, nil
	}
	dispatch.Notice, dispatch.Token, err = claimReminder(ctx, tx, scope, notices[index], now)
	if err != nil {
		return reminders.Dispatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return reminders.Dispatch{}, err
	}
	dispatch.Scope, dispatch.ItemName, dispatch.URL = scope, item.Name, destination.URL
	return dispatch, nil
}

// CanSend rechecks the destination, collection and item before delivery.
func (s GarageReminderStore) CanSend(ctx context.Context, scope reminders.Scope) (bool, error) {
	if s.emergencyStop {
		return false, nil
	}
	destination, err := currentReminderDestination(ctx, s.db, scope)
	if err != nil || destination == nil {
		return false, err
	}
	return s.db.Entity.Query().Where(entity.ID(scope.ItemID), entity.HasGroupWith(
		group.ID(scope.GroupID), group.GarageEnabled(true), group.GarageEffectsPaused(false)),
		vehicleActivePredicate()).Exist(ctx)
}

func currentReminderDestination(ctx context.Context, db *ent.Client, scope reminders.Scope) (*ent.Notifier, error) {
	destination, err := db.Notifier.Query().Where(notifier.ID(scope.DestinationID), notifier.GroupID(scope.GroupID), notifier.IsActive(true)).Only(ctx)
	if err != nil {
		return nil, ent.MaskNotFound(err)
	}
	member, err := db.UserGroup.Query().Where(usergroup.GroupID(scope.GroupID), usergroup.UserID(destination.UserID)).Exist(ctx)
	if err != nil || !member {
		return nil, err
	}
	return destination, nil
}

func pendingReminderAppointments(ctx context.Context, db *ent.Client, gid uuid.UUID, itemIDs []uuid.UUID) ([]*ent.ServiceAppointment, error) {
	return db.ServiceAppointment.Query().Where(serviceappointment.EntityIDIn(itemIDs...),
		serviceappointment.HasEntityWith(entity.HasGroupWith(group.ID(gid))), serviceappointment.StateEQ(serviceappointment.StatePending)).
		Order(ent.Asc(serviceappointment.FieldCreatedAt, serviceappointment.FieldID)).WithEntry().WithTargets().All(ctx)
}

func itemReminderNotices(snapshot ServiceScheduleSnapshot, rows []*ent.ServiceAppointment) []reminders.Notice {
	statuses := appointmentStatuses(snapshot.Statuses)
	bookings := make([]reminders.Booking, 0, len(rows))
	for _, appointment := range rows {
		entry := appointment.Edges.Entry
		if garage.HasInventoryDate(entry.Date) {
			continue
		}
		booking := reminders.Booking{ID: appointment.ID, Name: entry.Name, Day: types.DateFromDBTime(entry.ScheduledDate).String()}
		for _, target := range appointment.Edges.Targets {
			key, intact := appointmentOccurrence(target)
			if !intact || target.Outcome != serviceappointmenttarget.OutcomePending {
				continue
			}
			if snapshot.ProjectionLimited {
				booking.DeadlineOnly = true
				break
			}
			status := statuses[key]
			if appointmentStatusAvailable(status) && status.Decision == nil {
				booking.Targets = append(booking.Targets, reminders.ScheduleWork(status))
			}
		}
		bookings = append(bookings, booking)
	}
	return reminders.Notices(snapshot.Today, snapshot.Statuses, bookings)
}

func claimReminder(ctx context.Context, tx *ent.Tx, scope reminders.Scope, notice reminders.Notice, now time.Time) (reminders.Notice, uuid.UUID, error) {
	deadlines := make(map[reminders.Key]uuid.UUID, len(notice.Sources))
	byID := make(map[uuid.UUID]map[reminders.Stage]reminders.Key, len(notice.Sources))
	ids := make([]uuid.UUID, 0, len(notice.Sources))
	allowed := reminders.Notice{Selector: notice.Selector}
	for _, source := range notice.Sources {
		deadline, err := ensureReminderDeadline(ctx, tx, scope.GroupID, scope.ItemID, source.Key, now)
		if err != nil {
			return reminders.Notice{}, uuid.Nil, err
		}
		if reminders.StageCovered(source.Stage, reminders.Stage(deadline.QuietThroughStage)) {
			continue
		}
		allowed.Sources = append(allowed.Sources, source)
		deadlines[source.Key] = deadline.ID
		if byID[deadline.ID] == nil {
			byID[deadline.ID] = make(map[reminders.Stage]reminders.Key)
			ids = append(ids, deadline.ID)
		}
		byID[deadline.ID][source.Stage] = source.Key
	}
	rows, err := tx.GarageDelivery.Query().Where(garagedelivery.DeadlineIDIn(ids...),
		garagedelivery.DestinationID(scope.DestinationID)).All(ctx)
	if err != nil {
		return reminders.Notice{}, uuid.Nil, err
	}
	existing := make(map[reminders.Key]reminders.Delivery, len(rows))
	rowIDs := make(map[reminders.Key]uuid.UUID, len(rows))
	for _, row := range rows {
		if key, ok := byID[row.DeadlineID][reminders.Stage(row.Stage)]; ok {
			existing[key], rowIDs[key] = deliveryFromRow(row), row.ID
		}
	}
	selected, changes, token := reminders.Start(allowed, existing, now)
	for key, value := range changes {
		if id := rowIDs[key]; id != uuid.Nil {
			err = updateDelivery(ctx, tx, id, value)
		} else {
			err = tx.GarageDelivery.Create().SetDeadlineID(deadlines[key]).SetDestinationID(scope.DestinationID).
				SetStage(garagedelivery.Stage(key.Stage)).SetState(garagedelivery.State(value.State)).SetClaimToken(value.Token).
				SetAttempts(value.Attempts).SetNextAt(value.NextAt).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		}
		if err != nil {
			return reminders.Notice{}, uuid.Nil, err
		}
	}
	return selected, token, nil
}

func reminderSourceIdentity(key reminders.Key) string {
	switch {
	case key.IssueFollowupID != uuid.Nil:
		return "issue-followup/" + key.IssueFollowupID.String()
	case key.RenewalID != uuid.Nil:
		return "renewal/" + key.RenewalID.String()
	case key.CoverageID != uuid.Nil:
		return "coverage/" + key.CoverageID.String()
	case key.BookingID != uuid.Nil:
		return key.BookingID.String()
	}
	occurrence := key.Occurrence
	return fmt.Sprintf("%s/%s/%s/%d/%s/%d", occurrence.RevisionID, occurrence.AnchorID, occurrence.ContextID,
		occurrence.Slot, occurrence.Phase, occurrence.Session)
}

func ensureReminderDeadline(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, key reminders.Key, now time.Time) (*ent.GarageDeadline, error) {
	occurrence := key.Occurrence
	serialized := reminderSourceIdentity(key)
	row, err := tx.GarageDeadline.Query().Where(garagedeadline.EntityID(itemID), garagedeadline.OccurrenceKey(serialized)).Only(ctx)
	if !ent.IsNotFound(err) {
		return row, err
	}
	write := tx.GarageDeadline.Create().SetEntityID(itemID).SetOccurrenceKey(serialized).SetCreatedAt(now).SetUpdatedAt(now)
	switch {
	case key.RenewalID != uuid.Nil:
		return write.SetRenewalTermID(key.RenewalID).Save(ctx)
	case key.CoverageID != uuid.Nil:
		return write.SetCoverageTermID(key.CoverageID).Save(ctx)
	case key.BookingID != uuid.Nil:
		return write.SetAppointmentID(key.BookingID).Save(ctx)
	}
	if key.IssueFollowupID != uuid.Nil {
		return write.SetIssueFollowupID(key.IssueFollowupID).Save(ctx)
	}
	write.SetScheduleRevisionID(occurrence.RevisionID).SetSlot(occurrence.Slot).SetPhase(occurrence.Phase).SetSession(occurrence.Session)
	switch occurrence.AnchorID {
	case occurrence.RevisionID:
		write.SetStartingBaseline(true)
	case uuid.Nil:
	default:
		write.SetBaselineLineID(occurrence.AnchorID)
	}
	if occurrence.ContextID != uuid.Nil {
		if occurrence.Phase == scheduleConditionMode {
			wheel, err := isWheelConditionReference(ctx, tx.Client(), gid, occurrence.ContextID)
			if err != nil {
				return nil, err
			}
			if wheel {
				write.SetWheelMeasurementID(occurrence.ContextID)
			} else {
				write.SetConditionReportID(occurrence.ContextID)
			}
		} else {
			write.SetContextID(occurrence.ContextID)
		}
	}
	return write.Save(ctx)
}

func (s GarageReminderStore) Resolve(ctx context.Context, scope reminders.Scope, dispatch reminders.Dispatch, result reminders.Result, now time.Time) error {
	tx, err := beginStorageMutation(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.GarageDelivery.Query().Where(garagedelivery.DestinationID(scope.DestinationID), garagedelivery.ClaimToken(dispatch.Token),
		garagedelivery.HasDeadlineWith(garagedeadline.EntityID(scope.ItemID),
			garagedeadline.HasEntityWith(entity.HasGroupWith(group.ID(scope.GroupID))))).All(ctx)
	if err != nil {
		return err
	}
	var retries int64
	for _, row := range rows {
		if next, ok := reminders.Finish(deliveryFromRow(row), dispatch.Token, result, now); ok {
			// A first suppressed claim never attempted delivery. Remove that
			// unused claim instead of storing an invalid zero-attempt row.
			// If it becomes eligible later, a new claim starts at attempt one.
			if next.State == reminders.Dormant && next.Attempts == 0 {
				if err := tx.GarageDelivery.DeleteOneID(row.ID).Exec(ctx); err != nil {
					return err
				}
				continue
			}
			if err := updateDelivery(ctx, tx, row.ID, next); err != nil {
				return err
			}
			if row.Attempts > 1 {
				retries++
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if retries != 0 {
		garage.CountDeliveryRetries(ctx, retries)
	}
	return nil
}

func deliveryFromRow(row *ent.GarageDelivery) reminders.Delivery {
	result := reminders.Delivery{
		State: reminders.DeliveryState(row.State), Token: optionalScheduleID(row.ClaimToken), Attempts: row.Attempts, UpdatedAt: row.UpdatedAt,
	}
	if row.NextAt != nil {
		result.NextAt = *row.NextAt
	}
	return result
}

func updateDelivery(ctx context.Context, tx *ent.Tx, id uuid.UUID, next reminders.Delivery) error {
	write := tx.GarageDelivery.UpdateOneID(id).SetState(garagedelivery.State(next.State)).SetAttempts(next.Attempts).SetUpdatedAt(next.UpdatedAt)
	if next.Token == uuid.Nil {
		write.ClearClaimToken()
	} else {
		write.SetClaimToken(next.Token)
	}
	if next.NextAt.IsZero() {
		write.ClearNextAt()
	} else {
		write.SetNextAt(next.NextAt)
	}
	return write.Exec(ctx)
}
