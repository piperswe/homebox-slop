package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/inbox"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// InboxCount is the badge total for the requesting member.
type InboxCount struct {
	Count int `json:"count"`
}

// InboxDismiss identifies a visible entry by its source and UUID.
type InboxDismiss struct {
	ID string `json:"id" validate:"required,max=96"`
}

func inboxError(err error) error {
	if errors.Is(err, services.ErrInboxStale) {
		return validate.NewRequestError(enrichProblem{"inbox_stale", "That entry is no longer available"}, http.StatusConflict)
	}
	if errors.Is(err, services.ErrEnrichForbidden) {
		return validate.NewRequestError(err, http.StatusForbidden)
	}
	return err
}

// HandleInboxList godoc
//
//	@Summary	List the member's Inbox, newest first
//	@Tags		Inbox
//	@Produce	json
//	@Param		duplicatesOnly	query		bool	false	"Only include possible duplicate notices"
//	@Param		identifiers		query		bool	false	"Include vehicle identifiers when permitted"
//	@Success	200				{array}		inbox.Entry
//	@Failure	403				{object}	validate.ErrorResponse
//	@Router		/v1/inbox [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxList() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) ([]inbox.Entry, error) {
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return nil, err
		}
		list := ctrl.svc.Inbox.List
		if r.URL.Query().Get("duplicatesOnly") == "true" {
			list = ctrl.svc.Inbox.Duplicates
		}
		entries, err := list(r.Context(), c, time.Now())
		return entries, inboxError(err)
	}, http.StatusOK))
}

// HandleInboxCount godoc
//
//	@Summary	Count visible Inbox entries
//	@Tags		Inbox
//	@Produce	json
//	@Success	200	{object}	InboxCount
//	@Failure	403	{object}	validate.ErrorResponse
//	@Router		/v1/inbox/count [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxCount() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (InboxCount, error) {
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return InboxCount{}, err
		}
		n, err := ctrl.svc.Inbox.Count(r.Context(), c, time.Now())
		return InboxCount{Count: n}, inboxError(err)
	}, http.StatusOK))
}

// HandleInboxDismiss godoc
//
//	@Summary	Dismiss an Inbox entry for the collection
//	@Tags		Inbox
//	@Accept		json
//	@Param		body	body	InboxDismiss	true	"Source-qualified entry ID"
//	@Success	204
//	@Failure	400	{object}	validate.ErrorResponse
//	@Failure	403	{object}	validate.ErrorResponse
//	@Failure	409	{object}	validate.ErrorResponse
//	@Failure	422	{object}	validate.ErrorResponse
//	@Router		/v1/inbox/dismiss [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxDismiss() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (any, error) {
		body, err := adapters.DecodeBody[InboxDismiss](r)
		if err != nil {
			return nil, err
		}
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return nil, err
		}
		return nil, inboxError(ctrl.svc.Inbox.Dismiss(r.Context(), c, body.ID, time.Now()))
	}, http.StatusNoContent))
}

// InboxAct requests a source-specific action on a visible entry.
type InboxAct struct {
	ID     string `json:"id"     validate:"required,max=96"`
	Action string `json:"action" validate:"required,max=96"`
}

// InboxSnooze hides an entry for the collection for a whole number of days.
type InboxSnooze struct {
	ID   string `json:"id"   validate:"required,max=96"`
	Days int    `json:"days" validate:"min=1,max=30"`
}

// HandleInboxAct godoc
//
//	@Summary	Complete maintenance or discard a draft
//	@Tags		Inbox
//	@Accept		json
//	@Param		body	body	InboxAct	true	"Source-qualified entry ID"
//	@Success	204
//	@Failure	400	{object}	validate.ErrorResponse
//	@Failure	403	{object}	validate.ErrorResponse
//	@Failure	409	{object}	validate.ErrorResponse
//	@Failure	422	{object}	validate.ErrorResponse
//	@Router		/v1/inbox/act [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxAct() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (any, error) {
		body, err := adapters.DecodeBody[InboxAct](r)
		if err != nil {
			return nil, err
		}
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		return nil, inboxError(ctrl.svc.Inbox.Act(r.Context(), c, body.ID, body.Action, now))
	}, http.StatusNoContent))
}

// HandleInboxSnooze godoc
//
//	@Summary	Snooze a collection entry for 1 to 30 days
//	@Tags		Inbox
//	@Accept		json
//	@Param		body	body	InboxSnooze	true	"Source-qualified entry ID"
//	@Success	204
//	@Failure	400	{object}	validate.ErrorResponse
//	@Failure	403	{object}	validate.ErrorResponse
//	@Failure	409	{object}	validate.ErrorResponse
//	@Failure	422	{object}	validate.ErrorResponse
//	@Router		/v1/inbox/snooze [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxSnooze() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (any, error) {
		body, err := adapters.DecodeBody[InboxSnooze](r)
		if err != nil {
			return nil, err
		}
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		return nil, inboxError(ctrl.svc.Inbox.Snooze(r.Context(), c, body.ID, now.Add(time.Duration(body.Days)*24*time.Hour), now))
	}, http.StatusNoContent))
}
