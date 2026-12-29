package repo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturedraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturesource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"gocloud.dev/blob"
)

const (
	captureDraftLimit = 20
	captureDraftTTL   = 24 * time.Hour
	captureVisitFact  = "visit"
)

var (
	ErrCaptureSourceRead    = errors.New("capture original exceeds its size limit or could not be read")
	ErrCaptureSourceChanged = errors.New("the capture original changed; select the source again")
	ErrCaptureDraftLimit    = errors.New("dismiss or confirm an existing draft before preparing another")
	ErrCaptureAlreadyUsed   = errors.New("the selected source was already confirmed for this item")
)

type CaptureAttachment struct {
	ID         uuid.UUID
	DocumentID *uuid.UUID
	OwnerID    uuid.UUID
	Path       string
	Title      string
	Data       []byte
}

func captureAttachment(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, documentID *uuid.UUID) (*ent.Attachment, error) {
	if documentID != nil {
		doc, err := ResolveGarageDocument(ctx, db, gid, itemID, *documentID)
		if err != nil {
			return nil, err
		}
		if id != uuid.Nil && id != doc.AttachmentID {
			return nil, ErrCaptureSourceChanged
		}
		return doc.Edges.Attachment, nil
	}
	return db.Attachment.Query().Where(
		attachment.ID(id), attachment.TypeNEQ(attachment.TypeThumbnail),
		attachment.HasEntityWith(entity.ID(itemID), entity.HasGroupWith(group.ID(gid))),
	).WithEntity().Only(ctx)
}

func (r *AttachmentRepo) ReadCaptureAttachment(ctx context.Context, gid, itemID, id uuid.UUID, documentID *uuid.UUID, limit int64) (CaptureAttachment, error) {
	row, err := captureAttachment(ctx, r.db, gid, itemID, id, documentID)
	if err != nil {
		return CaptureAttachment{}, err
	}
	key, err := r.AttachmentBlobKey(gid, row.Path, row.MimeType)
	if err != nil {
		return CaptureAttachment{}, err
	}
	bucket, err := blob.OpenBucket(ctx, r.GetConnString())
	if err != nil {
		return CaptureAttachment{}, ErrCaptureSourceChanged
	}
	defer func() { _ = bucket.Close() }()
	reader, err := bucket.NewReader(ctx, key, nil)
	if err != nil {
		return CaptureAttachment{}, ErrCaptureSourceChanged
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return CaptureAttachment{}, ErrCaptureSourceRead
	}
	return CaptureAttachment{ID: row.ID, DocumentID: documentID, OwnerID: row.Edges.Entity.ID, Path: row.Path, Title: row.Title, Data: data}, nil
}

func (r *AttachmentRepo) RecheckCaptureAttachment(ctx context.Context, gid, itemID uuid.UUID, source CaptureAttachment) error {
	return CheckCaptureAttachment(ctx, r.db, gid, itemID, source)
}

func CheckCaptureAttachment(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, source CaptureAttachment) error {
	row, err := captureAttachment(ctx, db, gid, itemID, source.ID, source.DocumentID)
	if ent.IsNotFound(err) {
		return ErrCaptureSourceChanged
	}
	if err != nil {
		return err
	}
	if row.Path != source.Path || row.Edges.Entity.ID != source.OwnerID {
		return ErrCaptureSourceChanged
	}
	_, err = LocalAttachmentPath(gid, row.Path, row.MimeType)
	return err
}

type CaptureDraftCreate struct {
	Attachment     CaptureAttachment
	Digest         string
	Task           string
	Provider       string
	Model          string
	Payload        string
	PreparationKey string
}

// FindCapturePreparation looks up only unexpired drafts scoped to the same
// collection, target, original, content and preparation parameters. Older
// drafts without a preparation key remain readable but are not reused.
func (r *GarageRepository) FindCapturePreparation(ctx context.Context, gid, itemID uuid.UUID, in CaptureDraftCreate, now time.Time) (*ent.CaptureDraft, error) {
	return findCapturePreparation(ctx, r.db, gid, itemID, in, now)
}

func findCapturePreparation(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, in CaptureDraftCreate, now time.Time) (*ent.CaptureDraft, error) {
	if in.PreparationKey == "" {
		return nil, nil
	}
	q := db.CaptureDraft.Query().Where(capturedraft.GroupID(gid), capturedraft.EntityID(itemID),
		capturedraft.AttachmentID(in.Attachment.ID), capturedraft.Digest(in.Digest), capturedraft.Task(in.Task),
		capturedraft.Provider(in.Provider), capturedraft.Model(in.Model), capturedraft.ExpiresAtGT(now),
		capturedraft.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if in.Attachment.DocumentID == nil {
		q.Where(capturedraft.DocumentIDIsNil())
	} else {
		q.Where(capturedraft.DocumentID(*in.Attachment.DocumentID))
	}
	rows, err := q.Order(ent.Asc(capturedraft.FieldCreatedAt, capturedraft.FieldID)).Limit(captureDraftLimit).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		var key struct {
			PreparationKey string `json:"preparationKey"`
		}
		if err := json.Unmarshal([]byte(row.Payload), &key); err != nil {
			return nil, err
		}
		if key.PreparationKey == in.PreparationKey {
			return row, nil
		}
	}
	return nil, nil
}

func (r *GarageRepository) CheckCaptureDraftRoom(ctx context.Context, gid uuid.UUID, now time.Time) error {
	return checkCaptureDraftRoom(ctx, r.db, gid, now)
}

func checkCaptureDraftRoom(ctx context.Context, db *ent.Client, gid uuid.UUID, now time.Time) error {
	n, err := db.CaptureDraft.Query().Where(capturedraft.GroupID(gid), capturedraft.ExpiresAtGT(now)).Count(ctx)
	if err != nil {
		return err
	}
	if n >= captureDraftLimit {
		return ErrCaptureDraftLimit
	}
	return nil
}

func (r *GarageRepository) CreateCaptureDraft(ctx context.Context, gid, itemID uuid.UUID, in CaptureDraftCreate, now time.Time) (*ent.CaptureDraft, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return nil, err
	}
	if !collection.GarageEnabled {
		return nil, ErrGarageDisabled
	}
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
		return nil, err
	}
	if err := CheckCaptureAttachment(ctx, tx.Client(), gid, itemID, in.Attachment); err != nil {
		return nil, err
	}
	existing, err := findCapturePreparation(ctx, tx.Client(), gid, itemID, in, now)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if in.Task != "csv" || existing.Payload == in.Payload {
			return existing, nil
		}
		// A changed CSV review must invalidate the old draft ID rather than
		// silently changing what an already-open review would confirm.
		if err := tx.CaptureDraft.DeleteOneID(existing.ID).Exec(ctx); err != nil {
			return nil, err
		}
	}
	if err := checkCaptureDraftRoom(ctx, tx.Client(), gid, now); err != nil {
		return nil, err
	}
	row, err := tx.CaptureDraft.Create().SetGroupID(gid).SetEntityID(itemID).SetAttachmentID(in.Attachment.ID).
		SetNillableDocumentID(in.Attachment.DocumentID).
		SetDigest(in.Digest).SetTask(in.Task).SetProvider(in.Provider).SetModel(in.Model).SetPayload(in.Payload).
		SetCreatedAt(now).SetUpdatedAt(now).SetExpiresAt(now.Add(captureDraftTTL)).Save(ctx)
	if err != nil {
		return nil, err
	}
	return row, tx.Commit()
}

func ReadCaptureDraft(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID, now time.Time) (*ent.CaptureDraft, error) {
	return db.CaptureDraft.Query().Where(capturedraft.ID(id), capturedraft.GroupID(gid), capturedraft.EntityID(itemID),
		capturedraft.ExpiresAtGT(now), capturedraft.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
}

func (r *GarageRepository) CaptureDraft(ctx context.Context, gid, itemID, id uuid.UUID, now time.Time) (*ent.CaptureDraft, error) {
	return ReadCaptureDraft(ctx, r.db, gid, itemID, id, now)
}

type CaptureDraftSummary struct {
	ID           uuid.UUID  `json:"id"`
	AttachmentID uuid.UUID  `json:"attachmentId"`
	DocumentID   *uuid.UUID `json:"documentId,omitempty" extensions:"x-nullable,x-omitempty"`
	Task         string     `json:"task"`
	Provider     string     `json:"provider"`
	Model        string     `json:"model"`
	ExpiresAt    time.Time  `json:"expiresAt"`
}

func SummarizeCaptureDraft(row *ent.CaptureDraft) CaptureDraftSummary {
	return CaptureDraftSummary{
		ID: row.ID, AttachmentID: row.AttachmentID, DocumentID: row.DocumentID, Task: row.Task, Provider: row.Provider,
		Model: row.Model, ExpiresAt: row.ExpiresAt,
	}
}

func (r *GarageRepository) CaptureDrafts(ctx context.Context, gid, itemID uuid.UUID, now time.Time) ([]CaptureDraftSummary, error) {
	if _, err := serviceItem(ctx, r.db, gid, itemID); err != nil {
		return nil, err
	}
	drafts, err := r.db.CaptureDraft.Query().Where(capturedraft.GroupID(gid), capturedraft.EntityID(itemID), capturedraft.ExpiresAtGT(now)).
		Order(ent.Desc(capturedraft.FieldCreatedAt), ent.Asc(capturedraft.FieldID)).Limit(captureDraftLimit).
		Select(capturedraft.FieldID, capturedraft.FieldAttachmentID, capturedraft.FieldDocumentID, capturedraft.FieldTask,
			capturedraft.FieldProvider, capturedraft.FieldModel, capturedraft.FieldExpiresAt).All(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]CaptureDraftSummary, 0, len(drafts))
	for _, draft := range drafts {
		rows = append(rows, SummarizeCaptureDraft(draft))
	}
	return rows, nil
}

func (r *GarageRepository) DismissCaptureDraft(ctx context.Context, gid, itemID, id uuid.UUID) error {
	_, err := r.db.CaptureDraft.Delete().Where(capturedraft.ID(id), capturedraft.GroupID(gid), capturedraft.EntityID(itemID),
		capturedraft.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Exec(ctx)
	return err
}

func (r *GarageRepository) PurgeCaptureDrafts(ctx context.Context, now time.Time) error {
	_, err := r.db.CaptureDraft.Delete().Where(capturedraft.ExpiresAtLTE(now)).Exec(ctx)
	return err
}

func (r *GarageRepository) CaptureDigestSeen(ctx context.Context, gid uuid.UUID, digest string) (bool, error) {
	return r.db.CaptureSource.Query().Where(capturesource.GroupID(gid), capturesource.Digest(digest)).Exist(ctx)
}

func CaptureSourceExists(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, sourceKey string) (bool, error) {
	return tx.CaptureSource.Query().Where(capturesource.GroupID(gid), capturesource.EntityID(itemID),
		capturesource.SourceKey(sourceKey)).Exist(ctx)
}

func (r *GarageRepository) CaptureItem(ctx context.Context, gid, itemID uuid.UUID) (*ent.Entity, error) {
	return serviceItem(ctx, r.db, gid, itemID)
}

// CaptureInvoiceSeen flags a potentially duplicate visit before confirmation.
// Shop is optional because partial originals may only include an invoice number.
func (r *GarageRepository) CaptureInvoiceSeen(ctx context.Context, gid, itemID uuid.UUID, number, shop string) (bool, error) {
	q := r.db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(itemID), servicevisit.InvoiceNumberEqualFold(number))
	if shop != "" {
		q.Where(servicevisit.ProviderNameEqualFold(shop))
	}
	return q.Exist(ctx)
}

type CaptureFact struct {
	Kind      string
	ID        uuid.UUID
	SourceKey string
	Location  string
}

// IndexCaptureOriginal reuses an existing M8 document for the attachment or
// indexes it at confirmation, when the reviewer is explicitly saving facts.
func IndexCaptureOriginal(ctx context.Context, tx *ent.Tx, draft *ent.CaptureDraft, source CaptureAttachment, now time.Time) (uuid.UUID, error) {
	if draft.DocumentID != nil {
		return *draft.DocumentID, nil
	}
	docID, err := documentsForItem(tx.Client(), draft.GroupID, draft.EntityID).
		Where(garagedocument.AttachmentID(draft.AttachmentID)).FirstID(ctx)
	if !ent.IsNotFound(err) {
		return docID, err
	}
	category := garageOwnershipOther
	switch draft.Task {
	case "invoice":
		category = garageInvoiceKind
	case "odometer":
		category = "photo"
	}
	title := source.Title
	if !garage.ValidateOwnershipLabel(title, 255, true) {
		title = "Capture original"
	}
	return IndexGarageDocument(ctx, tx, draft.GroupID, draft.EntityID, uuid.Nil,
		GarageDocumentUpdate{GarageDocumentFields: GarageDocumentFields{
			AttachmentID: draft.AttachmentID, Category: category, Title: title,
		}}, now)
}

func SaveCaptureSource(ctx context.Context, tx *ent.Tx, draft *ent.CaptureDraft, documentID uuid.UUID, fact CaptureFact, now time.Time) error {
	create := tx.CaptureSource.Create().SetGroupID(draft.GroupID).SetEntityID(draft.EntityID).
		SetAttachmentID(draft.AttachmentID).SetDocumentID(documentID).SetDigest(draft.Digest).SetSourceKey(fact.SourceKey).
		SetTask(draft.Task).SetProvider(draft.Provider).SetModel(draft.Model).SetSourceLocation(fact.Location).
		SetCreatedAt(now).SetUpdatedAt(now)
	switch fact.Kind {
	case "reading":
		create.SetUsageReadingID(fact.ID)
	case captureVisitFact:
		create.SetServiceVisitID(fact.ID)
	case "history":
		create.SetHistoricalEventID(fact.ID)
	case capture.DispositionRow:
		create.SetItemDisposition(true)
	default:
		return errors.New("unknown accepted capture fact")
	}
	return create.Exec(ctx)
}

func (r *GarageRepository) ExistingCaptureSourceKeys(ctx context.Context, gid, itemID uuid.UUID, keys []string) ([]string, error) {
	return r.db.CaptureSource.Query().Where(capturesource.GroupID(gid), capturesource.EntityID(itemID),
		capturesource.SourceKeyIn(keys...)).Select(capturesource.FieldSourceKey).Strings(ctx)
}

// PreviewCaptureReadings evaluates a batch in order against the same meter
// transaction used for confirmation. No records or reminder state commit.
func (r *GarageRepository) PreviewCaptureReadings(ctx context.Context, gid uuid.UUID, changes []UsageReadingChange, now time.Time) ([]error, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	results := make([]error, len(changes))
	for i, change := range changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_, results[i] = r.ApplyUsageReading(ctx, tx, gid, change, now)
	}
	return results, nil
}

func (r *GarageRepository) PreviewDispositionRows(ctx context.Context, gid, itemID uuid.UUID, rows []capture.CSVRow) (*time.Time, error) {
	var dispositions []int
	for i := range rows {
		if rows[i].Kind == capture.DispositionRow {
			dispositions = append(dispositions, i)
		}
	}
	if len(dispositions) == 0 {
		return nil, nil
	}
	item, err := vehicleItem(ctx, r.db, gid, itemID)
	if err != nil {
		return nil, err
	}
	for _, i := range dispositions {
		row := &rows[i]
		d := garage.DispositionFields{Kind: row.DispositionKind, Precision: row.DatePrecision, Date: row.Date}
		days, _ := d.Bounds()
		if item.Edges.VehicleProfile == nil || !meterEligible(item) {
			row.Problems = append(row.Problems, "A vehicle profile is required")
		}
		if dispositionFields(item) != nil {
			row.Problems = append(row.Problems, "Use the Garage disposition editor to correct the existing disposition")
		}
		if days.To != "" && days.To < types.DateFromDBTime(item.PurchaseDate).String() {
			row.Problems = append(row.Problems, "This period precedes the acquisition date")
		}
		if len(dispositions) > 1 {
			row.Problems = append(row.Problems, "Supply only one disposition for this vehicle in the CSV")
		}
	}
	return &item.UpdatedAt, nil
}
