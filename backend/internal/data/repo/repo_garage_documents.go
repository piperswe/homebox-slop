package repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocumentevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
)

var (
	ErrOwnershipRevision = errors.New("the Garage record changed; reload it before saving")
	ErrOwnershipConflict = errors.New("the Garage record conflicts with existing history")
)

type GarageDocumentFields struct {
	AttachmentID uuid.UUID `json:"attachmentId"`
	Category     string    `json:"category"`
	Title        string    `json:"title"`
	DocumentOn   string    `json:"documentOn"`
	Notes        string    `json:"notes"`
}

type GarageDocumentUpdate struct {
	ServiceCommand
	GarageDocumentFields
}

type GarageDocumentTarget struct {
	Kind             string    `json:"kind"`
	ID               uuid.UUID `json:"id"`
	ExpectedRevision int       `json:"expectedRevision"`
}

type GarageDocumentLink struct {
	ID       uuid.UUID `json:"id"`
	Kind     string    `json:"kind"`
	TargetID uuid.UUID `json:"targetId"`
	Label    string    `json:"label,omitempty" extensions:"x-omitempty"`
}

type GarageDocumentLinkUpdate struct {
	RequestKey string               `json:"requestKey"`
	Target     GarageDocumentTarget `json:"target"`
}

type GarageDocumentView struct {
	GarageDocumentFields
	ID             uuid.UUID            `json:"id"`
	Revision       int                  `json:"revision"`
	OriginalItemID uuid.UUID            `json:"originalItemId"`
	Filename       string               `json:"filename"`
	MimeType       string               `json:"mimeType"`
	External       bool                 `json:"external"`
	ThumbnailID    *uuid.UUID           `json:"thumbnailId,omitempty" extensions:"x-nullable,x-omitempty"`
	Links          []GarageDocumentLink `json:"links"`
}

type GarageDocumentPage struct {
	GroupID    uuid.UUID            `json:"groupId"`
	ItemID     uuid.UUID            `json:"itemId"`
	CanWrite   bool                 `json:"canWrite"`
	Documents  []GarageDocumentView `json:"documents"`
	NextCursor *uuid.UUID           `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

const (
	garageVisitKind      = "visit"
	garageInvoiceKind    = "invoice"
	garageOwnershipOther = "other"
)

var garageDocumentCategories = []string{
	"title", "purchase_agreement", "build_sheet", "window_sticker", garageRegistrationKind, "inspection", "emissions",
	"service_contract", "recall", garageInvoiceKind, "manual", "photo", garageOwnershipOther,
}

func documentsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageDocumentQuery {
	return db.GarageDocument.Query().Where(garagedocument.EntityID(itemID),
		garagedocument.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func originalDocumentAttachment(q *ent.AttachmentQuery) {
	q.WithEntity().WithThumbnail(WithThumbnailRelationships)
}

func validateOriginalDocument(gid uuid.UUID, file *ent.Attachment) error {
	if file == nil || file.Type == attachment.TypeThumbnail || file.Edges.Entity == nil {
		return &ent.NotFoundError{}
	}
	if IsExternalAttachment(file.MimeType) {
		if _, ok := ParseExternalAttachmentURL(file.Path); !ok {
			return ErrInvalidAttachmentReference
		}
		return nil
	}
	_, err := LocalAttachmentPath(gid, file.Path, file.MimeType)
	return err
}

func scopedDocumentOriginal(gid uuid.UUID) predicate.Attachment {
	return attachment.And(attachment.TypeNEQ(attachment.TypeThumbnail),
		attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

// ResolveGarageDocument checks both the item that indexes the document and the
// item that owns the original. Writers must pass the current transaction client.
func ResolveGarageDocument(ctx context.Context, db *ent.Client, gid, itemID, documentID uuid.UUID) (*ent.GarageDocument, error) {
	row, err := documentsForItem(db, gid, itemID).
		Where(garagedocument.ID(documentID), garagedocument.HasAttachmentWith(scopedDocumentOriginal(gid))).
		WithEntity().WithAttachment(originalDocumentAttachment).Only(ctx)
	if err != nil {
		return nil, err
	}
	return row, validateOriginalDocument(gid, row.Edges.Attachment)
}

// IndexGarageDocument records metadata for existing evidence. The original
// attachment and its ownership are immutable on each index entry.
func IndexGarageDocument(ctx context.Context, tx *ent.Tx, gid, itemID, documentID uuid.UUID, in GarageDocumentUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	if !slices.Contains(garageDocumentCategories, in.Category) ||
		!garage.ValidateOwnershipLabel(in.Title, 255, true) || !garage.ValidateOwnershipLabel(in.Notes, 2500, false) {
		return uuid.Nil, fmt.Errorf("%w: choose a document category and enter a title", garage.ErrOwnershipInput)
	}
	if err := garage.ValidateOwnershipDates(in.DocumentOn, ""); err != nil {
		return uuid.Nil, err
	}
	if documentID == uuid.Nil {
		if in.ExpectedRevision != 0 || in.AttachmentID == uuid.Nil {
			return uuid.Nil, garage.ErrOwnershipInput
		}
		file, err := tx.Attachment.Query().Where(attachment.ID(in.AttachmentID), scopedDocumentOriginal(gid)).
			WithEntity().Only(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		if err := validateOriginalDocument(gid, file); err != nil {
			return uuid.Nil, err
		}
		row, err := tx.GarageDocument.Create().SetEntityID(itemID).SetAttachmentID(file.ID).
			SetCategory(in.Category).SetTitle(in.Title).SetNotes(in.Notes).SetDocumentOn(in.DocumentOn).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if ent.IsConstraintError(err) {
			return uuid.Nil, ErrOwnershipConflict
		}
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	row, err := ResolveGarageDocument(ctx, tx.Client(), gid, itemID, documentID)
	if err != nil {
		return uuid.Nil, err
	}
	if row.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	if in.AttachmentID != row.AttachmentID {
		return uuid.Nil, fmt.Errorf("%w: index the new attachment separately", garage.ErrOwnershipInput)
	}
	err = tx.GarageDocument.UpdateOne(row).SetCategory(in.Category).SetTitle(in.Title).
		SetNotes(in.Notes).SetDocumentOn(in.DocumentOn).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	return row.ID, err
}

func (r *GarageRepository) GarageDocuments(ctx context.Context, gid, itemID, cursor uuid.UUID, category, search string, limit int, emergency bool) (GarageDocumentPage, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GarageDocumentPage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := usageItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return GarageDocumentPage{}, err
	}
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return GarageDocumentPage{}, err
	}
	out := GarageDocumentPage{GroupID: gid, ItemID: itemID, CanWrite: meterEligible(item) && g.GarageEnabled && !emergency,
		Documents: []GarageDocumentView{}}
	query := documentsForItem(tx.Client(), gid, itemID).
		Where(garagedocument.HasAttachmentWith(scopedDocumentOriginal(gid)))
	if category != "" {
		if !slices.Contains(garageDocumentCategories, category) {
			return out, garage.ErrOwnershipInput
		}
		query.Where(garagedocument.Category(category))
	}
	if search = strings.TrimSpace(search); search != "" {
		if !garage.ValidateOwnershipLabel(search, 255, false) {
			return out, garage.ErrOwnershipInput
		}
		query.Where(garagedocument.TitleContainsFold(search))
	}
	if cursor != uuid.Nil {
		found, err := query.Clone().Where(garagedocument.ID(cursor)).Exist(ctx)
		if err != nil {
			return out, err
		}
		if !found {
			return out, &ent.NotFoundError{}
		}
		query.Where(garagedocument.IDGT(cursor))
	}
	rows, err := query.WithAttachment(originalDocumentAttachment).WithEvidence().
		Order(ent.Asc(garagedocument.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return out, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = &rows[len(rows)-1].ID
	}
	out.Documents, err = garageDocumentViews(ctx, tx.Client(), gid, itemID, rows)
	return out, err
}

func garageDocumentViews(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, rows []*ent.GarageDocument) ([]GarageDocumentView, error) {
	attachments := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		if err := validateOriginalDocument(gid, row.Edges.Attachment); err != nil {
			return nil, err
		}
		attachments = append(attachments, row.AttachmentID)
	}
	relations, err := documentServiceLinks(ctx, db, gid, itemID, attachments)
	if err != nil {
		return nil, err
	}
	views := make([]GarageDocumentView, 0, len(rows))
	for _, row := range rows {
		file := row.Edges.Attachment
		out := GarageDocumentView{GarageDocumentFields: GarageDocumentFields{
			AttachmentID: file.ID, Category: row.Category, Title: row.Title, DocumentOn: row.DocumentOn, Notes: row.Notes,
		}, ID: row.ID, Revision: row.Revision, OriginalItemID: file.Edges.Entity.ID,
			Filename: EffectiveAttachmentFilename(file), MimeType: file.MimeType, External: IsExternalAttachment(file.MimeType), Links: []GarageDocumentLink{}}
		if thumb, err := AttachmentThumbnail(gid, file); err == nil {
			out.ThumbnailID = &thumb.ID
		}
		out.Links = append(out.Links, relations[file.ID]...)
		for _, link := range row.Edges.Evidence {
			out.Links = append(out.Links, ownershipDocumentLink(link))
		}
		views = append(views, out)
	}
	return views, nil
}

func documentServiceLinks(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, files []uuid.UUID) (map[uuid.UUID][]GarageDocumentLink, error) {
	links := make(map[uuid.UUID][]GarageDocumentLink)
	if len(files) == 0 {
		return links, nil
	}
	visitScope := servicevisit.And(servicevisit.GroupID(gid), servicevisit.EntityID(itemID))
	invoices, err := db.InvoiceAllocation.Query().Where(invoiceallocation.HasVisitWith(visitScope),
		invoiceallocation.HasInvoiceWith(serviceinvoice.GroupID(gid))).QueryInvoice().IDs(ctx)
	if err != nil {
		return nil, err
	}
	historyScope := historicalevent.And(historicalevent.GroupID(gid), historicalevent.EntityID(itemID))
	rows, err := db.ServiceEvidence.Query().Where(serviceevidence.AttachmentIDIn(files...), serviceevidence.Or(
		serviceevidence.HasVisitWith(visitScope),
		serviceevidence.HasHistoricalEventWith(historyScope),
		serviceevidence.InvoiceIDIn(invoices...),
	)).WithVisit(func(query *ent.ServiceVisitQuery) {
		query.Where(visitScope).WithEntry()
	}).WithHistoricalEvent(func(query *ent.HistoricalEventQuery) {
		query.Where(historyScope)
	}).WithInvoice(func(query *ent.ServiceInvoiceQuery) {
		query.Where(serviceinvoice.GroupID(gid), serviceinvoice.IDIn(invoices...))
	}).Order(ent.Asc(serviceevidence.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		link := GarageDocumentLink{ID: row.ID}
		switch {
		case row.Edges.Visit != nil:
			link.Kind, link.TargetID = garageVisitKind, row.Edges.Visit.ID
			if entry := row.Edges.Visit.Edges.Entry; entry != nil {
				link.Label = entry.Name
			}
		case row.Edges.HistoricalEvent != nil:
			link.Kind, link.TargetID, link.Label = "historical_event", row.Edges.HistoricalEvent.ID, row.Edges.HistoricalEvent.Title
		case row.Edges.Invoice != nil:
			invoice := row.Edges.Invoice
			link.Kind, link.TargetID, link.Label = garageInvoiceKind, invoice.ID, invoice.Number
			if link.Label == "" {
				link.Label = invoice.ProviderName
			}
		default:
			continue
		}
		links[row.AttachmentID] = append(links[row.AttachmentID], link)
	}
	return links, nil
}

func ownershipDocumentLink(row *ent.GarageDocumentEvidence) GarageDocumentLink {
	link := GarageDocumentLink{ID: row.ID}
	switch {
	case row.ProvenanceID != nil:
		link.Kind, link.TargetID = "provenance", *row.ProvenanceID
	case row.RenewalID != nil:
		link.Kind, link.TargetID = "renewal", *row.RenewalID
	case row.CoverageID != nil:
		link.Kind, link.TargetID = "coverage", *row.CoverageID
	case row.ObservationID != nil:
		link.Kind, link.TargetID = "component_observation", *row.ObservationID
	}
	return link
}

// LinkGarageDocument is shared by manual entry and accepted capture. Use this
// within the transaction that validates the destination and owns the write.
func LinkGarageDocument(ctx context.Context, tx *ent.Tx, gid, itemID, documentID uuid.UUID, target GarageDocumentTarget, now time.Time) (uuid.UUID, error) {
	document, err := ResolveGarageDocument(ctx, tx.Client(), gid, itemID, documentID)
	if err != nil {
		return uuid.Nil, err
	}
	in := tx.GarageDocumentEvidence.Create().SetDocumentID(documentID).SetCreatedAt(now).SetUpdatedAt(now)
	var forTarget predicate.GarageDocumentEvidence
	var revision int
	switch target.Kind {
	case "provenance":
		row, queryErr := tx.GarageProvenance.Query().Where(garageprovenance.ID(target.ID),
			garageprovenance.EntityID(itemID)).Only(ctx)
		if queryErr != nil {
			return uuid.Nil, queryErr
		}
		revision = row.Revision
		in.SetProvenanceID(target.ID)
		forTarget = garagedocumentevidence.ProvenanceID(target.ID)
	case "renewal":
		row, queryErr := tx.GarageRenewalTerm.Query().Where(garagerenewalterm.ID(target.ID),
			garagerenewalterm.EntityID(itemID)).Only(ctx)
		if queryErr != nil {
			return uuid.Nil, queryErr
		}
		revision = row.Revision
		in.SetRenewalID(target.ID)
		forTarget = garagedocumentevidence.RenewalID(target.ID)
	case "coverage":
		row, queryErr := tx.GarageCoverageTerm.Query().Where(garagecoverageterm.ID(target.ID),
			garagecoverageterm.EntityID(itemID)).Only(ctx)
		if queryErr != nil {
			return uuid.Nil, queryErr
		}
		revision = row.Revision
		in.SetCoverageID(target.ID)
		forTarget = garagedocumentevidence.CoverageID(target.ID)
	case "component_observation":
		row, queryErr := tx.CatalogComponentObservation.Query().Where(catalogcomponentobservation.ID(target.ID),
			catalogcomponentobservation.HasRoleWith(equipmentrole.EntityID(itemID))).Only(ctx)
		if queryErr != nil {
			return uuid.Nil, queryErr
		}
		revision = row.Revision
		in.SetObservationID(target.ID)
		forTarget = garagedocumentevidence.ObservationID(target.ID)
	case garageVisitKind, "historical_event", garageInvoiceKind:
		return linkGarageServiceEvidence(ctx, tx, gid, itemID, document, target, now)
	default:
		return uuid.Nil, garage.ErrOwnershipInput
	}
	if revision != target.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	prior, err := tx.GarageDocumentEvidence.Query().Where(garagedocumentevidence.DocumentID(documentID), forTarget).Only(ctx)
	if !ent.IsNotFound(err) {
		if err != nil {
			return uuid.Nil, err
		}
		return prior.ID, nil
	}
	created, err := in.Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return created.ID, nil
}

func (r *GarageRepository) RemoveGarageDocument(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, expectedRevision int) error {
	doc, err := ResolveGarageDocument(ctx, tx.Client(), gid, itemID, id)
	if err != nil {
		return err
	}
	if doc.Revision != expectedRevision {
		return ErrOwnershipRevision
	}
	hasEvidence, err := doc.QueryEvidence().Exist(ctx)
	if err != nil {
		return err
	}
	if hasEvidence {
		return fmt.Errorf("%w: unlink the document from its ownership records first", ErrOwnershipConflict)
	}
	if err := tx.GarageDocument.DeleteOne(doc).Exec(ctx); err != nil {
		if ent.IsConstraintError(err) {
			return ErrAttachmentReferenced
		}
		return err
	}
	return nil
}

func (r *GarageRepository) UnlinkGarageDocument(ctx context.Context, tx *ent.Tx, gid, itemID, documentID, linkID uuid.UUID) error {
	if _, err := ResolveGarageDocument(ctx, tx.Client(), gid, itemID, documentID); err != nil {
		return err
	}
	return tx.GarageDocumentEvidence.DeleteOneID(linkID).Where(garagedocumentevidence.DocumentID(documentID)).Exec(ctx)
}
