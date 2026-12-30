package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagereminderrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

const reminderPageSize = 32

type GarageReminderItem struct {
	ID             uuid.UUID
	Notices        []reminders.Notice
	EventTimeZones []string
}

type GarageReminderStatus struct {
	GroupID uuid.UUID `json:"groupId"`
	Paused  bool      `json:"paused"`
	// ServerPaused is true while the operator has stopped Garage for the whole
	// server. No setting of the collection changes that.
	ServerPaused    bool       `json:"serverPaused"`
	RestoreReview   bool       `json:"restoreReview"`
	LastEvaluatedAt *time.Time `json:"lastEvaluatedAt,omitempty" extensions:"x-nullable,x-omitempty"`
	LastFailureAt   *time.Time `json:"lastFailureAt,omitempty"   extensions:"x-nullable,x-omitempty"`
	Uncertain       int        `json:"uncertain"`
}

func (s GarageReminderStore) Status(ctx context.Context, gid uuid.UUID) (GarageReminderStatus, error) {
	out := GarageReminderStatus{GroupID: gid, ServerPaused: s.emergencyStop}
	collection, err := s.db.Group.Get(ctx, gid)
	if err != nil {
		return out, err
	}
	out.Paused = s.emergencyStop || !collection.GarageEnabled || collection.GarageEffectsPaused
	run, err := reminderRun(ctx, s.db, gid)
	if err != nil {
		return out, err
	}
	if run != nil {
		out.RestoreReview, out.LastEvaluatedAt, out.LastFailureAt = run.RestoreReview, run.LastEvaluatedAt, run.LastFailureAt
	}
	out.Uncertain, err = s.db.GarageDelivery.Query().Where(
		garagedelivery.HasDestinationWith(notifier.GroupID(gid)),
		garagedelivery.HasDeadlineWith(garagedeadline.HasEntityWith(entity.HasGroupWith(group.ID(gid)))),
		garagedelivery.StateEQ(garagedelivery.StateUncertain),
	).Count(ctx)
	return out, err
}

func reminderRun(ctx context.Context, db *ent.Client, gid uuid.UUID) (*ent.GarageReminderRun, error) {
	run, err := db.GarageReminderRun.Query().Where(garagereminderrun.GroupID(gid)).Only(ctx)
	return run, ent.MaskNotFound(err)
}

func markGarageRemindersDirty(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	run, err := reminderRun(ctx, tx.Client(), gid)
	if err != nil {
		return err
	}
	if run == nil {
		return tx.GarageReminderRun.Create().SetGroupID(gid).SetDesiredGeneration(1).Exec(ctx)
	}
	return tx.GarageReminderRun.UpdateOneID(run.ID).AddDesiredGeneration(1).Exec(ctx)
}

func markActiveGarageRemindersDirty(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil || !collection.GarageEnabled || collection.GarageEffectsPaused {
		return err
	}
	return markGarageRemindersDirty(ctx, tx, gid)
}

func (s GarageReminderStore) RunState(ctx context.Context, gid uuid.UUID) (*ent.GarageReminderRun, error) {
	return reminderRun(ctx, s.db, gid)
}

func (s GarageReminderStore) RecordRun(ctx context.Context, gid uuid.UUID, generation int64, now, nextCalendar time.Time, failed bool) error {
	tx, err := beginStorageMutation(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	run, err := reminderRun(ctx, tx.Client(), gid)
	if err != nil {
		return err
	}
	if run == nil {
		write := tx.GarageReminderRun.Create().SetGroupID(gid).SetDesiredGeneration(generation)
		if !failed {
			write.SetLastEvaluatedAt(now).SetEvaluatedGeneration(generation)
			if !nextCalendar.IsZero() {
				write.SetNextCalendarAt(nextCalendar)
			}
		}
		if failed {
			write.SetLastFailureAt(now)
		}
		err = write.Exec(ctx)
	} else {
		write := tx.GarageReminderRun.UpdateOneID(run.ID)
		if !failed && generation >= run.EvaluatedGeneration &&
			(generation > run.EvaluatedGeneration || run.LastEvaluatedAt == nil || !now.Before(*run.LastEvaluatedAt)) {
			write.SetLastEvaluatedAt(now).SetEvaluatedGeneration(generation)
			if nextCalendar.IsZero() {
				write.ClearNextCalendarAt()
			} else {
				write.SetNextCalendarAt(nextCalendar)
			}
		}
		if failed && (run.LastFailureAt == nil || !now.Before(*run.LastFailureAt)) {
			write.SetLastFailureAt(now)
			// A failed startup/full pass must remain due even if the prior
			// successful pass already scheduled tomorrow. Do not invalidate
			// a newer concurrent successful evaluation.
			if generation >= run.EvaluatedGeneration && (run.LastEvaluatedAt == nil || !now.Before(*run.LastEvaluatedAt)) {
				write.ClearNextCalendarAt()
			}
		}
		err = write.Exec(ctx)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s GarageReminderStore) Page(ctx context.Context, gid, after uuid.UUID, now time.Time) ([]GarageReminderItem, uuid.UUID, error) {
	tx, err := usageReadTx(ctx, s.db)
	if err != nil {
		return nil, uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil || s.emergencyStop || !collection.GarageEnabled || collection.GarageEffectsPaused {
		return nil, uuid.Nil, ent.MaskNotFound(err)
	}
	items, err := reminderCollectionItems(ctx, tx.Client(), gid, after, reminderPageSize+1)
	if err != nil {
		return nil, uuid.Nil, err
	}
	cursor := uuid.Nil
	if len(items) > reminderPageSize {
		items = items[:reminderPageSize]
		cursor = items[len(items)-1].ID
	}
	plans, err := projectReminders(ctx, tx.Client(), collection, items, now, true)
	return plans, cursor, err
}

func projectReminders(ctx context.Context, db *ent.Client, collection *ent.Group, items []*ent.Entity, now time.Time, eventCalendars bool) ([]GarageReminderItem, error) {
	today, err := serviceDay(collection.GarageTimeZone, now)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	data, err := loadScheduleData(ctx, db, collection.ID, ids, today)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []GarageReminderItem{}, nil
	}
	issueNotices, err := issueFollowupNotices(ctx, db, collection.ID, ids, today)
	if err != nil {
		return nil, err
	}
	ownership, err := loadOwnershipReminderTerms(ctx, db, collection.ID, ids)
	if err != nil {
		return nil, err
	}
	appointments, err := pendingReminderAppointments(ctx, db, collection.ID, ids)
	if err != nil {
		return nil, err
	}
	appointmentsByItem := make(map[uuid.UUID][]*ent.ServiceAppointment)
	for _, appointment := range appointments {
		appointmentsByItem[appointment.EntityID] = append(appointmentsByItem[appointment.EntityID], appointment)
	}
	out := make([]GarageReminderItem, 0, len(items))
	for _, item := range items {
		snapshot, err := data.snapshot(item, collection, today, now, false)
		if err != nil {
			return nil, err
		}
		ownershipNotices, err := ownership.notices(ctx, db, collection.ID, item, snapshot.Today)
		if err != nil {
			return nil, err
		}
		notices := append(itemReminderNotices(snapshot, appointmentsByItem[item.ID]), ownershipNotices...)
		row := GarageReminderItem{ID: item.ID, Notices: append(notices, issueNotices[item.ID]...)}
		if eventCalendars {
			row.EventTimeZones = reminderEventTimeZones(snapshot)
		}
		out = append(out, row)
	}
	return out, nil
}

func reminderEventTimeZones(snapshot ServiceScheduleSnapshot) []string {
	pending := make(map[uuid.UUID]bool)
	for _, status := range snapshot.Statuses {
		phase := garage.ServiceTaskPhase(status.Occurrence.Phase)
		if (scheduleTaskUsesContext(phase, scheduleTrack) || scheduleTaskUsesContext(phase, scheduleRide)) &&
			!status.ApplicabilityReview && status.Suppression == "" && status.State != garage.ScheduleCompleted && status.State != garage.ScheduleCancelled {
			pending[status.Occurrence.ContextID] = true
		}
	}
	var zones []string
	for _, event := range snapshot.Contexts {
		if pending[event.ID] && !event.Cancelled && event.TimeZone != snapshot.TimeZone {
			zones = append(zones, event.TimeZone)
		}
	}
	return zones
}

// RetryItems includes only still-active hosts and destinations. Re-projecting
// the whole item allows a failed notice to coalesce with newly due work.
func (s GarageReminderStore) RetryItems(ctx context.Context, gid, after uuid.UUID, now time.Time) ([]GarageReminderItem, uuid.UUID, error) {
	if s.emergencyStop {
		return nil, uuid.Nil, nil
	}
	pending, err := s.db.GarageDelivery.Query().Where(
		garagedelivery.HasDestinationWith(notifier.GroupID(gid), notifier.IsActive(true)),
		garagedelivery.HasDeadlineWith(garagedeadline.HasEntityWith(entity.HasGroupWith(group.ID(gid)), vehicleActivePredicate())),
		garagedelivery.StateEQ(garagedelivery.StateRetry), garagedelivery.NextAtLTE(now),
	).Order(ent.Asc(garagedelivery.FieldNextAt)).Select(garagedelivery.FieldNextAt).First(ctx)
	if err != nil {
		return nil, uuid.Nil, ent.MaskNotFound(err)
	}
	if after == uuid.Nil && pending.NextAt != nil {
		garage.ObserveRetryQueueAge(ctx, now.Sub(*pending.NextAt))
	}
	tx, err := beginStorageMutation(ctx, s.db)
	if err != nil {
		return nil, uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil || s.emergencyStop || !collection.GarageEnabled || collection.GarageEffectsPaused {
		return nil, uuid.Nil, ent.MaskNotFound(err)
	}
	due := tx.GarageDelivery.Query().Where(
		garagedelivery.HasDestinationWith(notifier.GroupID(gid), notifier.IsActive(true)),
		garagedelivery.StateEQ(garagedelivery.StateRetry), garagedelivery.NextAtLTE(now),
	).QueryDeadline().QueryEntity().Where(entity.HasGroupWith(group.ID(gid)), vehicleActivePredicate())
	if after != uuid.Nil {
		due.Where(entity.IDGT(after))
	}
	items, err := due.Order(ent.Asc(entity.FieldID)).Limit(reminderPageSize + 1).All(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	cursor := uuid.Nil
	if len(items) > reminderPageSize {
		items = items[:reminderPageSize]
		cursor = items[len(items)-1].ID
	}
	plans, err := projectReminders(ctx, tx.Client(), collection, items, now, false)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if err := parkInactiveRetries(ctx, tx, gid, plans, now); err != nil {
		return nil, uuid.Nil, err
	}
	return plans, cursor, tx.Commit()
}

func parkInactiveRetries(ctx context.Context, tx *ent.Tx, gid uuid.UUID, items []GarageReminderItem, now time.Time) error {
	type sourceStage struct {
		source string
		stage  garagedelivery.Stage
	}
	eligible := make(map[uuid.UUID]map[sourceStage]bool, len(items))
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
		eligible[item.ID] = make(map[sourceStage]bool)
		for _, notice := range item.Notices {
			for _, source := range notice.Sources {
				key := sourceStage{reminderSourceIdentity(source.Key), garagedelivery.Stage(source.Stage)}
				eligible[item.ID][key] = true
			}
		}
	}
	expired, err := tx.GarageDelivery.Query().WithDeadline().Where(
		garagedelivery.HasDestinationWith(notifier.GroupID(gid)),
		garagedelivery.HasDeadlineWith(garagedeadline.EntityIDIn(ids...)),
		garagedelivery.StateEQ(garagedelivery.StateRetry), garagedelivery.NextAtLTE(now),
	).All(ctx)
	if err != nil {
		return err
	}
	var inactive []uuid.UUID
	for _, row := range expired {
		deadline := row.Edges.Deadline
		if !eligible[deadline.EntityID][sourceStage{deadline.OccurrenceKey, row.Stage}] {
			inactive = append(inactive, row.ID)
		}
	}
	if len(inactive) == 0 {
		return nil
	}
	_, err = tx.GarageDelivery.Update().Where(garagedelivery.IDIn(inactive...)).
		SetState(garagedelivery.StateDormant).ClearNextAt().SetUpdatedAt(now).Save(ctx)
	return err
}

func (s GarageReminderStore) ExpireInterrupted(ctx context.Context, gid uuid.UUID, now time.Time) error {
	expired := []predicate.GarageDelivery{
		garagedelivery.HasDeadlineWith(garagedeadline.HasEntityWith(entity.HasGroupWith(group.ID(gid)))),
		garagedelivery.StateEQ(garagedelivery.StateSending), garagedelivery.NextAtLTE(now),
	}
	pending, err := s.db.GarageDelivery.Query().Where(expired...).Exist(ctx)
	if err != nil || !pending {
		return err
	}
	tx, err := beginStorageMutation(ctx, s.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Recheck after taking the same lock as claim and resolve.
	_, err = tx.GarageDelivery.Update().Where(expired...).
		SetState(garagedelivery.StateUncertain).ClearNextAt().SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func quietRestoredReminders(ctx context.Context, tx *ent.Tx, collection *ent.Group, now time.Time) error {
	run, err := reminderRun(ctx, tx.Client(), collection.ID)
	if err != nil || run == nil || !run.RestoreReview {
		return err
	}
	cursor := uuid.Nil
	for {
		items, err := reminderCollectionItems(ctx, tx.Client(), collection.ID, cursor, reminderPageSize)
		if err != nil {
			return err
		}
		plans, err := projectReminders(ctx, tx.Client(), collection, items, now, false)
		if err != nil {
			return err
		}
		for _, item := range plans {
			if err := quietCurrentReminders(ctx, tx, collection.ID, item, now); err != nil {
				return err
			}
		}
		if len(items) < reminderPageSize {
			break
		}
		cursor = items[len(items)-1].ID
	}
	return tx.GarageReminderRun.UpdateOneID(run.ID).SetRestoreReview(false).Exec(ctx)
}

func quietCurrentReminders(ctx context.Context, tx *ent.Tx, gid uuid.UUID, item GarageReminderItem, now time.Time) error {
	for _, notice := range item.Notices {
		for _, source := range notice.Sources {
			deadline, err := ensureReminderDeadline(ctx, tx, gid, item.ID, source.Key, now)
			if err != nil {
				return err
			}
			if reminders.StageCovered(source.Stage, reminders.Stage(deadline.QuietThroughStage)) {
				continue
			}
			if err := tx.GarageDeadline.UpdateOneID(deadline.ID).SetQuietThroughStage(string(source.Stage)).Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
