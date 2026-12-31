package repo

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptattachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptclaim"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptdirectoryrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptline"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// ErrLineClaimed signals that a previously offered line no longer covers the item.
var ErrLineClaimed = errors.New("that line is no longer available")

// ReceiptContext captures private inputs that never enter a conversation.
func (r *ReceiptRepository) ReceiptContext(ctx context.Context, g uuid.UUID) (int64, string, error) {
	gr, err := r.db.Group.Get(ctx, g)
	if err != nil {
		return 0, "", err
	}
	rev, err := r.db.ReceiptDirectoryRevision.Query().Where(receiptdirectoryrevision.GroupID(g)).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, gr.Currency, nil
	}
	if err != nil {
		return 0, "", err
	}
	return rev.Revision, gr.Currency, nil
}

// ReceiptContext serializes comparison with changes to the receipt directory.
func (w *EnrichWrite) ReceiptContext() (int64, string, error) {
	g := w.run.GroupID
	if err := w.tx.ReceiptDirectoryRevision.Update().Where(receiptdirectoryrevision.GroupID(g)).AddRevision(0).Exec(w.ctx); err != nil {
		return 0, "", err
	}
	return (&ReceiptRepository{db: w.tx.Client()}).ReceiptContext(w.ctx, g)
}

// PurchaseLines excludes this item's claim when considering a replacement.
func (w *EnrichWrite) PurchaseLines(simulated bool) ([]ReceiptEvidence, error) {
	g := w.run.GroupID
	rows, err := receiptEvidence(w.ctx, w.tx.Client(), g, *w.run.EntityID)
	if err != nil || !simulated {
		return rows, err
	}
	others, err := w.tx.EnrichStageRow.Query().Where(enrichstagerow.GroupID(g), enrichstagerow.Stage(string(spec.StagePurchase)), enrichstagerow.Applied(true), enrichstagerow.RunIDNEQ(w.run.ID), enrichstagerow.HasRunWith(enrichrun.BatchID(w.run.BatchID))).All(w.ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]*ReceiptEvidence{}
	for i := range rows {
		byID[rows[i].Line.ID] = &rows[i]
	}
	for _, row := range others {
		var d spec.Decision
		if row.Decision == "" {
			continue
		}
		if err = json.Unmarshal([]byte(row.Decision), &d); err != nil {
			return nil, err
		}
		if c := d.Purchase; c != nil && d.Simulated {
			if r := byID[c.LineID]; r != nil {
				r.Taken += c.Quantity
				r.Extra += c.Extra
			}
		}
	}
	return rows, nil
}

// Allocation assigns remaining indivisible minor units in claim order.
func (r ReceiptEvidence) Allocation(q float64) (spec.PurchaseAllocation, error) {
	l := r.Line
	if !(q > 0 && q <= 1e9 && q == math.Trunc(q) && l.Quantity > 0 && l.Quantity <= 1e9 && math.Trunc(l.Quantity) == l.Quantity) || int64(q) > int64(l.Quantity)-r.Taken || l.LineTotal == nil || *l.LineTotal < l.AllocatedDiscount || l.AllocatedDiscount < 0 {
		return spec.PurchaseAllocation{}, ErrLineClaimed
	}
	n, Q, units := *l.LineTotal-l.AllocatedDiscount, int64(l.Quantity), int64(q)
	extra := min(units, max(int64(0), n%Q-r.Extra))
	return spec.PurchaseAllocation{LineID: l.ID, Quantity: units, Extra: extra, AmountMinor: units*(n/Q) + extra}, nil
}

// PurchaseClaim returns the current association, including member-approved claims.
func (w *EnrichWrite) PurchaseClaim() (*ent.ReceiptClaim, error) {
	c, err := w.tx.ReceiptClaim.Query().Where(receiptclaim.GroupID(w.run.GroupID), receiptclaim.EntityID(*w.run.EntityID)).Only(w.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return c, err
}

// ClaimReceiptLine replaces the current association only for an explicit member answer.
func (w *EnrichWrite) ClaimReceiptLine(c spec.PurchaseAllocation) error {
	if err := w.checkFiles(); err != nil {
		return err
	}
	if err := w.validateAllocation(c); err != nil {
		return err
	}
	old, err := w.PurchaseClaim()
	if err != nil {
		return err
	}
	if old != nil {
		if !w.user {
			return ErrLineClaimed
		}
		if err = w.tx.ReceiptClaim.DeleteOne(old).Exec(w.ctx); err != nil {
			return err
		}
	}
	q := w.tx.ReceiptClaim.Create().SetGroupID(w.run.GroupID).SetEntityID(*w.run.EntityID).SetLineID(c.LineID).SetQuantity(float64(c.Quantity)).SetAmountMinor(c.AmountMinor).SetExtra(c.Extra)
	if !w.user {
		q.SetRunID(w.run.ID)
	}
	if err = q.Exec(w.ctx); err != nil {
		return err
	}
	return bumpReceiptRevision(w.ctx, w.tx, w.run.GroupID)
}

// ReleaseRunClaims releases only an automatic association owned by this run.
func (w *EnrichWrite) ReleaseRunClaims() (int, error) {
	if err := w.checkFiles(); err != nil {
		return 0, err
	}
	n, err := w.tx.ReceiptClaim.Delete().Where(receiptclaim.GroupID(w.run.GroupID), receiptclaim.EntityID(*w.run.EntityID), receiptclaim.RunID(w.run.ID)).Exec(w.ctx)
	if err != nil || n == 0 {
		return n, err
	}
	return n, bumpReceiptRevision(w.ctx, w.tx, w.run.GroupID)
}

// AttachReceipt shares the original's content key, preserving existing ownership.
func (w *EnrichWrite) AttachReceipt(h *ent.Receipt, category string) (uuid.UUID, error) {
	if err := w.checkFiles(); err != nil {
		return uuid.Nil, err
	}
	g := w.run.GroupID
	if h.GroupID != g {
		return uuid.Nil, ErrLineClaimed
	}
	id, err := w.tx.Attachment.Query().Where(attachment.Sha256(h.Sha256), attachment.TypeEQ(attachment.Type(category)), attachment.HasEntityWith(entity.ID(*w.run.EntityID), entity.HasGroupWith(group.ID(g)))).FirstID(w.ctx)
	if ent.IsNotFound(err) {
		create := w.tx.Attachment.Create().SetPath(h.StoragePath).SetMimeType(h.MimeType).SetSize(h.Size).SetSha256(h.Sha256).SetFilename(h.Filename)
		id, err = w.insertAttachment(create, EnrichFile{Title: h.Filename, Category: category, Description: "From the receipt directory"})
	}
	if err != nil {
		return uuid.Nil, err
	}
	exists, err := w.tx.ReceiptAttachment.Query().Where(receiptattachment.GroupID(g), receiptattachment.ReceiptID(h.ID), receiptattachment.AttachmentID(id)).Exist(w.ctx)
	if err != nil || exists {
		return id, err
	}
	return id, w.tx.ReceiptAttachment.Create().SetGroupID(g).SetReceiptID(h.ID).SetAttachmentID(id).Exec(w.ctx)
}

func checkReceiptProof(ctx context.Context, db *ent.Client, g uuid.UUID, ids []uuid.UUID) error {
	links, err := db.ReceiptAttachment.Query().Where(receiptattachment.GroupID(g), receiptattachment.AttachmentIDIn(ids...)).WithAttachment(func(q *ent.AttachmentQuery) { q.WithEntity() }).All(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		a := link.Edges.Attachment
		if a == nil || a.Edges.Entity == nil {
			continue
		}
		held, err := db.ReceiptClaim.Query().Where(receiptclaim.GroupID(g), receiptclaim.EntityID(a.Edges.Entity.ID), receiptclaim.HasLineWith(receiptline.GroupID(g), receiptline.ReceiptID(link.ReceiptID))).Exist(ctx)
		if err != nil {
			return err
		}
		if held {
			return ErrAttachmentReferenced
		}
	}
	return nil
}

// CheckPurchaseDate preserves the ordinary disposition constraint under the item lock.
func (w *EnrichWrite) CheckPurchaseDate(date string) error {
	row, err := w.tx.Entity.Query().Where(entity.ID(*w.run.EntityID), entity.HasGroupWith(group.ID(w.run.GroupID))).Only(w.ctx)
	if err != nil {
		return err
	}
	if last := dispositionLastDay(row); row.GarageDispositionKind != "" && last != "" && date > last {
		return ErrDispositionConflict
	}
	return nil
}

// ProductPhoto excludes receipt originals regardless of current file category.
// Legacy rows with unknown sizes need a metadata pass before the digest pass.
func (r *AttachmentRepo) ProductPhoto(ctx context.Context, g uuid.UUID, a *ent.Attachment) bool {
	if a.Type != attachment.TypePhoto {
		return false
	}
	for i := 0; i < 2 && a.Sha256 == nil; i++ {
		var size int64
		if a.Size != nil {
			size = *a.Size
		}
		if r.ResolveDigests(ctx, g, size) != nil {
			return false
		}
		row, err := r.db.Attachment.Query().Where(attachment.ID(a.ID), attachment.Path(a.Path), attachment.HasEntityWith(entity.HasGroupWith(group.ID(g)))).Only(ctx)
		if err != nil {
			return false
		}
		a = row
	}
	if a.Sha256 == nil {
		return false
	}
	found, err := (&ReceiptRepository{db: r.db}).IsReceiptDigest(ctx, g, *a.Sha256)
	return err == nil && !found
}
func (r *EntityRepository) filterReceiptPhotos(ctx context.Context, g uuid.UUID, rows []*ent.Entity) {
	for _, row := range rows {
		photos := row.Edges.Attachments[:0]
		for _, a := range row.Edges.Attachments {
			if r.attachments.ProductPhoto(ctx, g, a) {
				photos = append(photos, a)
			}
		}
		row.Edges.Attachments = photos
	}
}

// OptionsForItem reports current availability without reserving a line.
func (r *ReceiptRepository) OptionsForItem(ctx context.Context, g, item uuid.UUID) ([]ReceiptEvidence, error) {
	return receiptEvidence(ctx, r.db, g, item)
}

func (w *EnrichWrite) validateAllocation(c spec.PurchaseAllocation) error {
	item, err := w.Item()
	if err != nil {
		return err
	}
	rows, err := w.PurchaseLines(false)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Line.ID == c.LineID {
			allowed, err := r.Allocation(item.Quantity)
			if err == nil && allowed == c {
				return nil
			}
			break
		}
	}
	return ErrLineClaimed
}
