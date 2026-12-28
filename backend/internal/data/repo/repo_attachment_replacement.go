package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

const replacementClear = "clear"

type AttachmentReplacement struct {
	Filename         string            `json:"filename,omitempty"`
	ExpectedRevision *int              `json:"expectedRevision,omitempty"`
	Decisions        map[string]string `json:"decisions,omitempty"`
	Edit             AttachmentEdit    `json:"edit"`
}

type AttachmentReplacementResult struct {
	ReplacedID    uuid.UUID         `json:"replacedId"`
	Attachment    AttachmentDetails `json:"attachment"`
	ClearedFields []string          `json:"clearedFields"`
}

func replacementString(current, key string, edit *OptionalAttachmentField[string], decisions map[string]string, cleared, missing *[]string) error {
	decision := decisions[key]
	if decision != "" && decision != "keep" && decision != replacementClear {
		return fmt.Errorf("%w: invalid replacement decision for %s", ErrInvalidAttachmentDetails, key)
	}
	if edit.Present {
		if decision != "" {
			return fmt.Errorf("%w: conflicting replacement decision for %s", ErrInvalidAttachmentDetails, key)
		}
		if current != "" && (edit.Value == nil || *edit.Value == "") {
			*cleared = append(*cleared, key)
		}
		return nil
	}
	if current == "" && decision == "" {
		return nil
	}
	switch decision {
	case "keep":
		*edit = OptionalAttachmentField[string]{Present: true, Value: &current}
	case replacementClear:
		*edit = OptionalAttachmentField[string]{Present: true}
		if current != "" {
			*cleared = append(*cleared, key)
		}
	default:
		*missing = append(*missing, key)
	}
	return nil
}

//nolint:gocyclo // Keep replacement decisions and required prior-field confirmations together.
func (r *AttachmentRepo) ReplaceOrganized(ctx context.Context, gid, entityID, id uuid.UUID, input AttachmentReplacement, content io.Reader) (AttachmentReplacementResult, error) {
	old, err := r.db.Attachment.Query().Where(attachmentInEntity(gid, entityID, id)...).Only(ctx)
	if err != nil {
		return AttachmentReplacementResult{}, err
	}
	if IsExternalAttachment(old.MimeType) || input.ExpectedRevision == nil {
		return AttachmentReplacementResult{}, ErrInvalidAttachmentDetails
	}
	if old.Revision != *input.ExpectedRevision {
		return AttachmentReplacementResult{}, &AttachmentConflict{ID: id, Revision: old.Revision}
	}
	for key, decision := range input.Decisions {
		switch key {
		case "filename", "version", "date", "dateKind", "checksum", "checksumAlgorithm", "releaseDate", "captureDate", "targets":
		default:
			return AttachmentReplacementResult{}, fmt.Errorf("%w: unknown replacement field %q", ErrInvalidAttachmentDetails, key)
		}
		if decision != "keep" && decision != replacementClear {
			return AttachmentReplacementResult{}, fmt.Errorf("%w: invalid replacement decision for %q", ErrInvalidAttachmentDetails, key)
		}
	}
	edit := input.Edit
	cleared, missing := []string{}, []string{}
	if input.Filename != "" && input.Decisions["filename"] != "" {
		return AttachmentReplacementResult{}, fmt.Errorf("%w: conflicting filename decisions", ErrInvalidAttachmentDetails)
	}
	legacyName := old.LegacyFilename
	if legacyName != nil {
		if normalized, err := attachmentcatalog.Filename(*legacyName); err == nil {
			legacyName = &normalized
		} else {
			legacyName = nil
		}
	}
	if input.Filename != "" {
		legacyName = nil
	} else if old.Filename != nil || legacyName != nil {
		switch input.Decisions["filename"] {
		case "keep":
			if old.Filename != nil {
				input.Filename = *old.Filename
			}
		case replacementClear:
			legacyName = nil
			cleared = append(cleared, "filename")
		case "":
			missing = append(missing, "filename")
		default:
			return AttachmentReplacementResult{}, ErrInvalidAttachmentDetails
		}
	}
	for _, field := range []struct {
		key, value string
		change     *OptionalAttachmentField[string]
	}{
		{"version", old.Version, &edit.Version}, {"date", old.DocumentDate, &edit.Date}, {"dateKind", old.DateKind, &edit.DateKind},
	} {
		if err := replacementString(field.value, field.key, field.change, input.Decisions, &cleared, &missing); err != nil {
			return AttachmentReplacementResult{}, err
		}
	}
	metadata := map[string]any{}
	if err := json.Unmarshal([]byte(old.Metadata), &metadata); err != nil {
		return AttachmentReplacementResult{}, err
	}
	incoming := map[string]any{}
	if edit.Metadata.Value != nil {
		for key, value := range *edit.Metadata.Value {
			if !attachmentcatalog.KnownMetadataField(key) {
				return AttachmentReplacementResult{}, fmt.Errorf("%w: unknown field %q", ErrInvalidAttachmentDetails, key)
			}
			incoming[key] = value
		}
	} else if edit.Metadata.Present {
		for key := range metadata {
			incoming[key] = nil
		}
	}
	for _, key := range []string{"checksum", "checksumAlgorithm", "releaseDate", "captureDate"} {
		oldValue, _ := metadata[key].(string)
		if oldValue == "" {
			continue
		}
		var field OptionalAttachmentField[string]
		if value, exists := incoming[key]; exists {
			field.Present = true
			if value != nil {
				text, ok := value.(string)
				if !ok {
					return AttachmentReplacementResult{}, fmt.Errorf("%w: invalid replacement value for %s", ErrInvalidAttachmentDetails, key)
				}
				field.Value = &text
			}
		}
		if err := replacementString(oldValue, key, &field, input.Decisions, &cleared, &missing); err != nil {
			return AttachmentReplacementResult{}, err
		}
		if field.Present && (field.Value == nil || *field.Value == "") {
			delete(metadata, key)
			delete(incoming, key)
		}
	}
	for key, value := range incoming {
		if value == nil {
			if _, existed := metadata[key]; existed {
				cleared = append(cleared, key)
			}
			delete(metadata, key)
		} else {
			metadata[key] = value
		}
	}
	edit.Metadata = OptionalAttachmentField[map[string]any]{Present: true, Value: &metadata}
	targets, err := attachmentTargets(ctx, r.db.AttachmentTarget, id)
	if err != nil {
		return AttachmentReplacementResult{}, err
	}
	if len(targets) > 0 {
		if edit.Targets.Present && input.Decisions["targets"] != "" {
			return AttachmentReplacementResult{}, ErrInvalidAttachmentDetails
		}
		if !edit.Targets.Present {
			switch input.Decisions["targets"] {
			case "keep":
				edit.Targets = OptionalAttachmentField[[]attachmentcatalog.Target]{Present: true, Value: &targets}
			case replacementClear:
				cleared = append(cleared, "targets")
			case "":
				missing = append(missing, "targets")
			default:
				return AttachmentReplacementResult{}, ErrInvalidAttachmentDetails
			}
		} else if edit.Targets.Value == nil || len(*edit.Targets.Value) == 0 {
			cleared = append(cleared, "targets")
		}
	}
	slices.Sort(cleared)
	if len(missing) != 0 {
		return AttachmentReplacementResult{}, &AttachmentConflict{ID: old.ID, Revision: old.Revision, Fields: missing}
	}
	if !edit.Description.Present {
		edit.Description = OptionalAttachmentField[string]{Present: true, Value: &old.Description}
	}
	if !edit.Title.Present && !old.TitleIsDefault {
		edit.Title = OptionalAttachmentField[string]{Present: true, Value: &old.Title}
	}
	primary := old.Primary
	if edit.Primary != nil {
		primary = *edit.Primary
	}
	replacement := &AttachmentUploadOptions{
		Filename: input.Filename, Edit: edit, replacementBase: old, legacyFilename: legacyName,
	}
	var outcome AttachmentUploadOutcome
	row, err := r.writeAttachment(ctx, gid, entityID, id, ItemCreateAttachment{Content: content}, old.Type, primary, replacement, &outcome)
	if err != nil {
		return AttachmentReplacementResult{}, err
	}
	details, err := r.Details(ctx, gid, entityID, row.ID)
	return AttachmentReplacementResult{ReplacedID: id, Attachment: details, ClearedFields: cleared}, err
}

func checkReplacementRevision(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, expected int) (*ent.Attachment, error) {
	current, err := tx.Attachment.Query().Where(attachmentInEntity(gid, itemID, id)...).Only(ctx)
	if err != nil {
		return nil, err
	}
	if current.Revision != expected {
		return nil, &AttachmentConflict{ID: id, Revision: current.Revision}
	}
	return current, nil
}
