package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func detailEditError(err error) error {
	switch {
	case errors.Is(err, repo.ErrOptimisticConflict), errors.Is(err, repo.ErrCableIdentity):
		return validate.NewRequestError(repo.ErrOptimisticConflict, http.StatusConflict)
	case validate.IsFieldError(err):
		return err
	case ent.IsValidationError(err):
		return validate.NewRequestError(repo.ErrInvalidDetailEdit, http.StatusUnprocessableEntity)
	case errors.Is(err, repo.ErrInvalidDetailEdit):
		return validate.NewRequestError(err, http.StatusBadRequest)
	}
	return cableError(vehicleError(err))
}

func (ctrl *V1Controller) adaptiveEdit(next errchain.HandlerFunc) errchain.HandlerFunc {
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		if !ctrl.config.AdaptiveDetailsEnabled() {
			return validate.NewRequestError(errors.New("adaptive editing disabled"), http.StatusNotFound)
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		return next(w, r)
	})
}

// HandleDetailDraft godoc
//
//	@Summary	Get a consistent, redacted editor snapshot and field version
//	@Tags		Entities
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.DetailDraft
//	@Router		/v1/entities/{id}/detail-edit [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDetailDraft() errchain.HandlerFunc {
	return ctrl.adaptiveEdit(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.DetailDraft, error) {
		out, err := ctrl.svc.Garage.DetailDraft(services.NewContext(r.Context()), id, []byte(ctrl.config.Auth.APIKeyPepper))
		return out, detailEditError(err)
	}, http.StatusOK))
}

// HandleDetailEdit godoc
//
//	@Summary	Atomically commit inventory and profile changes with retry protection
//	@Tags		Entities
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string			true	"Item ID"
//	@Param		edit	body		repo.DetailEdit	true	"Draft token, request key and changed sections"
//	@Success	200		{object}	repo.DetailResult
//	@Failure	409		{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/detail-edit [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDetailEdit() errchain.HandlerFunc {
	return ctrl.adaptiveEdit(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.DetailEdit) (repo.DetailResult, error) {
		out, err := ctrl.svc.Garage.SaveDetail(services.NewContext(r.Context()), id, in, []byte(ctrl.config.Auth.APIKeyPepper), time.Now())
		return out, detailEditError(err)
	}, http.StatusOK))
}
