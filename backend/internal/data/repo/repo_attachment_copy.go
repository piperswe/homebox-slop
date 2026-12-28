package repo

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmenttarget"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
)

func attachmentCopyBuilder(tx *ent.Tx, target uuid.UUID, original *ent.Attachment) *ent.AttachmentCreate {
	return tx.Attachment.Create().SetEntityID(target).SetType(original.Type).
		SetTitle(original.Title).SetTitleIsDefault(original.TitleIsDefault).SetPath(original.Path).SetMimeType(original.MimeType).
		SetNillableFilename(original.Filename).SetNillableLegacyFilename(original.LegacyFilename).
		SetNillableCustomCategoryID(original.CustomCategoryID).SetNillableSha256(original.Sha256).SetNillableSize(original.Size).
		SetDescription(original.Description).SetDocumentDate(original.DocumentDate).SetDateKind(original.DateKind).
		SetVersion(original.Version).SetMetadataVersion(original.MetadataVersion).SetMetadata(original.Metadata)
}

func cloneAttachmentTargets(ctx context.Context, tx *ent.Tx, source, destination uuid.UUID) error {
	targets, err := attachmentTargets(ctx, tx.AttachmentTarget, source)
	if err != nil || len(targets) == 0 {
		return err
	}
	return setAttachmentTargets(ctx, tx, destination, targets)
}

func attachmentTargetKeys(ctx context.Context, client *ent.AttachmentTargetClient, sets ...[]*ent.Attachment) (map[uuid.UUID][]string, error) {
	ids := make([]uuid.UUID, 0)
	for _, set := range sets {
		for _, row := range set {
			ids = append(ids, row.ID)
		}
	}
	keys := make(map[uuid.UUID][]string)
	if len(ids) == 0 {
		return keys, nil
	}
	rows, err := client.Query().Where(attachmenttarget.AttachmentIDIn(ids...)).
		Order(ent.Asc(attachmenttarget.FieldTargetKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		keys[row.AttachmentID] = append(keys[row.AttachmentID], row.TargetKey)
	}
	return keys, nil
}

func attachmentCopyIdentity(row *ent.Attachment, targets []string) string {
	metadata := json.RawMessage(row.Metadata)
	if !json.Valid(metadata) {
		metadata, _ = json.Marshal(row.Metadata)
	}
	value, _ := json.Marshal([]any{row.Path, row.Type, row.Title, row.Filename, row.LegacyFilename, row.TitleIsDefault,
		row.CustomCategoryID, row.MimeType, row.Description, row.DocumentDate, row.DateKind, row.Version,
		row.MetadataVersion, metadata, targets})
	return string(value)
}

type MergeAttachmentDecision struct {
	SourceID                    uuid.UUID  `json:"sourceId"`
	MatchedID                   *uuid.UUID `json:"matchedId,omitempty"`
	Decision                    string     `json:"decision"`
	SharedPathDifferentMetadata bool       `json:"sharedPathDifferentMetadata"`
}

func previewAttachmentCopies(ctx context.Context, tx *ent.Tx, targetID uuid.UUID, originals []*ent.Attachment) ([]MergeAttachmentDecision, error) {
	targets, err := tx.Entity.Query().Where(entity.ID(targetID)).QueryAttachments().All(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := attachmentTargetKeys(ctx, tx.AttachmentTarget, originals, targets)
	if err != nil {
		return nil, err
	}
	exact := make(map[string]uuid.UUID, len(targets))
	paths := make(map[string]bool, len(targets))
	for _, row := range targets {
		exact[attachmentCopyIdentity(row, keys[row.ID])] = row.ID
		paths[row.Path] = true
	}
	result := make([]MergeAttachmentDecision, 0, len(originals))
	for _, row := range originals {
		if row.Type == attachment.TypeThumbnail {
			continue
		}
		identity := attachmentCopyIdentity(row, keys[row.ID])
		decision := MergeAttachmentDecision{SourceID: row.ID, Decision: "copy"}
		if match, exists := exact[identity]; exists {
			decision.Decision, decision.MatchedID = "collapse", &match
		} else {
			decision.SharedPathDifferentMetadata = paths[row.Path]
			exact[identity] = row.ID
			paths[row.Path] = true
		}
		result = append(result, decision)
	}
	return result, nil
}
