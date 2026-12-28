package repo

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

func buyerProvenanceEntries(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, fields garage.BuyerHistorySelection) ([]garage.BuyerHistoryEntry, error) {
	if !fields.Provenance {
		return nil, nil
	}
	query := db.GarageProvenance.Query().Where(garageprovenance.EntityID(itemID),
		garageprovenance.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if fields.From != "" {
		query.Where(garageprovenance.DateFromGTE(fields.From))
	}
	if fields.To != "" {
		query.Where(garageprovenance.DateToNEQ(""), garageprovenance.DateToLTE(fields.To))
	}
	rows, err := query.Order(ent.Asc(garageprovenance.FieldID)).Limit(buyerHistoryMaxRows + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]garage.BuyerHistoryEntry, 0, len(rows))
	for _, row := range rows {
		notes := row.Description
		if row.Source != "" {
			notes = strings.TrimSpace(notes + "\n" + row.Source)
		}
		out = append(out, garage.BuyerHistoryEntry{Kind: "provenance", Date: row.DateFrom, DateTo: row.DateTo,
			Title: row.Subject, Provenance: strings.Join([]string{row.Kind, row.Originality, row.Confidence, row.Precision}, " · "), Notes: notes})
	}
	return out, nil
}

func validateBuyerAttachmentIDs(ids []uuid.UUID) error {
	if len(ids) > 25 {
		return fmt.Errorf("%w: choose up to 25 attachments", garage.ErrOwnershipCost)
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, exists := seen[id]; exists {
			return fmt.Errorf("%w: attachment selection is invalid", garage.ErrOwnershipCost)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func buyerHistoryOriginals(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, ids []uuid.UUID) ([]*ent.Attachment, error) {
	if err := validateBuyerAttachmentIDs(ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	files, err := db.Attachment.Query().Where(attachment.IDIn(ids...), scopedDocumentOriginal(gid),
		attachment.HasEntityWith(entity.ID(itemID))).All(ctx)
	if err != nil || len(files) == len(ids) {
		return files, err
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, file := range files {
		seen[file.ID] = true
	}
	indexed, err := documentsForItem(db, gid, itemID).Where(garagedocument.AttachmentIDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, record := range indexed {
		if seen[record.AttachmentID] {
			continue
		}
		document, err := ResolveGarageDocument(ctx, db, gid, itemID, record.ID)
		if err != nil {
			return nil, err
		}
		files = append(files, document.Edges.Attachment)
		seen[record.AttachmentID] = true
	}
	if len(files) != len(ids) {
		return nil, &ent.NotFoundError{}
	}
	return files, nil
}
