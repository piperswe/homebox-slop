package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecompletion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduledecision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointmenttarget"
)

var ErrScheduleSessionHistory = errors.New("cannot reduce the session count while removed sessions have linked service history")

const (
	scheduleTrack   = "track"
	scheduleStorage = "storage"
	scheduleRide    = "ride"
)

type ScheduleContextSettings struct {
	Kind           string     `json:"kind"`
	Name           string     `json:"name"`
	Date           string     `json:"date"`
	FinishDate     string     `json:"finishDate,omitempty"`
	TimeZone       string     `json:"timeZone"`
	RepeatMonths   int        `json:"repeatMonths,omitempty"`
	RepeatDays     int        `json:"repeatDays,omitempty"`
	SeriesDate     string     `json:"seriesDate,omitempty"`
	Cancelled      bool       `json:"cancelled"`
	SessionCount   int        `json:"sessionCount"`
	SessionsOpened int        `json:"sessionsOpened"`
	SessionsClosed int        `json:"sessionsClosed"`
	Distance       string     `json:"distance,omitempty"`
	DistanceUnit   string     `json:"distanceUnit,omitempty"`
	Duration       string     `json:"duration,omitempty"`
	DurationUnit   string     `json:"durationUnit,omitempty"`
	SeriesID       *uuid.UUID `json:"seriesId,omitempty"     extensions:"x-nullable,x-omitempty"`
	Occurrence     int        `json:"occurrence,omitempty"`
}

type ScheduleContextUpdate struct {
	ScheduleContextSettings
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

type ScheduleContextView struct {
	ScheduleContextSettings
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

func scheduleContextView(row *ent.ScheduleContext) ScheduleContextView {
	return ScheduleContextView{ID: row.ID, Revision: row.Revision, ScheduleContextSettings: ScheduleContextSettings{
		Kind: row.Kind, Name: row.Name, Date: row.Date, FinishDate: row.FinishDate, TimeZone: row.TimeZone,
		RepeatMonths: row.RepeatMonths, RepeatDays: row.RepeatDays, SeriesDate: row.SeriesDate, Cancelled: row.Cancelled,
		SessionCount: row.SessionCount, SessionsOpened: row.SessionsOpened, SessionsClosed: row.SessionsClosed,
		Distance: row.Distance, DistanceUnit: row.DistanceUnit, Duration: row.Duration, DurationUnit: row.DurationUnit,
		SeriesID: row.SeriesID, Occurrence: row.Occurrence,
	}}
}

func scheduleContextsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.ScheduleContextQuery {
	return db.ScheduleContext.Query().Where(schedulecontext.EntityID(itemID), schedulecontext.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func (r *GarageRepository) SaveScheduleContext(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ScheduleContextUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	settings := in.ScheduleContextSettings
	settings.Name = strings.TrimSpace(settings.Name)
	if id == uuid.Nil {
		return createScheduleContext(ctx, tx, gid, itemID, settings, in.ExpectedRevision, now)
	}
	row, err := scheduleContextsForItem(tx.Client(), gid, itemID).Where(schedulecontext.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if settings.Kind != row.Kind || (settings.SeriesID != nil && optionalScheduleID(settings.SeriesID) != optionalScheduleID(row.SeriesID)) ||
		(settings.Occurrence != 0 && settings.Occurrence != row.Occurrence) {
		return uuid.Nil, fmt.Errorf("%w: an occurrence cannot change its type or series", garage.ErrServiceInterval)
	}
	settings.SeriesID, settings.Occurrence, settings.SeriesDate = row.SeriesID, row.Occurrence, row.SeriesDate
	if settings.SeriesID == nil && settings.RepeatMonths == 0 && settings.RepeatDays == 0 {
		settings.SeriesDate = ""
	} else if settings.SeriesDate == "" && (settings.RepeatMonths > 0 || settings.RepeatDays > 0) {
		settings.SeriesDate = settings.Date
	}
	if err := validateScheduleContext(ctx, tx.Client(), gid, itemID, id, settings, now); err != nil {
		return uuid.Nil, err
	}
	if settings.SessionCount < row.SessionCount {
		if err := checkScheduleContextHistory(ctx, tx.Client(), id, settings.SessionCount); err != nil {
			return uuid.Nil, err
		}
	}
	err = tx.ScheduleContext.UpdateOneID(id).SetName(settings.Name).SetDate(settings.Date).SetFinishDate(settings.FinishDate).SetTimeZone(settings.TimeZone).
		SetRepeatMonths(settings.RepeatMonths).SetRepeatDays(settings.RepeatDays).SetSeriesDate(settings.SeriesDate).SetCancelled(settings.Cancelled).
		SetSessionCount(settings.SessionCount).SetSessionsOpened(settings.SessionsOpened).SetSessionsClosed(settings.SessionsClosed).
		SetDistance(settings.Distance).SetDistanceUnit(settings.DistanceUnit).SetDuration(settings.Duration).SetDurationUnit(settings.DurationUnit).
		AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	if err == nil && settings.SessionCount > row.SessionCount {
		err = checkScheduleBudget(ctx, tx.Client(), gid, itemID)
	}
	return id, err
}

func createScheduleContext(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, settings ScheduleContextSettings, expected int, now time.Time) (uuid.UUID, error) {
	if err := checkServiceRevision(0, expected); err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	settings.SeriesDate = ""
	if settings.SeriesID == nil {
		settings.Occurrence = 1
		if settings.RepeatMonths != 0 || settings.RepeatDays != 0 {
			settings.SeriesDate = settings.Date
		}
	} else if err := setGeneratedContext(ctx, tx.Client(), gid, itemID, &settings); err != nil {
		return uuid.Nil, err
	}
	if err := validateScheduleContext(ctx, tx.Client(), gid, itemID, id, settings, now); err != nil {
		return uuid.Nil, err
	}
	err := tx.ScheduleContext.Create().SetID(id).SetEntityID(itemID).SetNillableSeriesID(settings.SeriesID).
		SetKind(settings.Kind).SetName(settings.Name).SetDate(settings.Date).SetFinishDate(settings.FinishDate).SetTimeZone(settings.TimeZone).
		SetOccurrence(settings.Occurrence).SetRepeatMonths(settings.RepeatMonths).SetRepeatDays(settings.RepeatDays).SetSeriesDate(settings.SeriesDate).
		SetCancelled(settings.Cancelled).SetSessionCount(settings.SessionCount).SetSessionsOpened(settings.SessionsOpened).SetSessionsClosed(settings.SessionsClosed).
		SetDistance(settings.Distance).SetDistanceUnit(settings.DistanceUnit).SetDuration(settings.Duration).SetDurationUnit(settings.DurationUnit).
		SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
	if settings.SeriesID != nil && ent.IsConstraintError(err) {
		return uuid.Nil, ErrServiceRevision
	}
	if err == nil {
		err = checkScheduleBudget(ctx, tx.Client(), gid, itemID)
	}
	return id, err
}

func setGeneratedContext(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, settings *ScheduleContextSettings) error {
	root, err := scheduleContextsForItem(db, gid, itemID).Where(schedulecontext.ID(*settings.SeriesID), schedulecontext.SeriesIDIsNil(),
		schedulecontext.Kind(scheduleTrack)).Only(ctx)
	if err != nil {
		return err
	}
	if root.Cancelled || root.SeriesDate == "" || settings.Occurrence < 2 || root.RepeatMonths+root.RepeatDays == 0 {
		return fmt.Errorf("%w: choose an active recurring series and a later occurrence", garage.ErrServiceInterval)
	}
	exists, err := scheduleContextsForItem(db, gid, itemID).Where(schedulecontext.SeriesID(root.ID),
		schedulecontext.Occurrence(settings.Occurrence)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrServiceRevision
	}
	series := garage.ServiceEventSeries{FirstDate: root.SeriesDate, Repeat: &garage.ServiceCalendarInterval{Months: root.RepeatMonths, Days: root.RepeatDays}}
	settings.Date, err = series.Date(settings.Occurrence)
	if err != nil {
		return err
	}
	settings.Kind, settings.TimeZone, settings.SessionCount = root.Kind, root.TimeZone, root.SessionCount
	settings.RepeatMonths, settings.RepeatDays = 0, 0
	if settings.Name == "" {
		settings.Name = root.Name
	}
	return nil
}

func validateScheduleContext(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, settings ScheduleContextSettings, now time.Time) error {
	if !garage.ServiceText(settings.Name, 200, true) || settings.SessionCount < 0 || settings.SessionCount > 100 ||
		settings.SessionsClosed < 0 || settings.SessionsClosed > settings.SessionsOpened || settings.SessionsOpened > settings.SessionCount ||
		settings.RepeatMonths < 0 || settings.RepeatMonths > 1200 || settings.RepeatDays < 0 || settings.RepeatDays > 36600 ||
		(settings.SeriesID != nil && settings.RepeatMonths+settings.RepeatDays != 0) {
		return garage.ErrServiceInterval
	}
	if settings.SeriesID == nil && settings.RepeatMonths+settings.RepeatDays > 0 && !garage.ValidServiceDay(settings.SeriesDate) {
		return garage.ErrServiceInterval
	}
	if err := ValidateGarageTimeZone(settings.TimeZone); err != nil {
		return err
	}
	period := garage.ServiceStoragePeriod{ID: id, From: settings.Date, Return: settings.FinishDate}
	if err := period.Validate(); err != nil {
		return err
	}
	switch settings.Kind {
	case scheduleStorage:
		return validateScheduleStorage(ctx, db, gid, itemID, id, settings)
	case scheduleTrack, scheduleRide:
		return validateScheduleEvent(settings, now)
	default:
		return garage.ErrServiceInterval
	}
}

func validateScheduleStorage(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, settings ScheduleContextSettings) error {
	if settings.SessionCount != 0 || settings.RepeatMonths+settings.RepeatDays != 0 || settings.Distance != "" || settings.DistanceUnit != "" ||
		settings.Duration != "" || settings.DurationUnit != "" || settings.SeriesID != nil {
		return garage.ErrServiceInterval
	}
	if settings.Cancelled {
		return nil
	}
	query := scheduleContextsForItem(db, gid, itemID).Where(schedulecontext.IDNEQ(id), schedulecontext.Kind(scheduleStorage), schedulecontext.Cancelled(false),
		schedulecontext.Or(schedulecontext.FinishDateEQ(""), schedulecontext.FinishDateGT(settings.Date)))
	if settings.FinishDate != "" {
		query.Where(schedulecontext.DateLT(settings.FinishDate))
	}
	conflict, err := query.Exist(ctx)
	if err != nil {
		return err
	}
	if conflict {
		return fmt.Errorf("%w: storage periods cannot overlap", garage.ErrServiceInterval)
	}
	return nil
}

func validateScheduleEvent(settings ScheduleContextSettings, now time.Time) error {
	if settings.Kind == scheduleRide && (settings.SessionCount > 1 || settings.RepeatMonths+settings.RepeatDays != 0 || settings.SeriesID != nil) {
		return garage.ErrServiceInterval
	}
	today, err := serviceDay(settings.TimeZone, now)
	if err != nil {
		return err
	}
	if settings.FinishDate > today || (settings.SessionsOpened > 0 && settings.Date > today) {
		return fmt.Errorf("%w: event completion and sessions cannot be in the future", garage.ErrServiceInterval)
	}
	for _, value := range []struct {
		amount, unit string
		dimension    garage.Dimension
	}{{settings.Distance, settings.DistanceUnit, garage.Distance}, {settings.Duration, settings.DurationUnit, garage.Duration}} {
		if value.amount != "" || value.unit != "" {
			if _, err := garage.NormalizeQuantity(value.amount, value.unit, value.dimension); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *GarageRepository) DeleteScheduleContext(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, expected int) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	row, err := scheduleContextsForItem(tx.Client(), gid, itemID).Where(schedulecontext.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, expected); err != nil {
		return uuid.Nil, err
	}
	if err := checkScheduleContextHistory(ctx, tx.Client(), id, -1); err != nil {
		return uuid.Nil, err
	}
	generated, err := scheduleContextsForItem(tx.Client(), gid, itemID).Where(schedulecontext.SeriesID(id)).Exist(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if generated {
		return uuid.Nil, ErrScheduleSessionHistory
	}
	return id, tx.ScheduleContext.DeleteOneID(id).Exec(ctx)
}

func checkScheduleContextHistory(ctx context.Context, db *ent.Client, id uuid.UUID, remainingSessions int) error {
	linked, err := db.ScheduleCompletion.Query().Where(schedulecompletion.ContextID(id), schedulecompletion.SessionGT(remainingSessions)).Exist(ctx)
	if err != nil {
		return err
	}
	if linked {
		return ErrScheduleSessionHistory
	}
	target, err := db.ServiceAppointmentTarget.Query().Where(serviceappointmenttarget.ContextID(id), serviceappointmenttarget.SessionGT(remainingSessions)).Exist(ctx)
	if err != nil {
		return err
	}
	if target {
		return ErrScheduleSessionHistory
	}
	decision, err := db.ScheduleDecision.Query().Where(scheduledecision.ContextID(id), scheduledecision.SessionGT(remainingSessions)).Exist(ctx)
	if err != nil {
		return err
	}
	if decision {
		return ErrScheduleSessionHistory
	}
	return nil
}
