package repo

import (
	"context"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentref"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

var ErrInvalidAttachmentReference = attachmentref.ErrInvalid

// ParseExternalAttachmentURL validates the shared format for link attachments.
// These URLs are references for clients and are never fetched by Homebox.
func ParseExternalAttachmentURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	return u, true
}

// RedactExternalAttachmentURL returns the URL suitable for diagnostic attributes and display.
func RedactExternalAttachmentURL(raw string) string {
	u, ok := ParseExternalAttachmentURL(raw)
	if !ok {
		return ""
	}
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

func LocalAttachmentPath(gid uuid.UUID, relativePath, mimeType string) (string, error) {
	return attachmentref.LocalAttachmentPath(gid, relativePath, mimeType)
}

// AttachmentBlobKey is the storage key for bytes accessible to this collection.
func (r *AttachmentRepo) AttachmentBlobKey(gid uuid.UUID, relativePath, mimeType string) (string, error) {
	relativePath, err := LocalAttachmentPath(gid, relativePath, mimeType)
	if err != nil {
		return "", err
	}
	return r.fullPath(relativePath), nil
}

func AttachmentThumbnail(gid uuid.UUID, original *ent.Attachment) (*ent.Attachment, error) {
	return attachmentref.AttachmentThumbnail(gid, original)
}

func WithThumbnailRelationships(q *ent.AttachmentQuery) {
	attachmentref.WithThumbnailRelationships(q)
}

func (r *AttachmentRepo) Get(ctx context.Context, gid uuid.UUID, id uuid.UUID) (*ent.Attachment, error) {
	return r.getScoped(ctx, gid, uuid.Nil, id)
}

// GetForEntity scopes both original and direct thumbnail lookups to the owning
// collection and to the particular item in a download URL.
func (r *AttachmentRepo) GetForEntity(ctx context.Context, gid, entityID, id uuid.UUID) (*ent.Attachment, error) {
	if entityID == uuid.Nil {
		return nil, &ent.NotFoundError{}
	}
	return r.getScoped(ctx, gid, entityID, id)
}

func (r *AttachmentRepo) getScoped(ctx context.Context, gid, entityID, id uuid.UUID) (*ent.Attachment, error) {
	owner := []predicate.Entity{entity.HasGroupWith(group.ID(gid))}
	if entityID != uuid.Nil {
		owner = append(owner, entity.ID(entityID))
	}
	originals := r.db.Attachment.Query().Where(attachment.HasEntityWith(owner...), attachment.TypeNEQ(attachment.TypeThumbnail)).
		WithEntity().WithThumbnail(WithThumbnailRelationships).WithCustomCategory()
	found, err := originals.Clone().Where(attachment.ID(id)).Only(ctx)
	if !ent.IsNotFound(err) {
		return found, err
	}
	parent, err := originals.Where(attachment.HasThumbnailWith(attachment.ID(id))).Only(ctx)
	if err != nil {
		return nil, err
	}
	return AttachmentThumbnail(gid, parent)
}
