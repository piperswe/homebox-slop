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
//	@Param		overview query bool false "Include current cable facts"
//	@Tags		Cables
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.CableDetail
//	@Router		/v1/entities/{id}/cable-profile [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableGet() errchain.HandlerFunc {
	return adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.CableDetail, error) {
		ctx := services.NewContext(r.Context())
		get := ctrl.repo.Entities.CableProfile
		if r.URL.Query().Get("overview") == "true" {
			get = ctrl.repo.Entities.CableProfileOverview
		}
		out, err := get(ctx, ctx.GID, id)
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

// HandleCableDefinitionSave godoc
//
//	@Summary	Define a collection-local cable connector, mating rule or property
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		repo.CableDefinitionInput	true	"Collection definition"
//	@Success	200		{object}	cables.Catalog
//	@Router		/v1/cable-definitions [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableDefinitionSave() errchain.HandlerFunc {
	return adapters.Action(func(r *http.Request, in repo.CableDefinitionInput) (cables.Catalog, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.SaveCableDefinition(ctx, ctx.GID, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableStock godoc
//
//	@Summary	Read wire spool measurements and corrections
//	@Tags		Cables
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.CableStock
//	@Router		/v1/entities/{id}/wire-stock [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableStock() errchain.HandlerFunc {
	return adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.CableStock, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableStock(ctx, ctx.GID, id)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableMeasure godoc
//
//	@Summary	Append a spool measurement or correct the latest balance
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.CableMeasurement	true	"Measured balance and source"
//	@Success	200		{object}	repo.CableStock
//	@Router		/v1/entities/{id}/wire-stock [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableMeasure() errchain.HandlerFunc {
	return adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.CableMeasurement) (repo.CableStock, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.MeasureCable(ctx, ctx.GID, id, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableHistory godoc
//
//	@Summary	Read cable evidence and test history
//	@Tags		Cables
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.CableHistory
//	@Router		/v1/entities/{id}/cable-tests [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableHistory() errchain.HandlerFunc {
	return adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.CableHistory, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableHistory(ctx, ctx.GID, id)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableTest godoc
//
//	@Summary	Preview or append a cable test or correction
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		payload	body		repo.CableTestInput	true	"Test context and observations"
//	@Success	200		{object}	repo.CableHistory
//	@Router		/v1/entities/{id}/cable-tests [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableTest() errchain.HandlerFunc {
	return adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.CableTestInput) (repo.CableHistory, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.RecordCableTest(ctx, ctx.GID, id, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableSearch godoc
//
//	@Summary	Search cable profiles within this collection
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		repo.CableQuery	true	"Cable requirements"
//	@Success	200		{object}	repo.CablePage
//	@Router		/v1/cables/search [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableSearch() errchain.HandlerFunc {
	return adapters.Action(func(r *http.Request, in repo.CableQuery) (repo.CablePage, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.SearchCables(ctx, ctx.GID, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableFinder godoc
//
//	@Summary	Find available directional cable paths between two sockets
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		cables.Finder	true	"Cable requirements"
//	@Success	200		{object}	cables.Suggestions
//	@Router		/v1/cables/find [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableFinder() errchain.HandlerFunc {
	return adapters.Action(func(r *http.Request, in cables.Finder) (cables.Suggestions, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.FindCables(ctx, ctx.GID, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableCounts godoc
//
//	@Summary	Cable Library dashboard counts
//	@Tags		Cables
//	@Produce	json
//	@Success	200	{object}	repo.CableCounts
//	@Router		/v1/cables/counts [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableCounts() errchain.HandlerFunc {
	return adapters.Command(func(r *http.Request) (repo.CableCounts, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableCounts(ctx, ctx.GID)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableCut godoc
//
//	@Summary	Preview a spool cut or confirm the returned allocation
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string			true	"Spool ID"
//	@Param		payload	body		repo.CableCut	true	"Cut and optional confirmation"
//	@Success	200		{object}	cables.CutPlan
//	@Router		/v1/entities/{id}/wire-cuts [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableCut() errchain.HandlerFunc {
	return adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.CableCut) (cables.CutPlan, error) {
		out, err := ctrl.svc.Entities.CutCable(services.NewContext(r.Context()), id, in)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableBatch godoc
//
//	@Summary	Preview or confirm batch creation or lot conversion
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string			true	"Template or lot ID"
//	@Param		payload	body		repo.CableBatch	true	"Units and optional confirmation"
//	@Success	200		{object}	repo.CableBatchPlan
//	@Router		/v1/entities/{id}/cable-batches [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableBatch() errchain.HandlerFunc {
	fn := adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.CableBatch) (repo.CableBatchPlan, error) {
		out, err := ctrl.svc.Entities.BatchCables(services.NewContext(r.Context()), id, in)
		return out, cableError(err)
	}, http.StatusOK)
	return func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 512*1024)
		return fn(w, r)
	}
}

// HandleCableConnections godoc
//
//	@Summary	Read device ports and connection history
//	@Tags		Cables
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.CableConnections
//	@Router		/v1/entities/{id}/cable-connections [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableConnections() errchain.HandlerFunc {
	return adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.CableConnections, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.CableConnections(ctx, ctx.GID, id)
		return out, cableError(err)
	}, http.StatusOK)
}

// HandleCableConnectionChange godoc
//
//	@Summary	Manage a device port or record a connection change
//	@Tags		Cables
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.ConnectionCommand	true	"Port or connection command"
//	@Success	200		{object}	repo.CableConnections
//	@Router		/v1/entities/{id}/cable-connections [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCableConnectionChange() errchain.HandlerFunc {
	return adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.ConnectionCommand) (repo.CableConnections, error) {
		ctx := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.ChangeConnection(ctx, ctx.GID, id, in)
		return out, cableError(err)
	}, http.StatusOK)
}
