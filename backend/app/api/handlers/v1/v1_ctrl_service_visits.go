package v1

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func serviceError(err error) error {
	if conflict := inventoryConflict(err); conflict != nil {
		return conflict
	}
	switch {
	case errors.Is(err, services.ErrVehicleIdentifiers):
		return vehicleError(err)
	case errors.Is(err, repo.ErrServiceRevision), errors.Is(err, repo.ErrStructuredMaintenance), errors.Is(err, repo.ErrBookedMaintenance),
		errors.Is(err, repo.ErrServiceReading), errors.Is(err, repo.ErrServiceInvoice), errors.Is(err, repo.ErrServiceReconciled),
		errors.Is(err, repo.ErrScheduleSessionHistory), errors.Is(err, repo.ErrScheduleProjectionLimit),
		errors.Is(err, garage.ErrInstallationConflict), errors.Is(err, garage.ErrStockConflict),
		errors.Is(err, repo.ErrPartsHistory), errors.Is(err, repo.ErrPartsSale),
		errors.Is(err, repo.ErrDispositionConflict), errors.Is(err, repo.ErrGarageResume),
		errors.Is(err, repo.ErrOwnershipRevision), errors.Is(err, repo.ErrOwnershipConflict), errors.Is(err, repo.ErrAttachmentReferenced),
		errors.Is(err, repo.ErrIssueAlreadyConfirmed), errors.Is(err, repo.ErrVehicleIneligible), errors.Is(err, repo.ErrEnergyExpenseInUse):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, garage.ErrServiceInput), errors.Is(err, garage.ErrOwnershipCost), errors.Is(err, garage.ErrServiceInterval), errors.Is(err, catalog.ErrInput),
		errors.Is(err, garage.ErrInstallationInput), errors.Is(err, garage.ErrStockInput), errors.Is(err, garage.ErrOwnershipInput), errors.Is(err, garage.ErrIssueInput):
		return validate.NewRequestError(err, http.StatusBadRequest)
	default:
		return usageError(err)
	}
}

func serviceEndpoint[T, R any](path string, write bool, status int, call func(services.Context, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) errchain.HandlerFunc {
	handler := func(r *http.Request, input T) (R, error) {
		var empty R
		var itemID, recordID uuid.UUID
		var err error
		if strings.Contains(path, "{id}") {
			itemID, err = usagePathID(r, "id")
			if err != nil {
				return empty, serviceError(err)
			}
		}
		if strings.Contains(path, "{recordId}") {
			recordID, err = usagePathID(r, "recordId")
			if err != nil {
				return empty, serviceError(err)
			}
		}
		value, err := call(services.NewContext(r.Context()), itemID, recordID, input, time.Now())
		return value, serviceError(err)
	}
	if write {
		return privateGarageResponse(adapters.Action(handler, status))
	}
	var input T
	if _, empty := any(input).(struct{}); empty {
		return privateGarageResponse(adapters.Command(func(r *http.Request) (R, error) {
			return handler(r, input)
		}, status))
	}
	return privateGarageResponse(adapters.Query(handler, status))
}

func optionalServiceCursor(r *http.Request, key string) (uuid.UUID, error) {
	value := r.URL.Query().Get(key)
	if value == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: invalid %s", garage.ErrServiceInput, key)
	}
	return id, nil
}

func (ctrl *V1Controller) serviceHistory(item bool) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (repo.ServiceHistoryPage, error) {
		var itemID uuid.UUID
		var err error
		if item {
			itemID, err = usagePathID(r, "id")
			if err != nil {
				return repo.ServiceHistoryPage{}, serviceError(err)
			}
		}
		visitCursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ServiceHistoryPage{}, serviceError(err)
		}
		historyCursor, err := optionalServiceCursor(r, "historicalCursor")
		if err != nil {
			return repo.ServiceHistoryPage{}, serviceError(err)
		}
		page, err := ctrl.svc.Garage.ServiceHistory(services.NewContext(r.Context()), itemID, visitCursor, historyCursor, limit, time.Now())
		return page, serviceError(err)
	}, http.StatusOK))
}

// HandleServiceProviders godoc
//
//	@Summary	Service Providers
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{array}	repo.ServiceProvider
//	@Router		/v1/garage/providers [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceProviders() errchain.HandlerFunc {
	return serviceEndpoint("/garage/providers", false, http.StatusOK, func(auth services.Context, _, _ uuid.UUID, _ struct{}, _ time.Time) ([]repo.ServiceProvider, error) {
		return ctrl.svc.Garage.ServiceProviders(auth)
	})
}

// HandleCreateServiceProvider godoc
//
//	@Summary	Create Service Provider
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		payload	body		repo.ProviderUpdate	true	"Command input"
//	@Success	201		{object}	repo.ServiceProvider
//	@Router		/v1/garage/providers [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateServiceProvider() errchain.HandlerFunc {
	return serviceEndpoint("/garage/providers", true, http.StatusCreated, func(auth services.Context, _, _ uuid.UUID, in repo.ProviderUpdate, now time.Time) (repo.ServiceProvider, error) {
		return ctrl.svc.Garage.SaveProvider(auth, uuid.Nil, in, now)
	})
}

// HandleUpdateServiceProvider godoc
//
//	@Summary	Update Service Provider
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		recordId	path		string				true	"Record ID"
//	@Param		payload		body		repo.ProviderUpdate	true	"Command input"
//	@Success	200			{object}	repo.ServiceProvider
//	@Router		/v1/garage/providers/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateServiceProvider() errchain.HandlerFunc {
	return serviceEndpoint("/garage/providers/{recordId}", true, http.StatusOK, func(auth services.Context, _, recordID uuid.UUID, in repo.ProviderUpdate, now time.Time) (repo.ServiceProvider, error) {
		return ctrl.svc.Garage.SaveProvider(auth, recordID, in, now)
	})
}

// HandleServiceCatalog godoc
//
//	@Summary	Service Catalog
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{array}	repo.ServiceOperation
//	@Router		/v1/garage/operations [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceCatalog() errchain.HandlerFunc {
	return serviceEndpoint("/garage/operations", false, http.StatusOK, func(auth services.Context, _, _ uuid.UUID, _ struct{}, _ time.Time) ([]repo.ServiceOperation, error) {
		return ctrl.svc.Garage.ServiceOperations(auth, uuid.Nil)
	})
}

// HandleItemServiceCatalog godoc
//
//	@Summary	Item Service Catalog
//	@Tags		Garage
//	@Produce	json
//	@Param		id	path	string	true	"Item ID"
//	@Success	200	{array}	repo.ServiceOperation
//	@Router		/v1/entities/{id}/service-operations [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleItemServiceCatalog() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/service-operations", false, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, _ struct{}, _ time.Time) ([]repo.ServiceOperation, error) {
		return ctrl.svc.Garage.ServiceOperations(auth, itemID)
	})
}

// HandleSaveServiceOperation godoc
//
//	@Summary	Save Service Operation
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		payload	body		repo.OperationUpdate	true	"Command input"
//	@Success	200		{object}	repo.ServiceOperation
//	@Router		/v1/garage/operations [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSaveServiceOperation() errchain.HandlerFunc {
	return serviceEndpoint("/garage/operations", true, http.StatusOK, func(auth services.Context, _, _ uuid.UUID, in repo.OperationUpdate, now time.Time) (repo.ServiceOperation, error) {
		return ctrl.svc.Garage.SaveServiceOperation(auth, in, now)
	})
}

// HandleEquipmentRoles godoc
//
//	@Summary	Equipment Roles
//	@Tags		Garage
//	@Produce	json
//	@Param		id	path	string	true	"Item ID"
//	@Success	200	{array}	repo.ServiceRole
//	@Router		/v1/entities/{id}/equipment-roles [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEquipmentRoles() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/equipment-roles", false, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, _ struct{}, _ time.Time) ([]repo.ServiceRole, error) {
		return ctrl.svc.Garage.EquipmentRoles(auth, itemID)
	})
}

// HandleCreateEquipmentRole godoc
//
//	@Summary	Create Equipment Role
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.EquipmentRoleUpdate	true	"Command input"
//	@Success	201		{object}	repo.ServiceRole
//	@Router		/v1/entities/{id}/equipment-roles [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateEquipmentRole() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/equipment-roles", true, http.StatusCreated, func(auth services.Context, itemID, _ uuid.UUID, in repo.EquipmentRoleUpdate, now time.Time) (repo.ServiceRole, error) {
		return ctrl.svc.Garage.SaveEquipmentRole(auth, itemID, uuid.Nil, in, now)
	})
}

// HandleUpdateEquipmentRole godoc
//
//	@Summary	Update Equipment Role
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.EquipmentRoleUpdate	true	"Command input"
//	@Success	200			{object}	repo.ServiceRole
//	@Router		/v1/entities/{id}/equipment-roles/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateEquipmentRole() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/equipment-roles/{recordId}", true, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, in repo.EquipmentRoleUpdate, now time.Time) (repo.ServiceRole, error) {
		return ctrl.svc.Garage.SaveEquipmentRole(auth, itemID, recordID, in, now)
	})
}

// HandleAllServiceHistory godoc
//
//	@Summary	All Service History
//	@Tags		Garage
//	@Produce	json
//	@Param		cursor				query		string	false	"Visit cursor"
//	@Param		historicalCursor	query		string	false	"Historical cursor"
//	@Param		limit				query		int		false	"Page size, 1 to 100"
//	@Success	200					{object}	repo.ServiceHistoryPage
//	@Router		/v1/garage/service-history [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAllServiceHistory() errchain.HandlerFunc {
	return ctrl.serviceHistory(false)
}

// HandleItemServiceHistory godoc
//
//	@Summary	Item Service History
//	@Tags		Garage
//	@Produce	json
//	@Param		id					path		string	true	"Item ID"
//	@Param		cursor				query		string	false	"Visit cursor"
//	@Param		historicalCursor	query		string	false	"Historical cursor"
//	@Param		limit				query		int		false	"Page size, 1 to 100"
//	@Success	200					{object}	repo.ServiceHistoryPage
//	@Router		/v1/entities/{id}/service-history [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleItemServiceHistory() errchain.HandlerFunc {
	return ctrl.serviceHistory(true)
}

// HandleServiceVisit godoc
//
//	@Summary	Service Visit
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Record ID"
//	@Success	200			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/visits/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits/{recordId}", false, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, _ struct{}, _ time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.ServiceVisit(auth, itemID, recordID)
	})
}

// HandleCreateServiceVisit godoc
//
//	@Summary	Create Service Visit
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.ServiceVisitInput	true	"Command input"
//	@Success	201		{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/visits [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateServiceVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits", true, http.StatusCreated, func(auth services.Context, itemID, _ uuid.UUID, in repo.ServiceVisitInput, now time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.SaveServiceVisit(auth, itemID, uuid.Nil, in, false, now)
	})
}

// HandleUpdateServiceVisit godoc
//
//	@Summary	Update Service Visit
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.ServiceVisitInput	true	"Command input"
//	@Success	200			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/visits/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateServiceVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits/{recordId}", true, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ServiceVisitInput, now time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.SaveServiceVisit(auth, itemID, recordID, in, false, now)
	})
}

// HandlePreviewServiceVisit godoc
//
//	@Summary	Preview Service Visit
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string					true	"Item ID"
//	@Param		payload	body		repo.ServiceVisitInput	true	"Command input"
//	@Success	200		{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/visits/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewServiceVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits/preview", true, http.StatusOK, func(auth services.Context, itemID, _ uuid.UUID, in repo.ServiceVisitInput, now time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.SaveServiceVisit(auth, itemID, uuid.Nil, in, true, now)
	})
}

// HandlePreviewServiceVisitEdit godoc
//
//	@Summary	Preview Service Visit Edit
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Record ID"
//	@Param		payload		body		repo.ServiceVisitInput	true	"Command input"
//	@Success	200			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/visits/{recordId}/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewServiceVisitEdit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits/{recordId}/preview", true, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ServiceVisitInput, now time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.SaveServiceVisit(auth, itemID, recordID, in, true, now)
	})
}

// HandleDeleteServiceVisit godoc
//
//	@Summary	Delete Service Visit
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path	string				true	"Item ID"
//	@Param		recordId	path	string				true	"Record ID"
//	@Param		command		query	repo.ServiceCommand	true	"Revision and request key"
//	@Success	204
//	@Router		/v1/entities/{id}/visits/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteServiceVisit() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/visits/{recordId}", false, http.StatusNoContent, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ServiceCommand, now time.Time) (any, error) {
		return nil, ctrl.svc.Garage.DeleteServiceVisit(auth, itemID, recordID, in, now)
	})
}

// HandleHistoricalService godoc
//
//	@Summary	Historical Service
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Record ID"
//	@Success	200			{object}	repo.HistoricalService
//	@Router		/v1/entities/{id}/historical-services/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleHistoricalService() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services/{recordId}", false, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, _ struct{}, _ time.Time) (repo.HistoricalService, error) {
		return ctrl.svc.Garage.HistoricalService(auth, itemID, recordID)
	})
}

// HandleCreateHistoricalService godoc
//
//	@Summary	Create Historical Service
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string						true	"Item ID"
//	@Param		payload	body		repo.HistoricalServiceInput	true	"Command input"
//	@Success	201		{object}	repo.HistoricalService
//	@Router		/v1/entities/{id}/historical-services [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateHistoricalService() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services", true, http.StatusCreated, func(auth services.Context, itemID, _ uuid.UUID, in repo.HistoricalServiceInput, now time.Time) (repo.HistoricalService, error) {
		return ctrl.svc.Garage.SaveHistoricalService(auth, itemID, uuid.Nil, in, now)
	})
}

// HandleUpdateHistoricalService godoc
//
//	@Summary	Update Historical Service
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.HistoricalServiceInput	true	"Command input"
//	@Success	200			{object}	repo.HistoricalService
//	@Router		/v1/entities/{id}/historical-services/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateHistoricalService() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services/{recordId}", true, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, in repo.HistoricalServiceInput, now time.Time) (repo.HistoricalService, error) {
		return ctrl.svc.Garage.SaveHistoricalService(auth, itemID, recordID, in, now)
	})
}

// HandleDeleteHistoricalService godoc
//
//	@Summary	Delete Historical Service
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path	string				true	"Item ID"
//	@Param		recordId	path	string				true	"Record ID"
//	@Param		command		query	repo.ServiceCommand	true	"Revision and request key"
//	@Success	204
//	@Router		/v1/entities/{id}/historical-services/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteHistoricalService() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services/{recordId}", false, http.StatusNoContent, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ServiceCommand, now time.Time) (any, error) {
		return nil, ctrl.svc.Garage.DeleteHistoricalService(auth, itemID, recordID, in, now)
	})
}

// HandleReconcileHistoricalService godoc
//
//	@Summary	Reconcile Historical Service
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string						true	"Item ID"
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.ReconcileServiceInput	true	"Command input"
//	@Success	201			{object}	repo.ServiceVisit
//	@Router		/v1/entities/{id}/historical-services/{recordId}/reconcile [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReconcileHistoricalService() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services/{recordId}/reconcile", true, http.StatusCreated, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ReconcileServiceInput, now time.Time) (repo.ServiceVisit, error) {
		return ctrl.svc.Garage.ReconcileHistoricalService(auth, itemID, recordID, in, now)
	})
}

// HandleUndoServiceReconciliation godoc
//
//	@Summary	Undo Service Reconciliation
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		id			path		string				true	"Item ID"
//	@Param		recordId	path		string				true	"Record ID"
//	@Param		payload		body		repo.ServiceCommand	true	"Command input"
//	@Success	200			{object}	repo.HistoricalService
//	@Router		/v1/entities/{id}/historical-services/{recordId}/undo-reconciliation [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUndoServiceReconciliation() errchain.HandlerFunc {
	return serviceEndpoint("/entities/{id}/historical-services/{recordId}/undo-reconciliation", true, http.StatusOK, func(auth services.Context, itemID, recordID uuid.UUID, in repo.ServiceCommand, now time.Time) (repo.HistoricalService, error) {
		return ctrl.svc.Garage.UndoServiceReconciliation(auth, itemID, recordID, in, now)
	})
}

// HandleServiceInvoice godoc
//
//	@Summary	Service Invoice
//	@Tags		Garage
//	@Produce	json
//	@Param		recordId	path		string	true	"Record ID"
//	@Success	200			{object}	repo.ServiceInvoiceView
//	@Router		/v1/garage/service-invoices/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceInvoice() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-invoices/{recordId}", false, http.StatusOK, func(auth services.Context, _, recordID uuid.UUID, _ struct{}, _ time.Time) (repo.ServiceInvoiceView, error) {
		return ctrl.svc.Garage.ServiceInvoice(auth, recordID)
	})
}

// HandleCreateServiceInvoice godoc
//
//	@Summary	Create Service Invoice
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		payload	body		repo.ServiceInvoiceInput	true	"Command input"
//	@Success	201		{object}	repo.ServiceInvoiceView
//	@Router		/v1/garage/service-invoices [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCreateServiceInvoice() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-invoices", true, http.StatusCreated, func(auth services.Context, _, _ uuid.UUID, in repo.ServiceInvoiceInput, now time.Time) (repo.ServiceInvoiceView, error) {
		return ctrl.svc.Garage.SaveServiceInvoice(auth, uuid.Nil, in, now)
	})
}

// HandleUpdateServiceInvoice godoc
//
//	@Summary	Update Service Invoice
//	@Tags		Garage
//	@Produce	json
//	@Accept		json
//	@Param		recordId	path		string						true	"Record ID"
//	@Param		payload		body		repo.ServiceInvoiceInput	true	"Command input"
//	@Success	200			{object}	repo.ServiceInvoiceView
//	@Router		/v1/garage/service-invoices/{recordId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleUpdateServiceInvoice() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-invoices/{recordId}", true, http.StatusOK, func(auth services.Context, _, recordID uuid.UUID, in repo.ServiceInvoiceInput, now time.Time) (repo.ServiceInvoiceView, error) {
		return ctrl.svc.Garage.SaveServiceInvoice(auth, recordID, in, now)
	})
}

// HandleDeleteServiceInvoice godoc
//
//	@Summary	Delete Service Invoice
//	@Tags		Garage
//	@Produce	json
//	@Param		recordId	path	string				true	"Record ID"
//	@Param		command		query	repo.ServiceCommand	true	"Revision and request key"
//	@Success	204
//	@Router		/v1/garage/service-invoices/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDeleteServiceInvoice() errchain.HandlerFunc {
	return serviceEndpoint("/garage/service-invoices/{recordId}", false, http.StatusNoContent, func(auth services.Context, _, recordID uuid.UUID, in repo.ServiceCommand, now time.Time) (any, error) {
		return nil, ctrl.svc.Garage.DeleteServiceInvoice(auth, recordID, in, now)
	})
}

// HandleServiceAnswerSuggestion godoc
//
//	@Summary	Suggest prior answers for the same operation revision and component role
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		operation	query		string	true	"Operation key"
//	@Param		revision	query		int		true	"Operation revision"
//	@Param		roleId		query		string	false	"Equipment role ID"
//	@Success	200			{object}	repo.ServiceAnswerSuggestion
//	@Router		/v1/entities/{id}/service-operations/answers [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleServiceAnswerSuggestion() errchain.HandlerFunc {
	type filters struct {
		Operation string `schema:"operation" validate:"required"`
		Revision  int    `schema:"revision"  validate:"required,min=1"`
		RoleID    string `schema:"roleId"`
	}
	return privateGarageResponse(adapters.QueryID("id", func(r *http.Request, id uuid.UUID, input filters) (repo.ServiceAnswerSuggestion, error) {
		var role uuid.UUID
		if input.RoleID != "" {
			var err error
			role, err = uuid.Parse(input.RoleID)
			if err != nil || role == uuid.Nil {
				return repo.ServiceAnswerSuggestion{}, serviceError(garage.ErrServiceInput)
			}
		}
		out, err := ctrl.svc.Garage.ServiceAnswerSuggestion(services.NewContext(r.Context()), id, input.Operation, input.Revision, role)
		return out, serviceError(err)
	}, http.StatusOK))
}
