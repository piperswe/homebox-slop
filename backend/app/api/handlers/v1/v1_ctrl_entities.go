package v1

import (
	"context"
	"database/sql"

	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func entityCtrlTracer() trace.Tracer {
	return otel.Tracer("controller")
}

func recordCtrlSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

func startEntityCtrlSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return entityCtrlTracer().Start(ctx, name, trace.WithAttributes(attrs...))
}

func applyAssetSearch(method string, query *repo.EntityQuery) error {
	raw, marked := strings.CutPrefix(query.Search, "#")
	if method == http.MethodPost || !marked {
		return nil
	}
	id, ok := repo.ParseAssetID(raw)
	if !ok {
		return nil
	}
	if id.Nil() {
		return validate.NewRequestError(errors.New("asset ID must be positive"), http.StatusBadRequest)
	}
	query.Search = ""
	query.AssetID = id
	return nil
}

// HandleEntitiesGetAll godoc
//
//	@Summary	Query All Entities
//	@Tags		Entities
//	@Produce	json
//	@Param		q						query		string		false	"search string; matches names, descriptions, serial/model numbers, manufacturers, notes, purchase sources, tag names, and custom field values. Use #<assetId> to look up by asset ID and double quotes for exact phrases"
//	@Param		page					query		int			false	"page number"
//	@Param		pageSize				query		int			false	"items per page"
//	@Param		tags					query		[]string	false	"tags Ids"	collectionFormat(multi)
//	@Param		matchAllTags			query		bool		false	"require all selected tags to match (AND) instead of any (OR)"
//	@Param		parentIds				query		[]string	false	"parent Ids"																	collectionFormat(multi)
//	@Param		parentItemIds			query		[]string	false	"parent item IDs; matches direct children wherever they are stored"				collectionFormat(multi)
//	@Param		entityTypeIds			query		[]string	false	"entity type IDs; when provided this filter takes precedence over isLocation"	collectionFormat(multi)
//	@Param		insured					query		bool		false	"only insured (true) or only uninsured (false) entities; omit for both"
//	@Param		nameBefore				query		string		false	"only entities whose name sorts before this value, in natural order and ignoring case"
//	@Param		onlyArchived			query		bool		false	"only archived entities"
//	@Param		productBarcode			query		[]string	false	"exact product barcodes; matches entities holding any of them"	collectionFormat(multi)
//	@Param		allPagesValue			query		bool		false	"Compute totalPrice and totalPriceKnown over all matching pages"
//	@Param		orderBy					query		string		false	"field to order by; valid values: relevance, name, createdAt, updatedAt, assetId, purchasePrice, knownPurchasePrice, estimatedMarketValue, location, quantity, insured, archived"
//	@Param		orderDirection			query		string		false	"order direction; valid values: asc, desc. Defaults to desc for createdAt and updatedAt, asc otherwise"
//
//	@Param		attachmentQuery			query		string		false	"Search attachment title, filename or description"
//
//	@Param		attachmentCategory		query		string		false	"Filter by attachment Category"
//	@Param		attachmentDescription	query		string		false	"Filter by attachment Description"
//	@Param		attachmentDateFrom		query		string		false	"Filter by attachment DateFrom"
//	@Param		attachmentDateTo		query		string		false	"Filter by attachment DateTo"
//	@Param		attachmentVersion		query		string		false	"Filter by attachment Version"
//	@Param		attachmentVendor		query		string		false	"Filter by attachment Vendor"
//	@Param		attachmentPlatform		query		string		false	"Filter by attachment Platform"
//	@Param		attachmentOS			query		string		false	"Filter by attachment OS"
//	@Param		attachmentOSVersion		query		string		false	"Filter by attachment OSVersion"
//	@Param		attachmentArchitecture	query		string		false	"Filter by attachment Architecture"
//
//	@Success	200						{object}	repo.EntityListResult
//
//	@Failure	422						{object}	validate.ErrorResponse
//
//	@Router		/v1/entities [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntitiesGetAll() errchain.HandlerFunc {
	return ctrl.entityResults("")
}

func (ctrl *V1Controller) entityResults(projection string) errchain.HandlerFunc {
	extractQuery := func(r *http.Request) repo.EntityQuery {
		params := r.URL.Query()

		filterFieldItems := func(raw []string) []repo.FieldQuery {
			return lo.FilterMap(raw, func(v string, _ int) (repo.FieldQuery, bool) {
				parts := strings.SplitN(v, "=", 2)
				if len(parts) != 2 {
					return repo.FieldQuery{}, false
				}
				return repo.FieldQuery{
					Name:  parts[0],
					Value: parts[1],
				}, true
			})
		}

		v := repo.EntityQuery{
			AttachmentQuery:        params.Get("attachmentQuery"),
			AttachmentCategory:     params.Get("attachmentCategory"),
			AttachmentDescription:  params.Get("attachmentDescription"),
			AttachmentDateFrom:     params.Get("attachmentDateFrom"),
			AttachmentDateTo:       params.Get("attachmentDateTo"),
			AttachmentVersion:      params.Get("attachmentVersion"),
			AttachmentVendor:       params.Get("attachmentVendor"),
			AttachmentPlatform:     params.Get("attachmentPlatform"),
			AttachmentOS:           params.Get("attachmentOS"),
			AttachmentOSVersion:    params.Get("attachmentOSVersion"),
			AttachmentArchitecture: params.Get("attachmentArchitecture"),
			Page:                   queryIntOrNegativeOne(params.Get("page")),
			PageSize:               queryIntOrNegativeOne(params.Get("pageSize")),
			Search:                 params.Get("q"),
			ParentIDs:              queryUUIDList(params, "parentIds"),
			ParentItemIDs:          queryUUIDList(params, "parentItemIds"),
			EntityTypeIDs:          queryEntityTypeIDs(params),
			TagIDs:                 queryUUIDList(params, "tags"),
			NegateTags:             queryBool(params.Get("negateTags")),
			MatchAllTags:           queryBool(params.Get("matchAllTags")),
			OnlyWithoutPhoto:       queryBool(params.Get("onlyWithoutPhoto")),
			OnlyWithPhoto:          queryBool(params.Get("onlyWithPhoto")),
			IncludeArchived:        queryBool(params.Get("includeArchived")),
			OnlyArchived:           queryBool(params.Get("onlyArchived")),
			Fields:                 filterFieldItems(params["fields"]),
			ProductBarcodes:        params["productBarcode"],
			NameBefore:             params.Get("nameBefore"),
			OrderBy:                params.Get("orderBy"),
			OrderDirection:         params.Get("orderDirection"),
		}

		// Parse isLocation filter: "true" = locations only, "false" = items only, absent = default (items only)
		if isLocStr := params.Get("isLocation"); isLocStr != "" {
			isLoc := queryBool(isLocStr)
			v.IsLocation = &isLoc
		}

		v.FilterChildren = queryBool(params.Get("filterChildren"))
		v.Insured = queryOptionalBool(params.Get("insured"))

		return v
	}

	return func(w http.ResponseWriter, r *http.Request) error {
		query := extractQuery(r)
		if err := entityPage(r, &query, projection); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		if err := applyAssetSearch(r.Method, &query); err != nil {
			return err
		}
		if r.Method == http.MethodPost {
			if !ctrl.repo.Entities.GroupImageSearchEnabled(r.Context(), services.NewContext(r.Context()).GID) {
				return validate.NewRequestError(repo.ErrImageSearchDisabled, http.StatusNotFound)
			}
			r.Body = http.MaxBytesReader(w, r.Body, embed.MaxImageBytes+65536)
			if err := r.ParseMultipartForm(embed.MaxImageBytes + 65536); err != nil {
				return validate.NewRequestError(errors.New("invalid or oversized image upload"), http.StatusBadRequest)
			}
			if r.MultipartForm != nil {
				defer func() { _ = r.MultipartForm.RemoveAll() }()
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				return validate.NewRequestError(errors.New("image file required"), http.StatusBadRequest)
			}
			defer func() { _ = file.Close() }()
			data, err := io.ReadAll(io.LimitReader(file, embed.MaxImageBytes+1))
			if err != nil || len(data) > embed.MaxImageBytes {
				return validate.NewRequestError(errors.New("image exceeds 8 MiB"), http.StatusBadRequest)
			}
			if _, err = (embed.LocalImageProvider{}).EmbedImage(r.Context(), data); err != nil {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			if roi := r.FormValue("roi"); roi != "" {
				parts := strings.Split(roi, ",")
				if len(parts) != 4 {
					return validate.NewRequestError(errors.New("roi must be normalized x,y,width,height"), http.StatusBadRequest)
				}
				coords := make([]float64, 4)
				for i, p := range parts {
					coords[i], err = strconv.ParseFloat(p, 64)
					if err != nil {
						return validate.NewRequestError(errors.New("invalid roi"), http.StatusBadRequest)
					}
				}
				data, err = embed.CropImage(data, embed.Region{X: coords[0], Y: coords[1], Width: coords[2], Height: coords[3]})
				if err != nil {
					return validate.NewRequestError(err, http.StatusBadRequest)
				}
			}
			query.ImageQuery = data
			query.Search = ""
			query.OrderBy = "relevance"
		}
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntitiesGetAll",
			attribute.Int("query.search.length", len(query.Search)),
			attribute.Int("query.page", query.Page),
			attribute.Int("query.page_size", query.PageSize),
			attribute.Int("query.tag_ids.count", len(query.TagIDs)),
			attribute.Int("query.parent_ids.count", len(query.ParentIDs)),
			attribute.Int("query.entity_type_ids.count", len(query.EntityTypeIDs)),
			attribute.Int("query.fields.count", len(query.Fields)),
			attribute.Bool("query.include_archived", query.IncludeArchived),
			attribute.Bool("query.filter_children", query.FilterChildren),
			attribute.Bool("query.only_with_photo", query.OnlyWithPhoto),
			attribute.Bool("query.only_without_photo", query.OnlyWithoutPhoto),
			attribute.String("query.order_by", query.OrderBy),
			attribute.String("query.order_direction", query.OrderDirection),
			attribute.Bool("query.is_location.set", query.IsLocation != nil),
			attribute.Bool("query.is_location.value", query.IsLocation != nil && *query.IsLocation),
			attribute.Bool("query.asset_id.set", !query.AssetID.Nil()),
		)
		defer span.End()

		ctx := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))

		if projection != "" {
			return ctrl.writeEntityProjection(w, r, ctx.GID, query, projection)
		}
		if r.URL.Query().Get("allPagesValue") == "true" {
			result, err := ctrl.repo.Entities.QueryByGroupWithValue(ctx, ctx.GID, query)
			if err == nil {
				return server.JSON(w, http.StatusOK, result)
			}
			return entityResultsError(w, span, err)
		}
		items, err := ctrl.repo.Entities.QueryByGroup(ctx, ctx.GID, query)
		if err != nil {
			return entityResultsError(w, span, err)
		}

		_, totalSpan := startEntityCtrlSpan(spanCtx, "controller.V1.HandleEntitiesGetAll.totalPrice",
			attribute.Int("items.count", len(items.Items)))
		totalPrice, known := repo.OwnedValue(items.Items)
		totalSpan.SetAttributes(attribute.Float64("total_price", totalPrice))
		totalSpan.End()

		span.SetAttributes(
			attribute.Int("response.items.count", len(items.Items)),
			attribute.Int("response.total", items.Total),
			attribute.Float64("response.total_price", totalPrice),
		)

		return server.JSON(w, http.StatusOK, repo.EntityListResult{
			PaginationResult: items,
			TotalPrice:       totalPrice,
			TotalPriceKnown:  known,
		})
	}
}

func entityResultsError(w http.ResponseWriter, span trace.Span, err error) error {
	if errors.Is(err, repo.ErrInvalidAttachmentDetails) {
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	}
	if errors.Is(err, repo.ErrImageSearchBusy) {
		return validate.NewRequestError(err, http.StatusTooManyRequests)
	}
	if errors.Is(err, sql.ErrNoRows) {
		span.SetAttributes(attribute.Int("response.items.count", 0))
		return server.JSON(w, http.StatusOK, repo.PaginationResult[repo.EntitySummary]{
			Items: []repo.EntitySummary{},
		})
	}
	recordCtrlSpanError(span, err)
	log.Err(err).Msg("failed to get entities")
	return validate.NewRequestError(err, http.StatusInternalServerError)
}

// HandleEntityFullPath godoc
//
//	@Summary	Get the full path of an entity
//	@Tags		Entities
//	@Produce	json
//	@Param		id	path		string	true	"Entity ID"
//	@Success	200	{object}	[]repo.EntityPath
//	@Failure	404	{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/path [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityFullPath() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) ([]repo.EntityPath, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityFullPath",
			attribute.String("entity.id", ID.String()))
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		out, err := ctrl.repo.Entities.PathForEntity(auth, auth.GID, ID)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		if len(out) == 0 {
			return nil, validate.NewRequestError(errors.New("item not found"), http.StatusNotFound)
		}
		span.SetAttributes(attribute.Int("path.depth", len(out)))
		return out, nil
	}

	return adapters.CommandID("id", fn, http.StatusOK)
}

// HandleEntitiesCreate godoc
//
//	@Summary	Create Entity
//	@Tags		Entities
//	@Produce	json
//	@Param		payload	body		repo.EntityCreate	true	"Entity Data"
//	@Success	201		{object}	repo.EntityOut
//	@Router		/v1/entities [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntitiesCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, body repo.EntityCreate) (repo.EntityOut, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntitiesCreate",
			attribute.String("entity.name", body.Name),
			attribute.Float64("entity.quantity", body.Quantity),
			attribute.Bool("entity.parent_id.set", body.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", body.EntityTypeID != uuid.Nil),
			attribute.Int("entity.tags.count", len(body.TagIDs)),
		)
		defer span.End()

		ctx := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))
		out, err := ctrl.svc.Entities.Create(ctx, body)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		span.SetAttributes(attribute.String("entity.id", out.ID.String()))
		return out, nil
	}

	return adapters.Action(fn, http.StatusCreated)
}

// HandleEntityGet godoc
//
//	@Summary	Get Entity
//	@Tags		Entities
//	@Produce	json
//	@Param		id	path		string	true	"Entity ID"
//	@Success	200	{object}	repo.EntityOut
//	@Router		/v1/entities/{id} [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityGet() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (repo.EntityOut, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityGet",
			attribute.String("entity.id", ID.String()))
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		out, err := ctrl.repo.Entities.GetOneByGroup(auth, auth.GID, ID)
		if err != nil {
			recordCtrlSpanError(span, err)
		}
		if r.URL.Query().Get("inventoryOnly") == "1" {
			out.SerialNumber = ""
		}
		return out, err
	}

	return adapters.CommandID("id", fn, http.StatusOK)
}

// HandleEntityDelete godoc
//
//	@Summary	Delete Entity
//	@Tags		Entities
//	@Produce	json
//	@Param		id						path	string	true	"Entity ID"
//	@Param		confirmCableLinks		query	string	false	"Current cable deletion preview confirmation"
//	@Param		confirmGarageHistory	query	bool	false	"Confirm permanent deletion of Garage history"
//	@Success	204
//	@Failure	409	{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityDelete() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (any, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityDelete",
			attribute.String("entity.id", ID.String()))
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		confirmed := r.URL.Query().Get("confirmGarageHistory") == "true"
		err := ctrl.repo.Entities.DeleteWithConfirmation(auth, auth.GID, ID, confirmed, r.URL.Query().Get("confirmCableLinks"))
		if conflict := inventoryConflict(err); conflict != nil {
			err = conflict
		}
		if err != nil {
			recordCtrlSpanError(span, err)
		}
		return nil, err
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleEntityDeletionPreview godoc
//
//	@Summary	Preview dependent history before removing an entity
//	@Tags		Entities
//	@Produce	json
//	@Param		id	path		string	true	"Entity ID"
//	@Success	200	{object}	repo.EntityDeletionPreview
//	@Router		/v1/entities/{id}/deletion-preview [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityDeletionPreview() errchain.HandlerFunc {
	handle := adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.EntityDeletionPreview, error) {
		auth := services.NewContext(r.Context())
		out, err := ctrl.repo.Entities.DeletionPreview(auth, auth.GID, id)
		if conflict := inventoryConflict(err); conflict != nil {
			return out, conflict
		}
		return out, err
	}, http.StatusOK)
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "private, no-store")
		return handle(w, r)
	}
}

// HandleEntityUpdate godoc
//
//	@Summary		Update Entity
//	@Description	Send a complete update payload. A name-only PUT can cause data loss.
//	@Description	Omitting fields or tagIds removes all custom fields or tags, respectively.
//	@Description	Keep each existing custom field's id. Omitting assetId resets the asset ID.
//	@Description	Omitting parentId can unparent the entity. Omitting entityTypeId keeps its current type.
//	@Tags			Entities
//	@Produce		json
//	@Param			id		path		string				true	"Entity ID"
//	@Param			payload	body		repo.EntityUpdate	true	"Entity Data"
//	@Success		200		{object}	repo.EntityOut
//	@Failure		409		{object}	validate.ErrorResponse
//	@Router			/v1/entities/{id} [PUT]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntityUpdate() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, body repo.EntityUpdate) (repo.EntityOut, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityUpdate",
			attribute.String("entity.id", ID.String()),
			attribute.String("entity.name", body.Name),
			attribute.Float64("entity.quantity", body.Quantity),
			attribute.Bool("entity.archived", body.Archived),
			attribute.Bool("entity.parent_id.set", body.ParentID != uuid.Nil),
			attribute.Int("entity.tags.count", len(body.TagIDs)),
			attribute.Int("entity.fields.count", len(body.Fields)),
			attribute.Bool("entity.sync_child_locations", body.SyncChildEntityLocations),
		)
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))

		clientRefs := make(map[uuid.UUID]struct{})
		for _, field := range body.Fields {
			if field.ClientRef == nil || field.ID != uuid.Nil {
				continue
			}
			ref := *field.ClientRef
			if _, duplicate := clientRefs[ref]; duplicate || ref == uuid.Nil {
				return repo.EntityOut{}, validate.NewRequestError(errors.New("each new field must have a distinct nonzero clientRef"), http.StatusBadRequest)
			}
			clientRefs[ref] = struct{}{}
		}
		body.ID = ID
		out, err := ctrl.repo.Entities.UpdateByGroup(auth, auth.GID, body)
		if err != nil {
			if conflict := inventoryConflict(err); conflict != nil {
				return repo.EntityOut{}, conflict
			}
			recordCtrlSpanError(span, err)
		}
		return out, err
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleEntityPatch godoc
//
//	@Summary		Patch Entity
//	@Description	Update quantity, parentId, locationId, entityTypeId or tagIds.
//	@Description	PATCH leaves custom fields untouched. To rename an entity, change its
//	@Description	purchase price or edit custom fields, use GET followed by a complete PUT.
//	@Tags			Entities
//	@Produce		json
//	@Param			id		path		string				true	"Entity ID"
//	@Param			payload	body		repo.EntityPatch	true	"Entity Data"
//	@Success		200		{object}	repo.EntityOut
//	@Failure		409		{object}	validate.ErrorResponse
//	@Router			/v1/entities/{id} [Patch]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntityPatch() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, body repo.EntityPatch) (repo.EntityOut, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityPatch",
			attribute.String("entity.id", ID.String()),
			attribute.Bool("patch.import_ref.set", body.ImportRef != nil),
			attribute.Bool("patch.quantity.set", body.Quantity != nil),
			attribute.Bool("patch.parent_id.set", body.ParentID != uuid.Nil),
			attribute.Bool("patch.entity_type_id.set", body.EntityTypeID != uuid.Nil),
			attribute.Bool("patch.tag_ids.set", body.TagIDs != nil),
			attribute.Bool("patch.archived.set", body.Archived != nil),
		)
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))

		body.ID = ID
		err := ctrl.repo.Entities.Patch(auth, auth.GID, ID, body)
		if err != nil {
			if conflict := inventoryConflict(err); conflict != nil {
				return repo.EntityOut{}, conflict
			}
			recordCtrlSpanError(span, err)
			return repo.EntityOut{}, err
		}

		out, err := ctrl.repo.Entities.GetOneByGroup(auth, auth.GID, ID)
		if err != nil {
			recordCtrlSpanError(span, err)
		}
		if r.URL.Query().Get("inventoryOnly") == "1" {
			out.SerialNumber = ""
		}
		return out, err
	}

	return adapters.ActionID("id", fn, http.StatusOK)
}

// HandleEntityAIDescriptionClear godoc
//
//	@Summary		Clear AI Description
//	@Description	Removes the description enrichment wrote for an item. The field cannot be edited, only cleared.
//	@Tags			Entities
//	@Param			id	path	string	true	"Entity ID"
//	@Success		204
//	@Router			/v1/entities/{id}/ai-description [DELETE]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntityAIDescriptionClear() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID) (any, error) {
		auth := services.NewContext(r.Context())
		return nil, ctrl.repo.Entities.ClearAIDescription(auth, auth.GID, ID)
	}

	return adapters.CommandID("id", fn, http.StatusNoContent)
}

// HandleEntityDuplicate godoc
//
//	@Summary	Duplicate Entity
//	@Tags		Entities
//	@Produce	json
//	@Param		id		path		string					true	"Entity ID"
//	@Param		payload	body		repo.DuplicateOptions	true	"Duplicate Options"
//	@Success	201		{object}	repo.EntityOut
//	@Router		/v1/entities/{id}/duplicate [POST]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityDuplicate() errchain.HandlerFunc {
	fn := func(r *http.Request, ID uuid.UUID, options repo.DuplicateOptions) (repo.EntityOut, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityDuplicate",
			attribute.String("entity.source_id", ID.String()),
			attribute.Bool("options.copy_maintenance", options.CopyMaintenance),
			attribute.Bool("options.copy_attachments", options.CopyAttachments),
			attribute.Bool("options.copy_custom_fields", options.CopyCustomFields),
		)
		defer span.End()

		ctx := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))
		out, err := ctrl.svc.Entities.Duplicate(ctx, ctx.GID, ID, options)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		span.SetAttributes(attribute.String("entity.id", out.ID.String()))
		return out, nil
	}

	return adapters.ActionID("id", fn, http.StatusCreated)
}

// HandleGetAllCustomFieldNames godoc
//
//	@Summary	Get All Custom Field Names
//	@Tags		Entities
//	@Produce	json
//	@Success	200	{array}	string
//	@Router		/v1/entities/fields [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGetAllCustomFieldNames() errchain.HandlerFunc {
	fn := func(r *http.Request) ([]string, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleGetAllCustomFieldNames")
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		out, err := ctrl.repo.Entities.GetAllCustomFieldNames(auth, auth.GID)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		span.SetAttributes(attribute.Int("names.count", len(out)))
		return out, nil
	}

	return adapters.Command(fn, http.StatusOK)
}

// HandleGetAllCustomFieldValues godoc
//
//	@Summary	Get All Custom Field Values
//	@Tags		Entities
//	@Produce	json
//	@Param		field	query	string	true	"Field name"
//	@Success	200		{array}	string
//	@Router		/v1/entities/fields/values [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleGetAllCustomFieldValues() errchain.HandlerFunc {
	type query struct {
		Field string `schema:"field" validate:"required"`
		Live  bool   `schema:"live"` // The client uses this flag to bypass the service worker cache.
	}

	fn := func(r *http.Request, q query) ([]string, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleGetAllCustomFieldValues",
			attribute.String("field.name", q.Field))
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		out, err := ctrl.repo.Entities.GetAllCustomFieldValues(auth, auth.GID, q.Field)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		span.SetAttributes(attribute.Int("values.count", len(out)))
		return out, nil
	}

	return adapters.Query(fn, http.StatusOK)
}

// HandleEntitiesImport godoc
//
//	@Summary	Import Entities
//	@Tags		Entities
//	@Accept		multipart/form-data
//	@Produce	json
//	@Success	204
//	@Param		csv	formData	file	true	"CSV file to upload"
//	@Failure	409	{object}	validate.ErrorResponse
//	@Router		/v1/entities/import [Post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntitiesImport() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntitiesImport")
		defer span.End()

		allowSlowUpload(w, r)
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		_, parseSpan := startEntityCtrlSpan(spanCtx, "controller.V1.HandleEntitiesImport.parseForm")
		err := r.ParseMultipartForm(ctrl.maxParseMemory << 20)
		if err != nil {
			recordCtrlSpanError(parseSpan, err)
			parseSpan.End()
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to parse multipart form")
			return multipartFormError(err)
		}

		file, _, err := r.FormFile("csv")
		if err != nil {
			recordCtrlSpanError(parseSpan, err)
			parseSpan.End()
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to get file from form")
			if errors.Is(err, http.ErrMissingFile) {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			return err
		}
		parseSpan.End()
		defer func() { _ = file.Close() }()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))

		count, err := ctrl.svc.Entities.CsvImport(spanCtx, auth.GID, file)
		if err != nil {
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to import entities")
			if conflict := inventoryConflict(err); conflict != nil {
				return conflict
			}
			if errors.Is(err, reporting.ErrInvalidCSV) {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			return err
		}
		span.SetAttributes(attribute.Int("rows.imported.count", count))

		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// HandleLocationTreeQuery godoc
//
//	@Summary	Get Locations Tree
//	@Tags		Entities
//	@Produce	json
//	@Param		withItems	query		bool	false	"include items in response tree"
//	@Success	200			{object}	[]repo.TreeItem
//	@Router		/v1/entities/tree [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleLocationTreeQuery() errchain.HandlerFunc {
	fn := func(r *http.Request, query repo.TreeQuery) ([]repo.TreeItem, error) {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleLocationTreeQuery",
			attribute.Bool("query.with_items", query.WithItems))
		defer span.End()

		auth := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", auth.GID.String()))
		out, err := ctrl.repo.Entities.Tree(auth, auth.GID, query)
		if err != nil {
			recordCtrlSpanError(span, err)
			return out, err
		}
		span.SetAttributes(attribute.Int("tree.roots.count", len(out)))
		return out, nil
	}

	return adapters.Query(fn, http.StatusOK)
}

// HandleEntitiesExport godoc
//
//	@Summary	Export Entities
//	@Tags		Entities
//	@Success	200	{string}	string	"text/csv"
//	@Router		/v1/entities/export [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntitiesExport() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntitiesExport")
		defer span.End()

		ctx := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))

		allowSlowResponse(w, r)
		timestamp := time.Now().Format("2006-01-02_15-04-05")
		filename := fmt.Sprintf("homebox-entities_%s.csv", timestamp)

		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment;filename=%s", filename))

		dst := &exportResponse{Writer: w}
		if err := ctrl.svc.Entities.WriteCSV(spanCtx, ctx.GID, ctrl.appURL(r), dst); err != nil {
			recordCtrlSpanError(span, err)
			if dst.started {
				panic(http.ErrAbortHandler)
			}
			w.Header().Del("Content-Disposition")
			w.Header().Del("Content-Type")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		return nil
	}
}

// HandleImageSearchCapability exposes only the opt-in feature flag.
func (ctrl *V1Controller) HandleImageSearchCapability() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		return server.JSON(w, http.StatusOK, map[string]bool{"enabled": ctrl.repo.Entities.GroupImageSearchEnabled(r.Context(), services.NewContext(r.Context()).GID)})
	}
}

type exportResponse struct {
	io.Writer
	started bool
}

func (w *exportResponse) Write(p []byte) (int, error) {
	w.started = true
	return w.Writer.Write(p)
}
