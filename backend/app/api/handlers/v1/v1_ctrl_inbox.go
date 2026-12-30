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
//	@Param		identifiers	query		bool	false	"Include vehicle identifiers when permitted"
//	@Success	200			{array}		inbox.Entry
//	@Failure	403			{object}	validate.ErrorResponse
//	@Router		/v1/inbox [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleInboxList() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) ([]inbox.Entry, error) {
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			return nil, err
		}
		entries, err := ctrl.svc.Inbox.List(r.Context(), c, time.Now())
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
//	@Summary	Dismiss an Inbox entry for this member
//	@Tags		Inbox
//	@Accept		json
//	@Param		body	body	InboxDismiss	true	"Source-qualified entry ID"
//	@Success	204
//	@Failure	400	{object}	validate.ErrorResponse
//	@Failure	403	{object}	validate.ErrorResponse
//	@Failure	404	{object}	validate.ErrorResponse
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
		return nil, inboxError(ctrl.svc.Inbox.Dismiss(r.Context(), c, body.ID))
	}, http.StatusNoContent))
}
