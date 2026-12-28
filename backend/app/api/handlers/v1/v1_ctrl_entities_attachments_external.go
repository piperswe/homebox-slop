package v1

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
	"go.opentelemetry.io/otel/attribute"
)

type externalAttachmentRequest struct {
	SourceType     string                               `json:"source_type"`
	ExternalID     string                               `json:"external_id"`
	Title          repo.OptionalAttachmentField[string] `json:"title,omitzero"  swaggertype:"primitive,string"`
	Details        repo.AttachmentEdit                  `json:"details"`
	AttachmentType string                               `json:"attachment_type"`
}

type ExternalAttachmentResponse struct {
	repo.EntityOut
	AttachmentID uuid.UUID `json:"attachmentId"`
}

// HandleEntityAttachmentExternalCreate godoc
//
//	@Summary		Create External Link Attachment
//	@Description	Links an entity to a document or URL in an external system without copying
//				the file into Homebox. The source is identified by source_type.
//	@Tags			Entities Attachments
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string						true	"Entity ID"
//	@Param			payload	body		externalAttachmentRequest	true	"External document reference"
//	@Success		201		{object}	ExternalAttachmentResponse
//	@Failure		400		{object}	validate.ErrorResponse
//	@Failure		404		{object}	validate.ErrorResponse
//
//	@Failure		422		{object}	validate.ErrorResponse
//
//	@Router			/v1/entities/{id}/attachments/external [POST]
//	@Security		Bearer
func (ctrl *V1Controller) HandleEntityAttachmentExternalCreate() errchain.HandlerFunc {
	fn := func(r *http.Request, id uuid.UUID, body externalAttachmentRequest) (ExternalAttachmentResponse, error) {
		_, span := startEntityCtrlSpan(r.Context(), "controller.V1.HandleEntityAttachmentExternalCreate")
		defer span.End()

		body.SourceType = strings.TrimSpace(body.SourceType)
		body.ExternalID = strings.TrimSpace(body.ExternalID)

		if body.SourceType == "" {
			return ExternalAttachmentResponse{}, validate.NewRequestError(
				validate.NewFieldErrors().Append("source_type", "source_type is required"),
				http.StatusBadRequest,
			)
		}
		if body.ExternalID == "" {
			return ExternalAttachmentResponse{}, validate.NewRequestError(
				validate.NewFieldErrors().Append("external_id", "external_id is required"),
				http.StatusBadRequest,
			)
		}
		if _, ok := repo.MimeTypeForSourceType(body.SourceType); !ok {
			return ExternalAttachmentResponse{}, validate.NewRequestError(
				validate.NewFieldErrors().Append("source_type", fmt.Sprintf("unknown source_type %q", body.SourceType)),
				http.StatusBadRequest,
			)
		}
		if body.SourceType == "link" {
			if _, ok := repo.ParseExternalAttachmentURL(body.ExternalID); !ok {
				return ExternalAttachmentResponse{}, validate.NewRequestError(
					validate.NewFieldErrors().Append("external_id", "external_id must be a valid http/https URL"),
					http.StatusBadRequest,
				)
			}
		}

		if body.Title.Present && body.Details.Title.Present {
			return ExternalAttachmentResponse{}, validate.NewRequestError(repo.ErrInvalidAttachmentDetails, http.StatusUnprocessableEntity)
		}
		if body.Details.Title.Present {
			body.Title = body.Details.Title
		}
		title := repo.RedactExternalAttachmentURL(body.ExternalID)
		if body.Title.Present {
			title = ""
			if body.Title.Value != nil {
				title = strings.TrimSpace(*body.Title.Value)
			}
		}

		span.SetAttributes(
			attribute.String("entity.id", id.String()),
			attribute.String("integration.source_type", body.SourceType),
			attribute.String("integration.external_id", repo.RedactExternalAttachmentURL(body.ExternalID)),
		)

		ctx := services.NewContext(r.Context())
		span.SetAttributes(attribute.String("group.id", ctx.GID.String()))

		attType := attachment.Type(strings.TrimSpace(body.AttachmentType))
		if attType != "" && body.Details.Type.Value != nil && strings.TrimSpace(*body.Details.Type.Value) != string(attType) {
			return ExternalAttachmentResponse{}, validate.NewRequestError(repo.ErrInvalidAttachmentType, http.StatusUnprocessableEntity)
		}
		created, err := ctrl.repo.Attachments.CreateOrganizedLink(ctx, ctx.GID, id, body.ExternalID, title, repo.MimeTypeLinkURL, attType, body.Details)
		if err != nil {
			recordCtrlSpanError(span, err)
			log.Err(err).Msg("failed to add external link attachment")
			if ent.IsNotFound(err) || errors.Is(err, repo.ErrInvalidAttachmentReference) {
				return ExternalAttachmentResponse{}, attachmentNotFound()
			}
			if errors.Is(err, repo.ErrInvalidAttachmentType) || errors.Is(err, repo.ErrInvalidAttachmentDetails) {
				return ExternalAttachmentResponse{}, validate.NewRequestError(err, http.StatusUnprocessableEntity)
			}
			return ExternalAttachmentResponse{}, validate.NewRequestError(err, http.StatusInternalServerError)
		}

		entity, err := ctrl.repo.Entities.GetOneByGroup(ctx, ctx.GID, id)
		return ExternalAttachmentResponse{EntityOut: entity, AttachmentID: created.ID}, err
	}

	return adapters.ActionID("id", fn, http.StatusCreated)
}
