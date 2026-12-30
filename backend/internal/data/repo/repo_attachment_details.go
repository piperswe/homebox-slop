package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcategory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

type OptionalAttachmentField[T any] struct {
	Present bool
	Value   *T
}

func (field *OptionalAttachmentField[T]) UnmarshalJSON(data []byte) error {
	field.Present = true
	return json.Unmarshal(data, &field.Value)
}

func (field OptionalAttachmentField[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(field.Value)
}

func (field OptionalAttachmentField[T]) IsZero() bool { return !field.Present }

type AttachmentEdit struct {
	ExpectedRevision *int                                                `json:"expectedRevision,omitempty"`
	Title            OptionalAttachmentField[string]                     `json:"title,omitzero"             extensions:"x-nullable" swaggertype:"primitive,string"`
	Type             OptionalAttachmentField[string]                     `json:"type,omitzero"              extensions:"x-nullable" swaggertype:"primitive,string"`
	CustomCategoryID OptionalAttachmentField[uuid.UUID]                  `json:"customCategoryId,omitzero"  extensions:"x-nullable" swaggertype:"primitive,string"`
	Primary          *bool                                               `json:"primary,omitempty"`
	Description      OptionalAttachmentField[string]                     `json:"description,omitzero"       extensions:"x-nullable" swaggertype:"primitive,string"`
	Date             OptionalAttachmentField[string]                     `json:"date,omitzero"              extensions:"x-nullable" swaggertype:"primitive,string"`
	DateKind         OptionalAttachmentField[string]                     `json:"dateKind,omitzero"          extensions:"x-nullable" swaggertype:"primitive,string"`
	Version          OptionalAttachmentField[string]                     `json:"version,omitzero"           extensions:"x-nullable" swaggertype:"primitive,string"`
	Metadata         OptionalAttachmentField[map[string]any]             `json:"metadata,omitzero"          extensions:"x-nullable" swaggertype:"object"`
	Targets          OptionalAttachmentField[[]attachmentcatalog.Target] `json:"targets,omitzero"           extensions:"x-nullable" swaggertype:"array,object"`
}

type AttachmentConflict struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
	Fields   []string  `json:"fields,omitempty"`
}

func (e *AttachmentConflict) Error() string {
	return "attachment changed or differs from the submitted fields"
}

var ErrInvalidAttachmentDetails = errors.New("invalid attachment details")

type AttachmentDetails struct {
	ItemAttachment
	TitleIsDefault  bool                       `json:"titleIsDefault"`
	SHA256          *string                    `json:"sha256"          extensions:"x-nullable"`
	Description     string                     `json:"description"`
	Date            string                     `json:"date"            swaggertype:"string"`
	DateKind        string                     `json:"dateKind"`
	Version         string                     `json:"version"`
	MetadataVersion int                        `json:"metadataVersion"`
	Metadata        map[string]any             `json:"metadata"`
	Targets         []attachmentcatalog.Target `json:"targets"`
}

func EffectiveAttachmentFilename(row *ent.Attachment) string {
	for _, name := range []*string{row.Filename, row.LegacyFilename, &row.Title} {
		if name != nil {
			if safe, err := attachmentcatalog.Filename(*name); err == nil {
				return safe
			}
		}
	}
	return "attachment"
}

func (r *AttachmentRepo) Details(ctx context.Context, gid, entityID, id uuid.UUID) (AttachmentDetails, error) {
	row, err := r.db.Attachment.Query().Where(attachmentInEntity(gid, entityID, id)...).WithCustomCategory().Only(ctx)
	if err != nil {
		return AttachmentDetails{}, err
	}
	result := AttachmentDetails{
		ItemAttachment: ToItemAttachment(row),
		TitleIsDefault: row.TitleIsDefault, SHA256: row.Sha256, Description: row.Description,
		Date: row.DocumentDate, DateKind: row.DateKind, Version: row.Version, MetadataVersion: row.MetadataVersion,
	}
	if err := json.Unmarshal([]byte(row.Metadata), &result.Metadata); err != nil {
		return AttachmentDetails{}, err
	}
	result.Targets, err = attachmentTargets(ctx, r.db.AttachmentTarget, id)
	return result, err
}

func attachmentInEntity(gid, entityID, id uuid.UUID) []predicate.Attachment {
	return []predicate.Attachment{attachment.ID(id), attachment.TypeNEQ(attachment.TypeThumbnail),
		attachment.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid)))}
}

func attachmentTargets(ctx context.Context, client *ent.AttachmentTargetClient, id uuid.UUID) ([]attachmentcatalog.Target, error) {
	rows, err := client.Query().Where(attachmenttarget.AttachmentID(id)).Order(ent.Asc(attachmenttarget.FieldTargetKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	targets := make([]attachmentcatalog.Target, 0, len(rows))
	for _, row := range rows {
		var target attachmentcatalog.Target
		if err := json.Unmarshal([]byte(row.Detail), &target); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func attachmentTargetsChanged(ctx context.Context, client *ent.AttachmentTargetClient, id uuid.UUID, next []attachmentcatalog.Target) (bool, error) {
	current, err := attachmentTargets(ctx, client, id)
	if err != nil {
		return false, err
	}
	if len(current) != len(next) {
		return true, nil
	}
	seen := make(map[string]attachmentcatalog.Target, len(next))
	for _, target := range next {
		normalized, key, err := target.Normalize()
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
		}
		if _, exists := seen[key]; exists {
			return false, ErrInvalidAttachmentDetails
		}
		seen[key] = normalized
	}
	for _, target := range current {
		_, key, err := target.Normalize()
		if err != nil || !reflect.DeepEqual(target, seen[key]) {
			return true, nil
		}
	}
	return false, nil
}

func setAttachmentTargets(ctx context.Context, tx *ent.Tx, id uuid.UUID, targets []attachmentcatalog.Target) error {
	if len(targets) > 64 {
		return fmt.Errorf("%w: at most 64 compatibility targets", ErrInvalidAttachmentDetails)
	}
	builders := make([]*ent.AttachmentTargetCreate, 0, len(targets))
	keys := make(map[string]bool, len(targets))
	for _, target := range targets {
		normalized, key, err := target.Normalize()
		if err != nil || keys[key] {
			return fmt.Errorf("%w: invalid or duplicate compatibility target", ErrInvalidAttachmentDetails)
		}
		keys[key] = true
		detail, err := json.Marshal(normalized)
		if err != nil {
			return err
		}
		builders = append(builders, tx.AttachmentTarget.Create().SetAttachmentID(id).SetTargetKey(key).
			SetPlatform(normalized.Platform).SetOs(normalized.OS).SetArchitecture(normalized.Architecture).
			SetOsVersion(attachmentcatalog.Normalize(normalized.OSVersion)).SetDetail(string(detail)))
	}
	if _, err := tx.AttachmentTarget.Delete().Where(attachmenttarget.AttachmentID(id)).Exec(ctx); err != nil {
		return err
	}
	if len(builders) == 0 {
		return nil
	}
	return tx.AttachmentTarget.CreateBulk(builders...).Exec(ctx)
}

func normalizeNewAttachmentCategory(edit AttachmentEdit) AttachmentEdit {
	if edit.CustomCategoryID.Value != nil && edit.Type.Value != nil && *edit.Type.Value == "" {
		edit.Type = OptionalAttachmentField[string]{}
	}
	return edit
}

func editedCategory(ctx context.Context, tx *ent.Tx, gid uuid.UUID, existing *ent.Attachment, edit AttachmentEdit, legacy bool) (attachment.Type, *uuid.UUID, error) {
	typ, custom := existing.Type, existing.CustomCategoryID
	if edit.Type.Present {
		if edit.Type.Value == nil || *edit.Type.Value == "" {
			return "", nil, ErrInvalidAttachmentType
		}
		typ = attachment.Type(*edit.Type.Value)
		if !legacy || typ != attachment.TypeAttachment {
			custom = nil
		}
	}
	if edit.CustomCategoryID.Present {
		custom = edit.CustomCategoryID.Value
		if custom != nil {
			if edit.Type.Present && typ != attachment.TypeAttachment {
				return "", nil, ErrInvalidAttachmentType
			}
			typ = attachment.TypeAttachment
		}
	}
	if err := validateAttachmentType(typ); err != nil {
		return "", nil, err
	}
	if custom != nil && !reflect.DeepEqual(custom, existing.CustomCategoryID) {
		ok, err := tx.AttachmentCategory.Query().Where(attachmentcategory.ID(*custom),
			attachmentcategory.GroupID(gid), attachmentcategory.Archived(false)).Exist(ctx)
		if err != nil {
			return "", nil, err
		}
		if !ok {
			return "", nil, fmt.Errorf("%w: custom category is unavailable", ErrInvalidAttachmentDetails)
		}
	}
	return typ, custom, nil
}

func attachmentText(old string, change OptionalAttachmentField[string]) string {
	if !change.Present {
		return old
	}
	if change.Value == nil {
		return ""
	}
	return *change.Value
}

func (r *AttachmentRepo) EditDetails(ctx context.Context, gid, entityID, id uuid.UUID, edit AttachmentEdit) (*ent.Attachment, error) {
	return r.editDetails(ctx, gid, entityID, id, edit, false)
}

//nolint:gocyclo // Keep field presence, revisions, and the photo invariant in one transaction.
func (r *AttachmentRepo) editDetails(ctx context.Context, gid, entityID, id uuid.UUID, edit AttachmentEdit, legacy bool) (*ent.Attachment, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := tx.Attachment.Query().Where(attachmentInEntity(gid, entityID, id)...).WithEntity().WithThumbnail(WithThumbnailRelationships).WithCustomCategory().Only(ctx)
	if err != nil {
		return nil, err
	}
	if edit.ExpectedRevision != nil && *edit.ExpectedRevision != existing.Revision {
		return nil, &AttachmentConflict{ID: id, Revision: existing.Revision}
	}
	typ, category, err := editedCategory(ctx, tx, gid, existing, edit, legacy)
	if err != nil {
		return nil, err
	}
	primary := existing.Primary
	if edit.Primary != nil {
		primary = *edit.Primary
	}
	primary = primary && typ == attachment.TypePhoto
	if typ == attachment.TypePhoto && existing.Primary && !primary {
		hasOtherPhoto, err := tx.Attachment.Query().Where(attachment.IDNEQ(id), attachment.TypeEQ(attachment.TypePhoto),
			attachment.HasEntityWith(entity.ID(entityID))).Exist(ctx)
		if err != nil {
			return nil, err
		}
		primary = !hasOtherPhoto
	}
	title, defaultTitle := attachmentText(existing.Title, edit.Title), existing.TitleIsDefault
	if edit.Title.Present {
		title = strings.TrimSpace(title)
		defaultTitle = title == ""
		if !attachmentcatalog.ValidText(title, 255) || (defaultTitle && IsExternalAttachment(existing.MimeType)) {
			return nil, fmt.Errorf("%w: invalid attachment title", ErrInvalidAttachmentDetails)
		}
		if defaultTitle {
			title = EffectiveAttachmentFilename(existing)
		}
	}
	description := attachmentText(existing.Description, edit.Description)
	date := attachmentText(existing.DocumentDate, edit.Date)
	dateKind := attachmentText(existing.DateKind, edit.DateKind)
	version := attachmentText(existing.Version, edit.Version)
	if err := attachmentcatalog.ValidateCommon(description, date, dateKind, version); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
	}
	metadata := existing.Metadata
	if edit.Metadata.Present {
		fields := map[string]any{}
		if edit.Metadata.Value != nil {
			if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
				return nil, err
			}
			for key, value := range *edit.Metadata.Value {
				if !attachmentcatalog.KnownMetadataField(key) {
					return nil, fmt.Errorf("%w: unknown field %q", ErrInvalidAttachmentDetails, key)
				}
				if value == nil {
					delete(fields, key)
				} else {
					fields[key] = value
				}
			}
		}
		metadata, err = attachmentcatalog.ValidateMetadata(fields)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
		}
	}
	var targets []attachmentcatalog.Target
	targetsChanged := false
	if edit.Targets.Present {
		if edit.Targets.Value != nil {
			targets = *edit.Targets.Value
		}
		targetsChanged, err = attachmentTargetsChanged(ctx, tx.AttachmentTarget, id, targets)
		if err != nil {
			return nil, err
		}
	}
	if !targetsChanged && title == existing.Title && defaultTitle == existing.TitleIsDefault &&
		typ == existing.Type && reflect.DeepEqual(category, existing.CustomCategoryID) && primary == existing.Primary &&
		description == existing.Description && date == existing.DocumentDate && dateKind == existing.DateKind &&
		version == existing.Version && metadata == existing.Metadata {
		return existing, nil
	}
	update := tx.Attachment.UpdateOneID(id).SetTitle(title).SetTitleIsDefault(defaultTitle).SetPrimary(primary).
		SetType(typ).SetDescription(description).SetDocumentDate(date).SetDateKind(dateKind).SetVersion(version).
		SetMetadata(metadata).AddRevision(1)
	if category == nil {
		update.ClearCustomCategory()
	} else {
		update.SetCustomCategoryID(*category)
	}
	if err := update.Exec(ctx); err != nil {
		return nil, err
	}
	if targetsChanged {
		if err := setAttachmentTargets(ctx, tx, id, targets); err != nil {
			return nil, err
		}
	}
	if typ != existing.Type || primary != existing.Primary {
		var preferred, avoid uuid.UUID
		if primary {
			preferred = id
		} else if edit.Primary != nil {
			avoid = id
		}
		if _, err := ensurePrimaryPhoto(ctx, tx, entityID, preferred, avoid, id); err != nil {
			return nil, err
		}
	}
	if err := touchAttachmentOwner(ctx, tx, entityID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	r.publishAttachmentMutation(gid)
	return r.GetForEntity(ctx, gid, entityID, id)
}
