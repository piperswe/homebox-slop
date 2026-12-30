package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
	"github.com/gen2brain/avif"
	"github.com/gen2brain/heic"
	"github.com/gen2brain/jpegxl"
	"github.com/gen2brain/webp"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"github.com/zeebo/blake3"
	"go.opentelemetry.io/otel"

	"gocloud.dev/blob"
	_ "gocloud.dev/blob/azureblob"
	_ "gocloud.dev/blob/fileblob"
	_ "gocloud.dev/blob/gcsblob"
	_ "gocloud.dev/blob/memblob"
	_ "gocloud.dev/blob/s3blob"

	"gocloud.dev/pubsub"
	_ "gocloud.dev/pubsub/awssnssqs"
	_ "gocloud.dev/pubsub/azuresb"
	_ "gocloud.dev/pubsub/gcppubsub"
	_ "gocloud.dev/pubsub/kafkapubsub"
	_ "gocloud.dev/pubsub/mempubsub"
	_ "gocloud.dev/pubsub/natspubsub"
	_ "gocloud.dev/pubsub/rabbitpubsub"
)

// AttachmentRepo is a repository for Attachments table that links Items to their
// associated files while also specifying the type of the attachment.
type AttachmentRepo struct {
	thumbnails *thumbnailCache
	db         *ent.Client
	storage    config.Storage
	pubSubConn string
	thumbnail  config.Thumbnail
	bus        *eventbus.EventBus
}

func (r *AttachmentRepo) publishAttachmentMutation(gid uuid.UUID) {
	if r.bus != nil && gid != uuid.Nil {
		r.bus.Publish(eventbus.EventAttachmentMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

type (
	ItemAttachment struct {
		CustomCategoryName *string         `json:"customCategoryName"  extensions:"x-nullable"`
		CustomCategoryID   *uuid.UUID      `json:"customCategoryId"    extensions:"x-nullable"`
		Filename           *string         `json:"filename"            extensions:"x-nullable"`
		LegacyFilename     *string         `json:"legacyFilename"      extensions:"x-nullable"`
		Size               *int64          `json:"size"                extensions:"x-nullable"`
		Revision           int             `json:"revision"`
		ID                 uuid.UUID       `json:"id"`
		CreatedAt          time.Time       `json:"createdAt"`
		UpdatedAt          time.Time       `json:"updatedAt"`
		Type               string          `json:"type"`
		Primary            bool            `json:"primary"`
		Path               string          `json:"path"`
		Title              string          `json:"title"`
		MimeType           string          `json:"mimeType,omitempty"`
		Thumbnail          *ent.Attachment `json:"thumbnail,omitempty"`
	}

	ItemAttachmentUpdate struct {
		ID               uuid.UUID                          `json:"-"`
		Type             string                             `json:"type"`
		Title            string                             `json:"title"`
		Primary          bool                               `json:"primary"`
		CustomCategoryID OptionalAttachmentField[uuid.UUID] `json:"customCategoryId,omitzero"  extensions:"x-nullable" swaggertype:"primitive,string"`
		ExpectedRevision *int                               `json:"expectedRevision,omitempty"`
	}

	ItemCreateAttachment struct {
		Title   string    `json:"title"`
		Content io.Reader `json:"content"`
	}
)

const MimeTypeLinkURL = "link/url"

func MimeTypeForSourceType(sourceType string) (string, bool) {
	switch sourceType {
	case "link":
		return MimeTypeLinkURL, true
	default:
		return "", false
	}
}

// IsExternalAttachment identifies records whose path is an external reference.
func IsExternalAttachment(mimeType string) bool { return isExternalLink(mimeType) }

func isExternalLink(mimeType string) bool {
	mediaType, _, _ := strings.Cut(mimeType, ";")
	return strings.EqualFold(strings.TrimSpace(mediaType), MimeTypeLinkURL)
}

func ToItemAttachment(attachment *ent.Attachment) ItemAttachment {
	var categoryName *string
	if category := attachment.Edges.CustomCategory; category != nil {
		categoryName = &category.Name
	}
	var legacyFilename *string
	if attachment.LegacyFilename != nil {
		if name, err := attachmentcatalog.Filename(*attachment.LegacyFilename); err == nil {
			legacyFilename = &name
		}
	}
	return ItemAttachment{
		ID:                 attachment.ID,
		CustomCategoryID:   attachment.CustomCategoryID,
		CustomCategoryName: categoryName,
		Filename:           attachment.Filename,
		LegacyFilename:     legacyFilename,
		Revision:           attachment.Revision,
		Size:               attachment.Size,
		CreatedAt:          attachment.CreatedAt,
		UpdatedAt:          attachment.UpdatedAt,
		Type:               attachment.Type.String(),
		Primary:            attachment.Primary,
		Path:               attachment.Path,
		Title:              attachment.Title,
		MimeType:           attachment.MimeType,
		Thumbnail:          attachment.Edges.Thumbnail,
	}
}

// normalizePath converts backslashes to forward slashes and trims slashes from both ends
// This ensures consistent path separators for blob storage which expects forward slashes
func normalizePath(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	path = strings.Trim(path, "/")

	// Validate against path traversal sequences for defense-in-depth
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			log.Warn().Str("path", path).Msg("path traversal attempt detected")
			return ""
		}
	}

	return path
}

// legacyFlatPathToken is the gocloud fileblob escape sequence for a backslash
// (0x5c). On Windows, pre-v0.22.1 attachment keys built with filepath.Join used
// "\" as the path separator; fileblob escaped that to this token, so files were
// stored as flat names at the bucket root. v0.22.1+ uses "/" so files now live
// in real subdirectories.
const legacyFlatPathToken = "__0x5c__"

// bucketLocalDir returns the absolute on-disk directory backing the fileblob
// bucket, or "" if the storage backend is not a file:// URL.
func (r *AttachmentRepo) bucketLocalDir() (string, error) {
	_, directory, _, err := config.ResolveFileStorage(r.storage.ConnString)
	return directory, err
}

// MigrateLegacyFlatPaths renames attachment files written by older homebox
// versions on Windows from a flat-escaped layout into a real subdirectory
// layout. It is a no-op when the storage backend is not file:// or when no
// matching files are found, so it is safe to run on every startup. Callers
// should gate invocation on runtime.GOOS == "windows" since no other platform
// can produce these files.
func (r *AttachmentRepo) MigrateLegacyFlatPaths() error {
	root, err := r.bucketLocalDir()
	if err != nil {
		return err
	}
	if root == "" {
		return nil
	}
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read bucket root %s: %w", root, err)
	}

	moved, skipped := 0, 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.Contains(name, legacyFlatPathToken) {
			continue
		}

		decoded := strings.ReplaceAll(name, legacyFlatPathToken, string(filepath.Separator))
		oldPath := filepath.Join(root, name)
		newPath := filepath.Join(root, decoded)

		if _, statErr := os.Stat(newPath); statErr == nil {
			log.Warn().Str("source", oldPath).Str("target", newPath).
				Msg("legacy attachment migration: target already exists, leaving source in place")
			skipped++
			continue
		} else if !os.IsNotExist(statErr) {
			log.Err(statErr).Str("target", newPath).Msg("legacy attachment migration: failed to stat target")
			skipped++
			continue
		}

		if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
			log.Err(err).Str("dir", filepath.Dir(newPath)).Msg("legacy attachment migration: failed to create parent directory")
			skipped++
			continue
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			log.Err(err).Str("source", oldPath).Str("target", newPath).Msg("legacy attachment migration: failed to rename file")
			skipped++
			continue
		}
		moved++
	}

	if moved > 0 || skipped > 0 {
		log.Info().Int("moved", moved).Int("skipped", skipped).
			Msg("migrated legacy flat-encoded attachment files")
	}
	return nil
}

func (r *AttachmentRepo) path(gid uuid.UUID, hash string) string {
	// Always use forward slashes for consistency across platforms
	// This ensures paths are stored in the database with forward slashes
	return fmt.Sprintf("%s/documents/%s", gid.String(), hash)
}

func (r *AttachmentRepo) fullPath(relativePath string) string {
	// Normalize path separators to forward slashes for blob storage
	// The blob library expects forward slashes in keys regardless of OS
	normalizedRelativePath := normalizePath(relativePath)

	// Always use forward slashes when joining paths for blob storage
	if r.storage.PrefixPath == "" {
		return normalizedRelativePath
	}
	normalizedPrefix := normalizePath(r.storage.PrefixPath)

	if normalizedPrefix == "" {
		return normalizedRelativePath
	}

	return fmt.Sprintf("%s/%s", normalizedPrefix, normalizedRelativePath)
}

func (r *AttachmentRepo) GetFullPath(relativePath string) string {
	return r.fullPath(relativePath)
}

// ComputeContentPath computes the exact content-addressed relative blob path
// and hex blake3 key used for upload deduplication.
func (r *AttachmentRepo) ComputeContentPath(gid uuid.UUID, content []byte) (string, string) {
	hashOut := make([]byte, 32)
	blake3.DeriveKey(gid.String(), content, hashOut)
	hashHex := fmt.Sprintf("%x", hashOut)
	return r.path(gid, hashHex), hashHex
}

// FindByEntityAndPath returns an existing attachment row on the specified entity
// and group whose stored relative path matches relPath, or nil if none exists.
func (r *AttachmentRepo) FindByEntityAndPath(ctx context.Context, gid, entityID uuid.UUID, relPath string) (*ent.Attachment, error) {
	att, err := r.db.Attachment.Query().
		Where(
			attachment.Path(relPath),
			attachment.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))),
		).
		WithThumbnail().
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return att, nil
}

// ListOriginals loads an entity's attachments with the edges needed to validate thumbnails.
func (r *AttachmentRepo) ListOriginals(ctx context.Context, gid, entityID uuid.UUID) ([]*ent.Attachment, error) {
	item, err := r.db.Entity.Query().Where(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))).
		Select(entity.FieldID).
		WithAttachments(func(q *ent.AttachmentQuery) {
			q.Where(attachment.TypeNEQ(attachment.TypeThumbnail)).WithThumbnail(WithThumbnailRelationships)
		}).Only(ctx)
	if err != nil {
		return nil, err
	}
	return item.Edges.Attachments, nil
}

// ErrInvalidAttachmentType rejects user-facing mutations to internal thumbnails.
var ErrInvalidAttachmentType = errors.New("invalid attachment type")

func validateAttachmentType(typ attachment.Type) error {
	if typ == attachment.TypeThumbnail {
		return ErrInvalidAttachmentType
	}
	if err := attachment.TypeValidator(typ); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAttachmentType, err)
	}
	return nil
}

// ensurePrimaryPhoto preserves the existing primary unless a preferred photo
// is explicitly selected. If there is no primary, choose a deterministic
// fallback, avoiding the explicitly demoted photo when alternatives exist.
// Reconciled photos get a new revision so older full edits cannot undo the choice.
// All callers must hold the attachment storage transaction lock.
func ensurePrimaryPhoto(ctx context.Context, tx *ent.Tx, itemID, preferred, avoid, alreadyRevised uuid.UUID) (bool, error) {
	photos, err := tx.Attachment.Query().
		Where(attachment.HasEntityWith(entity.ID(itemID)), attachment.TypeEQ(attachment.TypePhoto)).
		Order(ent.Desc(attachment.FieldPrimary), ent.Asc(attachment.FieldCreatedAt), ent.Asc(attachment.FieldID)).
		All(ctx)
	if err != nil || len(photos) == 0 {
		return false, err
	}
	selected := photos[0].ID
	for _, photo := range photos {
		if photo.ID == preferred {
			selected = preferred
			break
		}
		if preferred == uuid.Nil && !photos[0].Primary && selected == avoid && photo.ID != avoid {
			selected = photo.ID
		}
	}
	changed := false
	for _, photo := range photos {
		if photo.Primary != (photo.ID == selected) {
			update := tx.Attachment.UpdateOneID(photo.ID).SetPrimary(photo.ID == selected)
			if photo.ID != alreadyRevised {
				update.AddRevision(1)
			}
			if err := update.Exec(ctx); err != nil {
				return false, err
			}
			changed = true
		}
	}
	return changed, nil
}

// UpdateMetadata partially updates an attachment's title, type, and/or primary
// status within the given group and entity, leaving nil fields unchanged.
func (r *AttachmentRepo) UpdateMetadata(ctx context.Context, gid, entityID, id uuid.UUID, title *string, typ *string, primary *bool) (*ent.Attachment, error) {
	return r.editDetails(ctx, gid, entityID, id, AttachmentEdit{
		Title:   OptionalAttachmentField[string]{Present: title != nil, Value: title},
		Type:    OptionalAttachmentField[string]{Present: typ != nil, Value: typ},
		Primary: primary,
	}, true)
}

func (r *AttachmentRepo) UpdateLegacyMetadata(ctx context.Context, gid, entityID uuid.UUID, data ItemAttachmentUpdate) (*ent.Attachment, error) {
	return r.editDetails(ctx, gid, entityID, data.ID, AttachmentEdit{
		Title:   OptionalAttachmentField[string]{Present: true, Value: &data.Title},
		Type:    OptionalAttachmentField[string]{Present: true, Value: &data.Type},
		Primary: &data.Primary, CustomCategoryID: data.CustomCategoryID, ExpectedRevision: data.ExpectedRevision,
	}, true)
}

func (r *AttachmentRepo) GetConnString() string {
	conn, _, _, err := config.ResolveFileStorage(r.storage.ConnString)
	if err != nil {
		log.Err(err).Msg("failed to resolve attachment storage URL")
		return r.storage.ConnString
	}
	return conn
}

func (r *AttachmentRepo) Create(ctx context.Context, itemID uuid.UUID, doc ItemCreateAttachment, typ attachment.Type, primary bool) (*ent.Attachment, error) {
	return r.writeAttachment(ctx, uuid.Nil, itemID, uuid.Nil, doc, typ, primary, nil, nil)
}

// Replace switches the file and attachment row together. A restrictive
// document FK rejects removal of the original before any upload takes place.
func (r *AttachmentRepo) Replace(ctx context.Context, gid, itemID, oldID uuid.UUID, doc ItemCreateAttachment, typ attachment.Type, primary bool) (*ent.Attachment, error) {
	return r.writeAttachment(ctx, gid, itemID, oldID, doc, typ, primary, nil, nil)
}

//nolint:gocyclo // Coordinate staged bytes, deduplication, and replacement under the storage transaction lock.
func (r *AttachmentRepo) writeAttachment(ctx context.Context, gid, itemID, oldID uuid.UUID, doc ItemCreateAttachment, typ attachment.Type, primary bool, opts *AttachmentUploadOptions, outcome *AttachmentUploadOutcome) (*ent.Attachment, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.writeAttachment")
	defer span.End()

	if err := validateAttachmentType(typ); err != nil {
		return nil, err
	}
	initialGroup, err := r.db.Entity.Query().Where(entity.ID(itemID)).QueryGroup().Only(ctx)
	if err != nil {
		return nil, err
	}
	if gid != uuid.Nil && initialGroup.ID != gid {
		return nil, ErrInvalidAttachmentReference
	}
	filename, filenameErr := attachmentcatalog.Filename(doc.Title)
	defaultTitle := filenameErr == nil
	if opts != nil {
		if oldID == uuid.Nil {
			opts.Edit = normalizeNewAttachmentCategory(opts.Edit)
		}
		if err := validateUploadOptions(opts); err != nil {
			return nil, err
		}
		filename, filenameErr = attachmentcatalog.Filename(opts.Filename)
		if filenameErr != nil && (opts.replacementBase == nil || opts.Filename != "") {
			return nil, fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, filenameErr)
		}
		opts.Filename = filename
		doc.Title = strings.TrimSpace(attachmentText("", opts.Edit.Title))
		defaultTitle = doc.Title == ""
		if defaultTitle {
			doc.Title = filename
			if doc.Title == "" && opts.legacyFilename != nil {
				doc.Title, _ = attachmentcatalog.Filename(*opts.legacyFilename)
			}
			if doc.Title == "" {
				doc.Title = "attachment"
			}
		}
		if !attachmentcatalog.ValidText(doc.Title, 255) {
			return nil, ErrInvalidAttachmentDetails
		}
	}
	if oldID != uuid.Nil {
		if err := r.checkReplacementRemovable(ctx, gid, itemID, oldID); err != nil {
			return nil, err
		}
	}

	staged, err := r.stageAttachment(ctx, initialGroup.ID, doc.Content)
	if err != nil {
		return nil, err
	}
	defer func() {
		if staged.token != uuid.Nil {
			r.abandonStagedAttachment(ctx, staged)
		}
	}()

	var hashes map[uuid.UUID]originalDigest
	var fingerprint string
	if opts != nil && opts.RequestKey != "" {
		fingerprint, err = uploadFingerprint(staged, opts, typ, primary)
		if err != nil {
			return nil, err
		}
		row, err := r.replayUploadBeforeMatching(ctx, gid, itemID, opts, fingerprint, staged.sha256, outcome)
		if err != nil || row != nil {
			return row, err
		}
	}
	var tx *ent.Tx
	for attempt := 0; attempt < 3; attempt++ {
		var partial bool
		if opts != nil && opts.Deduplicate {
			hashes, err = r.digestOriginals(ctx, gid, itemID, staged.size)
			partial = errors.Is(err, ErrAttachmentRetry) && len(hashes) > 0
			if err != nil && !partial {
				return nil, err
			}
		}
		ctx = withChangeSet(ctx)
		tx, err = beginStorageMutation(ctx, r.db)
		if err != nil {
			return nil, err
		}
		if opts == nil || !opts.Deduplicate {
			break
		}
		err = saveOriginalDigests(ctx, tx, gid, itemID, staged.size, hashes, partial)
		if err == nil && partial {
			// Commit immutable digest progress so a retry can continue a bounded scan.
			if err := tx.Commit(); err != nil {
				_ = tx.Rollback()
				return nil, err
			}
			return nil, ErrAttachmentRetry
		}
		if err == nil {
			break
		}
		_ = tx.Rollback()
		if !errors.Is(err, ErrAttachmentRetry) || attempt == 2 {
			return nil, err
		}
	}
	defer func() { _ = tx.Rollback() }()
	itemGroup, err := tx.Entity.Query().Where(entity.ID(itemID)).QueryGroup().Only(ctx)
	if err != nil {
		return nil, err
	}
	if initialGroup.ID != itemGroup.ID {
		return nil, ErrInvalidAttachmentReference
	}
	if oldID != uuid.Nil {
		if opts != nil && opts.replacementBase != nil {
			current, err := checkReplacementRevision(ctx, tx, gid, itemID, oldID, opts.replacementBase.Revision)
			if err != nil {
				return nil, err
			}
			if opts.Edit.Primary == nil {
				primary = current.Primary
			}
		}
		if err := removeReplacementTarget(ctx, tx, gid, itemID, oldID); err != nil {
			return nil, err
		}
	}

	var category *uuid.UUID
	if opts != nil {
		receipt, err := uploadReceipt(ctx, tx, gid, itemID, opts)
		if err != nil {
			return nil, err
		}
		if receipt != nil {
			row, err := replayAttachmentUpload(ctx, tx.Attachment, gid, itemID, receipt, fingerprint, staged.sha256, outcome)
			if err != nil {
				return nil, err
			}
			return row, tx.Commit()
		}

		base := opts.replacementBase
		if base == nil {
			base = &ent.Attachment{Type: typ}
		}
		typ, category, err = editedCategory(ctx, tx, gid, base, opts.Edit, false)
		if err != nil {
			return nil, err
		}

		if opts.Deduplicate {
			rows, err := tx.Attachment.Query().Where(comparableAttachment(gid, itemID, staged.size),
				attachment.Sha256EQ(staged.sha256)).Order(ent.Asc(attachment.FieldID)).All(ctx)
			if err != nil {
				return nil, err
			}
			var matched *ent.Attachment
			for _, row := range rows {
				if IsExternalAttachment(row.MimeType) {
					continue
				}
				differences, err := uploadDifferences(ctx, tx, row, opts, category, typ, primary)
				if err != nil {
					return nil, err
				}
				if matched == nil || len(differences) == 0 {
					matched = row
					*outcome = AttachmentUploadOutcome{AttachmentID: row.ID, SHA256: staged.sha256, Deduplicated: true, Differences: differences, OriginalFilenameUnknown: row.Filename == nil}
				}
				if len(differences) == 0 {
					break
				}
			}
			if matched != nil {
				if err := saveUploadReceipt(ctx, tx, gid, itemID, opts, fingerprint, *outcome); err != nil {
					return nil, err
				}
				return matched, tx.Commit()
			}
		}
	}
	bldr := tx.Attachment.Create().SetType(typ).SetEntityID(itemID).SetTitle(doc.Title).
		SetTitleIsDefault(defaultTitle).SetSha256(staged.sha256).SetSize(staged.size)
	if filenameErr == nil {
		bldr.SetFilename(filename)
	}
	if category != nil {
		bldr.SetCustomCategoryID(*category)
	}
	if opts != nil {
		edit := opts.Edit
		bldr.SetNillableLegacyFilename(opts.legacyFilename)
		bldr.SetDescription(attachmentText("", edit.Description)).SetDocumentDate(attachmentText("", edit.Date)).
			SetDateKind(attachmentText("", edit.DateKind)).SetVersion(attachmentText("", edit.Version))
		if edit.Metadata.Value != nil {
			metadata, err := attachmentcatalog.ValidateMetadata(*edit.Metadata.Value)
			if err != nil {
				return nil, err
			}
			bldr.SetMetadata(metadata)
		}
	}
	saved, err := bldr.SetMimeType(staged.ContentType).SetPath(staged.Path).Save(ctx)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		if opts.Edit.Targets.Value != nil {
			if err := setAttachmentTargets(ctx, tx, saved.ID, *opts.Edit.Targets.Value); err != nil {
				return nil, err
			}
		}
		*outcome = AttachmentUploadOutcome{AttachmentID: saved.ID, SHA256: staged.sha256}
		if err := saveUploadReceipt(ctx, tx, gid, itemID, opts, fingerprint, *outcome); err != nil {
			return nil, err
		}
	}
	var preferred uuid.UUID
	if typ == attachment.TypePhoto && primary {
		preferred = saved.ID
	}
	if _, err := ensurePrimaryPhoto(ctx, tx, itemID, preferred, uuid.Nil, saved.ID); err != nil {
		return nil, err
	}
	// Return the primary value chosen in this transaction, including fallback.
	saved, err = tx.Attachment.Get(ctx, saved.ID)
	if err != nil {
		return nil, err
	}
	if err := staged.publish(ctx, tx); err != nil {
		return nil, err
	}
	if err := touchAttachmentOwner(ctx, tx, itemID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	staged.token = uuid.Nil
	r.publishAttachmentMutation(itemGroup.ID)
	if r.thumbnail.Enabled {
		if err := r.enqueueThumbnail(ctx, itemGroup.ID, saved); err != nil {
			// The attachment transaction is committed. A thumbnail can be
			// generated again without retrying the upload.
			log.Warn().Err(err).Stringer("attachment_id", saved.ID).Msg("failed to enqueue thumbnail")
		}
	}
	return saved, nil
}

// Check restrictive document references before uploading. The final
// transaction repeats the same check because references can change meanwhile.
func (r *AttachmentRepo) checkReplacementRemovable(ctx context.Context, gid, itemID, oldID uuid.UUID) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	return removeReplacementTarget(ctx, tx, gid, itemID, oldID)
}

func removeReplacementTarget(ctx context.Context, tx *ent.Tx, gid, itemID, oldID uuid.UUID) error {
	old, err := tx.Attachment.Query().Where(attachment.ID(oldID),
		attachment.HasEntityWith(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)))).WithThumbnail().Only(ctx)
	if err != nil {
		return err
	}
	return deleteAttachmentRows(ctx, tx, gid, []*ent.Attachment{old})
}

func (r *AttachmentRepo) enqueueThumbnail(ctx context.Context, gid uuid.UUID, saved *ent.Attachment) error {
	conn, err := utils.GenerateSubPubConn(r.pubSubConn, "thumbnails")
	if err != nil {
		return err
	}
	topic, err := pubsub.OpenTopic(ctx, conn)
	if err != nil {
		return err
	}
	defer shutdownThumbnailTopic(ctx, conn, topic)
	return topic.Send(ctx, &pubsub.Message{
		Body: []byte(fmt.Sprintf("attachment_created:%s", saved.ID)),
		Metadata: map[string]string{
			"group_id": gid.String(), "attachment_id": saved.ID.String(),
			"title": EffectiveAttachmentFilename(saved), "path": saved.Path,
		},
	})
}

// The mempubsub URL opener caches one shared topic, including the worker's
// copy. Its lifecycle belongs to that worker, not to individual requests.
func shutdownThumbnailTopic(ctx context.Context, conn string, topic *pubsub.Topic) {
	if strings.HasPrefix(conn, "mem://") {
		return
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := topic.Shutdown(shutdownCtx); err != nil {
		log.Warn().Err(err).Msg("failed to shutdown thumbnail topic")
	}
}

// Advance the entity version in the same transaction as attachment metadata,
// ensuring REST and MCP changes are visible to incremental inventory sync.
func touchAttachmentOwner(ctx context.Context, tx *ent.Tx, itemID uuid.UUID) error {
	return tx.Entity.UpdateOneID(itemID).SetUpdatedAt(time.Now().UTC()).Exec(ctx)
}

func (r *AttachmentRepo) CreateExternalLink(ctx context.Context, entityID uuid.UUID, externalID string, title string, mimeType string, attType attachment.Type) (*ent.Attachment, error) {
	return r.CreateOrganizedLink(ctx, uuid.Nil, entityID, externalID, title, mimeType, attType, AttachmentEdit{})
}

func (r *AttachmentRepo) CreateOrganizedLink(ctx context.Context, gid, entityID uuid.UUID, externalID, title, mimeType string, attType attachment.Type, edit AttachmentEdit) (*ent.Attachment, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateExternalLink")
	defer span.End()

	if attType == "" {
		attType = attachment.TypeAttachment
	}

	u, ok := ParseExternalAttachmentURL(externalID)
	if !ok || !IsExternalAttachment(mimeType) {
		return nil, ErrInvalidAttachmentReference
	}

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	owner, err := tx.Entity.Query().Where(entity.ID(entityID)).QueryGroup().Only(ctx)
	if err != nil || (gid != uuid.Nil && owner.ID != gid) {
		if err != nil {
			return nil, err
		}
		return nil, ErrInvalidAttachmentReference
	}
	if err := validateAttachmentType(attType); err != nil {
		return nil, err
	}
	edit = normalizeNewAttachmentCategory(edit)
	if edit.CustomCategoryID.Value != nil && attType != attachment.TypeAttachment {
		return nil, ErrInvalidAttachmentType
	}
	attType, custom, err := editedCategory(ctx, tx, owner.ID, &ent.Attachment{Type: attType}, edit, false)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(title) == "" || !attachmentcatalog.ValidText(title, 255) {
		return nil, fmt.Errorf("%w: external links require a title", ErrInvalidAttachmentDetails)
	}
	if err := validateUploadOptions(&AttachmentUploadOptions{Edit: edit}); err != nil {
		return nil, err
	}
	bldr := tx.Attachment.Create().SetType(attType).SetEntityID(entityID).SetTitle(title).
		SetPath(u.String()).SetMimeType(MimeTypeLinkURL).SetPrimary(false).
		SetDescription(attachmentText("", edit.Description)).SetDocumentDate(attachmentText("", edit.Date)).
		SetDateKind(attachmentText("", edit.DateKind)).SetVersion(attachmentText("", edit.Version)).
		SetNillableCustomCategoryID(custom)
	if edit.Metadata.Value != nil {
		metadata, err := attachmentcatalog.ValidateMetadata(*edit.Metadata.Value)
		if err != nil {
			return nil, err
		}
		bldr.SetMetadata(metadata)
	}
	att, err := bldr.Save(ctx)
	if err != nil {
		return nil, err
	}

	if edit.Targets.Value != nil {
		if err := setAttachmentTargets(ctx, tx, att.ID, *edit.Targets.Value); err != nil {
			return nil, err
		}
	}

	if attType == attachment.TypePhoto {
		if _, err := ensurePrimaryPhoto(ctx, tx, entityID, uuid.Nil, uuid.Nil, att.ID); err != nil {
			return nil, err
		}
		att, err = tx.Attachment.Get(ctx, att.ID)
		if err != nil {
			return nil, err
		}
	}
	if err := touchAttachmentOwner(ctx, tx, entityID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return att, nil
}

func (r *AttachmentRepo) Update(ctx context.Context, gid uuid.UUID, id uuid.UUID, data *ItemAttachmentUpdate) (*ent.Attachment, error) {
	existing, err := r.Get(ctx, gid, id)
	if err != nil {
		return nil, err
	}
	if existing.Edges.Entity == nil {
		return nil, ErrInvalidAttachmentReference
	}
	// Preserve historical repository behavior: callers of Update only change
	// type and primary. REST uses UpdateMetadata to include title atomically.
	return r.UpdateMetadata(ctx, gid, existing.Edges.Entity.ID, id, nil, &data.Type, &data.Primary)
}

func (r *AttachmentRepo) Delete(ctx context.Context, gid uuid.UUID, id uuid.UUID) error {
	return r.deleteScoped(ctx, gid, uuid.Nil, id)
}

// DeleteForEntity scopes the mutation itself, not just a preceding lookup.
func (r *AttachmentRepo) DeleteForEntity(ctx context.Context, gid, entityID, id uuid.UUID) error {
	if entityID == uuid.Nil {
		return &ent.NotFoundError{}
	}
	return r.deleteScoped(ctx, gid, entityID, id)
}

func (r *AttachmentRepo) deleteScoped(ctx context.Context, gid, entityID, id uuid.UUID) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := tx.Attachment.Query().Where(attachment.ID(id), attachment.TypeNEQ(attachment.TypeThumbnail),
		attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if entityID != uuid.Nil {
		q.Where(attachment.HasEntityWith(entity.ID(entityID)))
	}
	doc, err := q.WithEntity().WithThumbnail().Only(ctx)
	if err != nil {
		return err
	}
	if err := deleteAttachmentRows(ctx, tx, gid, []*ent.Attachment{doc}); err != nil {
		return err
	}
	if _, err := ensurePrimaryPhoto(ctx, tx, doc.Edges.Entity.ID, uuid.Nil, uuid.Nil, uuid.Nil); err != nil {
		return err
	}
	if err := touchAttachmentOwner(ctx, tx, doc.Edges.Entity.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.publishAttachmentMutation(gid)
	return nil
}

func (r *AttachmentRepo) Rename(ctx context.Context, gid uuid.UUID, id uuid.UUID, title string) (*ent.Attachment, error) {
	existing, err := r.Get(ctx, gid, id)
	if err != nil {
		return nil, err
	}
	if existing.Edges.Entity == nil {
		return nil, ErrInvalidAttachmentReference
	}
	return r.UpdateMetadata(ctx, gid, existing.Edges.Entity.ID, id, &title, nil, nil)
}

// ErrThumbnailNotSupported is returned by CreateThumbnail for a file that no
// thumbnail is made for, such as a PDF. This is expected for documents, so
// callers log it at debug level, not as an error.
var ErrThumbnailNotSupported = errors.New("file type is not supported for thumbnail creation")

func (r *AttachmentRepo) CreateThumbnail(ctx context.Context, gid, attachmentID uuid.UUID, title, path string) error {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateThumbnail")
	defer span.End()

	original, err := attachmentForThumbnail(ctx, r.db.Attachment, gid, attachmentID, path)
	if err != nil || original.Edges.Thumbnail != nil {
		return err
	}
	key, err := r.AttachmentBlobKey(gid, original.Path, original.MimeType)
	if err != nil {
		return err
	}
	cacheKey := fmt.Sprintf("%s/%s/%d/%d/%d", gid, key, r.thumbnail.Width, r.thumbnail.Height, r.thumbnail.MaxPixels)
	rendered := r.thumbnails.get(cacheKey)
	if rendered == nil {
		img, orientation, err := r.readThumbnailSource(ctx, title, key)
		if err != nil {
			return err
		}
		rendered, err = r.renderThumbnail(ctx, img, orientation)
		if err != nil {
			return err
		}

		r.thumbnails.put(cacheKey, rendered)
	}
	thumbTitle := title + "-thumb"
	staged, err := r.stageAttachment(ctx, gid, bytes.NewReader(rendered))
	if err != nil {
		return err
	}
	defer func() {
		if staged.token != uuid.Nil {
			r.abandonStagedAttachment(ctx, staged)
		}
	}()

	// The source key is immutable. Recheck the row after rendering and
	// staging so a concurrent deletion or replacement cannot leave an edge.
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	original, err = attachmentForThumbnail(ctx, tx.Attachment, gid, attachmentID, path)
	if err != nil || original.Edges.Thumbnail != nil {
		return err
	}
	thumbnail, err := tx.Attachment.Create().SetTitle(thumbTitle).SetType(attachment.TypeThumbnail).
		SetPath(staged.Path).SetMimeType("image/webp").Save(ctx)
	if err != nil {
		return err
	}
	if err := tx.Attachment.UpdateOneID(attachmentID).SetThumbnail(thumbnail).Exec(ctx); err != nil {
		return err
	}
	if err := staged.publish(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	staged.token = uuid.Nil
	r.publishAttachmentMutation(gid)
	return nil
}

func attachmentForThumbnail(ctx context.Context, attachments *ent.AttachmentClient, gid, id uuid.UUID, path string) (*ent.Attachment, error) {
	a, err := attachments.Query().Where(attachment.ID(id),
		attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).WithThumbnail().Only(ctx)
	if err != nil {
		return nil, err
	}
	if a.Path != path || a.Type == attachment.TypeThumbnail || IsExternalAttachment(a.MimeType) {
		return nil, ErrInvalidAttachmentReference
	}
	return a, nil
}

func (r *AttachmentRepo) readThumbnailSource(ctx context.Context, title, key string) (image.Image, uint16, error) {
	log.Debug().Msg("opening original file")
	bucket, err := blob.OpenBucket(ctx, r.GetConnString())
	if err != nil {
		log.Err(err).Msg("failed to open bucket")
		return nil, 0, err
	}
	defer func(bucket *blob.Bucket) {
		err := bucket.Close()
		if err != nil {
			log.Err(err).Msg("failed to close bucket")
		}
	}(bucket)

	origFile, err := bucket.Open(key)
	if err != nil {
		return nil, 0, err
	}
	defer func(file fs.File) {
		err := file.Close()
		if err != nil {
			log.Err(err).Msg("failed to close file")
		}
	}(origFile)

	log.Debug().Msg("stat original file for file size")
	stats, err := origFile.Stat()
	if err != nil {
		log.Err(err).Msg("failed to stat original file")
		return nil, 0, err
	}

	return r.decodeThumbnailSource(title, origFile, stats.Size())
}

const (
	mimeAVIF = "image/avif"
	mimeJXL  = "image/jxl"
)

func (r *AttachmentRepo) decodeThumbnailSource(title string, src io.Reader, size int64) (image.Image, uint16, error) {
	head, err := io.ReadAll(io.LimitReader(src, 512))
	if err != nil {
		return nil, 0, err
	}
	contentType := http.DetectContentType(head)
	if contentType == "application/octet-stream" {
		switch strings.ToLower(filepath.Ext(title)) {
		case ".heic", ".heif":
			contentType = "image/heic"
		case ".avif":
			contentType = mimeAVIF
		case ".jxl":
			contentType = mimeJXL
		}
	}

	if !isImageFile(contentType) {
		switch contentType {
		case "image/webp", mimeAVIF, "image/heic", "image/heif", mimeJXL:
		default:
			return nil, 0, fmt.Errorf("%w: %s", ErrThumbnailNotSupported, title)
		}
	}
	const maxSize = 100 << 20
	if size > maxSize {
		return nil, 0, fmt.Errorf("original file %s is too large to create a thumbnail", title)
	}
	contentBytes, err := io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(head), src), maxSize))
	if err != nil {
		return nil, 0, err
	}

	// Read the declared dimensions before decoding. Decoded memory scales with
	// width*height, which the file header sets independently of the compressed
	// size, so a sub-megabyte image can otherwise force a multi-gigabyte
	// allocation and take the whole process down.
	if err := checkThumbnailSourceDimensions(contentType, contentBytes, r.thumbnail.MaxPixels); err != nil {
		log.Warn().Err(err).Str("title", title).Msg("skipping thumbnail creation")
		return nil, 0, err
	}

	// Pre-read orientation once for all image types that support it
	// This avoids re-decoding the metadata for each image type
	var orientation uint16 = 1 // Default orientation
	if contentType != mimeAVIF && contentType != mimeJXL {
		imageMeta, err := imagemeta.Decode(bytes.NewReader(contentBytes))
		if err == nil {
			// imagemeta v1 groups the primary image tags under IFD0 rather than
			// exposing Orientation directly on Exif.
			orientation = uint16(imageMeta.IFD0.Orientation)
		}
		// If error, just use default orientation (1)
	}

	reader := bytes.NewReader(contentBytes)
	var img image.Image
	switch {
	case contentType == "image/jpeg":
		img, err = r.decodeJPEG(contentBytes, orientation)
	case isImageFile(contentType):
		img, _, err = image.Decode(reader)
	case contentType == "image/webp":
		img, err = webp.Decode(reader)
	case contentType == mimeAVIF:
		img, err = avif.Decode(reader)
	case contentType == "image/heic" || contentType == "image/heif":
		img, err = heic.Decode(reader)
	case contentType == mimeJXL:
		img, err = jpegxl.Decode(reader)
	default:
		return nil, 0, fmt.Errorf("%w: %s (or document thumbnails are disabled)", ErrThumbnailNotSupported, title)
	}
	return img, orientation, err
}

func (r *AttachmentRepo) CreateMissingThumbnails(ctx context.Context, groupId uuid.UUID) (int, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateMissingThumbnails")
	defer span.End()

	if !r.thumbnail.Enabled {
		return 0, nil
	}
	attachments, err := r.db.Attachment.Query().
		Where(
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(groupId))),
			attachment.TypeNEQ(attachment.TypeThumbnail),
			attachment.Not(attachment.HasThumbnail()),
		).
		All(ctx)
	if err != nil || len(attachments) == 0 {
		return 0, err
	}

	pubsubString, err := utils.GenerateSubPubConn(r.pubSubConn, "thumbnails")
	if err != nil {
		return 0, fmt.Errorf("generate thumbnail pubsub connection: %w", err)
	}
	topic, err := pubsub.OpenTopic(ctx, pubsubString)
	if err != nil {
		return 0, fmt.Errorf("open thumbnail pubsub topic: %w", err)
	}
	defer shutdownThumbnailTopic(ctx, pubsubString, topic)

	count := 0
	for _, attachment := range attachments {
		if count > 0 && count%100 == 0 {
			select {
			case <-ctx.Done():
				return count, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		err = topic.Send(ctx, &pubsub.Message{
			Body: []byte(fmt.Sprintf("attachment_created:%s", attachment.ID.String())),
			Metadata: map[string]string{
				"group_id":      groupId.String(),
				"attachment_id": attachment.ID.String(),
				"title":         EffectiveAttachmentFilename(attachment),
				"path":          attachment.Path,
			},
		})
		if err != nil {
			return count, fmt.Errorf("send thumbnail pubsub message: %w", err)
		}
		count++
	}
	return count, nil
}

// UploadResult contains the results of uploading a file
type UploadResult struct {
	Path        string
	ContentType string
}

// detectContentType is http.DetectContentType plus the phone video containers
// it does not know, such as the QuickTime files an iPhone records.
func detectContentType(data []byte) string {
	head := data[:min(512, len(data))]
	contentType := http.DetectContentType(head)
	if contentType != "application/octet-stream" || len(head) < 12 || string(head[4:8]) != "ftyp" {
		return contentType
	}

	// The major brand of the ISO base media file type box. Anything else that
	// uses the container (HEIC, AVIF, M4A) is left alone.
	switch brand := string(head[8:12]); {
	case brand == "qt  ":
		return "video/quicktime"
	case strings.HasPrefix(brand, "3gp"):
		return "video/3gpp"
	case strings.HasPrefix(brand, "3g2"):
		return "video/3gpp2"
	case brand == "M4V ", brand == "isom", brand == "iso2", brand == "mp41", brand == "mp42", brand == "avc1":
		return "video/mp4"
	}

	return contentType
}

// checkThumbnailSourceDimensions reads only the header of an image and rejects it
// when its decoded pixel count exceeds maxPixels. Content types the thumbnail
// worker does not decode are passed through unchanged. maxPixels <= 0 disables
// the check.
func checkThumbnailSourceDimensions(contentType string, data []byte, maxPixels int) error {
	if maxPixels <= 0 {
		return nil
	}

	var (
		cfg image.Config
		err error
	)

	switch {
	case isImageFile(contentType):
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	case contentType == mimeAVIF:
		cfg, err = avif.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/heic" || contentType == "image/heif":
		cfg, err = heic.DecodeConfig(bytes.NewReader(data))
	case contentType == mimeJXL:
		cfg, err = jpegxl.DecodeConfig(bytes.NewReader(data))
	default:
		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to read image dimensions: %w", err)
	}

	if cfg.Width <= 0 || cfg.Height <= 0 {
		return fmt.Errorf("image has invalid dimensions %dx%d", cfg.Width, cfg.Height)
	}

	// Both dimensions are positive. Divide the limit instead of multiplying
	// untrusted dimensions, which may overflow even a signed 64-bit product.
	if cfg.Width > maxPixels/cfg.Height {
		return fmt.Errorf("image dimensions %dx%d exceed the %d pixel thumbnail limit", cfg.Width, cfg.Height, maxPixels)
	}

	return nil
}

func isImageFile(mimetype string) bool {
	// Check file extension for image types
	return strings.Contains(mimetype, "image/jpeg") || strings.Contains(mimetype, "image/png") || strings.Contains(mimetype, "image/gif")
}

// calculateThumbnailDimensions calculates new dimensions that preserve aspect ratio
// while fitting within the configured maximum width and height
func calculateThumbnailDimensions(origWidth, origHeight, maxWidth, maxHeight int) (int, int) {
	if origWidth <= maxWidth && origHeight <= maxHeight {
		return origWidth, origHeight
	}

	// Calculate scaling factors for both dimensions
	scaleX := float64(maxWidth) / float64(origWidth)
	scaleY := float64(maxHeight) / float64(origHeight)

	// Use the smaller scaling factor to ensure both dimensions fit
	scale := scaleX
	if scaleY < scaleX {
		scale = scaleY
	}

	newWidth := int(float64(origWidth) * scale)
	newHeight := int(float64(origHeight) * scale)

	// Ensure we don't get zero dimensions
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}

	return newWidth, newHeight
}

func (r *AttachmentRepo) renderThumbnail(ctx context.Context, img image.Image, orientation uint16) ([]byte, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.renderThumbnail")
	defer span.End()

	_, resizeSpan := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.renderThumbnail.resize")
	dst := r.scaleThumbnail(img, orientation)
	resizeSpan.End()

	_, encodeSpan := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.renderThumbnail.encode")
	buf := new(bytes.Buffer)
	err := webp.Encode(buf, dst, webp.Options{Quality: 80, Lossless: false})
	encodeSpan.End()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PhotoThumbnail renders a scoped photo without creating any attachment rows.
func (r *AttachmentRepo) PhotoThumbnail(ctx context.Context, gid, entityID, id uuid.UUID) ([]byte, error) {
	row, err := r.GetForEntity(ctx, gid, entityID, id)
	if err != nil {
		return nil, err
	}
	if row.Type != attachment.TypePhoto {
		return nil, ErrCaptureSourceChanged
	}
	key, err := r.AttachmentBlobKey(gid, row.Path, row.MimeType)
	if err != nil {
		return nil, err
	}
	img, orientation, err := r.readThumbnailSource(ctx, row.Title, key)
	if err != nil {
		return nil, err
	}
	return r.renderThumbnail(ctx, img, orientation)
}
