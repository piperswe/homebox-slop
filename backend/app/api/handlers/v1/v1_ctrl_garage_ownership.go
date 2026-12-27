package v1

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

const garageOwnershipPath = "/entities/{id}/garage-ownership"

// HandleAdoptGarageWheelWarranty godoc
//
//	@Summary	Adopt a saved wheel warranty as a structured term
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string								true	"Item ID"	Format(uuid)
//	@Param		update	body		repo.GarageWheelWarrantyAdoption	true	"Reviewed wheel warranty"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/warranties/adopt-wheel [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAdoptGarageWheelWarranty() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/warranties/adopt-wheel", true, http.StatusCreated,
		func(auth services.Context, item, _ uuid.UUID, in repo.GarageWheelWarrantyAdoption, now time.Time) (services.GarageOwnershipWrite, error) {
			return ctrl.svc.Garage.AdoptGarageWheelWarranty(auth, item, in, now)
		})
}

// HandleEnrollGarageLegacy godoc
//
//	@Summary	Link the item's existing warranty to Garage reminders
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		update	body		repo.GarageLegacyEnrollment	true	"Reviewed existing warranty"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/warranties/legacy [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrollGarageLegacy() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/warranties/legacy", true, http.StatusCreated,
		func(auth services.Context, item, _ uuid.UUID, in repo.GarageLegacyEnrollment, now time.Time) (services.GarageOwnershipWrite, error) {
			return ctrl.svc.Garage.EnrollGarageLegacy(auth, item, in, now)
		})
}

// HandleGarageWarrantyOverview godoc
//
//	@Summary	List structured warranties for active collection items
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{object}	repo.GarageWarrantyOverview
//	@Router		/v1/garage/warranties [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageWarrantyOverview() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.GarageWarrantyOverview, error) {
		auth := services.NewContext(r.Context())
		if err := services.RequireGaragePrivateAccess(auth); err != nil {
			return repo.GarageWarrantyOverview{}, err
		}
		overview, err := ctrl.repo.Garage.GarageWarrantyOverview(auth, auth.GID, time.Now())
		return overview, serviceError(err)
	}, http.StatusOK))
}

// HandleGarageOwnership godoc
//
//	@Summary	Read an item's private ownership records
//	@Tags		Garage
//	@Produce	json
//	@Param		id	path		string	true	"Item ID"
//	@Success	200	{object}	repo.GarageOwnershipSnapshot
//	@Router		/v1/entities/{id}/garage-ownership [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageOwnership() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath, false, http.StatusOK, func(auth services.Context, item, _ uuid.UUID, _ struct{}, now time.Time) (repo.GarageOwnershipSnapshot, error) {
		return ctrl.svc.Garage.GarageOwnership(auth, item, now)
	})
}

// HandleGarageDocuments godoc
//
//	@Summary	List an item's indexed documents
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		category	query		string	false	"Document category"
//	@Param		search		query		string	false	"Search document titles"
//	@Param		cursor		query		string	false	"Document cursor"
//	@Param		limit		query		int		false	"Page size, 1 to 100"
//	@Success	200			{object}	repo.GarageDocumentPage
//	@Router		/v1/entities/{id}/garage-ownership/documents [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGarageDocuments() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.GarageDocumentPage, error) {
		item, err := usagePathID(r, "id")
		if err != nil {
			return repo.GarageDocumentPage{}, serviceError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.GarageDocumentPage{}, serviceError(err)
		}
		query := r.URL.Query()
		records, err := ctrl.svc.Garage.GarageDocuments(services.NewContext(r.Context()), item, cursor, query.Get("category"), query.Get("search"), limit)
		return records, serviceError(err)
	}, http.StatusOK))
}

// HandleCreateGarageDocument godoc
//
//	@Summary	Index an attachment
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		update	body		repo.GarageDocumentUpdate	true	"Record fields"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/documents [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGarageDocument() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/documents", true, http.StatusCreated, ctrl.svc.Garage.SaveGarageDocument)
}

// HandleUpdateGarageDocument godoc
//
//	@Summary	Edit indexed document metadata
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		update		body		repo.GarageDocumentUpdate	true	"Record fields"
//	@Success	200			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/documents/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateGarageDocument() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/documents/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGarageDocument)
}

// HandleCreateGarageRenewal godoc
//
//	@Summary	Record a statutory term or its renewal
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		update	body		repo.GarageRenewalUpdate	true	"Record fields"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/renewals [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGarageRenewal() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/renewals", true, http.StatusCreated, ctrl.svc.Garage.SaveGarageRenewal)
}

// HandleUpdateGarageRenewal godoc
//
//	@Summary	Correct a statutory term
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		update		body		repo.GarageRenewalUpdate	true	"Record fields"
//	@Success	200			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/renewals/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateGarageRenewal() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/renewals/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGarageRenewal)
}

// HandleCreateGaragePlate godoc
//
//	@Summary	Record an effective plate change
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string					true	"Item ID"
//	@Param		update	body		repo.GaragePlateUpdate	true	"Record fields"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/plates [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGaragePlate() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/plates", true, http.StatusCreated, ctrl.svc.Garage.SaveGaragePlate)
}

// HandleUpdateGaragePlate godoc
//
//	@Summary	Correct a plate record
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		update		body		repo.GaragePlateUpdate	true	"Record fields"
//	@Success	200			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/plates/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateGaragePlate() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/plates/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGaragePlate)
}

// HandleCreateGarageWarranty godoc
//
//	@Summary	Record a warranty term or its renewal
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		update	body		repo.GarageCoverageUpdate	true	"Record fields"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/warranties [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGarageWarranty() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/warranties", true, http.StatusCreated, ctrl.svc.Garage.SaveGarageCoverage)
}

// HandleUpdateGarageWarranty godoc
//
//	@Summary	Correct a warranty term
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		update		body		repo.GarageCoverageUpdate	true	"Record fields"
//	@Success	200			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/warranties/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateGarageWarranty() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/warranties/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGarageCoverage)
}

// HandleCreateGarageProvenance godoc
//
//	@Summary	Record a provenance claim
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		update	body		repo.GarageProvenanceUpdate	true	"Record fields"
//	@Success	201		{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/provenance [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateGarageProvenance() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/provenance", true, http.StatusCreated, ctrl.svc.Garage.SaveGarageProvenance)
}

// HandleUpdateGarageProvenance godoc
//
//	@Summary	Correct a provenance claim
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		update		body		repo.GarageProvenanceUpdate	true	"Record fields"
//	@Success	200			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/provenance/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateGarageProvenance() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/provenance/{recordId}", true, http.StatusOK, ctrl.svc.Garage.SaveGarageProvenance)
}

// HandleRemoveGarageDocument godoc
//
//	@Summary	Remove a document from the index
//	@Tags		Garage
//	@Param		id			path	string				true	"Item ID"
//	@Param		recordId	path	string				true	"Document ID"
//	@Param		command		query	repo.ServiceCommand	true	"Revision and request key"
//	@Success	204
//	@Router		/v1/entities/{id}/garage-ownership/documents/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRemoveGarageDocument() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/documents/{recordId}", false, http.StatusNoContent,
		func(auth services.Context, item, id uuid.UUID, in repo.ServiceCommand, now time.Time) (any, error) {
			return nil, ctrl.svc.Garage.RemoveGarageDocument(auth, item, id, in, now)
		})
}

// HandleLinkGarageDocument godoc
//
//	@Summary	Link a document to a record on this item
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Document ID"
//	@Param		update		body		repo.GarageDocumentLinkUpdate	true	"Evidence target"
//	@Success	201			{object}	services.GarageOwnershipWrite
//	@Router		/v1/entities/{id}/garage-ownership/documents/{recordId}/links [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLinkGarageDocument() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/documents/{recordId}/links", true, http.StatusCreated, ctrl.svc.Garage.LinkGarageDocument)
}

// HandleUnlinkGarageDocument godoc
//
//	@Summary	Remove a link to a Garage ownership record
//	@Tags		Garage
//	@Param		id			path	string							true	"Item ID"
//	@Param		recordId	path	string							true	"Document ID"
//	@Param		command		query	services.GarageDocumentUnlink	true	"Link and request key"
//	@Success	204
//	@Router		/v1/entities/{id}/garage-ownership/documents/{recordId}/links [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUnlinkGarageDocument() errchain.HandlerFunc {
	return serviceEndpoint(garageOwnershipPath+"/documents/{recordId}/links", false, http.StatusNoContent,
		func(auth services.Context, item, id uuid.UUID, in services.GarageDocumentUnlink, now time.Time) (any, error) {
			return nil, ctrl.svc.Garage.UnlinkGarageDocument(auth, item, id, in, now)
		})
}
