package v1

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func privateGarageResponse(next errchain.HandlerFunc) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "private, no-store")
		return next(w, r)
	}
}

func vehicleError(err error) error {
	if conflict := inventoryConflict(err); conflict != nil {
		return conflict
	}
	switch {
	case errors.Is(err, services.ErrVehicleIdentifiers):
		return validate.NewRequestError(err, http.StatusForbidden)
	case errors.Is(err, repo.ErrGarageDisabled), errors.Is(err, repo.ErrGarageEmergencyStop),
		errors.Is(err, repo.ErrGarageRequestConflict), errors.Is(err, repo.ErrVehicleRevision),
		errors.Is(err, repo.ErrVehicleIneligible), errors.Is(err, repo.ErrVehicleReview), errors.Is(err, repo.ErrVehicleKind), errors.Is(err, garage.ErrStockConflict):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, services.ErrVehicleInput), errors.Is(err, garage.ErrInstallationInput):
		return validate.NewRequestError(err, http.StatusBadRequest)
	default:
		return err
	}
}

// HandleVehicles godoc
//
//	@Summary	List Garage vehicles or eligible setup candidates
//	@Tags		Garage
//	@Produce	json
//	@Param		lifecycle	query		string	false	"active, former or archived"
//	@Param		kind		query		string	false	"Vehicle kind key"
//	@Param		q			query		string	false	"Search name, make or model"
//	@Param		cursor		query		string	false	"Next cursor returned by the preceding page"
//	@Param		limit		query		int		false	"Page size, 1 to 100"
//	@Param		candidates	query		bool	false	"List eligible items without a vehicle profile"
//	@Param		suggested	query		bool	false	"Restrict candidates to inherited vehicle tags"
//	@Param		includeItem	query		bool	false	"Include the inventory item summary for each result"
//	@Success	200			{object}	repo.VehiclePage
//	@Router		/v1/garage [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleVehicles() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.VehiclePage, error) {
		q := r.URL.Query()
		filter := repo.VehicleQuery{
			Lifecycle: garage.Lifecycle(q.Get("lifecycle")), Kind: q.Get("kind"), Search: q.Get("q"),
			IncludeItem: q.Get("includeItem") == "true",
		}
		var err error
		if raw := q.Get("cursor"); raw != "" {
			filter.Cursor, err = uuid.Parse(raw)
			if err != nil {
				return repo.VehiclePage{}, vehicleError(errors.Join(services.ErrVehicleInput, errors.New("invalid cursor")))
			}
		}
		if raw := q.Get("limit"); raw != "" {
			filter.Limit, err = strconv.Atoi(raw)
			if err != nil || filter.Limit < 1 {
				return repo.VehiclePage{}, vehicleError(errors.Join(services.ErrVehicleInput, errors.New("invalid page size")))
			}
		}
		out, err := ctrl.svc.Garage.Vehicles(services.NewContext(r.Context()), filter, q.Get("candidates") == "true", q.Get("suggested") == "true")
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleVehicleDefinitions godoc
//
//	@Summary	List supported vehicle kinds and capabilities
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{object}	garage.VehicleDefinitions
//	@Router		/v1/garage/definitions [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleVehicleDefinitions() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(_ *http.Request) (garage.VehicleDefinitions, error) {
		return ctrl.svc.Garage.VehicleDefinitions(), nil
	}, http.StatusOK))
}

// HandleVehicleGet godoc
//
//	@Summary	Get Garage details or setup eligibility for an item
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		identifiers	query		bool	false	"Include VIN, frame number and item serial"
//	@Success	200			{object}	repo.VehicleDetail
//	@Router		/v1/entities/{id}/vehicle [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleVehicleGet() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.VehicleDetail, error) {
		out, err := ctrl.svc.Garage.Vehicle(services.NewContext(r.Context()), id, r.URL.Query().Get("identifiers") == "true", false)
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleVehiclePreview godoc
//
//	@Summary	Review identifier conflicts before saving a vehicle profile
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		payload	body		repo.VehicleUpdate	true	"Proposed profile"
//	@Success	200		{object}	repo.VehicleReview
//	@Router		/v1/entities/{id}/vehicle/preview [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleVehiclePreview() errchain.HandlerFunc {
	return privateGarageResponse(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, update repo.VehicleUpdate) (repo.VehicleReview, error) {
		out, err := ctrl.svc.Garage.PreviewVehicle(services.NewContext(r.Context()), id, update)
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleVehiclePut godoc
//
//	@Summary	Enable or edit a vehicle profile with revision and retry checks
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		payload	body		repo.VehicleUpdate	true	"Vehicle profile"
//	@Success	200		{object}	repo.VehicleDetail
//	@Router		/v1/entities/{id}/vehicle [PUT]
//	@Security	Bearer
func (ctrl *V1Controller) HandleVehiclePut() errchain.HandlerFunc {
	return privateGarageResponse(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, update repo.VehicleUpdate) (repo.VehicleDetail, error) {
		out, err := ctrl.svc.Garage.SaveVehicle(services.NewContext(r.Context()), id, update, time.Now().UTC())
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleItemDetail godoc
//
//	@Summary	Read inventory and authorized profile facts without revealing vehicle identifiers
//	@Tags		Entities
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.ItemDetailContext
//	@Router		/v1/entities/{id}/detail-context [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleItemDetail() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.ItemDetailContext, error) {
		out, err := ctrl.svc.Garage.ItemDetail(services.NewContext(r.Context()), id)
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleDetailActivity godoc
//
//	@Summary	Read a vehicle's activity in descending order
//	@Tags		Entities
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		cursor	query		string	false	"Next cursor from the preceding page"
//	@Success	200		{object}	repo.DetailActivity
//	@Router		/v1/entities/{id}/detail-context/activity [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDetailActivity() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.DetailActivity, error) {
		auth := services.NewContext(r.Context())
		if err := services.RequireGaragePrivateAccess(auth); err != nil {
			return repo.DetailActivity{}, err
		}
		out, err := ctrl.repo.Garage.DetailActivity(auth, auth.GID, id, r.URL.Query().Get("cursor"), 30)
		if errors.Is(err, repo.ErrActivityCursor) {
			return out, validate.NewRequestError(err, http.StatusBadRequest)
		}
		return out, vehicleError(err)
	}, http.StatusOK))
}

// HandleDetailReferences godoc
//
//	@Summary	List accessible uses of an inventory original
//	@Tags		Entities
//	@Produce	json
//	@Param		id				path		string	true	"Original owner item ID"
//	@Param		attachmentId	query		string	true	"Original attachment ID"
//	@Param		cursor			query		string	false	"Next cursor from the preceding page"
//	@Success	200				{object}	repo.DetailReferences
//	@Router		/v1/entities/{id}/detail-context/references [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDetailReferences() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.DetailReferences, error) {
		auth := services.NewContext(r.Context())
		if err := services.RequireGaragePrivateAccess(auth); err != nil {
			return repo.DetailReferences{}, err
		}
		file, err := uuid.Parse(r.URL.Query().Get("attachmentId"))
		if err != nil {
			return repo.DetailReferences{}, validate.NewRequestError(err, http.StatusBadRequest)
		}
		g, err := ctrl.repo.Groups.GroupByID(auth, auth.GID)
		if err != nil {
			return repo.DetailReferences{}, err
		}
		out, err := ctrl.repo.Entities.DetailReferences(auth, g, id, file, r.URL.Query().Get("cursor"), 25)
		if errors.Is(err, repo.ErrReferenceCursor) {
			return out, validate.NewRequestError(err, http.StatusBadRequest)
		}
		return out, vehicleError(err)
	}, http.StatusOK))
}
