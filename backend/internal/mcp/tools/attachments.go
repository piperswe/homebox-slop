package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

const (
	defaultMaxUploadBytes           int64 = 100 * 1024 * 1024
	defaultMaxInlineAttachmentBytes int64 = 20 * 1024 * 1024
)

// User-facing categories; thumbnail is an internal implementation detail.
var attachmentTypeValues = func() []string {
	categories := attachmentcatalog.List()
	values := make([]string, 0, len(categories))
	for _, category := range categories {
		values = append(values, category.ID)
	}
	return values
}()

func (e *Env) maxUploadBytes() int64 {
	if e.Config.MaxUploadBytes > 0 {
		return e.Config.MaxUploadBytes
	}
	return defaultMaxUploadBytes
}

func (e *Env) maxInlineAttachmentBytes() int64 {
	if e.Config.MaxInlineAttachmentBytes > 0 {
		return e.Config.MaxInlineAttachmentBytes
	}
	return defaultMaxInlineAttachmentBytes
}

type attachmentInfo struct {
	CustomCategoryName *string                 `json:"customCategoryName,omitempty"`
	TitleIsDefault     bool                    `json:"titleIsDefault"`
	SHA256             *string                 `json:"sha256"`
	Filename           *string                 `json:"filename"`
	LegacyFilename     *string                 `json:"legacyFilename"`
	CustomCategoryID   *uuid.UUID              `json:"customCategoryId"`
	Revision           int                     `json:"revision"`
	Details            *repo.AttachmentDetails `json:"details,omitempty"`
	ID                 string                  `json:"id"`
	EntityID           string                  `json:"entityId"`
	Title              string                  `json:"title"`
	Type               string                  `json:"type"`
	MimeType           string                  `json:"mimeType"`
	Primary            bool                    `json:"primary"`
	SizeBytes          *int64                  `json:"sizeBytes"`
	IsExternalLink     bool                    `json:"isExternalLink"`
	ExternalURL        string                  `json:"externalUrl,omitempty"`
	ThumbnailID        string                  `json:"thumbnailId,omitempty"`
	CreatedAt          string                  `json:"createdAt"`
	UpdatedAt          string                  `json:"updatedAt"`
}

func normalizeMIME(raw string) string {
	m := strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
	if m == "image/jpg" {
		return "image/jpeg"
	}
	if m == "" {
		return "application/octet-stream"
	}
	return m
}

func statAttachmentSize(ctx context.Context, env *Env, bucket *blob.Bucket, gid uuid.UUID, relPath, mimeType string) *int64 {
	if bucket == nil {
		return nil
	}
	key, err := env.Repos.Attachments.AttachmentBlobKey(gid, relPath, mimeType)
	if err != nil {
		return nil
	}
	attrs, err := bucket.Attributes(ctx, key)
	if err != nil {
		return nil
	}
	sz := attrs.Size
	return &sz
}

func buildAttachmentInfo(ctx context.Context, env *Env, bucket *blob.Bucket, gid, entityID uuid.UUID, a repo.ItemAttachment) attachmentInfo {
	isLink := repo.IsExternalAttachment(a.MimeType)
	info := attachmentInfo{
		ID:       a.ID.String(),
		Filename: a.Filename, LegacyFilename: a.LegacyFilename, CustomCategoryID: a.CustomCategoryID, Revision: a.Revision,
		EntityID:       entityID.String(),
		Title:          a.Title,
		Type:           a.Type,
		MimeType:       a.MimeType,
		Primary:        a.Primary,
		IsExternalLink: isLink,
		CreatedAt:      a.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		UpdatedAt:      a.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
	}
	if isLink {
		if u, ok := repo.ParseExternalAttachmentURL(a.Path); ok {
			info.ExternalURL = u.String()
		}
	} else {
		info.SizeBytes = statAttachmentSize(ctx, env, bucket, gid, a.Path, a.MimeType)
	}
	if a.Thumbnail != nil && a.Thumbnail.ID != uuid.Nil {
		info.ThumbnailID = a.Thumbnail.ID.String()
	}
	return info
}

func buildAttachmentInfoFromEnt(ctx context.Context, env *Env, bucket *blob.Bucket, gid, entityID uuid.UUID, a *ent.Attachment) attachmentInfo {
	info := buildAttachmentInfo(ctx, env, bucket, gid, entityID, repo.ToItemAttachment(a))
	info.TitleIsDefault, info.SHA256 = a.TitleIsDefault, a.Sha256
	if a.Size != nil {
		info.SizeBytes = a.Size
	}
	return info
}

func attachmentMutationInfo(ctx context.Context, env *Env, gid, entityID uuid.UUID, row *ent.Attachment) (attachmentInfo, error) {
	details, err := env.Repos.Attachments.Details(ctx, gid, entityID, row.ID)
	if err != nil {
		return attachmentInfo{}, attachmentToolError(err)
	}
	info := buildAttachmentInfoFromEnt(ctx, env, nil, gid, entityID, row)
	info.Details, info.CustomCategoryName = &details, details.CustomCategoryName
	return info, nil
}

func readAttachmentBlob(ctx context.Context, env *Env, gid uuid.UUID, att *ent.Attachment, maxBytes int64) ([]byte, error) {
	fullPath, err := env.Repos.Attachments.AttachmentBlobKey(gid, att.Path, att.MimeType)
	if err != nil {
		return nil, err
	}
	bucket, err := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()

	if attrs, err := bucket.Attributes(ctx, fullPath); err == nil && maxBytes > 0 && attrs.Size > maxBytes {
		return nil, NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("attachment size %d bytes exceeds max inline limit of %d bytes; use mode='thumbnail' or mode='metadata_only'", attrs.Size, maxBytes),
			map[string]any{"sizeBytes": attrs.Size, "maxInlineBytes": maxBytes},
		)
	}

	reader, err := bucket.NewReader(ctx, fullPath, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()

	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("attachment exceeds max inline limit of %d bytes; use mode='thumbnail' or mode='metadata_only'", maxBytes),
			map[string]any{"maxInlineBytes": maxBytes},
		)
	}
	return data, nil
}

func decodeBase64Payload(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "data:") {
		idx := strings.Index(trimmed, ",")
		if idx < 0 {
			return nil, NewStructuredError(errCodeValidation, "invalid data URI in contentBase64")
		}
		trimmed = strings.TrimSpace(trimmed[idx+1:])
	}
	if trimmed == "" {
		return nil, NewStructuredError(errCodeValidation, "contentBase64 is required")
	}
	// Try standard base64 first, then raw (unpadded), then URL-safe.
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if data, err := encoding.DecodeString(trimmed); err == nil && len(data) > 0 {
			return data, nil
		}
	}
	return nil, NewStructuredError(errCodeValidation, "contentBase64 is not valid base64")
}

func verifyAttachmentUploadIntegrity(args map[string]any, data []byte, maxBytes int64) error {
	if int64(len(data)) > maxBytes {
		return NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("upload size %d bytes exceeds configured limit of %d bytes", len(data), maxBytes),
			map[string]any{"sizeBytes": len(data), "maxUploadBytes": maxBytes},
		)
	}
	if expectedSize, ok := getInt(args, "expectedSizeBytes"); ok && expectedSize >= 0 && len(data) != expectedSize {
		return NewStructuredError(
			errCodeValidation,
			fmt.Sprintf("decoded size %d bytes does not match expectedSizeBytes %d", len(data), expectedSize),
		)
	}
	if expectedSHA, ok := getString(args, "expectedSha256"); ok && strings.TrimSpace(expectedSHA) != "" {
		sum := sha256.Sum256(data)
		got := hex.EncodeToString(sum[:])
		if !strings.EqualFold(strings.TrimSpace(expectedSHA), got) {
			return NewStructuredError(
				errCodeValidation,
				fmt.Sprintf("sha256 mismatch: expected %s, got %s", strings.TrimSpace(expectedSHA), got),
			)
		}
	}
	return nil
}

func parseAttachmentType(raw string) (attachment.Type, error) {
	if raw == "" {
		return attachment.TypeAttachment, nil
	}
	t := strings.ToLower(strings.TrimSpace(raw))
	if !slices.Contains(attachmentTypeValues, t) {
		return "", NewStructuredError(errCodeValidation, fmt.Sprintf("invalid attachment type %q (expected %s)", raw, strings.Join(attachmentTypeValues, ", ")))
	}
	return attachment.Type(t), nil
}

func attachmentNotFoundError(id uuid.UUID) error {
	return NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", id))
}

func attachmentTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	editSchema := func(extra map[string]any, required ...string) map[string]any {
		properties := attachmentEditProperties()
		maps.Copy(properties, extra)
		return schemaObj(properties, required...)
	}

	return []ToolDef{
		{
			Name:        "attachments_list",
			Description: "List an item's attachments with IDs, original filenames, MIME types, sizes, categories, and primary-photo status.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"includeThumbnails": propBool("Include internal thumbnail attachment rows (default false)"),
			}, keyItemID),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				originals, err := env.Repos.Attachments.ListOriginals(ctx, sc.GID, itemID)
				if err != nil {
					return nil, err
				}
				includeThumbs, _ := getBool(args, "includeThumbnails")

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}

				list := make([]attachmentInfo, 0, len(originals))
				seen := make(map[uuid.UUID]bool)
				for _, original := range originals {
					info := buildAttachmentInfoFromEnt(ctx, env, bucket, sc.GID, itemID, original)
					info.ThumbnailID = ""
					thumb, thumbnailErr := repo.AttachmentThumbnail(sc.GID, original)
					if thumbnailErr == nil {
						info.ThumbnailID = thumb.ID.String()
					}
					list = append(list, info)
					if includeThumbs && thumb != nil && !seen[thumb.ID] {
						shown := buildAttachmentInfoFromEnt(ctx, env, bucket, sc.GID, itemID, thumb)
						shown.ThumbnailID = ""
						list = append(list, shown)
						seen[thumb.ID] = true
					}
				}
				return map[string]any{
					keyItemID:     itemID.String(),
					keyCount:      len(list),
					"attachments": list,
				}, nil
			},
		},
		{
			Name:        "attachments_get",
			Description: "Retrieve an attachment's metadata and bytes (native MCP image content for supported images, embedded resource for PDFs/documents, or base64 JSON). Supports thumbnail mode for efficient inspection.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID("Attachment UUID"),
				keyItemID:  propSafeID("Optional item UUID to verify ownership"),
				"mode":     propEnum("Retrieval mode: original (default), thumbnail, or metadata_only", "original", "thumbnail", "metadata_only"),
				"encoding": propEnum("Payload encoding: mcp (default native ImageContent/EmbeddedResource) or base64 (JSON dataBase64 field)", "mcp", "base64"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				var entityID uuid.UUID
				var att *ent.Attachment
				if _, has := args[keyItemID]; has {
					entityID, err = requireUUID(args, keyItemID)
					if err != nil {
						return nil, err
					}
					att, err = env.Repos.Attachments.GetForEntity(ctx, sc.GID, entityID, attID)
				} else {
					att, err = env.Repos.Attachments.Get(ctx, sc.GID, attID)
				}
				if err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", attID))
				}
				if att.Edges.Entity != nil {
					entityID = att.Edges.Entity.ID
				}

				mode, _ := getString(args, "mode")
				if mode == "" {
					mode = "original"
				}
				encoding, _ := getString(args, "encoding")
				if encoding == "" {
					encoding = "mcp"
				}

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}
				meta := buildAttachmentInfoFromEnt(ctx, env, bucket, sc.GID, entityID, att)
				if att.Type != attachment.TypeThumbnail && entityID != uuid.Nil {
					details, err := env.Repos.Attachments.Details(ctx, sc.GID, entityID, att.ID)
					if err != nil {
						return nil, attachmentToolError(err)
					}
					meta.Details = &details
				}

				if mode == "metadata_only" || meta.IsExternalLink {
					return map[string]any{
						attTypeAttachment: meta,
						"mode":            mode,
					}, nil
				}

				targetAtt := att
				usedMode := "original"
				if mode == "thumbnail" {
					if att.Edges.Thumbnail != nil && att.Edges.Thumbnail.ID != uuid.Nil {
						targetAtt, err = repo.AttachmentThumbnail(sc.GID, att)
						if err != nil {
							return nil, err
						}
						usedMode = "thumbnail"
					} else {
						mime := normalizeMIME(att.MimeType)
						if !strings.HasPrefix(mime, "image/") {
							return map[string]any{
								attTypeAttachment: meta,
								"mode":            "metadata_only",
								"note":            "no thumbnail available for non-image attachment",
							}, nil
						}
						usedMode = "original"
					}
				}

				data, err := readAttachmentBlob(ctx, env, sc.GID, targetAtt, env.maxInlineAttachmentBytes())
				if err != nil {
					return nil, err
				}
				mime := normalizeMIME(targetAtt.MimeType)
				sum := sha256.Sum256(data)
				shaHex := hex.EncodeToString(sum[:])

				val := map[string]any{
					attTypeAttachment: meta,
					"mode":            usedMode,
					"mimeType":        mime,
					"sizeBytes":       len(data),
					"sha256":          shaHex,
				}
				if encoding == "base64" {
					val["dataBase64"] = base64.StdEncoding.EncodeToString(data)
					return val, nil
				}
				return ToolContentResult{
					Value:       val,
					TextSummary: fmt.Sprintf("Attachment %s (%s, %s, %d bytes, mode=%s, sha256=%s)", meta.ID, meta.Title, mime, len(data), usedMode, shaHex),
					Binaries: []BinaryContent{
						{
							Data:     data,
							MimeType: mime,
							URI:      fmt.Sprintf("homebox://attachments/%s", targetAtt.ID.String()),
						},
					},
				}, nil
			},
		},
		{
			Name:        "attachments_upload",
			Description: "Upload a photo, receipt, manual, or other document via base64. Reuses identical content on an item by default and reports metadata differences without overwriting the existing attachment.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: editSchema(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"filename":          propStr("Original filename to preserve"),
				"contentBase64":     propStr("File bytes encoded as base64 (or a data: URI)"),
				"type":              propEnum("Attachment category (default attachment)", attachmentTypeValues...),
				"primary":           propBool("Set as primary photo (only applies when type=photo)"),
				"idempotencyKey":    propStr("Stable retry key for this upload"),
				"deduplicate":       propBool("Reuse an existing attachment on this item with identical content hash (default true)"),
				"expectedSizeBytes": propInt("Optional integrity check: exact decoded byte length", intPtr(0), nil),
				"expectedSha256":    propStr("Optional integrity check: expected lowercase/uppercase hex SHA-256"),
			}, keyItemID, "filename", "contentBase64"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				filename, _ := getString(args, "filename")
				filename = strings.TrimSpace(filename)
				if filename == "" {
					return nil, NewStructuredError(errCodeValidation, "filename is required")
				}
				rawType, _ := getString(args, "type")
				attType, err := parseAttachmentType(rawType)
				if err != nil {
					return nil, err
				}
				primary, _ := getBool(args, "primary")
				var edit repo.AttachmentEdit
				if err := decodeAttachmentToolArgs(args, &edit); err != nil {
					return nil, err
				}
				if rawType == "" && edit.CustomCategoryID.Value == nil {
					attType = repo.InferUploadAttachmentType(filename)
				}
				dedup := true
				if b, ok := getBool(args, "deduplicate"); ok {
					dedup = b
				}
				rawB64, _ := getString(args, "contentBase64")
				data, err := decodeBase64Payload(rawB64)
				if err != nil {
					return nil, err
				}
				if err := verifyAttachmentUploadIntegrity(args, data, env.maxUploadBytes()); err != nil {
					return nil, err
				}
				// Verify entity belongs to caller's group.
				if _, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID); err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("item %s not found", itemID))
				}

				key, _ := getString(args, "idempotencyKey")
				created, outcome, err := env.Repos.Attachments.Upload(ctx, sc.GID, itemID, repo.ItemCreateAttachment{
					Title: filename, Content: bytes.NewReader(data),
				}, attType, primary, repo.AttachmentUploadOptions{Deduplicate: dedup, Principal: services.AttachmentUploadPrincipal(sc), RequestKey: key,
					Filename: filename, ExplicitFilename: true, Edit: edit})
				if err != nil {
					return nil, attachmentToolError(err)
				}
				info, err := attachmentMutationInfo(ctx, env, sc.GID, itemID, created)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"attachmentId": outcome.AttachmentID, "deduplicated": outcome.Deduplicated, "sha256": outcome.SHA256,
					"differences": outcome.Differences, "originalFilenameUnknown": outcome.OriginalFilenameUnknown, attTypeAttachment: info,
				}, nil
			},
		},
		{
			Name:        "attachments_add_link",
			Description: "Attach an external http:// or https:// documentation or receipt link to an item.",
			Write:       true,
			Annotations: &ToolAnnotations{OpenWorld: false},
			InputSchema: editSchema(map[string]any{
				keyItemID: propSafeID("Item or location UUID"),
				"url":     propStr("External http:// or https:// URL"),
				"title":   propStr("Display title for the link"),
				"type":    propEnum("Attachment category (default attachment)", attachmentTypeValues...),
			}, keyItemID, "url", "title"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				rawURL, _ := getString(args, "url")
				u, ok := repo.ParseExternalAttachmentURL(rawURL)
				if !ok {
					return nil, NewStructuredError(errCodeValidation, "url must be a valid http:// or https:// URL")
				}
				title, _ := getString(args, "title")
				title = strings.TrimSpace(title)
				if title == "" {
					return nil, NewStructuredError(errCodeValidation, "title is required")
				}
				rawType, _ := getString(args, "type")
				attType, err := parseAttachmentType(rawType)
				if err != nil {
					return nil, err
				}
				var edit repo.AttachmentEdit
				if err := decodeAttachmentToolArgs(args, &edit); err != nil {
					return nil, err
				}
				row, err := env.Repos.Attachments.CreateOrganizedLink(ctx, sc.GID, itemID, u.String(), title, repo.MimeTypeLinkURL, attType, edit)
				if err != nil {
					return nil, attachmentToolError(err)
				}
				entOut, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID)
				if err != nil {
					return nil, attachmentToolError(err)
				}
				info, err := attachmentMutationInfo(ctx, env, sc.GID, itemID, row)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					keyItemID:         itemID.String(),
					"url":             u.String(),
					"title":           title,
					"type":            row.Type.String(),
					"attachmentId":    row.ID,
					"attachmentCount": len(entOut.Attachments),
					attTypeAttachment: info,
				}, nil
			},
		},
		{
			Name:        "attachments_update",
			Description: "Partially update an attachment's title, category (type), or primary-photo status without resetting omitted fields.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: editSchema(map[string]any{
				keyItemID: propSafeID("Item or location UUID"),
				"id":      propSafeID("Attachment UUID"),
				"title":   propNullableStr("New display title, or null to restore the filename"),
				"type":    propEnum("New attachment category", attachmentTypeValues...),
				"primary": propBool("Set primary photo status (only applies when type is photo)"),
			}, keyItemID, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				var edit repo.AttachmentEdit
				if err := decodeAttachmentToolArgs(args, &edit); err != nil {
					return nil, err
				}
				updated, err := env.Repos.Attachments.EditDetails(ctx, sc.GID, itemID, attID, edit)
				if err != nil {
					return nil, attachmentToolError(err)
				}

				info, err := attachmentMutationInfo(ctx, env, sc.GID, itemID, updated)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					attTypeAttachment: info,
				}, nil
			},
		},
		{
			Name:        "attachments_replace",
			Description: "Explicitly replace an individual attachment's file bytes (preserving omitted metadata). Replaces the attachment in a single transaction.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: editSchema(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"id":                propSafeID("Existing attachment UUID to replace"),
				"contentBase64":     propStr("Replacement file bytes encoded as base64 (or a data: URI)"),
				"filename":          propStr("New original filename, or provide a filename decision"),
				"type":              propEnum("Optional new attachment category (defaults to existing type)", attachmentTypeValues...),
				"primary":           propBool("Optional new primary photo status (defaults to existing)"),
				"expectedSizeBytes": propInt("Optional integrity check: exact decoded byte length", intPtr(0), nil),
				"decisions":         map[string]any{"type": schemaTypeObject, keyDescription: "Per-field keep or clear decisions"},
				"expectedSha256":    propStr("Optional integrity check: expected hex SHA-256"),
			}, keyItemID, "id", "contentBase64"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				oldID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				oldAtt, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, oldID)
				if err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", oldID))
				}
				if oldAtt.Edges.Entity == nil || oldAtt.Edges.Entity.ID != itemID {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s does not belong to item %s", oldID, itemID))
				}

				rawB64, _ := getString(args, "contentBase64")
				data, err := decodeBase64Payload(rawB64)
				if err != nil {
					return nil, err
				}
				if err := verifyAttachmentUploadIntegrity(args, data, env.maxUploadBytes()); err != nil {
					return nil, err
				}

				var input repo.AttachmentReplacement
				if err := decodeAttachmentToolArgs(args, &input); err != nil {
					return nil, err
				}
				if err := decodeAttachmentToolArgs(args, &input.Edit); err != nil {
					return nil, err
				}
				if input.ExpectedRevision == nil {
					input.ExpectedRevision = &oldAtt.Revision
				}
				result, err := env.Repos.Attachments.ReplaceOrganized(ctx, sc.GID, itemID, oldID, input, bytes.NewReader(data))
				if err != nil {
					return nil, attachmentToolError(err)
				}
				return map[string]any{"replacedId": result.ReplacedID, "sha256": result.Attachment.SHA256,
					"clearedFields": result.ClearedFields, attTypeAttachment: result.Attachment}, nil
			},
		},
		{
			Name:        "attachments_delete",
			Description: "Explicitly delete an individual attachment by ID.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"id":      propSafeID("Attachment UUID"),
				keyItemID: propSafeID("Optional item UUID to verify ownership before deleting"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				att, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, attID)
				if ent.IsNotFound(err) || errors.Is(err, repo.ErrInvalidAttachmentReference) {
					return nil, attachmentNotFoundError(attID)
				}
				if err != nil {
					return nil, err
				}
				if att.Type == attachment.TypeThumbnail || att.Edges.Entity == nil {
					return nil, attachmentNotFoundError(attID)
				}
				entityID := att.Edges.Entity.ID
				if _, has := args[keyItemID]; has {
					checkItemID, err := requireUUID(args, keyItemID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if entityID != checkItemID {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s does not belong to item %s", attID, checkItemID))
					}
				}
				if err := env.Services.Entities.AttachmentDeleteForEntity(ctx, sc.GID, entityID, attID); err != nil {
					if ent.IsNotFound(err) {
						return nil, attachmentNotFoundError(attID)
					}
					return nil, err
				}
				return map[string]any{resDeleted: true, "id": attID.String(), keyItemID: entityID.String()}, nil
			},
		},
	}
}
