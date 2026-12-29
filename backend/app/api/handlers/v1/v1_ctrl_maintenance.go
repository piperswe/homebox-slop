package v1

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleMaintenanceGetAll godoc
//
//	@Summary	Query All Maintenance
//	@Tags		Maintenance
//	@Produce	json
//	@Param		filters	query	repo.MaintenanceFilters	false	"which maintenance to retrieve"
//	@Success	200		{array}	repo.MaintenanceEntryWithDetails[]
//	@Router		/v1/maintenance [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMaintenanceGetAll() errchain.HandlerFunc {
	fn := func(r *http.Request, filters repo.MaintenanceFilters) ([]repo.MaintenanceEntryWithDetails, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.MaintEntry.GetAllMaintenance(auth, auth.GID, filters)
		return out, serviceError(err)
	}

	return privateGarageResponse(adapters.Query(fn, http.StatusOK))
}

// HandleMaintenanceEntryUpdate godoc
//
//	@Summary	Update Maintenance Entry
//	@Tags		Maintenance
//	@Produce	json
//	@Param		id		path		string						true	"Maintenance ID"
//	@Param		payload	body		repo.MaintenanceEntryUpdate	true	"Entry Data"
//	@Success	200		{object}	repo.MaintenanceEntry
//	@Router		/v1/maintenance/{id} [PUT]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMaintenanceEntryUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, entryID uuid.UUID, body repo.MaintenanceEntryUpdate) (repo.MaintenanceEntry, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.MaintEntry.Update(auth, auth.GID, entryID, body)
		return out, serviceError(err)
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleMaintenanceEntryComplete godoc
//
//	@Summary	Complete Maintenance Entry
//	@Tags		Maintenance
//	@Produce	json
//	@Param		id			path		string						true	"Maintenance ID"
//	@Param		payload		body		repo.MaintenanceCompletion	true	"Completion date"
//	@Param		timeZone	query		string						false	"Local time zone when the collection calendar is disabled"
//	@Success	200			{object}	repo.MaintenanceCompletion
//	@Router		/v1/maintenance/{id}/complete [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMaintenanceEntryComplete() errchain.HandlerFunc {
	fn := func(r *http.Request, entryID uuid.UUID, body repo.MaintenanceCompletion) (repo.MaintenanceCompletion, error) {
		auth := services.NewContext(r.Context())
		date, changed, err := ctrl.repo.MaintEntry.CompleteLocal(auth, auth.GID, entryID, body.CompletedDate, r.URL.Query().Get("timeZone"))
		if err != nil {
			return body, serviceError(err)
		}
		if !changed {
			return body, validate.NewRequestError(errors.New("maintenance already has a completion date"), http.StatusConflict)
		}
		return repo.MaintenanceCompletion{CompletedDate: date}, nil
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleMaintenanceEntryDelete godoc
//
//	@Summary	Delete Maintenance Entry
//	@Tags		Maintenance
//	@Produce	json
//	@Param		id	path	string	true	"Maintenance ID"
//	@Success	204
//	@Router		/v1/maintenance/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMaintenanceEntryDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, entryID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		err := ctrl.repo.MaintEntry.Delete(auth, auth.GID, entryID)
		return nil, serviceError(err)
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}
