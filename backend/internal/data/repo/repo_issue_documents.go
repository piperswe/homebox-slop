package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageworkdocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

type WorkDocumentInput struct {
	IssueRequest
	DocumentID uuid.UUID `json:"documentId"`
}

type WorkDocumentView struct {
	ID             uuid.UUID `json:"id"`
	DocumentID     uuid.UUID `json:"documentId"`
	Title          string    `json:"title"`
	Category       string    `json:"category"`
	AttachmentID   uuid.UUID `json:"attachmentId"`
	OriginalItemID uuid.UUID `json:"originalItemId"`
}

type WorkDocumentOwner string

const (
	WorkDocumentIssue   WorkDocumentOwner = "issue"
	WorkDocumentProject WorkDocumentOwner = "project"
	maxWorkDocuments                      = 50
)

func workDocumentScope(ctx context.Context, db *ent.Client, gid, itemID, ownerID uuid.UUID, owner WorkDocumentOwner) (predicate.GarageWorkDocument, error) {
	switch owner {
	case WorkDocumentIssue:
		if _, err := checkedIssue(ctx, db, gid, itemID, ownerID); err != nil {
			return nil, err
		}
		return garageworkdocument.IssueID(ownerID), nil
	case WorkDocumentProject:
		if _, err := restorationProject(ctx, db, gid, itemID, ownerID); err != nil {
			return nil, err
		}
		return garageworkdocument.ProjectID(ownerID), nil
	default:
		return nil, fmt.Errorf("%w: unknown document owner", garage.ErrIssueInput)
	}
}

func (r *GarageRepository) LinkWorkDocument(ctx context.Context, tx *ent.Tx, gid, itemID, ownerID, documentID uuid.UUID, owner WorkDocumentOwner, now time.Time) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	scope, err := workDocumentScope(ctx, tx.Client(), gid, itemID, ownerID, owner)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := ResolveGarageDocument(ctx, tx.Client(), gid, itemID, documentID); err != nil {
		return uuid.Nil, err
	}
	query := tx.GarageWorkDocument.Query().Where(scope)
	existing, err := query.Clone().Where(garageworkdocument.DocumentID(documentID)).OnlyID(ctx)
	if err == nil {
		return existing, nil
	}
	if !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	count, err := query.Count(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if count >= maxWorkDocuments {
		return uuid.Nil, fmt.Errorf("%w: link at most %d indexed documents", garage.ErrIssueInput, maxWorkDocuments)
	}
	write := tx.GarageWorkDocument.Create().SetDocumentID(documentID).SetCreatedAt(now).SetUpdatedAt(now)
	switch owner {
	case WorkDocumentIssue:
		write.SetIssueID(ownerID)
	case WorkDocumentProject:
		write.SetProjectID(ownerID)
	}
	row, err := write.Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func (r *GarageRepository) UnlinkWorkDocument(ctx context.Context, tx *ent.Tx, gid, itemID, ownerID, linkID uuid.UUID, owner WorkDocumentOwner) (uuid.UUID, error) {
	if err := checkIssueWritable(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	scope, err := workDocumentScope(ctx, tx.Client(), gid, itemID, ownerID, owner)
	if err != nil {
		return uuid.Nil, err
	}
	removed, err := tx.GarageWorkDocument.Delete().Where(scope, garageworkdocument.ID(linkID)).Exec(ctx)
	if err == nil && removed == 0 {
		err = &ent.NotFoundError{}
	}
	return linkID, err
}

func workDocuments(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, scope predicate.GarageWorkDocument) ([]WorkDocumentView, error) {
	rows, err := db.GarageWorkDocument.Query().Where(scope).Order(ent.Asc(garageworkdocument.FieldID)).
		WithDocument(func(q *ent.GarageDocumentQuery) {
			q.Where(garagedocument.EntityID(itemID), garagedocument.HasAttachmentWith(scopedDocumentOriginal(gid))).
				WithAttachment(originalDocumentAttachment)
		}).Limit(maxWorkDocuments).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WorkDocumentView, 0, len(rows))
	for _, row := range rows {
		doc := row.Edges.Document
		if doc == nil {
			return nil, &ent.NotFoundError{}
		}
		file := doc.Edges.Attachment
		if err := validateOriginalDocument(gid, file); err != nil {
			return nil, err
		}
		out = append(out, WorkDocumentView{ID: row.ID, DocumentID: doc.ID, Title: doc.Title, Category: doc.Category,
			AttachmentID: file.ID, OriginalItemID: file.Edges.Entity.ID})
	}
	return out, nil
}
