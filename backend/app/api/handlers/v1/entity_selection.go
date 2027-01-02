package v1

import (
	"database/sql"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// HandleEntityIDs resolves matching IDs without loading item summaries.
//
//	@Summary	List matching inventory IDs with the filters supported by GET /entities
//	@Tags		Entities
//	@Param		page		query		int	false	"One-based page"
//	@Param		pageSize	query		int	false	"Page size (default 50, maximum 500)"
//	@Success	200			{object}	repo.EntityIDPage
//	@Router		/v1/entities/ids [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityIDs() errchain.HandlerFunc { return ctrl.entityResults("ids") }

// HandleEntitySelection resolves a bulk selection against current filters.
//
//	@Summary	Select all matching entities using GET /entities filters
//	@Tags		Entities
//	@Param		exclude	query	[]string	false	"Excluded UUIDs"	collectionFormat(multi)
//	@Success	200		{array}	repo.EntitySelection
//	@Router		/v1/entities/selection [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntitySelection() errchain.HandlerFunc {
	return ctrl.entityResults("selection")
}

// HandleEntityNameCounts returns both counts used to jump to a name boundary.
//
//	@Summary	Count matching entities and those before a name boundary
//	@Tags		Entities
//	@Param		nameBefore	query		string	true	"Name boundary"
//	@Success	200			{object}	repo.EntityNameCounts
//	@Router		/v1/entities/name-counts [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityNameCounts() errchain.HandlerFunc {
	return ctrl.entityResults("name-counts")
}

// HandleMaintenancePicker returns item labels for the maintenance picker.
//
//	@Summary	List active item labels for the maintenance picker
//	@Tags		Entities
//	@Param		page		query		int	false	"One-based page"
//	@Param		pageSize	query		int	false	"Page size (default 50, maximum 500)"
//	@Success	200			{object}	repo.PaginationResult[repo.EntityPickerItem]
//	@Router		/v1/entities/maintenance-picker [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMaintenancePicker() errchain.HandlerFunc {
	return ctrl.entityResults("maintenance-picker")
}

var errInvalidSelection = errors.New("invalid inventory selection filter or pagination")

func entityPage(r *http.Request, q *repo.EntityQuery, projection string) error {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return errInvalidSelection
	}
	if projection == "name-counts" && params.Get("nameBefore") == "" {
		return errInvalidSelection
	}
	if projection != "" {
		for key, values := range params {
			if !validSelectionFilter(key, values, projection) {
				return errInvalidSelection
			}
		}
	}
	if !params.Has("page") {
		q.Page = 1
	}
	if !params.Has("pageSize") {
		q.PageSize = 50
	}
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 500 || q.Page-1 > math.MaxInt/q.PageSize {
		return errInvalidSelection
	}
	return nil
}

func validSelectionFilter(key string, values []string, projection string) bool {
	if projection == "maintenance-picker" {
		return (key == "page" || key == "pageSize" || key == "live") && len(values) == 1
	}
	switch key {
	case "parentIds", "parentItemIds", "entityTypeIds", "tags", "exclude":
		if key == "exclude" && projection != "selection" {
			return false
		}
		for _, value := range values {
			if uuid.Validate(value) != nil || uuid.MustParse(value) == uuid.Nil {
				return false
			}
		}
	case "fields":
		for _, v := range values {
			name, _, ok := strings.Cut(v, "=")
			if !ok || strings.TrimSpace(name) == "" {
				return false
			}
		}
	case "isLocation", "filterChildren", "insured", "negateTags", "matchAllTags", "onlyWithoutPhoto", "onlyWithPhoto", "includeArchived", "onlyArchived":
		return len(values) == 1 && queryOptionalBool(values[0]) != nil
	case "page", "pageSize":
		return projection == "ids" && len(values) == 1
	case "q", "orderBy", "orderDirection", "nameBefore", "live", "attachmentQuery", "attachmentCategory", "attachmentDescription", "attachmentDateFrom", "attachmentDateTo", "attachmentVersion", "attachmentVendor", "attachmentPlatform", "attachmentOS", "attachmentOSVersion", "attachmentArchitecture":
		return len(values) == 1
	default:
		return false
	}
	return true
}

func (ctrl *V1Controller) writeEntityProjection(w http.ResponseWriter, r *http.Request, gid uuid.UUID, q repo.EntityQuery, projection string) error {
	var result any
	var err error
	switch projection {
	case "ids":
		result, err = ctrl.repo.Entities.EntityIDs(r.Context(), gid, q)
	case "name-counts":
		result, err = ctrl.repo.Entities.CountEntityNames(r.Context(), gid, q)
	case "maintenance-picker":
		result, err = ctrl.repo.Entities.MaintenancePickerPage(r.Context(), gid, q)
	default:
		result, err = ctrl.repo.Entities.SelectMatching(r.Context(), gid, q, queryUUIDList(r.URL.Query(), "exclude"))
	}
	switch {
	case err == nil, errors.Is(err, sql.ErrNoRows):
		return server.JSON(w, http.StatusOK, result)
	case errors.Is(err, repo.ErrInvalidAttachmentDetails):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	case errors.Is(err, repo.ErrImageSearchBusy):
		return validate.NewRequestError(err, http.StatusTooManyRequests)
	default:
		return validate.NewRequestError(err, http.StatusInternalServerError)
	}
}
