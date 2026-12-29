package v1

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// HandleEntityHistory godoc
//
//	@Summary		Get the recorded changes of an item
//	@Description	Returns one page of changes, newest first. Changes written by one operation share a changeSet. Cable profile changes are returned only to a caller with cable access. The serial number values of an item with a vehicle profile are withheld unless identifiers is true.
//	@Tags			Entities
//	@Produce		json
//	@Param			id			path		string	true	"Entity ID"
//	@Param			cursor		query		string	false	"nextCursor of the previous page"
//	@Param			limit		query		int		false	"Page size, 1 to 200. Defaults to 50"
//	@Param			identifiers	query		bool	false	"Include the serial number values of a vehicle"
//	@Success		200			{object}	repo.ItemHistoryPage
//	@Router			/v1/entities/{id}/history [GET]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntityHistory() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.ItemHistoryPage, error) {
		query := r.URL.Query()
		limit := 0
		if raw := query.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				return repo.ItemHistoryPage{}, validate.NewFieldErrors(validate.NewFieldError("limit", "must be a number from 1 to 200"))
			}
			limit = n
		}
		out, err := ctrl.svc.Entities.History(services.NewContext(r.Context()), id, query.Get("cursor"), limit, query.Get("identifiers") == "true")
		return out, vehicleError(err)
	}, http.StatusOK))
}
