package repo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

// ReceiptJob identifies a scoped original and the worker's lease.
type ReceiptJob struct{ Group, ID, Actor, Token uuid.UUID }

// ReceiptFence checks the active inference assignment inside the committing transaction.
type ReceiptFence func(context.Context, ent.FenceTx) error

// ReceiptParsedFields stores monetary values in minor units.
type ReceiptParsedFields struct {
	Kind, Merchant, OrderNumber, OrderDate, Currency, Notes string
	CurrencyExponent                                        int
	Subtotal, Discount, Tax, Shipping, Total                *int64
}

// ReceiptLineCreate is an ordered, cited and normalized receipt line.
type ReceiptLineCreate struct {
	Description, SKU               string
	Page, Position                 int
	Quantity                       float64
	UnitPrice, Discount, LineTotal *int64
	AllocatedDiscount              int64
}

const parseFailure = "Could not parse this receipt."

var errLease = errors.New("receipt lease expired")

// ReceiptJobs discovers potential work without consuming an attempt.
func (r *ReceiptRepository) ReceiptJobs(ctx context.Context, state string) ([]ReceiptJob, error) {
	rows, err := r.db.Receipt.Query().Where(receipt.State(state)).Select(receipt.FieldID, receipt.FieldGroupID, receipt.FieldUploadedBy).Order(ent.Asc(receipt.FieldCreatedAt, receipt.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]ReceiptJob, 0, len(rows))
	for _, row := range rows {
		j := ReceiptJob{Group: row.GroupID, ID: row.ID}
		if row.UploadedBy != nil {
			j.Actor = *row.UploadedBy
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// ReceiptActor falls back to an owner for restored receipts and departed uploaders.
func (r *ReceiptRepository) ReceiptActor(ctx context.Context, j ReceiptJob) (uuid.UUID, error) {
	q := r.db.UserGroup.Query().Where(usergroup.GroupID(j.Group))
	if j.Actor != uuid.Nil {
		ok, err := q.Clone().Where(usergroup.UserID(j.Actor)).Exist(ctx)
		if err != nil || ok {
			return j.Actor, err
		}
	}
	u, err := q.Where(usergroup.RoleEQ(usergroup.RoleOwner)).Order(ent.Asc(usergroup.FieldUserID)).First(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return u.UserID, nil
}

// ReapParses counts an expired attempt even if the assignment has since been removed.
func (r *ReceiptRepository) ReapParses(ctx context.Context, now time.Time) error {
	q := func() *ent.ReceiptUpdate {
		return r.db.Receipt.Update().Where(receipt.State("parsing"), receipt.LeaseUntilLTE(now)).ClearLeaseUntil().ClearClaimToken()
	}
	if err := q().Where(receipt.AttemptsGTE(3)).SetState("failed").SetParseError(parseFailure).Exec(ctx); err != nil {
		return err
	}
	return q().Where(receipt.AttemptsLT(3)).SetState("uploaded").Exec(ctx)
}

// ClaimForParse conditionally acquires exactly the original whose actor was resolved.
func (r *ReceiptRepository) ClaimForParse(ctx context.Context, g, id uuid.UUID, now time.Time, lease time.Duration) (ReceiptJob, bool, error) {
	j := ReceiptJob{Group: g, ID: id, Token: uuid.New()}
	n, err := r.db.Receipt.Update().Where(receipt.GroupID(g), receipt.ID(id), receipt.State("uploaded"), receipt.AttemptsLT(3)).SetState("parsing").SetClaimToken(j.Token).SetLeaseUntil(now.Add(lease)).AddAttempts(1).Save(ctx)
	return j, n == 1, err
}

func leased(tx *ent.Tx, j ReceiptJob) *ent.ReceiptUpdate {
	return tx.Receipt.Update().Where(receipt.GroupID(j.Group), receipt.ID(j.ID), receipt.State("parsing"), receipt.ClaimToken(j.Token), receipt.LeaseUntilGT(time.Now())).ClearLeaseUntil().ClearClaimToken()
}
func finishLease(ctx context.Context, tx *ent.Tx, j ReceiptJob, release bool) error {
	q := leased(tx, j).SetState("uploaded")
	if release {
		q.AddAttempts(-1)
	} else {
		n, err := leased(tx, j).Where(receipt.AttemptsGTE(3)).SetState("failed").SetParseError(parseFailure).Save(ctx)
		if err != nil {
			return err
		}
		if n == 1 {
			return tx.Commit()
		}
	}
	n, err := q.Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return errLease
	}
	return tx.Commit()
}

// FailParse records only a neutral error. Configuration blocks cost no attempt.
func (r *ReceiptRepository) FailParse(ctx context.Context, j ReceiptJob, f ReceiptFence, release bool) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if f != nil && f(ctx, ent.FenceTx{Tx: tx}) != nil {
		release = true
	}
	return finishLease(ctx, tx, j, release)
}

// SaveParsed commits the entire generation, or releases a revoked job.
func (r *ReceiptRepository) SaveParsed(ctx context.Context, j ReceiptJob, f ReceiptFence, h ReceiptParsedFields, lines []ReceiptLineCreate) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if f != nil {
		if err = f(ctx, ent.FenceTx{Tx: tx}); err != nil {
			return errors.Join(err, finishLease(ctx, tx, j, true))
		}
	}
	if err = bumpReceiptRevision(ctx, tx, j.Group); err != nil {
		return err
	}
	n, err := leased(tx, j).SetState("parsed").SetParsedAt(time.Now()).SetMerchant(h.Merchant).SetKind(h.Kind).SetOrderDate(h.OrderDate).SetOrderNumber(h.OrderNumber).SetCurrency(h.Currency).SetCurrencyExponent(h.CurrencyExponent).SetNotes(h.Notes).SetNillableTax(h.Tax).SetNillableSubtotal(h.Subtotal).SetNillableDiscount(h.Discount).SetNillableShipping(h.Shipping).SetNillableTotal(h.Total).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return errLease
	}
	for _, l := range lines {
		if err = tx.ReceiptLine.Create().SetGroupID(j.Group).SetReceiptID(j.ID).SetPosition(l.Position).SetPage(l.Page).SetDescription(l.Description).SetSku(l.SKU).SetQuantity(l.Quantity).SetNillableUnitPrice(l.UnitPrice).SetNillableDiscount(l.Discount).SetNillableLineTotal(l.LineTotal).SetAllocatedDiscount(l.AllocatedDiscount).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}
