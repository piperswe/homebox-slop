package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentuploadreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"gocloud.dev/blob"
)

var ErrAttachmentRetry = errors.New("attachment comparison is incomplete; retry the upload")
var ErrAttachmentReceiptUnavailable = errors.New("the original upload result is no longer available")

type AttachmentUploadOptions struct {
	Deduplicate      bool
	Principal        string
	RequestKey       string
	Filename         string
	ExplicitFilename bool
	Edit             AttachmentEdit
	replacementBase  *ent.Attachment
	legacyFilename   *string
}

type AttachmentUploadOutcome struct {
	AttachmentID            uuid.UUID `json:"attachmentId"`
	SHA256                  string    `json:"sha256"`
	Deduplicated            bool      `json:"deduplicated"`
	Differences             []string  `json:"differences,omitempty"`
	OriginalFilenameUnknown bool      `json:"originalFilenameUnknown,omitempty"`
}

func (r *AttachmentRepo) Upload(ctx context.Context, gid, itemID uuid.UUID, input ItemCreateAttachment,
	typ attachment.Type, primary bool, options AttachmentUploadOptions,
) (*ent.Attachment, AttachmentUploadOutcome, error) {
	var outcome AttachmentUploadOutcome
	row, err := r.writeAttachment(ctx, gid, itemID, uuid.Nil, input, typ, primary, &options, &outcome)
	return row, outcome, err
}

func comparableAttachment(gid, itemID uuid.UUID, size int64) predicate.Attachment {
	return attachment.And(collectionOriginals(gid, size), attachment.HasEntityWith(entity.ID(itemID)))
}

func collectionOriginals(gid uuid.UUID, size int64) predicate.Attachment {
	scope := entity.HasGroupWith(group.ID(gid))
	return attachment.And(attachment.TypeNEQ(attachment.TypeThumbnail),
		func(selector *sql.Selector) {
			selector.Where(sql.P(func(builder *sql.Builder) {
				column := "LOWER(TRIM(" + selector.C(attachment.FieldMimeType) + "))"
				builder.WriteString("(").WriteString(column).WriteOp(sql.OpNEQ).Arg(MimeTypeLinkURL).
					WriteString(" AND ").WriteString(column).WriteString(" NOT LIKE ").Arg(MimeTypeLinkURL + ";%").
					WriteString(" AND ").WriteString(column).WriteString(" NOT LIKE ").Arg(MimeTypeLinkURL + " %").
					WriteString(")")
			}))
		},
		attachment.HasEntityWith(scope),
		attachment.Or(attachment.SizeIsNil(), attachment.SizeEQ(size)))
}

type originalDigest struct {
	path   string
	digest string
	size   int64
}

func (r *AttachmentRepo) digestOriginals(ctx context.Context, gid, itemID uuid.UUID, size int64) (map[uuid.UUID]originalDigest, error) {
	return r.digestCandidates(ctx, gid, size, comparableAttachment(gid, itemID, size))
}

func (r *AttachmentRepo) digestCandidates(ctx context.Context, gid uuid.UUID, size int64, scope predicate.Attachment) (map[uuid.UUID]originalDigest, error) {
	hashes := make(map[uuid.UUID]originalDigest)
	query := r.db.Attachment.Query().Where(scope, attachment.Sha256IsNil())
	bucket, err := blob.OpenBucket(ctx, r.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()
	var after uuid.UUID
	var remaining int64 = 2 << 30
	for {
		page := query.Clone().Order(ent.Asc(attachment.FieldID)).Limit(32)
		if after != uuid.Nil {
			page.Where(attachment.IDGT(after))
		}
		rows, err := page.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			after = row.ID
			if len(hashes) >= 2048 {
				return hashes, ErrAttachmentRetry
			}
			if IsExternalAttachment(row.MimeType) {
				continue
			}
			key, err := r.AttachmentBlobKey(gid, row.Path, row.MimeType)
			if err != nil {
				return hashes, ErrAttachmentRetry
			}
			if attrs, err := bucket.Attributes(ctx, key); err == nil && attrs.Size != size {
				hashes[row.ID] = originalDigest{path: row.Path, size: attrs.Size}
				continue
			}
			if size > remaining {
				return hashes, ErrAttachmentRetry
			}
			reader, err := bucket.NewReader(ctx, key, nil)
			if err != nil {
				return hashes, ErrAttachmentRetry
			}
			digest := sha256.New()
			count, readErr := io.Copy(digest, io.LimitReader(reader, size+1))
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || count > size {
				return hashes, ErrAttachmentRetry
			}
			remaining -= count
			hashes[row.ID] = originalDigest{row.Path, hex.EncodeToString(digest.Sum(nil)), count}
		}
		if len(rows) < 32 {
			return hashes, nil
		}
	}
}

func saveOriginalDigests(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, size int64, hashes map[uuid.UUID]originalDigest, partial bool) error {
	query := tx.Attachment.Query().Where(comparableAttachment(gid, itemID, size), attachment.Sha256IsNil())
	if partial {
		ids := make([]uuid.UUID, 0, len(hashes))
		for id := range hashes {
			ids = append(ids, id)
		}
		query.Where(attachment.IDIn(ids...))
	}
	rows, err := query.Limit(len(hashes) + 1).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if IsExternalAttachment(row.MimeType) {
			continue
		}
		hash, ok := hashes[row.ID]
		if !ok || row.Path != hash.path {
			if partial {
				continue
			}
			return ErrAttachmentRetry
		}
		// These backfilled values aren't editable metadata and must not bump callbacks or revisions.
		update := tx.Attachment.UpdateOne(row).SetSize(hash.size).SetUpdatedAt(row.UpdatedAt)
		if hash.digest != "" {
			update.SetSha256(hash.digest)
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func uploadFingerprint(staged stagedAttachment, opts *AttachmentUploadOptions, typ attachment.Type, primary bool) (string, error) {
	data, err := json.Marshal(struct {
		Digest, Filename              string
		Type                          attachment.Type
		Primary                       bool
		Deduplicate, ExplicitFilename bool
		Edit                          AttachmentEdit
	}{staged.sha256, opts.Filename, typ, primary, opts.Deduplicate, opts.ExplicitFilename, opts.Edit})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func replayAttachmentUpload(ctx context.Context, client *ent.AttachmentClient, gid, itemID uuid.UUID, receipt *ent.AttachmentUploadReceipt, fingerprint, digest string, outcome *AttachmentUploadOutcome) (*ent.Attachment, error) {
	if receipt.PayloadDigest != fingerprint {
		return nil, &AttachmentConflict{ID: receipt.ResultID, Fields: []string{"requestKey"}}
	}
	row, err := client.Query().Where(attachmentInEntity(gid, itemID, receipt.ResultID)...).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrAttachmentReceiptUnavailable
	}
	if err != nil {
		return nil, err
	}
	*outcome = AttachmentUploadOutcome{AttachmentID: row.ID, SHA256: digest, Deduplicated: receipt.Deduplicated,
		Differences: receipt.Differences, OriginalFilenameUnknown: receipt.OriginalFilenameUnknown}
	return row, nil
}

func findUploadReceipt(ctx context.Context, client *ent.AttachmentUploadReceiptClient, gid, itemID uuid.UUID, opts *AttachmentUploadOptions) (*ent.AttachmentUploadReceipt, error) {
	row, err := client.Query().Where(
		attachmentuploadreceipt.GroupID(gid), attachmentuploadreceipt.EntityID(itemID),
		attachmentuploadreceipt.Principal(opts.Principal), attachmentuploadreceipt.Operation("upload"),
		attachmentuploadreceipt.RequestKey(opts.RequestKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

func (r *AttachmentRepo) replayUploadBeforeMatching(ctx context.Context, gid, itemID uuid.UUID, opts *AttachmentUploadOptions, fingerprint, digest string, outcome *AttachmentUploadOutcome) (*ent.Attachment, error) {
	receipt, err := findUploadReceipt(ctx, r.db.AttachmentUploadReceipt, gid, itemID, opts)
	if err != nil || receipt == nil || !receipt.ExpiresAt.After(time.Now()) {
		return nil, err
	}
	return replayAttachmentUpload(ctx, r.db.Attachment, gid, itemID, receipt, fingerprint, digest, outcome)
}

func uploadReceipt(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, opts *AttachmentUploadOptions) (*ent.AttachmentUploadReceipt, error) {
	if opts.RequestKey == "" {
		return nil, nil
	}
	row, err := findUploadReceipt(ctx, tx.AttachmentUploadReceipt, gid, itemID, opts)
	if err != nil || row == nil {
		return nil, err
	}
	if !row.ExpiresAt.After(time.Now()) {
		return nil, tx.AttachmentUploadReceipt.DeleteOne(row).Exec(ctx)
	}
	return row, nil
}

func saveUploadReceipt(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, opts *AttachmentUploadOptions, fingerprint string, outcome AttachmentUploadOutcome) error {
	if opts == nil || opts.RequestKey == "" {
		return nil
	}
	return tx.AttachmentUploadReceipt.Create().SetGroupID(gid).SetEntityID(itemID).
		SetPrincipal(opts.Principal).SetOperation("upload").SetRequestKey(opts.RequestKey).
		SetPayloadDigest(fingerprint).SetResultID(outcome.AttachmentID).SetDeduplicated(outcome.Deduplicated).SetDifferences(outcome.Differences).
		SetOriginalFilenameUnknown(outcome.OriginalFilenameUnknown).
		SetExpiresAt(time.Now().Add(24 * time.Hour)).Exec(ctx)
}

func uploadDifferences(ctx context.Context, tx *ent.Tx, row *ent.Attachment, opts *AttachmentUploadOptions, category *uuid.UUID, typ attachment.Type, primary bool) ([]string, error) {
	edit := opts.Edit
	var fields []string
	for _, entry := range []struct {
		field   string
		differs bool
	}{
		{"filename", opts.ExplicitFilename && row.Filename != nil && *row.Filename != opts.Filename},
		{"title", strings.TrimSpace(attachmentText("", edit.Title)) != "" && strings.TrimSpace(attachmentText("", edit.Title)) != row.Title},
		{"category", (edit.Type.Present || edit.CustomCategoryID.Present) && (row.Type != typ || !reflect.DeepEqual(row.CustomCategoryID, category))},
		{"primary", edit.Primary != nil && row.Primary != (primary && typ == attachment.TypePhoto)},
		{"description", attachmentText(row.Description, edit.Description) != row.Description},
		{"date", attachmentText(row.DocumentDate, edit.Date) != row.DocumentDate},
		{"dateKind", attachmentText(row.DateKind, edit.DateKind) != row.DateKind},
		{"version", attachmentText(row.Version, edit.Version) != row.Version},
	} {
		if entry.differs {
			fields = append(fields, entry.field)
		}
	}
	if edit.Metadata.Present {
		existing := map[string]any{}
		if err := json.Unmarshal([]byte(row.Metadata), &existing); err != nil {
			return nil, err
		}
		if edit.Metadata.Value == nil {
			if len(existing) > 0 {
				fields = append(fields, "metadata")
			}
		} else {
			for key, value := range *edit.Metadata.Value {
				if !reflect.DeepEqual(existing[key], value) {
					fields = append(fields, "metadata")
					break
				}
			}
		}
	}
	if edit.Targets.Present {
		existing, err := tx.AttachmentTarget.Query().Where(attachmenttarget.AttachmentID(row.ID)).Select(attachmenttarget.FieldTargetKey).Strings(ctx)
		if err != nil {
			return nil, err
		}
		var requested []string
		if edit.Targets.Value != nil {
			for _, target := range *edit.Targets.Value {
				_, key, err := target.Normalize()
				if err != nil {
					return nil, err
				}
				requested = append(requested, key)
			}
		}
		slices.Sort(existing)
		slices.Sort(requested)
		if !slices.Equal(existing, requested) {
			fields = append(fields, "targets")
		}
	}
	return fields, nil
}

func validateUploadOptions(opts *AttachmentUploadOptions) error {
	if opts.RequestKey != "" && (opts.Principal == "" || !attachmentcatalog.ValidText(opts.RequestKey, 255)) {
		return fmt.Errorf("%w: invalid upload idempotency key", ErrInvalidAttachmentDetails)
	}
	if err := attachmentcatalog.ValidateCommon(attachmentText("", opts.Edit.Description),
		attachmentText("", opts.Edit.Date), attachmentText("", opts.Edit.DateKind), attachmentText("", opts.Edit.Version)); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
	}
	if opts.Edit.Metadata.Value != nil {
		if _, err := attachmentcatalog.ValidateMetadata(*opts.Edit.Metadata.Value); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
		}
	}
	if opts.Edit.Targets.Value != nil {
		targets := *opts.Edit.Targets.Value
		if len(targets) > 64 {
			return fmt.Errorf("%w: at most 64 compatibility targets", ErrInvalidAttachmentDetails)
		}
		keys := make(map[string]bool, len(targets))
		for _, target := range targets {
			_, key, err := target.Normalize()
			if err != nil || keys[key] {
				return fmt.Errorf("%w: invalid or duplicate compatibility target", ErrInvalidAttachmentDetails)
			}
			keys[key] = true
		}
	}
	return nil
}

func InferUploadAttachmentType(filename string) attachment.Type {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff", ".avif", ".ico", ".heic", ".heif", ".jxl":
		return attachment.TypePhoto
	case ".mp4", ".m4v", ".mov", ".webm", ".3gp", ".3g2", ".ogv":
		return attachment.TypeVideo
	default:
		return attachment.TypeAttachment
	}
}

// PurgeUploadReceipts removes expired attachment upload retry records.
func (r *AttachmentRepo) PurgeUploadReceipts(ctx context.Context, now time.Time) error {
	_, err := r.db.AttachmentUploadReceipt.Delete().Where(attachmentuploadreceipt.ExpiresAtLTE(now)).Exec(ctx)
	return err
}
