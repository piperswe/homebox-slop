package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type AttachmentCatalogResponse struct {
	CanManage        bool                          `json:"canManage"`
	Builtins         []attachmentcatalog.Category  `json:"builtins"`
	Groups           []string                      `json:"groups"`
	Custom           []repo.AttachmentCategoryView `json:"custom"`
	Profiles         []attachmentcatalog.Profile   `json:"profiles"`
	DateKinds        []string                      `json:"dateKinds"`
	Platforms        []string                      `json:"platforms"`
	OperatingSystems []string                      `json:"operatingSystems"`
	Architectures    []string                      `json:"architectures"`
}

func attachmentOrganizationError(w http.ResponseWriter, err error) error {
	var conflict *repo.AttachmentConflict
	switch {
	case errors.As(err, &conflict):
		return server.JSON(w, http.StatusConflict, conflict)
	case errors.Is(err, repo.ErrInvalidAttachmentDetails), errors.Is(err, repo.ErrInvalidAttachmentType):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	case errors.Is(err, repo.ErrAttachmentRetry):
		w.Header().Set("Retry-After", "1")
		return validate.NewRequestError(err, http.StatusServiceUnavailable)
	case errors.Is(err, repo.ErrAttachmentReceiptUnavailable), errors.Is(err, repo.ErrAttachmentReferenced):
		return validate.NewRequestError(err, http.StatusConflict)
	case ent.IsNotFound(err), errors.Is(err, repo.ErrInvalidAttachmentReference):
		return attachmentNotFound()
	default:
		return err
	}
}

// HandleAttachmentCatalog lists attachment categories and supported metadata fields.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		archived	query		bool	false	"Include archived custom categories"
//	@Success	200			{object}	AttachmentCatalogResponse
//	@Router		/v1/attachment-categories [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentCatalog() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		custom, err := ctrl.repo.Attachments.Categories(ctx, ctx.GID, r.URL.Query().Get("archived") == "true")
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		canManage := false
		if !services.IsWorkloadIdentityAuth(ctx) && ctx.UID != uuid.Nil {
			canManage, err = ctrl.repo.Groups.IsOwnerOf(ctx, ctx.UID, ctx.GID)
			if err != nil {
				return attachmentOrganizationError(w, err)
			}
		}
		return server.JSON(w, http.StatusOK, AttachmentCatalogResponse{
			CanManage: canManage, Builtins: attachmentcatalog.List(), Groups: attachmentcatalog.Groups, Custom: repo.ViewAttachmentCategories(custom),
			Profiles: attachmentcatalog.Profiles, DateKinds: attachmentcatalog.DateKinds, Platforms: attachmentcatalog.Platforms,
			OperatingSystems: attachmentcatalog.OperatingSystems, Architectures: attachmentcatalog.Architectures,
		})
	}
}

// HandleAttachmentPreferences reads or replaces the caller's picker preferences.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		body	body		repo.AttachmentPreferences	false	"Ordered favorites, hidden categories and current revision"
//	@Success	200		{object}	repo.AttachmentPreferences
//	@Router		/v1/attachment-preferences [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentPreferences() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		if r.Method == http.MethodGet {
			result, err := ctrl.repo.Attachments.Preferences(ctx, ctx.GID, ctx.UID)
			if err != nil {
				return attachmentOrganizationError(w, err)
			}
			return server.JSON(w, http.StatusOK, result)
		}
		var data repo.AttachmentPreferences
		if r.Method == http.MethodDelete {
			revision, err := strconv.Atoi(r.URL.Query().Get("revision"))
			if err != nil || revision < 0 {
				return validate.NewRequestError(errors.New("a nonnegative revision is required"), http.StatusUnprocessableEntity)
			}
			data.Revision = revision
		} else if err := server.Decode(r, &data); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		result, err := ctrl.repo.Attachments.SetPreferences(ctx, ctx.GID, ctx.UID, data)
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		return server.JSON(w, http.StatusOK, result)
	}
}

// HandleAttachmentSuggestions ranks categories for supplied filenames and MIME hints.
//
//	@Tags		Attachments
//	@Accept		json
//	@Produce	json
//	@Param		body	body	[]repo.AttachmentSuggestionInput	true	"Files"
//	@Success	200		{array}	[]repo.AttachmentSuggestion
//	@Router		/v1/attachment-categories/suggestions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentSuggestions() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		var inputs []repo.AttachmentSuggestionInput
		if err := server.Decode(r, &inputs); err != nil || len(inputs) == 0 || len(inputs) > 64 {
			return validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
		}
		userID := ctx.UID
		scopes, delegated := oauth.GrantScopesFromContext(ctx)
		if services.IsWorkloadIdentityAuth(ctx) || (delegated && !oauth.ScopeAllows(scopes, oauth.ScopeAccountRead)) {
			userID = uuid.Nil
		}
		result := make([][]repo.AttachmentSuggestion, 0, len(inputs))
		for _, input := range inputs {
			entry, err := ctrl.repo.Attachments.Suggest(ctx, ctx.GID, userID, input)
			if err != nil {
				return attachmentOrganizationError(w, err)
			}
			result = append(result, entry)
		}
		return server.JSON(w, http.StatusOK, result)
	}
}

// HandleAttachmentCategoryCreate creates a collection-owned custom category.
//
//	@Tags		Attachments
//	@Accept		json
//	@Produce	json
//	@Param		body	body		repo.AttachmentCategoryEdit	true	"Category name and group"
//	@Success	201		{object}	repo.AttachmentCategoryView
//	@Router		/v1/attachment-categories [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentCategoryCreate() errchain.HandlerFunc {
	return ctrl.HandleAttachmentCategory(nil, false)
}

// HandleAttachmentCategory edits a collection-owned custom category.
//
//	@Tags		Attachments
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Category ID"
//	@Param		body	body		repo.AttachmentCategoryEdit	true	"Category changes and current revision"
//	@Success	200		{object}	repo.AttachmentCategoryView
//	@Router		/v1/attachment-categories/{id} [patch]
//	@Router		/v1/attachment-categories/{id}/archive [post]
//	@Router		/v1/attachment-categories/{id}/restore [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentCategory(archived *bool, existing bool) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		id := uuid.Nil
		if existing {
			var err error
			id, err = ctrl.routeID(r)
			if err != nil {
				return err
			}
		}
		var data repo.AttachmentCategoryEdit
		if err := server.Decode(r, &data); err != nil {
			return validate.NewRequestError(err, http.StatusBadRequest)
		}
		if archived != nil && (data.Name != nil || data.Group != nil) {
			return validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
		}
		data.Archived = archived
		result, err := ctrl.repo.Attachments.EditCategory(ctx, ctx.GID, id, data)
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		status := http.StatusOK
		if !existing {
			status = http.StatusCreated
		}
		return server.JSON(w, status, repo.ViewAttachmentCategory(result))
	}
}

// HandleAttachmentDetails returns or updates attachment organization metadata.
//
//	@Tags		Attachments
//	@Accept		json
//	@Produce	json
//	@Param		id				path		string				true	"Entity ID"
//	@Param		attachment_id	path		string				true	"Attachment ID"
//	@Param		body			body		repo.AttachmentEdit	false	"Partial metadata changes and current revision"
//	@Success	200				{object}	repo.AttachmentDetails
//	@Failure	409				{object}	repo.AttachmentConflict
//	@Router		/v1/entities/{id}/attachments/{attachment_id}/metadata [patch]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentDetails() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		id, err := ctrl.routeID(r)
		if err != nil {
			return err
		}
		attachmentID, err := ctrl.routeUUID(r, "attachment_id")
		if err != nil {
			return err
		}
		if r.Method == http.MethodPatch {
			var edit repo.AttachmentEdit
			if err := server.Decode(r, &edit); err != nil {
				return validate.NewRequestError(err, http.StatusBadRequest)
			}
			if edit.ExpectedRevision == nil {
				return validate.NewRequestError(errors.New("expectedRevision is required"), http.StatusUnprocessableEntity)
			}
			if _, err := ctrl.repo.Attachments.EditDetails(ctx, ctx.GID, id, attachmentID, edit); err != nil {
				return attachmentOrganizationError(w, err)
			}
		}
		result, err := ctrl.repo.Attachments.Details(ctx, ctx.GID, id, attachmentID)
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		return server.JSON(w, http.StatusOK, result)
	}
}

// HandleAttachmentsSearch returns authorized attachment matches with category counts.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		query			query		string	false	"Title, filename or description"
//	@Param		category		query		string	false	"Built-in key or custom UUID"
//	@Param		description		query		string	false	"Description substring"
//	@Param		dateFrom		query		string	false	"Earliest date"
//	@Param		dateTo			query		string	false	"Latest date"
//	@Param		version			query		string	false	"Version"
//	@Param		vendor			query		string	false	"Vendor"
//	@Param		platform		query		string	false	"Platform"
//	@Param		os				query		string	false	"OS family"
//	@Param		osVersion		query		string	false	"Exact normalized OS version"
//	@Param		architecture	query		string	false	"Architecture"
//	@Param		offset			query		int		false	"Results to skip"
//	@Param		limit			query		int		false	"Results per page, maximum 100"
//	@Success	200				{object}	repo.AttachmentSearchResult
//	@Router		/v1/attachments/search [get]
//	@Router		/v1/entities/{id}/attachments [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentsSearch(entityScoped bool) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		id := uuid.Nil
		if entityScoped {
			var err error
			id, err = ctrl.routeID(r)
			if err != nil {
				return err
			}
			if _, err := ctrl.repo.Entities.GetOneByGroup(ctx, ctx.GID, id); err != nil {
				return attachmentOrganizationError(w, err)
			}
		}
		q := r.URL.Query()
		parseInt := func(key string) (int, error) {
			if q.Get(key) == "" {
				return 0, nil
			}
			return strconv.Atoi(q.Get(key))
		}
		offset, offsetErr := parseInt("offset")
		limit, limitErr := parseInt("limit")
		if offsetErr != nil || limitErr != nil {
			return validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
		}
		result, err := ctrl.repo.Attachments.Search(ctx, ctx.GID, id, repo.AttachmentSearch{
			Query: q.Get("query"), Category: q.Get("category"), Description: q.Get("description"),
			DateFrom: q.Get("dateFrom"), DateTo: q.Get("dateTo"), Version: q.Get("version"), Vendor: q.Get("vendor"),
			Platform: q.Get("platform"), OS: q.Get("os"), OSVersion: q.Get("osVersion"), Architecture: q.Get("architecture"), Offset: offset, Limit: limit,
		})
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		return server.JSON(w, http.StatusOK, result)
	}
}

// AttachmentCategoryResponse describes the common fields and the fields specific to either category kind.
type AttachmentCategoryResponse struct {
	ID       string `json:"id"`
	Group    string `json:"group"`
	Label    string `json:"label,omitempty"    extensions:"x-omitempty"`
	Heading  string `json:"heading,omitempty"  extensions:"x-omitempty"`
	Name     string `json:"name,omitempty"     extensions:"x-omitempty"`
	Archived *bool  `json:"archived,omitempty" extensions:"x-omitempty"`
	Revision *int   `json:"revision,omitempty" extensions:"x-omitempty"`
}

// HandleAttachmentCategoryGet returns a built-in or collection custom category.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		category	path		string	true	"Built-in key or custom UUID"
//	@Success	200			{object}	AttachmentCategoryResponse
//	@Router		/v1/attachment-categories/{category} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentCategoryGet() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := services.NewContext(r.Context())
		key := chi.URLParam(r, "category")
		if builtin, ok := attachmentcatalog.Get(key); ok {
			return server.JSON(w, http.StatusOK, builtin)
		}
		id, err := uuid.Parse(key)
		if err != nil {
			return attachmentNotFound()
		}
		category, err := ctrl.repo.Attachments.Category(ctx, ctx.GID, id)
		if err != nil {
			return attachmentOrganizationError(w, err)
		}
		return server.JSON(w, http.StatusOK, repo.ViewAttachmentCategory(category))
	}
}

// HandleAttachmentPreferencesGet documents the read-only picker preferences operation.
//
//	@Tags		Attachments
//	@Produce	json
//	@Success	200	{object}	repo.AttachmentPreferences
//	@Router		/v1/attachment-preferences [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentPreferencesGet() errchain.HandlerFunc {
	return ctrl.HandleAttachmentPreferences()
}

// HandleAttachmentDetailsGet documents the read-only attachment metadata operation.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		id				path		string	true	"Entity ID"
//	@Param		attachment_id	path		string	true	"Attachment ID"
//	@Success	200				{object}	repo.AttachmentDetails
//	@Router		/v1/entities/{id}/attachments/{attachment_id}/metadata [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentDetailsGet() errchain.HandlerFunc {
	return ctrl.HandleAttachmentDetails()
}

// HandleAttachmentPreferencesReset clears preferences at the caller's observed revision.
//
//	@Tags		Attachments
//	@Produce	json
//	@Param		revision	query		int	true	"Current preference revision"	minimum(0)
//	@Success	200			{object}	repo.AttachmentPreferences
//	@Failure	409			{object}	repo.AttachmentConflict
//	@Failure	422			{object}	validate.ErrorResponse
//	@Router		/v1/attachment-preferences [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAttachmentPreferencesReset() errchain.HandlerFunc {
	return ctrl.HandleAttachmentPreferences()
}
