package repo

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturedraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocumentevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinspection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissueevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationproject"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerestorationtask"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageworkdocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
)

// ErrReferenceCursor indicates an invalid reference page boundary.
var ErrReferenceCursor = errors.New("invalid evidence cursor")

// DetailReference identifies a use of an attachment.
type DetailReference struct {
	ID       uuid.UUID `json:"id"`
	Kind     string    `json:"kind"`
	RecordID uuid.UUID `json:"recordId"`
	ItemID   uuid.UUID `json:"itemId"`
}

// DetailReferences contains a page of uses of the original file.
type DetailReferences struct {
	GroupID      uuid.UUID         `json:"groupId"`
	OwnerID      uuid.UUID         `json:"ownerId"`
	AttachmentID uuid.UUID         `json:"attachmentId"`
	Uses         []DetailReference `json:"uses"`
	NextCursor   string            `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

// DetailReferences finds linked uses within the caller's collection.
// Every page starts at the original, even if the caller came from a linked
// document on another item. The cursor only selects a source and row position.
func (r *EntityRepository) DetailReferences(ctx context.Context, g Group, owner, file uuid.UUID, cursor string, limit int) (DetailReferences, error) {
	out := DetailReferences{GroupID: g.ID, OwnerID: owner, AttachmentID: file, Uses: []DetailReference{}}
	if limit < 1 || limit > 50 {
		return out, ErrReferenceCursor
	}
	original, err := r.db.Attachment.Query().Where(attachment.ID(file), scopedDocumentOriginal(g.ID), attachment.HasEntityWith(entity.ID(owner))).WithEntity().Only(ctx)
	if err != nil {
		return out, err
	}
	if err = validateOriginalDocument(g.ID, original); err != nil {
		return out, err
	}
	access, err := r.detailCableAccess(ctx, g)
	if err != nil {
		return out, err
	}
	add := func(link uuid.UUID, kind string, record, item uuid.UUID) {
		out.Uses = append(out.Uses, DetailReference{ID: link, Kind: kind, RecordID: record, ItemID: item})
	}
	sources := r.documentSources(ctx, g, file, owner, add)
	sources = append(sources, r.relatedSources(ctx, g, file, access, add)...)
	index := 0
	after := uuid.Nil
	if cursor != "" {
		raw, position, ok := strings.Cut(cursor, ":")
		if !ok {
			return out, ErrReferenceCursor
		}
		index, err = strconv.Atoi(raw)
		if err != nil || index < 0 || index >= len(sources) {
			return out, ErrReferenceCursor
		}
		after, err = uuid.Parse(position)
		if err != nil {
			return out, ErrReferenceCursor
		}
	}
	for ; index < len(sources); index++ {
		start := len(out.Uses)
		if err := sources[index](after, limit+1-start); err != nil {
			return out, err
		}
		if len(out.Uses) > limit {
			if start < limit {
				after = out.Uses[limit-1].ID
			}
			out.NextCursor = strconv.Itoa(index) + ":" + after.String()
			out.Uses = out.Uses[:limit]
			break
		}
		after = uuid.Nil
	}
	return out, nil
}

type referenceSource func(uuid.UUID, int) error
type addReference func(uuid.UUID, string, uuid.UUID, uuid.UUID)

func (r *EntityRepository) documentSources(ctx context.Context, g Group, file, owner uuid.UUID, add addReference) []referenceSource {
	scope := entity.HasGroupWith(group.ID(g.ID))
	doc := garagedocument.And(garagedocument.AttachmentID(file), garagedocument.HasEntityWith(scope))
	return []referenceSource{
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageDocument.Query().Where(doc, garagedocument.IDGT(after)).Order(ent.Asc(garagedocument.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "document", row.ID, row.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageDocumentEvidence.Query().Where(garagedocumentevidence.HasDocumentWith(doc), garagedocumentevidence.IDGT(after)).WithDocument().Order(ent.Asc(garagedocumentevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				link := ownershipDocumentLink(row)
				add(row.ID, link.Kind, link.TargetID, row.Edges.Document.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageWorkDocument.Query().Where(garageworkdocument.HasDocumentWith(doc), garageworkdocument.Or(garageworkdocument.HasIssueWith(garageissue.HasEntityWith(scope)), garageworkdocument.HasProjectWith(garagerestorationproject.HasEntityWith(scope))), garageworkdocument.IDGT(after)).WithDocument().Order(ent.Asc(garageworkdocument.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if row.IssueID != nil {
					add(row.ID, "issue", *row.IssueID, row.Edges.Document.EntityID)
				} else if row.ProjectID != nil {
					add(row.ID, "project", *row.ProjectID, row.Edges.Document.EntityID)
				}
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.ServiceEvidence.Query().Where(serviceevidence.AttachmentID(file), serviceevidence.Or(serviceevidence.HasVisitWith(servicevisit.GroupID(g.ID)), serviceevidence.HasHistoricalEventWith(historicalevent.GroupID(g.ID)), serviceevidence.HasInvoiceWith(serviceinvoice.GroupID(g.ID))), serviceevidence.IDGT(after)).WithVisit(func(q *ent.ServiceVisitQuery) { q.Where(servicevisit.GroupID(g.ID)) }).WithHistoricalEvent(func(q *ent.HistoricalEventQuery) { q.Where(historicalevent.GroupID(g.ID)) }).WithInvoice(func(q *ent.ServiceInvoiceQuery) { q.Where(serviceinvoice.GroupID(g.ID)) }).Order(ent.Asc(serviceevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				switch {
				case row.Edges.Visit != nil:
					add(row.ID, "visit", row.Edges.Visit.ID, row.Edges.Visit.EntityID)
				case row.Edges.HistoricalEvent != nil:
					add(row.ID, "historical", row.Edges.HistoricalEvent.ID, row.Edges.HistoricalEvent.EntityID)
				case row.Edges.Invoice != nil:
					add(row.ID, "invoice", row.Edges.Invoice.ID, owner)
				}
			}
			return nil
		},
	}
}
func (r *EntityRepository) relatedSources(ctx context.Context, g Group, file uuid.UUID, access string, add addReference) []referenceSource {
	scope := entity.HasGroupWith(group.ID(g.ID))
	return []referenceSource{
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageIssueEvidence.Query().Where(garageissueevidence.AttachmentID(file), garageissueevidence.HasObservationWith(garageobservation.HasIssueWith(garageissue.HasEntityWith(scope))), garageissueevidence.IDGT(after)).WithObservation(func(q *ent.GarageObservationQuery) { q.WithIssue() }).Order(ent.Asc(garageissueevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "observation", row.Edges.Observation.ID, row.Edges.Observation.Edges.Issue.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageIssueEvidence.Query().Where(garageissueevidence.AttachmentID(file), garageissueevidence.HasInspectionWith(garageinspection.HasEntityWith(scope)), garageissueevidence.IDGT(after)).WithInspection().Order(ent.Asc(garageissueevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "inspection", row.Edges.Inspection.ID, row.Edges.Inspection.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageIssueEvidence.Query().Where(garageissueevidence.AttachmentID(file), garageissueevidence.HasTaskWith(garagerestorationtask.HasProjectWith(garagerestorationproject.HasEntityWith(scope))), garageissueevidence.IDGT(after)).WithTask(func(q *ent.GarageRestorationTaskQuery) { q.WithProject() }).Order(ent.Asc(garageissueevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "task", row.Edges.Task.ID, row.Edges.Task.Edges.Project.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.GarageExpense.Query().Where(garageexpense.GroupID(g.ID), garageexpense.AttachmentID(file), garageexpense.IDGT(after)).Order(ent.Asc(garageexpense.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "expense", row.ID, row.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.CaptureSource.Query().Where(capturesource.GroupID(g.ID), capturesource.AttachmentID(file), capturesource.IDGT(after)).Order(ent.Asc(capturesource.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "capture", row.ID, row.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			rows, err := r.db.CaptureDraft.Query().Where(capturedraft.GroupID(g.ID), capturedraft.AttachmentID(file), capturedraft.IDGT(after)).Order(ent.Asc(capturedraft.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "draft", row.ID, row.EntityID)
			}
			return nil
		},
		func(after uuid.UUID, n int) error {
			if access != CableRead && access != CableWrite {
				return nil
			}
			rows, err := r.db.CableEvidence.Query().Where(cableevidence.GroupID(g.ID), cableevidence.AttachmentID(file), cableevidence.HasProfileWith(cableprofile.GroupID(g.ID)), cableevidence.IDGT(after)).WithProfile().Order(ent.Asc(cableevidence.FieldID)).Limit(n).All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				add(row.ID, "cable", row.ID, row.Edges.Profile.EntityID)
			}
			return nil
		},
	}
}
