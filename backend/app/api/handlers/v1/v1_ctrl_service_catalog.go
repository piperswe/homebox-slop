package v1

import (
	"net/http"

	"github.com/hay-kot/httpkit/errchain"
)

// HandleCatalogIdentities godoc
//
//	@Summary	List sourced vehicle identities for manual setup
//	@Tags		Garage
//	@Produce	json
//	@Param		kind	query		string	false	"Vehicle kind"
//	@Param		search	query		string	false	"Make and model search"
//	@Param		offset	query		int		false	"Result offset"
//	@Param		limit	query		int		false	"Page size, 1 to 100"
//	@Success	200		{object}	catalog.IdentityPage
//	@Router		/v1/garage/catalog/identities [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCatalogIdentities() errchain.HandlerFunc {
	return serviceEndpoint("/garage/catalog/identities", false, http.StatusOK, ctrl.svc.Garage.CatalogIdentities)
}

// HandleCatalogMatches godoc
//
//	@Summary	Match offline maintenance guidance against a vehicle
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.CatalogMatchInput	true	"Owner-confirmed selectors and duty"
//	@Success	200		{object}	repo.CatalogMatchResult
//	@Router		/v1/entities/{id}/catalog/matches [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCatalogMatches() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/catalog/matches", true, http.StatusOK, ctrl.svc.Garage.CatalogMatches)
}

// HandlePreviewCatalog godoc
//
//	@Summary	Preview the selected catalog rules and their projected deadlines
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.CatalogAdoptionInput	true	"Selection and local overrides"
//	@Success	200		{object}	repo.CatalogAdoptionPreview
//	@Router		/v1/entities/{id}/catalog/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewCatalog() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/catalog/preview", true, http.StatusOK, ctrl.svc.Garage.PreviewCatalog)
}

// HandleAdoptCatalog godoc
//
//	@Summary	Adopt or update selected manufacturer rules from a current preview
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.CatalogAdoptionInput	true	"Confirmed preview and request key"
//	@Success	200		{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/catalog/adopt [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdoptCatalog() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/catalog/adopt", true, http.StatusOK, ctrl.svc.Garage.AdoptCatalog)
}

// HandleSaveCatalogObservation godoc
//
//	@Summary	Confirm the model currently fitted at an equipment position
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Assembly role ID"
//	@Param		payload		body		repo.CatalogObservationUpdate	true	"Dated component model observation"
//	@Success	201			{object}	services.ScheduleWriteResult
//	@Router		/v1/entities/{id}/catalog/observations/{recordId} [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSaveCatalogObservation() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/catalog/observations/{recordId}", true, http.StatusCreated, ctrl.svc.Garage.SaveCatalogObservation)
}
