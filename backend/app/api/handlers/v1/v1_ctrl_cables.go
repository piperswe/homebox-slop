package v1

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func cableError(err error) error {
	switch {
	case errors.Is(err, repo.ErrCableAccess), errors.Is(err, repo.ErrCableDisabled):
		return validate.NewRequestError(err, http.StatusForbidden)
	case errors.Is(err, repo.ErrCableHistory), errors.Is(err, repo.ErrCableConflict):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, cables.ErrInvalid):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	case ent.IsNotFound(err):
		return validate.NewRequestError(errors.New("cable or item not found"), http.StatusNotFound)
	}
	if conflict := inventoryConflict(err); conflict != nil {
		return conflict
	}
	return err
}

// HandleCableCatalog godoc
//
//	@Summary	Get the collection's offline cable definitions
//	@Tags		Cables
//	@Produce	json
//	@Success	200	{object}	cables.Catalog
//	@Router		/v1/cable-definitions [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableCatalog() errchain.HandlerFunc {
	return adapters.Command(func(r *http.Request) (cables.Catalog, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableCatalog(ctx, ctx.GID)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableGet godoc
//
//	@Summary	Get an item's cable profile
//	@Tags		Cables
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.CableDetail
//	@Router		/v1/entities/{id}/cable-profile [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableGet() errchain.HandlerFunc {
	return adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.CableDetail, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableProfile(ctx, ctx.GID, id)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableSave godoc
//
//	@Summary	Create or revise an item's cable profile
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string			true	"Item ID"
//	@Param		payload	body		repo.CableSave	true	"Profile, unique request key and expected revision (zero for create)"
//	@Success	200		{object}	repo.CableDetail
//	@Router		/v1/entities/{id}/cable-profile [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableSave() errchain.HandlerFunc {
	fn := adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.CableSave) (repo.CableDetail, error) {
		out, err := ctrl.svc.Entities.SaveCable(services.NewContext(r.Context()), id, in)
		return out, cableError(err)
	}, http.StatusOK)
	return func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 512*1024)
		return fn(w, r)
	}
}
