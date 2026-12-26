package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleconditionreport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecontext"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
)

type scheduleInventoryCount struct {
	SchedulePlans       int `json:"schedulePlans"`
	ScheduleContexts    int `json:"scheduleContexts"`
	ScheduleConditions  int `json:"scheduleConditions"`
	ServiceAppointments int `json:"serviceAppointments"`
}

func countScheduleInventory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (scheduleInventoryCount, error) {
	scope := []predicate.Entity{entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid))}
	var out scheduleInventoryCount
	var err error
	out.SchedulePlans, err = db.SchedulePlan.Query().Where(scheduleplan.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.ScheduleContexts, err = db.ScheduleContext.Query().Where(schedulecontext.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.ScheduleConditions, err = db.ScheduleConditionReport.Query().Where(scheduleconditionreport.HasEntityWith(scope...)).Count(ctx)
	if err != nil {
		return out, err
	}
	out.ServiceAppointments, err = db.ServiceAppointment.Query().Where(serviceappointment.HasEntityWith(scope...)).Count(ctx)
	return out, err
}

func removeItemSchedules(ctx context.Context, tx *ent.Tx, filters []predicate.Entity) error {
	if _, err := tx.ServiceAppointment.Delete().Where(serviceappointment.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.SchedulePlan.Delete().Where(scheduleplan.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.ScheduleContext.Delete().Where(schedulecontext.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	_, err := tx.ScheduleConditionReport.Delete().Where(scheduleconditionreport.HasEntityWith(filters...)).Exec(ctx)
	return err
}
