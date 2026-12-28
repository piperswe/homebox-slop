package v1

import (
	"math"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"

	"github.com/rs/zerolog/log"
)

// HandleAssetGet godocs
//
//	@Summary	Get Item by Asset ID
//	@Tags		Items
//	@Produce	json
//	@Param		id	path		string	true	"Asset ID"
//	@Success	200	{object}	repo.PaginationResult[repo.EntitySummary]{}
//	@Router		/v1/assets/{id} [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAssetGet() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		assetID, ok := repo.ParseAssetID(chi.URLParam(r, "id"))
		if !ok {
			return server.JSON(w, http.StatusBadRequest, "Invalid asset ID")
		}
		query := r.URL.Query()
		page, pageSize := int64(-1), int64(-1)
		if query.Has("page") || query.Has("pageSize") {
			var pageErr, sizeErr error
			page, pageErr = strconv.ParseInt(query.Get("page"), 10, 32)
			pageSize, sizeErr = strconv.ParseInt(query.Get("pageSize"), 10, 32)
			if pageErr != nil || sizeErr != nil ||
				(page < 1 && (page != -1 || pageSize != -1)) ||
				(pageSize != -1 && (pageSize < 1 || (page-1)*pageSize > math.MaxInt32)) {
				return server.JSON(w, http.StatusBadRequest, "Invalid page or page size")
			}
			// An explicitly unbounded page size always returns the whole result.
			if pageSize == -1 {
				page = -1
			}
		}

		items, err := ctrl.repo.Entities.QueryByAssetID(r.Context(), ctx.GID, assetID, int(page), int(pageSize))
		if err != nil {
			log.Err(err).Msg("failed to get item")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		return server.JSON(w, http.StatusOK, items)
	}
}
