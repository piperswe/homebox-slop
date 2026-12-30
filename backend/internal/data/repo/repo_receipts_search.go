package repo

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptclaim"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptline"
)

// ReceiptEvidence retains exact amounts for the writer and local ranking.
type ReceiptEvidence struct {
	Header       *ent.Receipt
	Line         *ent.ReceiptLine
	Taken, Extra int64
}

// SearchLines only joins current, parsed originals in the requested group.
func (r *ReceiptRepository) SearchLines(ctx context.Context, g uuid.UUID) ([]ReceiptEvidence, error) {
	return receiptEvidence(ctx, r.db, g, uuid.Nil)
}
func receiptEvidence(ctx context.Context, db *ent.Client, g, except uuid.UUID) ([]ReceiptEvidence, error) {
	lines, err := db.ReceiptLine.Query().Where(receiptline.GroupID(g), receiptline.HasReceiptWith(receipt.GroupID(g), receipt.State("parsed"))).WithReceipt(func(q *ent.ReceiptQuery) { q.Where(receipt.GroupID(g), receipt.State("parsed")) }).Order(ent.Asc(receiptline.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	claims, err := db.ReceiptClaim.Query().Where(receiptclaim.GroupID(g), receiptclaim.EntityIDNEQ(except)).All(ctx)
	if err != nil {
		return nil, err
	}
	taken, extra := map[uuid.UUID]int64{}, map[uuid.UUID]int64{}
	for _, c := range claims {
		taken[c.LineID] += int64(c.Quantity)
		extra[c.LineID] += c.Extra
	}
	out := make([]ReceiptEvidence, 0, len(lines))
	for _, l := range lines {
		if l.Edges.Receipt != nil {
			out = append(out, ReceiptEvidence{l.Edges.Receipt, l, taken[l.ID], extra[l.ID]})
		}
	}
	return out, nil
}

// Unindexed returns one provider batch for an original.
func (r *ReceiptRepository) Unindexed(ctx context.Context, j ReceiptJob, key string, limit int) ([]*ent.ReceiptLine, error) {
	return r.db.ReceiptLine.Query().Where(receiptline.GroupID(j.Group), receiptline.ReceiptID(j.ID), receiptline.HasReceiptWith(receipt.GroupID(j.Group), receipt.State("parsed")), receiptline.Or(receiptline.VectorIsNil(), receiptline.VectorModelNEQ(key))).WithReceipt().Order(ent.Asc(receiptline.FieldPosition)).Limit(limit).All(ctx)
}

// SaveVectors checks the publication and original generation after inference.
func (r *ReceiptRepository) SaveVectors(ctx context.Context, j ReceiptJob, key string, vectors map[uuid.UUID][]byte, f ReceiptFence) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = f(ctx, ent.FenceTx{Tx: tx}); err != nil {
		return err
	}
	for id, v := range vectors {
		n, err := tx.ReceiptLine.Update().Where(receiptline.GroupID(j.Group), receiptline.ReceiptID(j.ID), receiptline.ID(id), receiptline.HasReceiptWith(receipt.GroupID(j.Group), receipt.State("parsed"))).SetVectorModel(key).SetVector(v).Save(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("receipt changed during indexing")
		}
	}
	return tx.Commit()
}
