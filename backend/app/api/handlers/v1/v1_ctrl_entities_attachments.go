package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"go.opentelemetry.io/otel/attribute"

	"gocloud.dev/blob"
	_ "gocloud.dev/blob/azureblob"
	_ "gocloud.dev/blob/fileblob"
	_ "gocloud.dev/blob/gcsblob"
	_ "gocloud.dev/blob/memblob"
	_ "gocloud.dev/blob/s3blob"
)

// HandleEntityAttachmentCreate godoc
//
//	@Summary	Create Entity Attachment
//	@Tags		Entities Attachments
//	@Accept		multipart/form-data
//	@Produce	json
//	@Param		id		path		string	true	"Entity ID"
//	@Param		file	formData	file	true	"File attachment"
//	@Param		type	formData	string	false	"Type of file"
//	@Param		primary	formData	bool	false	"Is this the primary attachment"
//	@Param		name	formData	string	false	"name of the file including extension"
//	@Failure	422		{object}	validate.ErrorResponse
//	@Failure	404		{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/attachments [POST]
//
//	@Param		filename			formData	string	false	"Original filename; takes precedence over name"
//	@Param		title				formData	string	false	"Separate display title"
//	@Param		deduplicate			formData	bool	false	"Reuse an identical attachment on this entity; defaults to false"
//	@Param		idempotencyKey		formData	string	false	"Retry key for this upload"
//
//	@Param		customCategoryId	formData	string	false	"Custom category UUID"
//
//	@Param		details				formData	string	false	"JSON attachment metadata"
//	@Success	200					{object}	services.AttachmentUploadResponse
//	@Success	201					{object}	services.AttachmentUploadResponse
//	@Header		201					{string}	X-Homebox-Attachment-ID	"UUID of the newly created attachment"
//	@Failure	409					{object}	repo.AttachmentUploadOutcome
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityAttachmentCreate() errchain.HandlerFunc {
	return ctrl.handleAttachmentFileMutation(false)
}

// HandleEntityAttachmentReplace replaces an attachment's original bytes.
//
//	@Tags		Attachments
//	@Accept		multipart/form-data
//	@Produce	json
//	@Param		id				path		string	true	"Entity ID"
//	@Param		attachment_id	path		string	true	"Attachment ID"
//	@Param		file			formData	file	true	"Replacement bytes"
//	@Param		replacement		formData	string	true	"JSON replacement decisions and expected revision"
//	@Success	201				{object}	repo.AttachmentReplacementResult
//	@Failure	409				{object}	repo.AttachmentConflict
//	@Router		/v1/entities/{id}/attachments/{attachment_id}/replacement [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityAttachmentReplace() errchain.HandlerFunc {
	return ctrl.handleAttachmentFileMutation(true)
}

//nolint:gocyclo // Keep multipart limits, cleanup, and upload or replacement response handling together.
func (ctrl *V1Controller) handleAttachmentFileMutation(replace bool) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityAttachmentCreate")
		defer span.End()

		allowSlowUpload(w, r)

		_, parseSpan := startEntityCtrlSpan(spanCtx, "controller.V1.HandleEntityAttachmentCreate.parseForm")
		// ParseMultipartForm may populate MultipartForm even on a query parse error.
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		// The request middleware allows an extra MiB for multipart framing.
		// Keep the in-memory file budget independent of the upload limit.
		err := r.ParseMultipartForm(min(max(ctrl.maxParseMemory, 0), 4) << 20)
		if err != nil {
			recordCtrlSpanError(parseSpan, err)
			parseSpan.End()
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to parse multipart form")
			return multipartFormError(err)
		}

		errs := validate.NewFieldErrors()

		file, header, err := r.FormFile("file")
		if err != nil {
			switch {
			case errors.Is(err, http.ErrMissingFile):
				log.Debug().Msg("file for attachment is missing")
				errs = errs.Append("file", "file is required")
			default:
				recordCtrlSpanError(parseSpan, err)
				parseSpan.End()
				recordCtrlSpanError(span, err)
				log.Err(err).Msg("failed to get file from form")
				return validate.NewRequestError(err, http.StatusInternalServerError)
			}
		}

		if file != nil {
			defer func() { _ = file.Close() }()
			if limit := ctrl.maxUploadSize; limit > 0 && limit <= math.MaxInt64>>20 && header.Size > limit<<20 {
				parseSpan.End()
				return multipartFormError(&http.MaxBytesError{Limit: limit << 20})
			}
		}
		filename := r.FormValue("filename")
		explicitFilename := filename != ""
		if filename == "" {
			filename = r.FormValue("name")
		}
		if filename == "" && header != nil && !replace {
			filename = header.Filename
		}
		attachmentName, nameErr := attachmentcatalog.Filename(filename)
		if nameErr != nil && (!replace || filename != "") {
			errs = errs.Append("filename", "a valid filename is required")
		}
		parseSpan.End()

		if !errs.Nil() {
			span.SetAttributes(attribute.String("response.status", "validation_error"))
			return server.JSON(w, http.StatusUnprocessableEntity, errs)
		}

		var edit repo.AttachmentEdit
		if raw := r.FormValue("details"); raw != "" {
			if err := json.Unmarshal([]byte(raw), &edit); err != nil {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
		}
		if _, present := r.MultipartForm.Value["title"]; present {
			title := r.FormValue("title")
			edit.Title = repo.OptionalAttachmentField[string]{Present: true, Value: &title}
		}
		if raw := r.FormValue("customCategoryId"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
			if edit.CustomCategoryID.Present && (edit.CustomCategoryID.Value == nil || *edit.CustomCategoryID.Value != id) {
				return validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
			}
			edit.CustomCategoryID = repo.OptionalAttachmentField[uuid.UUID]{Present: true, Value: &id}
		}
		attachmentType := r.FormValue("type")
		if attachmentType != "" {
			if edit.Type.Present && (edit.Type.Value == nil || *edit.Type.Value != attachmentType) {
				return validate.NewRequestError(repo.ErrInvalidAttachmentType, http.StatusUnprocessableEntity)
			}
			edit.Type = repo.OptionalAttachmentField[string]{Present: true, Value: &attachmentType}
		} else if edit.Type.Value != nil {
			attachmentType = *edit.Type.Value
		}
		if attachmentType == "" {
			switch {
			case edit.CustomCategoryID.Value != nil:
				attachmentType = attachment.TypeAttachment.String()
			default:
				attachmentType = string(repo.InferUploadAttachmentType(attachmentName))
			}
		}
		primary := false
		if edit.Primary != nil {
			primary = *edit.Primary
		}
		if raw := r.FormValue("primary"); raw != "" {
			primary, err = strconv.ParseBool(raw)
			if err != nil {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
			edit.Primary = &primary
		}
		deduplicate := false
		if raw := r.FormValue("deduplicate"); raw != "" {
			deduplicate, err = strconv.ParseBool(raw)
			if err != nil {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
		}
		id, err := ctrl.routeID(r)
		if err != nil {
			recordCtrlSpanError(span, err)
			return err
		}

		span.SetAttributes(
			attribute.String("entity.id", id.String()),
			attribute.String("attachment.name", attachmentName),
			attribute.String("attachment.type", attachmentType),
			attribute.Bool("attachment.primary", primary),
		)

		ctx := services.NewContext(spanCtx)
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))

		if replace {
			attachmentID, err := ctrl.routeUUID(r, "attachment_id")
			if err != nil {
				return err
			}
			var input repo.AttachmentReplacement
			if err := json.Unmarshal([]byte(r.FormValue("replacement")), &input); err != nil {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
			for _, field := range []string{"details", "title", "customCategoryId", "type", "primary", "deduplicate"} {
				if _, present := r.MultipartForm.Value[field]; present {
					return validate.NewRequestError(fmt.Errorf("%w: set %s in replacement JSON", repo.ErrInvalidAttachmentDetails, field), http.StatusUnprocessableEntity)
				}
			}
			if attachmentName != "" {
				if input.Filename != "" && input.Filename != attachmentName {
					return validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
				}
				input.Filename = attachmentName
			}
			result, err := ctrl.repo.Attachments.ReplaceOrganized(ctx, ctx.GID, id, attachmentID, input, file)
			if err != nil {
				return attachmentOrganizationError(w, err)
			}
			return server.JSON(w, http.StatusCreated, result)
		}
		item, err := ctrl.svc.Entities.AttachmentUpload(ctx, id, attachmentName, attachment.Type(attachmentType), primary, file,
			repo.AttachmentUploadOptions{Deduplicate: deduplicate, Principal: services.AttachmentUploadPrincipal(ctx),
				RequestKey: r.FormValue("idempotencyKey"), Filename: attachmentName, ExplicitFilename: explicitFilename, Edit: edit})
		if err != nil {
			recordCtrlSpanError(span, err)
			return attachmentOrganizationError(w, err)
		}
		if len(item.Differences) != 0 {
			return server.JSON(w, http.StatusConflict, item.AttachmentUploadOutcome)
		}
		status := http.StatusCreated
		if !item.Deduplicated {
			w.Header().Set("X-Homebox-Attachment-ID", item.AttachmentID.String())
		}
		if item.Deduplicated {
			status = http.StatusOK
		}
		return server.JSON(w, status, item)
	}
}

// HandleEntityAttachmentGet godoc
//
//	@Summary	Get Entity Attachment
//	@Tags		Entities Attachments
//	@Produce	application/octet-stream
//	@Param		id				path		string	true	"Entity ID"
//	@Param		attachment_id	path		string	true	"Attachment ID"
//	@Success	200				{file}		file
//	@Failure	404				{object}	validate.ErrorResponse
//	@Failure	422				{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/attachments/{attachment_id} [GET]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityAttachmentGet() errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if r.URL.Query().Get("garagePhoto") == "true" || r.URL.Query().Get("garageEvidence") == "true" {
			w.Header().Set("Cache-Control", "private, no-store")
		}
		return ctrl.handleEntityAttachmentsHandler(w, r)
	}
}

// HandleEntityAttachmentDelete godoc
//
//	@Summary	Delete Entity Attachment
//	@Tags		Entities Attachments
//	@Param		id				path	string	true	"Entity ID"
//	@Param		attachment_id	path	string	true	"Attachment ID"
//	@Success	204
//	@Failure	409	{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/attachments/{attachment_id} [DELETE]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityAttachmentDelete() errchain.HandlerFunc {
	return ctrl.handleEntityAttachmentsHandler
}

// HandleEntityAttachmentUpdate godoc
//
//	@Summary	Update Entity Attachment
//	@Tags		Entities Attachments
//	@Param		id				path		string						true	"Entity ID"
//	@Param		attachment_id	path		string						true	"Attachment ID"
//	@Param		payload			body		repo.ItemAttachmentUpdate	true	"Attachment Update"
//	@Success	200				{object}	repo.EntityOut
//	@Router		/v1/entities/{id}/attachments/{attachment_id} [PUT]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEntityAttachmentUpdate() errchain.HandlerFunc {
	return ctrl.handleEntityAttachmentsHandler
}

func (ctrl *V1Controller) handleEntityAttachmentsHandler(w http.ResponseWriter, r *http.Request) error {
	spanCtx, span := startEntityCtrlSpan(r.Context(), "controller.V1.handleEntityAttachmentsHandler",
		attribute.String("http.method", r.Method))
	defer span.End()

	ID, err := ctrl.routeID(r)
	if err != nil {
		recordCtrlSpanError(span, err)
		return err
	}

	attachmentID, err := ctrl.routeUUID(r, "attachment_id")
	if err != nil {
		recordCtrlSpanError(span, err)
		return err
	}

	span.SetAttributes(
		attribute.String("entity.id", ID.String()),
		attribute.String("attachment.id", attachmentID.String()),
	)

	ctx := services.NewContext(spanCtx)
	span.SetAttributes(attribute.String("group.id", ctx.GID.String()))

	switch r.Method {
	case http.MethodGet:
		getCtx, getSpan := startEntityCtrlSpan(spanCtx, "controller.V1.handleEntityAttachmentsHandler.get")
		defer getSpan.End()

		doc, err := ctrl.repo.Attachments.GetForEntity(getCtx, ctx.GID, ID, attachmentID)
		if err != nil {
			recordCtrlSpanError(getSpan, err)
			recordCtrlSpanError(span, err)
			if ent.IsNotFound(err) || errors.Is(err, repo.ErrInvalidAttachmentReference) {
				return attachmentNotFound()
			}
			log.Err(err).Msg("failed to get attachment path")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		getSpan.SetAttributes(
			attribute.String("attachment.path", doc.Path),
			attribute.String("attachment.mime_type", doc.MimeType),
			attribute.String("attachment.title", doc.Title),
		)

		if repo.IsExternalAttachment(doc.MimeType) {
			parsed, ok := repo.ParseExternalAttachmentURL(doc.Path)
			if !ok {
				err = errors.New("invalid external URL attachment")
				recordCtrlSpanError(getSpan, err)
				recordCtrlSpanError(span, err)
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}

			http.Redirect(w, r, parsed.String(), http.StatusFound)
			return nil
		}

		key, err := ctrl.repo.Attachments.AttachmentBlobKey(ctx.GID, doc.Path, doc.MimeType)
		if err != nil {
			return attachmentNotFound()
		}

		bucketCtx, bucketSpan := startEntityCtrlSpan(getCtx, "controller.V1.handleEntityAttachmentsHandler.openBucket")
		bucket, err := blob.OpenBucket(bucketCtx, ctrl.repo.Attachments.GetConnString())
		if err != nil {
			recordCtrlSpanError(bucketSpan, err)
			bucketSpan.End()
			recordCtrlSpanError(getSpan, err)
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to open bucket")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		bucketSpan.End()
		defer func(bucket *blob.Bucket) {
			err := bucket.Close()
			if err != nil {
				log.Err(err).Msg("failed to close bucket")
			}
		}(bucket)

		readerCtx, readerSpan := startEntityCtrlSpan(getCtx, "controller.V1.handleEntityAttachmentsHandler.openReader")
		file, err := bucket.NewReader(readerCtx, key, nil)
		if err != nil {
			recordCtrlSpanError(readerSpan, err)
			readerSpan.End()
			recordCtrlSpanError(getSpan, err)
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to open file")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}
		readerSpan.End()

		defer func(file *blob.Reader) {
			err := file.Close()
			if err != nil {
				log.Err(err).Msg("failed to close file")
			}
		}(file)

		// Attachments are user-supplied and can be arbitrarily large (videos,
		// scanned manuals). Without this the default 10s write timeout truncates
		// them mid-transfer on slow links.
		allowSlowResponse(w, r)

		disposition := "attachment"
		if doc.Type != attachment.TypeDriver && isSafeInlineType(doc.MimeType) {
			disposition = "inline"
		}
		filename := repo.EffectiveAttachmentFilename(doc)
		w.Header().Set("Content-Disposition", attachmentContentDisposition(disposition, filename))
		// ServeContent otherwise guesses from the title's extension, using a
		// system MIME table that a minimal container may not have.
		if videoType := videoContentType(doc.MimeType, filename); videoType != "" {
			w.Header().Set("Content-Type", videoType)
		} else if disposition == "inline" {
			w.Header().Set("Content-Type", doc.MimeType)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Download-Options", "noopen")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox;")

		_, serveSpan := startEntityCtrlSpan(getCtx, "controller.V1.handleEntityAttachmentsHandler.serveContent",
			attribute.String("attachment.disposition", disposition))
		http.ServeContent(w, r, filename, doc.CreatedAt, file)
		serveSpan.End()
		return nil

	case http.MethodDelete:
		err = ctrl.svc.Entities.AttachmentDeleteForEntity(spanCtx, ctx.GID, ID, attachmentID)
		if conflict := inventoryConflict(err); conflict != nil {
			return conflict
		}
		if err != nil {
			recordCtrlSpanError(span, err)
			if ent.IsNotFound(err) || errors.Is(err, repo.ErrInvalidAttachmentReference) {
				return attachmentNotFound()
			}
			if errors.Is(err, repo.ErrInvalidAttachmentType) {
				return validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
			log.Err(err).Msg("failed to delete attachment")
			return validate.NewRequestError(err, http.StatusInternalServerError)
		}

		return server.JSON(w, http.StatusNoContent, nil)

	case http.MethodPut:
		var attachment repo.ItemAttachmentUpdate
		err = server.Decode(r, &attachment)
		if err != nil {
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to decode attachment")
			return validate.NewRequestError(err, http.StatusBadRequest)
		}

		attachment.ID = attachmentID
		span.SetAttributes(
			attribute.String("attachment.type", attachment.Type),
			attribute.String("attachment.title", attachment.Title),
			attribute.Bool("attachment.primary", attachment.Primary),
		)

		val, err := ctrl.svc.Entities.AttachmentUpdate(ctx, ctx.GID, ID, &attachment)
		if err != nil {
			recordCtrlSpanError(span, err)
			return attachmentOrganizationError(w, err)
		}

		return server.JSON(w, http.StatusOK, val)
	}

	return nil
}

// FormatMediaType encodes filenames according to RFC 2231/5987 (not
// form/query encoding, which represents spaces as literal plus signs).
func attachmentNotFound() error {
	return validate.NewRequestError(errors.New("attachment unavailable"), http.StatusNotFound)
}

func attachmentContentDisposition(disposition, title string) string {
	return mime.FormatMediaType(disposition, map[string]string{"filename": title})
}

// isSafeInlineType returns true if the MIME type is safe to display inline
func isSafeInlineType(mimeType string) bool {
	safeMimeTypes := map[string]bool{
		"image/jpeg":      true,
		"image/jpg":       true,
		"image/png":       true,
		"image/gif":       true,
		"image/webp":      true,
		"image/bmp":       true,
		"image/tiff":      true,
		"image/avif":      true,
		"image/ico":       true,
		"image/x-icon":    true,
		"application/pdf": true, // PDFs are generally safe with proper CSP
	}

	// Check exact match
	if safeMimeTypes[strings.ToLower(mimeType)] {
		return true
	}

	// Block any text/html, application/javascript, image/svg+xml explicitly
	dangerousTypes := []string{
		"text/html",
		"text/xml",
		"application/xhtml",
		"application/xml",
		"application/javascript",
		"text/javascript",
		"image/svg+xml",
		"image/svg",
	}

	lowerMime := strings.ToLower(mimeType)
	for _, dangerous := range dangerousTypes {
		if strings.Contains(lowerMime, dangerous) {
			return false
		}
	}

	return false
}
