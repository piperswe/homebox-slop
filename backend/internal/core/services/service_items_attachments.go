package services

import (
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func (svc *EntityService) AttachmentPath(ctx context.Context, gid uuid.UUID, attachmentID uuid.UUID) (*ent.Attachment, error) {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.AttachmentPath",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("attachment.id", attachmentID.String()),
		))
	defer span.End()

	attachment, err := svc.repo.Attachments.Get(ctx, gid, attachmentID)
	if err != nil {
		recordServiceSpanError(span, err)
		return nil, err
	}

	return attachment, nil
}

func (svc *EntityService) AttachmentUpdate(ctx Context, gid uuid.UUID, entityID uuid.UUID, data *repo.ItemAttachmentUpdate) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.AttachmentUpdate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", entityID.String()),
			attribute.String("attachment.id", data.ID.String()),
			attribute.String("attachment.type", data.Type),
			attribute.String("attachment.title", data.Title),
			attribute.Bool("attachment.primary", data.Primary),
		))
	defer span.End()
	ctx.Context = spanCtx

	updateCtx, updateSpan := entityServiceTracer().Start(spanCtx, "service.EntityService.AttachmentUpdate.update")
	_, err := svc.repo.Attachments.UpdateLegacyMetadata(updateCtx, gid, entityID, *data)
	if err != nil {
		recordServiceSpanError(updateSpan, err)
		updateSpan.End()
		recordServiceSpanError(span, err)
		return repo.EntityOut{}, err
	}
	updateSpan.End()

	out, err := svc.repo.Entities.GetOneByGroup(ctx, ctx.GID, entityID)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

// AttachmentAdd adds an attachment to an entity by creating an entry in the Documents table and linking it to the Attachment
// Table and Entities table. The file provided via the reader is stored on the file system based on the provided
// relative path during construction of the service.
func (svc *EntityService) AttachmentAdd(ctx Context, entityID uuid.UUID, filename string, attachmentType attachment.Type, primary bool, file io.Reader) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.AttachmentAdd",
		trace.WithAttributes(
			attribute.String("group.id", ctx.GID.String()),
			attribute.String("entity.id", entityID.String()),
			attribute.String("attachment.filename", filename),
			attribute.String("attachment.type", attachmentType.String()),
			attribute.Bool("attachment.primary", primary),
		))
	defer span.End()
	ctx.Context = spanCtx

	verifyCtx, verifySpan := entityServiceTracer().Start(spanCtx, "service.EntityService.AttachmentAdd.verifyEntity")
	_, err := svc.repo.Entities.GetOneByGroup(verifyCtx, ctx.GID, entityID)
	if err != nil {
		recordServiceSpanError(verifySpan, err)
		verifySpan.End()
		recordServiceSpanError(span, err)
		return repo.EntityOut{}, err
	}
	verifySpan.End()

	createCtx, createSpan := entityServiceTracer().Start(spanCtx, "service.EntityService.AttachmentAdd.create")
	_, err = svc.repo.Attachments.Create(createCtx, entityID, repo.ItemCreateAttachment{Title: filename, Content: file}, attachmentType, primary)
	if err != nil {
		recordServiceSpanError(createSpan, err)
		createSpan.End()
		recordServiceSpanError(span, err)
		log.Err(err).Msg("failed to create attachment")
		return repo.EntityOut{}, err
	}
	createSpan.End()

	out, err := svc.repo.Entities.GetOneByGroup(ctx, ctx.GID, entityID)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

func (svc *EntityService) AttachmentAddExternalLink(ctx Context, entityID uuid.UUID, sourceType, externalID, title string, attType attachment.Type) (repo.EntityOut, error) {
	spanCtx, span := entityServiceTracer().Start(ctx.Context, "service.EntityService.AttachmentAddExternalLink",
		trace.WithAttributes(
			attribute.String("group.id", ctx.GID.String()),
			attribute.String("entity.id", entityID.String()),
			attribute.String("integration.source_type", sourceType),
			attribute.String("integration.external_id", repo.RedactExternalAttachmentURL(externalID)),
		))
	defer span.End()
	ctx.Context = spanCtx

	mimeType, ok := repo.MimeTypeForSourceType(sourceType)
	if !ok {
		err := fmt.Errorf("unknown source_type %q", sourceType)
		recordServiceSpanError(span, err)
		return repo.EntityOut{}, err
	}

	verifyCtx, verifySpan := entityServiceTracer().Start(spanCtx, "service.EntityService.AttachmentAddExternalLink.verifyEntity")
	_, err := svc.repo.Entities.GetOneByGroup(verifyCtx, ctx.GID, entityID)
	if err != nil {
		recordServiceSpanError(verifySpan, err)
		verifySpan.End()
		recordServiceSpanError(span, err)
		return repo.EntityOut{}, err
	}
	verifySpan.End()

	createCtx, createSpan := entityServiceTracer().Start(spanCtx, "service.EntityService.AttachmentAddExternalLink.create")
	_, err = svc.repo.Attachments.CreateExternalLink(createCtx, entityID, externalID, title, mimeType, attType)
	if err != nil {
		recordServiceSpanError(createSpan, err)
		createSpan.End()
		recordServiceSpanError(span, err)
		log.Err(err).Msg("failed to create external link attachment")
		return repo.EntityOut{}, err
	}
	createSpan.End()

	out, err := svc.repo.Entities.GetOneByGroup(ctx, ctx.GID, entityID)
	if err != nil {
		recordServiceSpanError(span, err)
	}
	return out, err
}

func (svc *EntityService) AttachmentDelete(ctx context.Context, gid uuid.UUID, attachmentID uuid.UUID) error {
	return svc.AttachmentDeleteForEntity(ctx, gid, uuid.Nil, attachmentID)
}

func (svc *EntityService) AttachmentDeleteForEntity(ctx context.Context, gid, entityID, attachmentID uuid.UUID) error {
	ctx, span := entityServiceTracer().Start(ctx, "service.EntityService.AttachmentDelete",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("attachment.id", attachmentID.String()),
		))
	defer span.End()

	err := svc.repo.Attachments.DeleteForEntity(ctx, gid, entityID, attachmentID)
	if err != nil {
		recordServiceSpanError(span, err)
		return err
	}

	return nil
}

type AttachmentUploadResponse struct {
	repo.EntityOut
	repo.AttachmentUploadOutcome
}

func (svc *EntityService) AttachmentUpload(ctx Context, entityID uuid.UUID, filename string, typ attachment.Type,
	primary bool, content io.Reader, options repo.AttachmentUploadOptions,
) (AttachmentUploadResponse, error) {
	_, outcome, err := svc.repo.Attachments.Upload(ctx, ctx.GID, entityID,
		repo.ItemCreateAttachment{Title: filename, Content: content}, typ, primary, options)
	if err != nil {
		return AttachmentUploadResponse{}, err
	}
	entity, err := svc.repo.Entities.GetOneByGroup(ctx, ctx.GID, entityID)
	return AttachmentUploadResponse{EntityOut: entity, AttachmentUploadOutcome: outcome}, err
}
