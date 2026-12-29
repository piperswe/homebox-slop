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

// HandleTireSets godoc
//
//	@Summary	Read a wheel layout, current positions and tire sets
//	@Tags		Garage
//	@Param		id				path		string	true	"Vehicle or wheel set item UUID"
//	@Param		cursor			query		string	false	"Next tire set cursor"
//	@Param		limit			query		int		false	"Page size"
//	@Param		positionDate	query		string	false	"Calendar date for historical positions"
//	@Param		positionOrder	query		int		false	"Event order on the position date"
//	@Success	200				{object}	repo.TireSetsPage
//	@Router		/v1/entities/{id}/tire-sets [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleTireSets() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.TireSetsPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.TireSetsPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.TireSetsPage{}, serviceError(err)
		}
		var at *garage.UsagePoint
		query := r.URL.Query()
		if query.Has("positionDate") || query.Has("positionOrder") {
			order, err := strconv.Atoi(query.Get("positionOrder"))
			if err != nil {
				return repo.TireSetsPage{}, serviceError(garage.ErrUsageInput)
			}
			at = &garage.UsagePoint{Date: query.Get("positionDate"), Order: order}
		}
		out, err := ctrl.svc.Garage.TireSetsAt(services.NewContext(r.Context()), id, cursor, limit, time.Now(), at)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleWheelItem godoc
//
//	@Summary	Read wheel inventory specifications
//	@Tags		Garage
//	@Param		id	path		string	true	"Inventory item UUID"
//	@Success	200	{object}	repo.WheelItemView
//	@Router		/v1/entities/{id}/wheel-item [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleWheelItem() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (*repo.WheelItemView, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return nil, serviceError(err)
		}
		out, err := ctrl.svc.Garage.WheelItem(services.NewContext(r.Context()), id)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleSaveWheelItem godoc
//
//	@Summary	Save specifications for an inventory wheel, tire, tube or set
//	@Tags		Garage
//	@Accept		json
//	@Param		id		path		string				true	"Inventory item UUID"
//	@Param		spec	body		repo.WheelItemInput	true	"Specifications and prior distance"
//	@Success	200		{object}	repo.WheelItemView
//	@Router		/v1/entities/{id}/wheel-item [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSaveWheelItem() errchain.HandlerFunc {
	return serviceEndpoint("{id}", true, http.StatusOK, func(ctx services.Context, item, _ uuid.UUID, in repo.WheelItemInput, now time.Time) (*repo.WheelItemView, error) {
		return ctrl.svc.Garage.SaveWheelItem(ctx, item, in, now)
	})
}

// HandleWheelMeasurements godoc
//
//	@Summary	Read recorded pressure or tread depth for an item
//	@Tags		Garage
//	@Param		id		path		string	true	"Inventory item UUID"
//	@Param		cursor	query		string	false	"Next measurement cursor"
//	@Param		limit	query		int		false	"Page size"
//	@Success	200		{object}	repo.WheelMeasurementPage
//	@Router		/v1/entities/{id}/wheel-measurements [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleWheelMeasurements() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.WheelMeasurementPage, error) {
		id, err := usagePathID(r, "id")
		if err != nil {
			return repo.WheelMeasurementPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.WheelMeasurementPage{}, serviceError(err)
		}
		out, err := ctrl.svc.Garage.WheelMeasurements(services.NewContext(r.Context()), id, cursor, limit)
		return out, serviceError(err)
	}, http.StatusOK))
}

// HandleCreateWheelMeasurement godoc
//
//	@Summary	Record a pressure or tread observation
//	@Tags		Garage
//	@Accept		json
//	@Param		id			path		string						true	"Inventory item UUID"
//	@Param		measurement	body		repo.WheelMeasurementInput	true	"Measurement"
//	@Success	200			{object}	repo.WheelMeasurementView
//	@Router		/v1/entities/{id}/wheel-measurements [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateWheelMeasurement() errchain.HandlerFunc {
	return ctrl.wheelMeasurementCommand("{id}")
}

// HandleUpdateWheelMeasurement godoc
//
//	@Summary	Correct a pressure or tread observation
//	@Tags		Garage
//	@Accept		json
//	@Param		id			path		string						true	"Inventory item UUID"
//	@Param		recordId	path		string						true	"Measurement UUID"
//	@Param		measurement	body		repo.WheelMeasurementInput	true	"Correction and reason"
//	@Success	200			{object}	repo.WheelMeasurementView
//	@Router		/v1/entities/{id}/wheel-measurements/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateWheelMeasurement() errchain.HandlerFunc {
	return ctrl.wheelMeasurementCommand("{id}/{recordId}")
}

func (ctrl *V1Controller) wheelMeasurementCommand(path string) errchain.HandlerFunc {
	return serviceEndpoint(path, true, http.StatusOK, func(ctx services.Context, item, id uuid.UUID, in repo.WheelMeasurementInput, now time.Time) (repo.WheelMeasurementView, error) {
		return ctrl.svc.Garage.SaveWheelMeasurement(ctx, item, id, in, now)
	})
}

// HandleWheelFitment godoc
//
//	@Summary	Apply a wheel fitment, changeover, rotation or transfer
//	@Tags		Garage
//	@Accept		json
//	@Param		command	body		repo.WheelFitmentInput	true	"Wheel installation changes and optional odometers"
//	@Success	200		{object}	repo.WheelFitmentView
//	@Router		/v1/garage/wheel-fitments [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleWheelFitment() errchain.HandlerFunc {
	return ctrl.wheelFitmentCommand(false)
}

// HandleWheelFitmentPreview godoc
//
//	@Summary	Preview a wheel fitment and review any warnings
//	@Tags		Garage
//	@Accept		json
//	@Param		command	body		repo.WheelFitmentInput	true	"Proposed wheel installation changes"
//	@Success	200		{object}	repo.WheelFitmentView
//	@Router		/v1/garage/wheel-fitments/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleWheelFitmentPreview() errchain.HandlerFunc {
	return ctrl.wheelFitmentCommand(true)
}

func (ctrl *V1Controller) wheelFitmentCommand(preview bool) errchain.HandlerFunc {
	return serviceEndpoint("", true, http.StatusOK, func(ctx services.Context, _, _ uuid.UUID, in repo.WheelFitmentInput, now time.Time) (repo.WheelFitmentView, error) {
		return ctrl.svc.Garage.ChangeWheelFitment(ctx, in, preview, now)
	})
}
