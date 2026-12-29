package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleGetUserNotifiers godoc
//
//	@Summary	Get Notifiers
//	@Tags		Notifiers
//	@Produce	json
//	@Success	200	{object}	[]repo.NotifierOut
//	@Router		/v1/notifiers [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGetUserNotifiers() errchain.HandlerFunc {
	fn := func(r *http.Request, _ struct{}) ([]repo.NotifierOut, error) {
		user := services.UseUserCtx(r.Context())
		tenant := services.UseTenantCtx(r.Context())
		return ctrl.repo.Notifiers.GetByUser(r.Context(), user.ID, tenant)
	}

	return adapters.Query(fn, http.StatusOK)
}

// HandleCreateNotifier godoc
//
//	@Summary	Create Notifier
//	@Tags		Notifiers
//	@Produce	json
//	@Param		payload	body		repo.NotifierCreate	true	"Notifier Data"
//	@Success	200		{object}	repo.NotifierOut
//	@Router		/v1/notifiers [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateNotifier() errchain.HandlerFunc {
	fn := func(r *http.Request, in repo.NotifierCreate) (repo.NotifierOut, error) {
		auth := services.NewContext(r.Context())

		// Validate notifier URL against block/allow lists
		if err := ctrl.validateNotifierURL(r.Context(), in.URL); err != nil {
			return repo.NotifierOut{}, validate.NewRequestError(err, http.StatusBadRequest)
		}

		return ctrl.repo.Notifiers.Create(auth, auth.GID, auth.UID, in)
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleDeleteNotifier godocs
//
//	@Summary	Delete a Notifier
//	@Tags		Notifiers
//	@Param		id	path	string	true	"Notifier ID"
//	@Success	204
//	@Router		/v1/notifiers/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteNotifier() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, ctrl.repo.Notifiers.Delete(auth, auth.UID, ID)
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleUpdateNotifier godocs
//
//	@Summary	Update Notifier
//	@Tags		Notifiers
//	@Param		id		path		string				true	"Notifier ID"
//	@Param		payload	body		repo.NotifierUpdate	true	"Notifier Data"
//	@Success	200		{object}	repo.NotifierOut
//	@Router		/v1/notifiers/{id} [PUT]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateNotifier() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, in repo.NotifierUpdate) (repo.NotifierOut, error) {
		auth := services.NewContext(r.Context())

		// Validate notifier URL against block/allow lists if URL is being updated
		if in.URL != nil {
			if err := ctrl.validateNotifierURL(r.Context(), *in.URL); err != nil {
				return repo.NotifierOut{}, validate.NewRequestError(err, http.StatusBadRequest)
			}
		}

		return ctrl.repo.Notifiers.Update(auth, auth.UID, ID, in)
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandlerNotifierTest godoc
//
//	@Summary	Test Notifier
//	@Tags		Notifiers
//	@Produce	json
//	@Param		url	query	string	true	"URL"
//	@Success	204
//	@Router		/v1/notifiers/test [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandlerNotifierTest() errchain.HandlerFunc {
	type body struct {
		URL string `json:"url" validate:"required"`
	}

	fn := func(r *http.Request, q body) (any, error) {
		// Validate notifier URL against block/allow lists
		if err := ctrl.validateNotifierURL(r.Context(), q.URL); err != nil {
			return nil, validate.NewRequestError(err, http.StatusBadRequest)
		}

		// Deliver through the guarded client so redirect hops and the resolved
		// address are re-checked against the same policy.
		if err := validate.SendNotifierMessageContext(r.Context(), q.URL, "Test message from HomeBox", &ctrl.config.Notifier); err != nil {
			// The delivery error can quote the URL, which carries the notifier's
			// credentials; do not log the raw error or URL.
			log.Warn().Msg("notifier test failed")
			return nil, validate.NewRequestError(errTestNotifierFailed, http.StatusBadRequest)
		}

		return nil, nil
	}

	return adapters.Action(fn, http.StatusOK)
}

var errTestNotifierFailed = errors.New("failed to send test notification")

func (ctrl *V1Controller) validateNotifierURL(ctx context.Context, url string) error {
	return validate.ValidateNotifierURLContext(ctx, url, &ctrl.config.Notifier)
}
