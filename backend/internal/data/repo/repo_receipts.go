package repo

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"math"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts/admit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptclaim"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptdirectoryrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptline"
	"gocloud.dev/blob"
)

// ReceiptRepository manages originals and derived records within a collection.
type ReceiptRepository struct {
	db    *ent.Client
	files *AttachmentRepo
}

var (
	// ErrReceiptAttached protects matching originals even after recategorization.
	ErrReceiptAttached = errors.New("still attached to an item")
	// ErrReceiptUnchecked prevents deletion when legacy file checks were incomplete.
	ErrReceiptUnchecked = errors.New("attached files could not be checked")
	// ErrReceiptClaimed protects lines that still back purchases.
	ErrReceiptClaimed = errors.New("receipt has claimed lines")
)

// ReceiptClaimOut identifies an item using units from a receipt line.
type ReceiptClaimOut struct {
	EntityID   uuid.UUID `json:"entityId"`
	EntityName string    `json:"entityName"`
	Quantity   float64   `json:"quantity"`
}

// ReceiptLineOut reports amounts in major currency units and remaining quantity.
type ReceiptLineOut struct {
	ID       uuid.UUID `json:"id"`
	Position int       `json:"position"`
	Page     int       `json:"page"`

	Description string `json:"description"`
	SKU         string `json:"sku"`

	Quantity          float64           `json:"quantity"`
	Discount          *float64          `json:"discount"`
	UnitPrice         *float64          `json:"unitPrice"`
	LineTotal         *float64          `json:"lineTotal"`
	AllocatedDiscount float64           `json:"allocatedDiscount"`
	Net               *float64          `json:"net"`       // LineTotal − AllocatedDiscount
	Unclaimed         float64           `json:"unclaimed"` // Quantity − claimed
	Claims            []ReceiptClaimOut `json:"claims"`
}

// ReceiptOut is the member-visible projection of a receipt.
type ReceiptOut struct {
	ID uuid.UUID `json:"id"`

	Filename string `json:"filename"`
	MimeType string `json:"mimeType"`
	State    string `json:"state"`
	Kind     string `json:"kind"`

	Merchant    string `json:"merchant"`
	OrderNumber string `json:"orderNumber"`
	OrderDate   string `json:"orderDate"`
	Currency    string `json:"currency"`

	Subtotal *float64 `json:"subtotal"`
	Discount *float64 `json:"discount"`
	Tax      *float64 `json:"tax"`
	Shipping *float64 `json:"shipping"`
	Total    *float64 `json:"total"`

	Notes      string `json:"notes"`
	ParseError string `json:"parseError"`

	Size int64 `json:"size"`

	CreatedAt time.Time `json:"createdAt"`

	ClaimedLines int              `json:"claimedLines"`
	Lines        []ReceiptLineOut `json:"lines"`
}

// StageReceiptFile reserves a collection content key through the restore deadline.
func (r *AttachmentRepo) StageReceiptFile(ctx context.Context, gid uuid.UUID, src io.Reader, until time.Time) (EnrichBlob, error) {
	if !until.After(time.Now()) {
		return EnrichBlob{}, context.DeadlineExceeded
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	s, err := r.stageUntil(ctx, gid, src, until)
	if err != nil {
		return EnrichBlob{}, err
	}
	return EnrichBlob{gid, s}, nil
}

// PublishRestoredBlob consumes a live staging claim in the restore transaction.
func PublishRestoredBlob(ctx context.Context, tx *sql.Tx, driver string, b EnrichBlob) (string, error) {
	query := "DELETE FROM attachment_cleanup_jobs WHERE path = ? AND claim_token = ? AND run_after > ?"
	if driver == dialect.Postgres {
		query = "DELETE FROM attachment_cleanup_jobs WHERE path = $1 AND claim_token = $2 AND run_after > $3"
	}
	res, err := tx.ExecContext(ctx, query, b.staged.Path, b.staged.token, time.Now())
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", errors.New("receipt upload claim expired")
	}
	return b.staged.Path, nil
}

// Upload publishes the row and consumes the storage claim atomically.
// A concurrent winner is visible when we acquire the gate after staging.
func (r *ReceiptRepository) Upload(ctx context.Context, gid, uid uuid.UUID, filename string, data []byte) (ReceiptOut, bool, error) {
	_, mime, name, err := admit.Receipt(ctx, data, filename)
	if err != nil {
		return ReceiptOut{}, false, err
	}
	s, err := r.files.stageAttachment(ctx, gid, bytes.NewReader(data))
	if err != nil {
		return ReceiptOut{}, false, err
	}
	published := false
	defer func() {
		if !published {
			r.files.abandonStagedAttachment(ctx, s)
		}
	}()
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return ReceiptOut{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := tx.Receipt.Query().Where(receipt.GroupID(gid), receipt.Sha256(s.sha256)).Only(ctx)
	duplicate := err == nil
	if ent.IsNotFound(err) {
		row, err = tx.Receipt.Create().SetGroupID(gid).SetUploadedBy(uid).SetFilename(name).
			SetStoragePath(s.Path).SetMimeType(mime).SetSize(s.size).SetSha256(s.sha256).Save(ctx)
	}
	if err != nil {
		return ReceiptOut{}, false, err
	}
	if err = s.publish(ctx, tx); err != nil {
		return ReceiptOut{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return ReceiptOut{}, false, err
	}
	published = true
	return receiptHeader(row), duplicate, nil
}

// IsReceiptDigest checks an original across the entire collection, irrespective of category.
func (r *ReceiptRepository) IsReceiptDigest(ctx context.Context, gid uuid.UUID, digest string) (bool, error) {
	return r.db.Receipt.Query().Where(receipt.GroupID(gid), receipt.Sha256(digest)).Exist(ctx)
}

func receiptAmount(n *int64, exp int) *float64 {
	if n == nil {
		return nil
	}
	v := float64(*n) / math.Pow10(exp)
	return &v
}

func receiptHeader(h *ent.Receipt) ReceiptOut {
	e := h.CurrencyExponent
	return ReceiptOut{
		ID: h.ID, Filename: h.Filename, MimeType: h.MimeType, State: h.State, Kind: h.Kind,
		Merchant: h.Merchant, OrderNumber: h.OrderNumber, OrderDate: h.OrderDate, Currency: h.Currency,
		Subtotal: receiptAmount(h.Subtotal, e), Discount: receiptAmount(h.Discount, e),
		Tax: receiptAmount(h.Tax, e), Shipping: receiptAmount(h.Shipping, e), Total: receiptAmount(h.Total, e),
		Notes: h.Notes, ParseError: h.ParseError,
		Size: h.Size, CreatedAt: h.CreatedAt, Lines: []ReceiptLineOut{},
	}
}

// List returns matching headers and claimed line counts, newest first.
func (r *ReceiptRepository) List(ctx context.Context, gid uuid.UUID, q string, page, size int) (PaginationResult[ReceiptOut], error) {
	out := PaginationResult[ReceiptOut]{Page: max(1, page), PageSize: min(100, max(size, 1)), Items: []ReceiptOut{}}
	query := r.db.Receipt.Query().Where(receipt.GroupID(gid))
	if q != "" {
		query.Where(receipt.Or(receipt.FilenameContainsFold(q), receipt.MerchantContainsFold(q), receipt.OrderNumberContainsFold(q)))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return out, err
	}
	out.Total = total
	rows, err := query.Order(ent.Desc(receipt.FieldCreatedAt, receipt.FieldID)).Offset(calculateOffset(out.Page, out.PageSize)).Limit(out.PageSize).All(ctx)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, h := range rows {
		ids[i] = h.ID
	}
	// Count each claimed line once, even when several items share it.
	claimed, err := r.db.ReceiptLine.Query().Where(receiptline.GroupID(gid), receiptline.ReceiptIDIn(ids...), func(s *entsql.Selector) {
		claims := entsql.Table(receiptclaim.Table)
		s.Where(entsql.In(s.C(receiptline.FieldID), entsql.Select(claims.C(receiptclaim.FieldLineID)).From(claims).Where(entsql.EQ(claims.C(receiptclaim.FieldGroupID), gid))))
	}).Select(receiptline.FieldID, receiptline.FieldReceiptID).All(ctx)
	if err != nil {
		return out, err
	}
	counts := make(map[uuid.UUID]int)
	for _, l := range claimed {
		counts[l.ReceiptID]++
	}
	for _, row := range rows {
		h := receiptHeader(row)
		h.ClaimedLines = counts[row.ID]
		out.Items = append(out.Items, h)
	}
	return out, nil
}

// Get includes the ordered lines and the items claiming each one.
func (r *ReceiptRepository) Get(ctx context.Context, gid, id uuid.UUID) (ReceiptOut, error) {
	h, err := r.db.Receipt.Query().Where(receipt.GroupID(gid), receipt.ID(id)).Only(ctx)
	if err != nil {
		return ReceiptOut{}, err
	}
	out := receiptHeader(h)
	lines, err := r.db.ReceiptLine.Query().Where(receiptline.GroupID(gid), receiptline.ReceiptID(id)).Order(ent.Asc(receiptline.FieldPosition)).All(ctx)
	if err != nil {
		return ReceiptOut{}, err
	}
	claims, err := r.db.ReceiptClaim.Query().Where(receiptclaim.GroupID(gid), receiptclaim.HasLineWith(receiptline.ReceiptID(id), receiptline.GroupID(gid))).WithEntity(func(q *ent.EntityQuery) { q.Where(entity.HasGroupWith(group.ID(gid))).Select(entity.FieldName) }).All(ctx)
	if err != nil {
		return ReceiptOut{}, err
	}
	byLine := map[uuid.UUID][]ReceiptClaimOut{}
	for _, c := range claims {
		if item := c.Edges.Entity; item != nil {
			byLine[c.LineID] = append(byLine[c.LineID], ReceiptClaimOut{item.ID, item.Name, c.Quantity})
		}
	}
	e := h.CurrencyExponent
	for _, l := range lines {
		line := ReceiptLineOut{
			ID: l.ID, Position: l.Position, Page: l.Page, Description: l.Description, SKU: l.Sku,
			Quantity: l.Quantity, UnitPrice: receiptAmount(l.UnitPrice, e), Discount: receiptAmount(l.Discount, e),
			LineTotal: receiptAmount(l.LineTotal, e), AllocatedDiscount: *receiptAmount(&l.AllocatedDiscount, e),
			Unclaimed: l.Quantity, Claims: append([]ReceiptClaimOut{}, byLine[l.ID]...),
		}
		if l.LineTotal != nil {
			net := *l.LineTotal - l.AllocatedDiscount
			line.Net = receiptAmount(&net, e)
		}
		if len(line.Claims) > 0 {
			out.ClaimedLines++
		}
		for _, c := range line.Claims {
			line.Unclaimed -= c.Quantity
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

// Original reads the unmodified file after checking collection ownership.
func (r *ReceiptRepository) Original(ctx context.Context, gid, id uuid.UUID) ([]byte, ReceiptOut, error) {
	h, err := r.db.Receipt.Query().Where(receipt.GroupID(gid), receipt.ID(id)).Only(ctx)
	if err != nil {
		return nil, ReceiptOut{}, err
	}
	key, err := r.files.AttachmentBlobKey(gid, h.StoragePath, h.MimeType)
	if err != nil {
		return nil, ReceiptOut{}, err
	}
	bucket, err := blob.OpenBucket(ctx, r.files.GetConnString())
	if err != nil {
		return nil, ReceiptOut{}, err
	}
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(ctx, key)
	return data, receiptHeader(h), err
}

// ResolveDigests performs all bucket reads before taking any writer lock.
// Persist partial progress under the same scope and path predicate so that
// a retry can finish a large collection without touching a replaced file.
func (r *AttachmentRepo) ResolveDigests(ctx context.Context, gid uuid.UUID, size int64) error {
	scope := collectionOriginals(gid, size)
	hashes, readErr := r.digestCandidates(ctx, gid, size, scope)
	for id, h := range hashes {
		update := r.db.Attachment.Update().Where(attachment.ID(id), scope, attachment.Sha256IsNil(), attachment.Path(h.path)).SetSize(h.size)
		if h.digest != "" {
			update.SetSha256(h.digest)
		}
		if err := update.Exec(ctx); err != nil {
			return err
		}
	}
	return readErr
}

// Collection deletion cascades the directory itself, unlike an inventory wipe.
func queueGroupReceipts(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	paths, err := tx.Receipt.Query().Where(receipt.GroupID(gid)).Select(receipt.FieldStoragePath).Strings(ctx)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := queueAttachmentCleanup(ctx, tx, path); err != nil {
			return err
		}
	}
	return nil
}

func bumpReceiptRevision(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	n, err := tx.ReceiptDirectoryRevision.Update().Where(receiptdirectoryrevision.GroupID(gid)).AddRevision(1).Save(ctx)
	if err != nil || n != 0 {
		return err
	}
	return tx.ReceiptDirectoryRevision.Create().SetGroupID(gid).SetRevision(1).Exec(ctx)
}

func releaseItemReceiptClaims(ctx context.Context, tx *ent.Tx, gid uuid.UUID, ids []uuid.UUID) error {
	n, err := tx.ReceiptClaim.Delete().Where(receiptclaim.GroupID(gid), receiptclaim.EntityIDIn(ids...)).Exec(ctx)
	if err != nil || n == 0 {
		return err
	}
	return bumpReceiptRevision(ctx, tx, gid)
}

// Delete removes an unclaimed original only after checking all matching attachments.
func (r *ReceiptRepository) Delete(ctx context.Context, gid, id uuid.UUID) error {
	h, err := r.db.Receipt.Query().Where(receipt.GroupID(gid), receipt.ID(id)).Only(ctx)
	if err != nil {
		return err
	}
	if err = r.files.ResolveDigests(ctx, gid, h.Size); err != nil {
		return ErrReceiptUnchecked
	}
	return r.change(ctx, gid, id, true)
}

// Reparse discards derived data and invalidates any active parse lease.
func (r *ReceiptRepository) Reparse(ctx context.Context, gid, id uuid.UUID) error {
	return r.change(ctx, gid, id, false)
}

func (r *ReceiptRepository) change(ctx context.Context, gid, id uuid.UUID, remove bool) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = bumpReceiptRevision(ctx, tx, gid); err != nil {
		return err
	}
	h, err := tx.Receipt.Query().Where(receipt.GroupID(gid), receipt.ID(id)).Only(ctx)
	if err != nil {
		return err
	}
	claimed, err := tx.ReceiptClaim.Query().Where(receiptclaim.GroupID(gid), receiptclaim.HasLineWith(receiptline.GroupID(gid), receiptline.ReceiptID(id))).Exist(ctx)
	if err != nil {
		return err
	}
	if claimed {
		return ErrReceiptClaimed
	}
	if remove {
		unchecked, err := tx.Attachment.Query().Where(collectionOriginals(gid, h.Size), attachment.Sha256IsNil()).Exist(ctx)
		if err != nil || unchecked {
			return ErrReceiptUnchecked
		}
		attached, err := tx.Attachment.Query().Where(attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))), attachment.Sha256(h.Sha256)).Exist(ctx)
		if err != nil {
			return err
		}
		if attached {
			return ErrReceiptAttached
		}
		if err = tx.Receipt.DeleteOne(h).Exec(ctx); err != nil {
			return err
		}
		if err = queueAttachmentCleanup(ctx, tx, h.StoragePath); err != nil {
			return err
		}
	} else {
		if _, err = tx.ReceiptLine.Delete().Where(receiptline.GroupID(gid), receiptline.ReceiptID(id)).Exec(ctx); err != nil {
			return err
		}
		if err = tx.Receipt.UpdateOne(h).ClearClaimToken().ClearLeaseUntil().ClearParsedAt().SetAttempts(0).SetParseError("").
			SetState("uploaded").SetKind("unknown").SetMerchant("").SetOrderNumber("").
			SetOrderDate("").SetCurrency("").SetCurrencyExponent(0).ClearSubtotal().
			ClearDiscount().ClearTax().ClearShipping().ClearTotal().SetNotes("").Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
