package repo

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleconditionreport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var scheduleMeasurementDecimal = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)

type ScheduleConditionSettings struct {
	RoleID       *uuid.UUID `json:"roleId,omitempty"  extensions:"x-nullable,x-omitempty"`
	VisitID      *uuid.UUID `json:"visitId,omitempty" extensions:"x-nullable,x-omitempty"`
	Signal       string     `json:"signal"`
	Date         string     `json:"date"`
	Order        int        `json:"order,omitempty"`
	Value        string     `json:"value,omitempty"`
	Unit         string     `json:"unit,omitempty"`
	Method       string     `json:"method,omitempty"`
	Source       string     `json:"source,omitempty"`
	IndicatedDue bool       `json:"indicatedDue"`
	AfterService bool       `json:"afterService"`
	Verified     bool       `json:"verified"`
}

type ScheduleConditionUpdate struct {
	ScheduleConditionSettings
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

type ScheduleConditionView struct {
	ScheduleConditionSettings
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

func (view ScheduleConditionView) observation() garage.ServiceConditionObservation {
	return garage.ServiceConditionObservation{
		ID: view.ID, Target: garage.ServiceTarget{RoleID: optionalScheduleID(view.RoleID)}, Signal: view.Signal,
		At:    garage.ServicePoint{Dates: garage.ServiceDateRange{Earliest: view.Date, Latest: view.Date}, Order: view.Order, Visit: optionalScheduleID(view.VisitID)},
		Value: view.Value, Unit: view.Unit, Method: view.Method, Source: view.Source, IndicatedDue: view.IndicatedDue,
		AfterService: view.AfterService && view.VisitID != nil, Verified: view.Verified,
	}
}

func scheduleConditionView(row *ent.ScheduleConditionReport) ScheduleConditionView {
	return ScheduleConditionView{ID: row.ID, Revision: row.Revision, ScheduleConditionSettings: ScheduleConditionSettings{
		RoleID: row.RoleID, VisitID: row.VisitID, Signal: row.Signal, Date: row.Date, Order: row.DayOrder, Value: row.Value, Unit: row.Unit,
		Method: row.Method, Source: row.Source, IndicatedDue: row.IndicatedDue, AfterService: row.AfterService && row.VisitID != nil, Verified: row.Verified,
	}}
}

func scheduleConditionsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.ScheduleConditionReportQuery {
	return db.ScheduleConditionReport.Query().Where(scheduleconditionreport.EntityID(itemID),
		scheduleconditionreport.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func (r *GarageRepository) SaveScheduleCondition(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in ScheduleConditionUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	settings := in.ScheduleConditionSettings
	if err := validateScheduleCondition(ctx, tx.Client(), gid, itemID, today, settings, true); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		id = uuid.New()
		err := tx.ScheduleConditionReport.Create().SetID(id).SetEntityID(itemID).SetNillableRoleID(settings.RoleID).SetNillableVisitID(settings.VisitID).
			SetSignal(settings.Signal).SetDate(settings.Date).SetDayOrder(settings.Order).SetValue(settings.Value).SetUnit(settings.Unit).
			SetMethod(settings.Method).SetSource(settings.Source).SetIndicatedDue(settings.IndicatedDue).SetAfterService(settings.AfterService).
			SetVerified(settings.Verified).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		if err == nil {
			err = checkScheduleBudget(ctx, tx.Client(), gid, itemID)
		}
		return id, err
	}
	row, err := scheduleConditionsForItem(tx.Client(), gid, itemID).Where(scheduleconditionreport.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	update := tx.ScheduleConditionReport.UpdateOneID(id).SetSignal(settings.Signal).SetDate(settings.Date).SetDayOrder(settings.Order).
		SetValue(settings.Value).SetUnit(settings.Unit).SetMethod(settings.Method).SetSource(settings.Source).SetIndicatedDue(settings.IndicatedDue).
		SetAfterService(settings.AfterService).SetVerified(settings.Verified).AddRevision(1).SetUpdatedAt(now)
	if settings.RoleID == nil {
		update.ClearRole()
	} else {
		update.SetRoleID(*settings.RoleID)
	}
	if settings.VisitID == nil {
		update.ClearVisit()
	} else {
		update.SetVisitID(*settings.VisitID)
	}
	return id, update.Exec(ctx)
}

func validateScheduleCondition(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, today string, in ScheduleConditionSettings, newWrite bool) error {
	date, err := time.Parse(time.DateOnly, in.Date)
	if err != nil || date.Year() < 1800 || in.Date > today || in.Order < 0 || in.Order > 1_000_000 ||
		!garage.ServiceText(in.Signal, 120, true) || !garage.ServiceText(in.Method, 250, false) || !garage.ServiceText(in.Source, 250, false) ||
		(in.AfterService && in.VisitID == nil) || (in.Value == "" && in.Unit != "") ||
		(in.Value != "" && (!scheduleMeasurementDecimal.MatchString(in.Value) || !garage.ServiceText(in.Unit, 30, true))) {
		return garage.ErrServiceInterval
	}
	if in.RoleID != nil {
		if _, err := serviceRoles(db, itemID).Where(equipmentrole.ID(*in.RoleID)).OnlyID(ctx); err != nil {
			return err
		}
	}
	if in.VisitID != nil {
		visit, err := visitByID(db, gid, itemID, *in.VisitID).WithEntry().Only(ctx)
		if err != nil {
			return err
		}
		if newWrite && (visit.Edges.Entry == nil || types.DateFromDBTime(visit.Edges.Entry.Date).String() != in.Date) {
			return fmt.Errorf("%w: report date must match its service visit", garage.ErrServiceInterval)
		}
	}
	return nil
}

func (r *GarageRepository) DeleteScheduleCondition(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, expected int) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	row, err := scheduleConditionsForItem(tx.Client(), gid, itemID).Where(scheduleconditionreport.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(row.Revision, expected); err != nil {
		return uuid.Nil, err
	}
	return id, tx.ScheduleConditionReport.DeleteOneID(id).Exec(ctx)
}
