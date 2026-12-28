package repo

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

var ErrInvalidAttachmentReference = errors.New("invalid attachment reference")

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

// LocalAttachmentPath accepts collection-owned document keys, including legacy
// Windows separators. An external reference is never a storage key.
func LocalAttachmentPath(gid uuid.UUID, relativePath, mimeType string) (string, error) {
	if gid == uuid.Nil || IsExternalAttachment(mimeType) {
		return "", ErrInvalidAttachmentReference
	}
	clean := normalizePath(relativePath)
	if !strings.HasPrefix(clean, gid.String()+"/documents/") || path.Clean(clean) != clean || strings.ContainsAny(clean, ":\x00") {
		return "", ErrInvalidAttachmentReference
	}
	return clean, nil
}

// AttachmentBlobKey is the storage key for bytes accessible to this collection.
func (r *AttachmentRepo) AttachmentBlobKey(gid uuid.UUID, relativePath, mimeType string) (string, error) {
	relativePath, err := LocalAttachmentPath(gid, relativePath, mimeType)
	if err != nil {
		return "", err
	}
	return r.fullPath(relativePath), nil
}

// AttachmentThumbnail checks the actual selected row on an already scoped
// original. The thumbnail edge must be loaded with the target's entity and
// thumbnail edges to verify ownership and allow only the original as a back-link.
func AttachmentThumbnail(gid uuid.UUID, original *ent.Attachment) (*ent.Attachment, error) {
	thumb := original.Edges.Thumbnail
	if thumb == nil || original.Type == attachment.TypeThumbnail ||
		thumb.ID == original.ID || thumb.Type != attachment.TypeThumbnail ||
		thumb.Edges.Entity != nil || (thumb.Edges.Thumbnail != nil && thumb.Edges.Thumbnail.ID != original.ID) {
		return nil, ErrInvalidAttachmentReference
	}
	if _, err := LocalAttachmentPath(gid, original.Path, original.MimeType); err != nil {
		return nil, err
	}
	if _, err := LocalAttachmentPath(gid, thumb.Path, thumb.MimeType); err != nil {
		return nil, err
	}
	return thumb, nil
}

// WithThumbnailRelationships loads the ownership and hierarchy used to
// validate a selected thumbnail.
func WithThumbnailRelationships(q *ent.AttachmentQuery) {
	q.WithEntity().WithThumbnail()
}

func (r *AttachmentRepo) Get(ctx context.Context, gid uuid.UUID, id uuid.UUID) (*ent.Attachment, error) {
	return r.GetForEntity(ctx, gid, uuid.Nil, id)
}

// GetForEntity scopes both original and direct thumbnail lookups to the owning
// collection, and optionally to the particular item in a download URL.
func (r *AttachmentRepo) GetForEntity(ctx context.Context, gid, entityID, id uuid.UUID) (*ent.Attachment, error) {
	owner := []predicate.Entity{entity.HasGroupWith(group.ID(gid))}
	if entityID != uuid.Nil {
		owner = append(owner, entity.ID(entityID))
	}
	originals := r.db.Attachment.Query().Where(attachment.HasEntityWith(owner...), attachment.TypeNEQ(attachment.TypeThumbnail)).
		WithEntity().WithThumbnail(WithThumbnailRelationships)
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
