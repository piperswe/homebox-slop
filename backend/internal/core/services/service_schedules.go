package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type ScheduleWriteResult struct {
	ID uuid.UUID `json:"id"`
}

type scheduleResourceWrite[T any] struct {
	ItemID   uuid.UUID
	ParentID uuid.UUID
	ID       uuid.UUID
	Input    T
}

func (s *GarageService) ServiceSchedules(ctx Context, itemID uuid.UUID, now time.Time) (repo.ServiceScheduleSnapshot, error) {
	result, err := s.repos.Garage.ServiceSchedules(ctx, ctx.GID, itemID, now, s.emergencyStop)
	recordGarageProjectionFailure(ctx, err)
	return result, err
}

func (s *GarageService) ServiceUpcoming(ctx Context, cursor uuid.UUID, limit int, now time.Time) (repo.ServiceUpcomingPage, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ServiceUpcomingPage{}, err
	}
	result, err := s.repos.Garage.ServiceUpcoming(ctx, ctx.GID, cursor, size, now, s.emergencyStop)
	recordGarageProjectionFailure(ctx, err)
	return result, err
}

func recordGarageProjectionFailure(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil && !ent.IsNotFound(err) && !errors.Is(err, repo.ErrGarageIdentity) {
		garage.CountCalculationFailure(ctx)
	}
}

func (s *GarageService) SaveSchedulePlan(ctx Context, itemID, id uuid.UUID, in repo.SchedulePlanUpdate, now time.Time) (ScheduleWriteResult, error) {
	in.Name = strings.TrimSpace(in.Name)
	payload := scheduleResourceWrite[repo.SchedulePlanUpdate]{ItemID: itemID, ID: id, Input: in}
	newID, err := s.usageCommand(ctx, now, "schedule_plan_save", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveSchedulePlan(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return ScheduleWriteResult{ID: newID}, err
}

func (s *GarageService) CloneSchedulePlan(ctx Context, itemID, id uuid.UUID, in repo.SchedulePlanClone, now time.Time) (ScheduleWriteResult, error) {
	in.Name = strings.TrimSpace(in.Name)
	payload := scheduleResourceWrite[repo.SchedulePlanClone]{ItemID: itemID, ID: id, Input: in}
	newID, err := s.usageCommand(ctx, now, "schedule_plan_clone", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.CloneSchedulePlan(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return ScheduleWriteResult{ID: newID}, err
}

func (s *GarageService) DeleteSchedulePlan(ctx Context, itemID, id uuid.UUID, in repo.ScheduleDelete, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleDelete]{ItemID: itemID, ID: id, Input: in}
	deleted, err := s.usageCommand(ctx, now, "schedule_plan_delete", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteSchedulePlan(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	return ScheduleWriteResult{ID: deleted}, err
}

func (s *GarageService) SaveScheduleRule(ctx Context, itemID, planID, id uuid.UUID, in repo.ScheduleRuleUpdate, now time.Time) (ScheduleWriteResult, error) {
	if err := in.ValidateLimitVariants(); err != nil {
		return ScheduleWriteResult{}, err
	}
	payload := scheduleResourceWrite[repo.ScheduleRuleUpdate]{ItemID: itemID, ParentID: planID, ID: id, Input: in}
	newID, err := s.usageCommand(ctx, now, "schedule_rule_save", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveScheduleRule(ctx, tx, ctx.GID, itemID, planID, id, in, now)
	})
	return ScheduleWriteResult{ID: newID}, err
}

func (s *GarageService) PreviewScheduleRule(ctx Context, itemID, planID, id uuid.UUID, in repo.ScheduleRuleUpdate, now time.Time) (repo.ServiceScheduleSnapshot, error) {
	if s.emergencyStop {
		return repo.ServiceScheduleSnapshot{}, repo.ErrGarageEmergencyStop
	}
	if err := in.ValidateLimitVariants(); err != nil {
		return repo.ServiceScheduleSnapshot{}, err
	}
	return s.repos.Garage.PreviewScheduleRule(ctx, ctx.GID, itemID, planID, id, in, now)
}

func (s *GarageService) ScheduleRuleRevisions(ctx Context, itemID, planID, id uuid.UUID, before, limit int) (repo.ScheduleRuleRevisions, error) {
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.ScheduleRuleRevisions{}, err
	}
	return s.repos.Garage.ScheduleRuleRevisions(ctx, ctx.GID, itemID, planID, id, before, size)
}

func (s *GarageService) SaveScheduleContext(ctx Context, itemID, id uuid.UUID, in repo.ScheduleContextUpdate, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleContextUpdate]{ItemID: itemID, ID: id, Input: in}
	newID, err := s.usageCommand(ctx, now, "schedule_context_save", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveScheduleContext(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return ScheduleWriteResult{ID: newID}, err
}

func (s *GarageService) DeleteScheduleContext(ctx Context, itemID, id uuid.UUID, in repo.ScheduleDelete, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleDelete]{ItemID: itemID, ID: id, Input: in}
	deleted, err := s.usageCommand(ctx, now, "schedule_context_delete", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteScheduleContext(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	return ScheduleWriteResult{ID: deleted}, err
}

func (s *GarageService) SaveScheduleCondition(ctx Context, itemID, id uuid.UUID, in repo.ScheduleConditionUpdate, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleConditionUpdate]{ItemID: itemID, ID: id, Input: in}
	newID, err := s.usageCommand(ctx, now, "schedule_condition_save", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.SaveScheduleCondition(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return ScheduleWriteResult{ID: newID}, err
}

func (s *GarageService) DeleteScheduleCondition(ctx Context, itemID, id uuid.UUID, in repo.ScheduleDelete, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleDelete]{ItemID: itemID, ID: id, Input: in}
	deleted, err := s.usageCommand(ctx, now, "schedule_condition_delete", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.DeleteScheduleCondition(ctx, tx, ctx.GID, itemID, id, in.ExpectedRevision)
	})
	return ScheduleWriteResult{ID: deleted}, err
}

func (s *GarageService) ApplyScheduleDecision(ctx Context, itemID uuid.UUID, in repo.ScheduleDecisionUpdate, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleDecisionUpdate]{ItemID: itemID, Input: in}
	id, err := s.usageCommand(ctx, now, "schedule_decision_apply", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyScheduleDecision(ctx, tx, ctx.GID, itemID, in, now)
	})
	return ScheduleWriteResult{ID: id}, err
}

func (s *GarageService) LinkScheduleCompletion(ctx Context, itemID uuid.UUID, in repo.ScheduleCompletionUpdate, now time.Time) (ScheduleWriteResult, error) {
	payload := scheduleResourceWrite[repo.ScheduleCompletionUpdate]{ItemID: itemID, Input: in}
	id, err := s.usageCommand(ctx, now, "schedule_completion_link", in.RequestKey, payload, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.LinkScheduleCompletion(ctx, tx, ctx.GID, itemID, in, now)
	})
	return ScheduleWriteResult{ID: id}, err
}
