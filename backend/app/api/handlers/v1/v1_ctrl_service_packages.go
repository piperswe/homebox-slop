package v1

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// HandleServiceReceiptCatalog lists receipt detail definitions.
//
//	@Summary	List receipt detail definitions
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{array}	garage.ReceiptDetail
//	@Router		/v1/garage/receipt-details [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceReceiptCatalog() errchain.HandlerFunc {
	return serviceEndpoint("/garage/receipt-details", false, http.StatusOK, func(_ services.Context, _, _ uuid.UUID, _ struct{}, _ time.Time) ([]garage.ReceiptDetail, error) {
		return garage.ReceiptDetails(), nil
	})
}

// HandleServicePackages lists templates available in a collection.
//
//	@Summary	List service packages
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{array}	repo.ServicePackageView
//	@Router		/v1/garage/service-packages [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServicePackages() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-packages", false, http.StatusOK, func(auth services.Context, _, _ uuid.UUID, _ struct{}, _ time.Time) ([]repo.ServicePackageView, error) {
		return ctrl.svc.Garage.ServicePackages(auth)
	})
}

// HandleCreateServicePackage creates a collection template.
//
//	@Summary	Create service package
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		payload	body		repo.ServicePackageInput	true	"Service package"
//	@Success	201		{object}	repo.ServicePackageView
//	@Router		/v1/garage/service-packages [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateServicePackage() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-packages", true, http.StatusCreated, func(auth services.Context, _, _ uuid.UUID, in repo.ServicePackageInput, now time.Time) (repo.ServicePackageView, error) {
		return ctrl.svc.Garage.SaveServicePackage(auth, uuid.Nil, in, now)
	})
}

// HandleUpdateServicePackage updates or retires a collection template.
//
//	@Summary	Update service package
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		recordId	path		string						true	"Package ID"
//	@Param		payload		body		repo.ServicePackageInput	true	"Service package"
//	@Success	200			{object}	repo.ServicePackageView
//	@Router		/v1/garage/service-packages/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateServicePackage() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-packages/{recordId}", true, http.StatusOK, func(auth services.Context, _, id uuid.UUID, in repo.ServicePackageInput, now time.Time) (repo.ServicePackageView, error) {
		return ctrl.svc.Garage.SaveServicePackage(auth, id, in, now)
	})
}
