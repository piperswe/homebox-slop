package v1

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleServiceSchedules godoc
//
//	@Summary		Get an item's plans, events, component status and upcoming service
//	@Description	An item over the schedule budget returns projectionLimited with bounded plan, event, and condition report metadata for recovery.
//	@Tags			Garage
//	@Produce		json
//	@Param			id	path		string	true	"Item ID"
//	@Success		200	{object}	repo.ServiceScheduleSnapshot
//	@Router			/v1/entities/{id}/schedules [get]
//	@Security		Bearer
func (ctrl *V1Controller) HandleServiceSchedules() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules", false, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, _ struct{}, now time.Time) (repo.ServiceScheduleSnapshot, error) {
		return ctrl.svc.Garage.ServiceSchedules(auth, itemID, now)
	})
}

// HandleUpcomingService godoc
//
//	@Summary	List upcoming service across the active collection
//	@Tags		Garage
//	@Produce	json
//	@Param		cursor	query		string	false	"Item cursor"
//	@Param		limit	query		integer	false	"Requested page size, 1 to 100. The server scans up to 5 items per page. Follow nextCursor to continue."
//	@Success	200		{object}	repo.ServiceUpcomingPage
//	@Router		/v1/garage/upcoming-maintenance [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpcomingService() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ServiceUpcomingPage, error) {
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ServiceUpcomingPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.ServiceUpcoming(services.NewContext(r.Context()), cursor, limit, time.Now())
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleCreateSchedulePlan godoc
//
//	@Summary	Create service plan
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.SchedulePlanUpdate	true	"Command input"
//	@Success	201		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateSchedulePlan() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules", true, http.StatusCreated, ctrl.svc.Garage.SaveSchedulePlan)
}

// HandleUpdateSchedulePlan godoc
//
//	@Summary	Edit service plan
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.SchedulePlanUpdate	true	"Command input"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateSchedulePlan() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveSchedulePlan)
}

// HandleCloneSchedulePlan godoc
//
//	@Summary	Clone service plan and its current rule revisions
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.SchedulePlanClone	true	"Command input"
//	@Success	201			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/{recordId}/clone [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCloneSchedulePlan() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/{recordId}/clone", true, http.StatusCreated, ctrl.svc.Garage.CloneSchedulePlan)
}

// HandleDeleteSchedulePlan godoc
//
//	@Summary	Permanently delete a service plan
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		recordId	path		string				true	"Record ID"
//	@Param		command		query		repo.ScheduleDelete	true	"Revision and request key"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteSchedulePlan() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/{recordId}", false, http.StatusOK, ctrl.svc.Garage.DeleteSchedulePlan)
}

// HandleCreateScheduleRule godoc
//
//	@Summary	Create a service rule
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		planId	path		string					true	"Plan ID"
//	@Param		payload	body		repo.ScheduleRuleUpdate	true	"Command input"
//	@Success	201		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/{planId}/rules [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateScheduleRule() errchain.HandlerFunc {
	return scheduleRuleEndpoint(false, http.StatusCreated, ctrl.svc.Garage.SaveScheduleRule)
}

// HandleUpdateScheduleRule godoc
//
//	@Summary	Create a revision of a service rule
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		planId	path		string					true	"Plan ID"
//	@Param		ruleId	path		string					true	"Rule ID"
//	@Param		payload	body		repo.ScheduleRuleUpdate	true	"Command input"
//	@Success	200		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/{planId}/rules/{ruleId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateScheduleRule() errchain.HandlerFunc {
	return scheduleRuleEndpoint(true, http.StatusOK, ctrl.svc.Garage.SaveScheduleRule)
}

// HandlePreviewScheduleRule godoc
//
//	@Summary	Preview a service rule before saving
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		planId	path		string					true	"Plan ID"
//	@Param		payload	body		repo.ScheduleRuleUpdate	true	"Command input"
//	@Success	200		{object}	repo.ServiceScheduleSnapshot
//	@Router		/v1/entities/{id}/schedules/{planId}/rules/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewScheduleRule() errchain.HandlerFunc {
	return scheduleRuleEndpoint(false, http.StatusOK, ctrl.svc.Garage.PreviewScheduleRule)
}

// HandlePreviewScheduleRuleEdit godoc
//
//	@Summary	Preview an edited service rule
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		planId	path		string					true	"Plan ID"
//	@Param		ruleId	path		string					true	"Rule ID"
//	@Param		payload	body		repo.ScheduleRuleUpdate	true	"Command input"
//	@Success	200		{object}	repo.ServiceScheduleSnapshot
//	@Router		/v1/entities/{id}/schedules/{planId}/rules/{ruleId}/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewScheduleRuleEdit() errchain.HandlerFunc {
	return scheduleRuleEndpoint(true, http.StatusOK, ctrl.svc.Garage.PreviewScheduleRule)
}

// HandleCreateScheduleContext godoc
//
//	@Summary	Create a track occurrence, ride or storage period
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.ScheduleContextUpdate	true	"Command input"
//	@Success	201		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/events [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateScheduleContext() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/events", true, http.StatusCreated, ctrl.svc.Garage.SaveScheduleContext)
}

// HandleUpdateScheduleContext godoc
//
//	@Summary	Edit a scheduled event, ride or storage period
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.ScheduleContextUpdate	true	"Command input"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/events/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateScheduleContext() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/events/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveScheduleContext)
}

// HandleDeleteScheduleContext godoc
//
//	@Summary	Permanently delete a scheduled event or storage period
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		recordId	path		string				true	"Record ID"
//	@Param		command		query		repo.ScheduleDelete	true	"Revision and request key"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/events/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteScheduleContext() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/events/{recordId}", false, http.StatusOK, ctrl.svc.Garage.DeleteScheduleContext)
}

// HandleCreateScheduleCondition godoc
//
//	@Summary	Record a component measurement or condition
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string							true	"Item ID"
//	@Param		payload	body		repo.ScheduleConditionUpdate	true	"Command input"
//	@Success	201		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/conditions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateScheduleCondition() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/conditions", true, http.StatusCreated, ctrl.svc.Garage.SaveScheduleCondition)
}

// HandleUpdateScheduleCondition godoc
//
//	@Summary	Correct a component measurement or condition
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Record ID"
//	@Param		payload		body		repo.ScheduleConditionUpdate	true	"Command input"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/conditions/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateScheduleCondition() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/conditions/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveScheduleCondition)
}

// HandleDeleteScheduleCondition godoc
//
//	@Summary	Permanently delete a component observation
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		recordId	path		string				true	"Record ID"
//	@Param		command		query		repo.ScheduleDelete	true	"Revision and request key"
//	@Success	200			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/conditions/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteScheduleCondition() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/conditions/{recordId}", false, http.StatusOK, ctrl.svc.Garage.DeleteScheduleCondition)
}

// HandleApplyScheduleDecision godoc
//
//	@Summary	Snooze, skip or clear a service occurrence decision
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.ScheduleDecisionUpdate	true	"Command input"
//	@Success	200		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/decisions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleApplyScheduleDecision() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/decisions", true, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, in repo.ScheduleDecisionUpdate, now time.Time) (services.ScheduleWriteResult, error) {
		return ctrl.svc.Garage.ApplyScheduleDecision(auth, itemID, in, now)
	})
}

// HandleLinkScheduleCompletion godoc
//
//	@Summary	Link qualifying service to a scoped checklist occurrence
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string							true	"Item ID"
//	@Param		payload	body		repo.ScheduleCompletionUpdate	true	"Command input"
//	@Success	200		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/schedules/completions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLinkScheduleCompletion() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/schedules/completions", true, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, in repo.ScheduleCompletionUpdate, now time.Time) (services.ScheduleWriteResult, error) {
		return ctrl.svc.Garage.LinkScheduleCompletion(auth, itemID, in, now)
	})
}

func scheduleRuleEndpoint[T, R any](existing bool, status int, call func(services.Context, uuid.UUID, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Action(func(r *http.Request, input T) (R, error) {
		var zero R
		ids, err := readScheduleRulePath(r, existing)
		if err != nil {
			return zero, serviceError(err)
		}
		out, err := call(services.NewContext(r.Context()), ids.item, ids.plan, ids.rule, input, time.Now())
		return out, serviceError(err)
	}, status))
}

type scheduleRulePath struct{ item, plan, rule uuid.UUID }

func readScheduleRulePath(r *http.Request, existing bool) (scheduleRulePath, error) {
	var ids scheduleRulePath
	var err error
	if ids.item, err = usagePathID(r, "id"); err != nil {
		return ids, err
	}
	if ids.plan, err = usagePathID(r, "planId"); err != nil {
		return ids, err
	}
	if existing {
		ids.rule, err = usagePathID(r, "ruleId")
	}
	return ids, err
}

// HandleScheduleRuleRevisions godoc
//
//	@Summary	List immutable service rule revisions
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		planId	path		string	true	"Plan ID"
//	@Param		ruleId	path		string	true	"Rule ID"
//	@Param		before	query		integer	false	"Show earlier revisions"
//	@Param		limit	query		integer	false	"Page size, 1 to 100"
//	@Success	200		{object}	repo.ScheduleRuleRevisions
//	@Router		/v1/entities/{id}/schedules/{planId}/rules/{ruleId}/revisions [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleScheduleRuleRevisions() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ScheduleRuleRevisions, error) {
		ids, err := readScheduleRulePath(r, true)
		if err != nil {
			return repo.ScheduleRuleRevisions{}, serviceError(err)
		}
		_, limit, err := usagePagination(r)
		if err != nil {
			return repo.ScheduleRuleRevisions{}, serviceError(err)
		}
		before := 0
		if raw := r.URL.Query().Get("before"); raw != "" {
			before, err = strconv.Atoi(raw)
			if err != nil || before < 1 {
				return repo.ScheduleRuleRevisions{}, serviceError(garage.ErrServiceInterval)
			}
		}
		out, err := ctrl.svc.Garage.ScheduleRuleRevisions(services.NewContext(r.Context()), ids.item, ids.plan, ids.rule, before, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}
