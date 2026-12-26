package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
)

const (
	maxItemSchedulePlans = 30
	maxPlanScheduleRules = 100
)

type SchedulePlanSettings struct {
	Name       string                  `json:"name"`
	Basis      garage.ServicePlanBasis `json:"basis"`
	Enabled    bool                    `json:"enabled"`
	SevereDuty bool                    `json:"severeDuty"`
	From       string                  `json:"from,omitempty"`
	Through    string                  `json:"through,omitempty"`
}

type SchedulePlanUpdate struct {
	SchedulePlanSettings
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

type SchedulePlanView struct {
	SchedulePlanSettings
	ID       uuid.UUID          `json:"id"`
	Revision int                `json:"revision"`
	Rules    []ScheduleRuleView `json:"rules"`
}

type SchedulePlanClone struct {
	Name             string `json:"name"`
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

type ScheduleDelete struct {
	ExpectedRevision int    `json:"expectedRevision" schema:"expectedRevision"`
	RequestKey       string `json:"requestKey"       schema:"requestKey"`
}

func schedulePlansForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.SchedulePlanQuery {
	return db.SchedulePlan.Query().Where(scheduleplan.EntityID(itemID), scheduleplan.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func scopedSchedulePlan(ctx context.Context, db *ent.Client, gid, itemID, planID uuid.UUID, revision int) (*ent.SchedulePlan, error) {
	plan, err := schedulePlansForItem(db, gid, itemID).Where(scheduleplan.ID(planID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkServiceRevision(plan.Revision, revision); err != nil {
		return nil, err
	}
	return plan, nil
}

func checkedScheduleItem(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (*ent.Entity, error) {
	item, err := serviceItem(ctx, db, gid, itemID)
	if err != nil {
		return nil, err
	}
	if garage.ItemLifecycle(item.Archived, item.SoldDate) != garage.Active {
		return nil, fmt.Errorf("%w: resume tracking before changing service plans", ErrVehicleIneligible)
	}
	return item, nil
}

func (p SchedulePlanSettings) schedule(id uuid.UUID) garage.ServicePlanSchedule {
	return garage.ServicePlanSchedule{ID: id, Name: p.Name, Basis: p.Basis, Enabled: p.Enabled, From: p.From, Through: p.Through}
}

func planSettingsFromRow(row *ent.SchedulePlan) SchedulePlanSettings {
	return SchedulePlanSettings{
		Name: row.Name, Basis: garage.ServicePlanBasis(row.Basis), Enabled: row.Enabled, SevereDuty: row.SevereDuty,
		From: row.ActiveFrom, Through: row.ActiveThrough,
	}
}

func (r *GarageRepository) SaveSchedulePlan(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in SchedulePlanUpdate, now time.Time) (uuid.UUID, error) {
	item, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		if err := checkScheduleBudget(ctx, tx.Client(), gid, itemID); err != nil {
			return uuid.Nil, err
		}
		return createSchedulePlan(ctx, tx, gid, itemID, in.SchedulePlanSettings, now)
	}
	previous, err := scopedSchedulePlan(ctx, tx.Client(), gid, itemID, id, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	if err := in.schedule(id).Validate(); err != nil {
		return uuid.Nil, err
	}
	if in.Enabled || in.Basis != garage.ServicePlanBasis(previous.Basis) || in.SevereDuty != previous.SevereDuty {
		if err := checkCatalogPlan(ctx, tx.Client(), gid, item, previous, in); err != nil {
			return uuid.Nil, err
		}
	}
	if in.SevereDuty != previous.SevereDuty {
		if err := checkScheduleBudget(ctx, tx.Client(), gid, itemID); err != nil {
			return uuid.Nil, err
		}
		if err := reviseScheduleDuty(ctx, tx, gid, itemID, id, in.SevereDuty, now); err != nil {
			return uuid.Nil, err
		}
	}
	err = tx.SchedulePlan.UpdateOneID(id).SetName(in.Name).SetBasis(string(in.Basis)).SetEnabled(in.Enabled).
		SetSevereDuty(in.SevereDuty).SetActiveFrom(in.From).SetActiveThrough(in.Through).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	return id, err
}

func reviseScheduleDuty(ctx context.Context, tx *ent.Tx, gid, itemID, planID uuid.UUID, severe bool, now time.Time) error {
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return err
	}
	rules, err := tx.ScheduleRule.Query().Where(schedulerule.PlanID(planID), schedulerule.Retired(false)).IDs(ctx)
	if err != nil {
		return err
	}
	rows, err := latestScheduleRevisions(ctx, tx.Client(), rules)
	if err != nil {
		return err
	}
	for _, previous := range rows {
		def := scheduleDefinitionFromRow(previous)
		changes := false
		for _, limit := range def.Limits {
			changes = changes || limit.Variant == scheduleSevereRepeat || limit.Variant == scheduleSevereInitial
		}
		if !changes {
			continue
		}
		slot, err := fixedAdoptionSlot(ctx, tx.Client(), gid, itemID, previous.RuleID, def, severe, today, nil)
		if err != nil {
			return err
		}
		if _, err := insertScheduleRevision(ctx, tx, previous.RuleID, previous.Revision+1, def,
			previous.RoleID, previous.OperationRevisionID, slot, catalogSource(previous), now); err != nil {
			return err
		}
	}
	return nil
}

func createSchedulePlan(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, settings SchedulePlanSettings, now time.Time) (uuid.UUID, error) {
	count, err := schedulePlansForItem(tx.Client(), gid, itemID).Count(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if count >= maxItemSchedulePlans {
		return uuid.Nil, fmt.Errorf("%w: use at most %d plans on one item", garage.ErrServiceInterval, maxItemSchedulePlans)
	}
	id := uuid.New()
	if err := settings.schedule(id).Validate(); err != nil {
		return uuid.Nil, err
	}
	err = tx.SchedulePlan.Create().SetID(id).SetEntityID(itemID).SetName(settings.Name).SetBasis(string(settings.Basis)).
		SetEnabled(settings.Enabled).SetSevereDuty(settings.SevereDuty).SetActiveFrom(settings.From).SetActiveThrough(settings.Through).
		SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
	return id, err
}

func (r *GarageRepository) CloneSchedulePlan(ctx context.Context, tx *ent.Tx, gid, itemID, sourceID uuid.UUID, in SchedulePlanClone, now time.Time) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	source, err := scopedSchedulePlan(ctx, tx.Client(), gid, itemID, sourceID, in.ExpectedRevision)
	if err != nil {
		return uuid.Nil, err
	}
	settings := planSettingsFromRow(source)
	settings.Name, settings.Enabled = strings.TrimSpace(in.Name), false
	id, err := createSchedulePlan(ctx, tx, gid, itemID, settings, now)
	if err != nil {
		return uuid.Nil, err
	}
	rows, err := tx.ScheduleRule.Query().Where(schedulerule.PlanID(sourceID), schedulerule.Retired(false)).Limit(maxPlanScheduleRules + 1).All(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if len(rows) > maxPlanScheduleRules {
		return uuid.Nil, ErrScheduleProjectionLimit
	}
	for _, row := range rows {
		revision, err := currentScheduleRevision(ctx, tx.Client(), row.ID)
		if err != nil {
			return uuid.Nil, err
		}
		fresh := uuid.New()
		if err := tx.ScheduleRule.Create().SetID(fresh).SetPlanID(id).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
		data := scheduleDefinitionFromRow(revision)
		if _, err := insertScheduleRevision(ctx, tx, fresh, 1, data, revision.RoleID, revision.OperationRevisionID, revision.FixedFirstSlot, catalogSource(revision), now); err != nil {
			return uuid.Nil, err
		}
	}
	return id, checkScheduleBudget(ctx, tx.Client(), gid, itemID)
}

func (r *GarageRepository) DeleteSchedulePlan(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, expectedRevision int) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if _, err := scopedSchedulePlan(ctx, tx.Client(), gid, itemID, id, expectedRevision); err != nil {
		return uuid.Nil, err
	}
	booked, err := planHasAppointmentHistory(ctx, tx.Client(), id)
	if err != nil {
		return uuid.Nil, err
	}
	if booked {
		return uuid.Nil, fmt.Errorf("%w: pause this plan to retain its appointment history", ErrServiceRevision)
	}
	return id, tx.SchedulePlan.DeleteOneID(id).Exec(ctx)
}

func currentScheduleRevision(ctx context.Context, db *ent.Client, ruleID uuid.UUID) (*ent.ScheduleRuleRevision, error) {
	return db.ScheduleRuleRevision.Query().Where(schedulerulerevision.RuleID(ruleID)).
		Order(ent.Desc(schedulerulerevision.FieldRevision)).WithLimits(func(query *ent.ScheduleRuleLimitQuery) { query.WithMeter() }).WithRole().WithCatalogSources(withCatalogSource).First(ctx)
}

func checkCatalogPlan(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, previous *ent.SchedulePlan, in SchedulePlanUpdate) error {
	ids, err := previous.QueryRules().Where(schedulerule.Retired(false)).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	rows, err := latestScheduleRevisions(ctx, db, ids)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(rows, func(row *ent.ScheduleRuleRevision) bool { return catalogSource(row) != nil }) {
		return nil
	}
	data, err := loadCatalogStatus(ctx, db, gid, []uuid.UUID{item.ID})
	if err != nil {
		return err
	}
	candidate := *previous
	candidate.Basis, candidate.SevereDuty = string(in.Basis), in.SevereDuty
	for _, row := range rows {
		source := catalogSource(row)
		if source == nil {
			continue
		}
		snapshot, err := sourceSnapshot(source)
		if err != nil {
			return err
		}
		if reason := data.reviewReason(item, &candidate, source, snapshot); reason != "" {
			return fmt.Errorf("%w: %s", catalog.ErrInput, reason)
		}
	}
	return nil
}
