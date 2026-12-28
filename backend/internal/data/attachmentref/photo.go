// Package attachmentref validates stored attachment references without fetching their contents.
package attachmentref

import (
	"errors"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
)

var ErrInvalid = errors.New("invalid attachment reference")

func External(mimeType string) bool {
	mediaType, _, _ := strings.Cut(mimeType, ";")
	return strings.EqualFold(strings.TrimSpace(mediaType), "link/url")
}

// LocalAttachmentPath accepts collection-owned document keys, including legacy
// Windows separators. An external reference is never a storage key.
func LocalAttachmentPath(gid uuid.UUID, relativePath, mimeType string) (string, error) {
	if gid == uuid.Nil || External(mimeType) {
		return "", ErrInvalid
	}
	clean := strings.Trim(strings.ReplaceAll(relativePath, "\\", "/"), "/")
	if !strings.HasPrefix(clean, gid.String()+"/documents/") || path.Clean(clean) != clean || strings.ContainsAny(clean, ":\x00") {
		return "", ErrInvalid
	}
	return clean, nil
}

// AttachmentThumbnail checks the actual selected row on an already scoped
// original. The thumbnail edge must be loaded with the target's entity and
// thumbnail edges to verify ownership and allow only the original as a back-link.
func AttachmentThumbnail(gid uuid.UUID, original *ent.Attachment) (*ent.Attachment, error) {
	thumb := original.Edges.Thumbnail
	if thumb == nil || original.Type == attachment.TypeThumbnail ||
		thumb.ID == original.ID || thumb.Type != attachment.TypeThumbnail ||
		thumb.Edges.Entity != nil || (thumb.Edges.Thumbnail != nil && thumb.Edges.Thumbnail.ID != original.ID) {
		return nil, ErrInvalid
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

// PhotoPaths describes the preferred and original storage paths for one photo.
type PhotoPaths struct {
	Primary  string
	Fallback string
}

func PathsForPhoto(gid uuid.UUID, original *ent.Attachment) (PhotoPaths, bool) {
	path, err := LocalAttachmentPath(gid, original.Path, original.MimeType)
	if err != nil {
		return PhotoPaths{}, false
	}
	if thumb, err := AttachmentThumbnail(gid, original); err == nil {
		preferred, _ := LocalAttachmentPath(gid, thumb.Path, thumb.MimeType)
		if preferred != path {
			return PhotoPaths{Primary: preferred, Fallback: path}, true
		}
	}
	return PhotoPaths{Primary: path}, true
}
