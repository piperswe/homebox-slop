package enrich

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptclaim"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func seedReceipt(f *writerFixture, kind string) uuid.UUID {
	if f.item().Quantity == 0 {
		f.edit(func(d *repo.EntityUpdate) { d.Quantity = 1 })
		f.snapshot()
	}
	r := f.Repos.Receipts
	h, _, err := r.Upload(f.Context, f.GroupID, f.uid, "receipt.eml", []byte("From: a@example.org\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\n"+uuid.NewString()))
	require.NoError(f.T, err)
	j, ok, err := r.ClaimForParse(f.Context, f.GroupID, h.ID, time.Now(), time.Minute)
	require.NoError(f.T, err)
	require.True(f.T, ok)
	total := int64(3000)
	require.NoError(f.T, r.SaveParsed(f.Context, j, nil, repo.ReceiptParsedFields{Kind: kind, Merchant: "Shop", OrderDate: "2025-01-01", Currency: "USD", CurrencyExponent: 2}, []repo.ReceiptLineCreate{{Page: 1, Position: 1, Quantity: 2, Description: "Acme X10", LineTotal: &total, AllocatedDiscount: 300}}))
	out, err := r.Get(f.Context, f.GroupID, h.ID)
	require.NoError(f.T, err)
	id := out.Lines[0].ID
	f.Retrieved.addReceipt(h.ID, id)
	f.Model = fakeModel{"receipts": true}
	f.Identity = &Identity{Model: "X10", Level: "exact"}
	return id
}
func selection(id uuid.UUID) Result {
	return Result{State: StateVerified, Candidates: []uuid.UUID{id}, Claims: Claims{{LineID: id, Quantity: 99}}}
}
func TestPurchaseRule_SingleMatchFillsEmptyFields(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		id := seedReceipt(f, "paid_receipt")
		d := f.result(selection(id))
		require.Len(f.T, d.Applied, 3)
		require.Len(f.T, d.Files, 1)
		item := f.item()
		require.Equal(f.T, "Shop", item.PurchaseFrom)
		require.Equal(f.T, "2025-01-01", item.PurchaseDate.String())
		require.InDelta(f.T, 13.50, item.PurchasePrice, 1e-7)
		require.Equal(f.T, 1, f.db.ReceiptClaim.Query().CountX(f.Context))
		require.Equal(f.T, 1, f.undo().Removed)
		require.Zero(f.T, f.db.ReceiptClaim.Query().CountX(f.Context))
		require.Empty(f.T, f.item().PurchaseFrom)
		require.False(f.T, f.item().PurchasePriceKnown)
	})
}
func TestPurchaseRule_TwoCandidatesAsk(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		id := seedReceipt(f, "invoice")
		seedReceipt(f, "invoice")
		require.Len(f.T, f.result(selection(id)).Asked, 1)
		q := f.questions()[0]
		require.Equal(f.T, spec.QuestionReceiptChoice, q.Kind)
		_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "line1"})
		require.NoError(f.T, err)
		require.Nil(f.T, f.db.ReceiptClaim.Query().OnlyX(f.Context).RunID)
		f.undo()
		require.Equal(f.T, "Shop", f.item().PurchaseFrom)
	})
}
func TestPurchaseRule_ReturnIsNotProof(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		require.NotEmpty(f.T, f.result(selection(seedReceipt(f, "return"))).Rejected)
		require.Empty(f.T, f.questions())
	})
}

func TestPurchaseRule_IneligibleAndStale(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		id := seedReceipt(f, "invoice")
		f.edit(func(d *repo.EntityUpdate) { d.PurchaseFrom = "Earlier" })
		f.snapshot()
		d := f.result(selection(id))
		require.Len(f.T, d.Asked, 1)
		q := f.questions()[0]
		line := f.db.ReceiptLine.GetX(f.Context, id)
		require.NoError(f.T, f.Repos.Receipts.Reparse(f.Context, f.GroupID, line.ReceiptID))
		_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "line1"})
		require.ErrorIs(f.T, err, repo.ErrLineClaimed)
		require.Len(f.T, f.questions(), 1)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: "none"})
		require.NoError(f.T, err)
		require.Equal(f.T, "Earlier", f.item().PurchaseFrom)
	})
}
func TestPurchaseRule_DryRun(t *testing.T) {
	writerTest(t, StagePurchase, true, func(f *writerFixture) {
		id := seedReceipt(f, "order_confirmation")
		d := f.result(selection(id))
		require.Len(f.T, d.Applied, 3)
		require.True(f.T, d.Simulated)
		require.EqualValues(f.T, 1350, d.Purchase.AmountMinor)
		require.Zero(f.T, f.db.ReceiptClaim.Query().CountX(f.Context))
		require.Empty(f.T, f.item().PurchaseFrom)
	})
}
func TestReceiptToolScope(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		id := seedReceipt(f, "invoice")
		r := f.RunContext
		r.Retrieved = &Retrieved{}
		_, err := receiptSearch(f.Context, r, nil)
		require.Error(f.T, err)
		r.purchase = true
		_, err = receiptGet(f.Context, r, wj(map[string]any{"receiptId": uuid.New()}))
		require.Error(f.T, err)
		out, err := receiptSearch(f.Context, r, nil)
		require.NoError(f.T, err)
		require.Contains(f.T, string(wj(out.Value)), id.String())
		require.False(f.T, r.Retrieved.seenReceipt(uuid.New(), id))
		r.Model = fakeModel{}
		_, err = receiptSearch(f.Context, r, nil)
		require.Error(f.T, err)
	})
}

func TestPurchaseCurrencyAndEligibility(t *testing.T) {
	reg := currencies.NewCurrencyService([]currencies.Currency{{Code: "JPY"}, {Code: "USD", Decimals: 2}})
	total := int64(1001)
	row := repo.ReceiptEvidence{Header: &ent.Receipt{Currency: "JPY", Kind: "paid_receipt", Merchant: "Shop", OrderDate: "2026-01-01"}, Line: &ent.ReceiptLine{LineTotal: &total, Quantity: 2, Description: "Acme X100"}}
	item := repo.EntityOut{Quantity: 1}
	option := func(currency string) receiptOption { return optionFor(row, item, currency, reg, nil) }
	o := option("JPY")
	require.True(t, o.Eligible)
	require.InDelta(t, 501, *o.Amount, 1e-9)
	require.Equal(t, "Different currency", option("USD").Reason)
	require.False(t, exactReceipt(row, item, &Identity{Level: "exact", Model: "X10"}))
	row.Header.CurrencyExponent = 2
	require.Equal(t, "Currency precision has changed", option("JPY").Reason)
	row.Header.Currency = "XYZ"
	require.Equal(t, "Unknown currency", option("XYZ").Reason)
	row.Header.Kind = "delivery_notice"
	require.Equal(t, "A delivery notice never supplies a price", option("JPY").Reason)
	row.Header.Kind = "invoice"
	row.Header.Currency = "USD"
	item.Quantity = .5
	require.False(t, option("USD").Eligible)
}

func TestPurchaseRule_LineClaimedOnce(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		id := seedReceipt(f, "invoice")
		f.db.ReceiptLine.UpdateOneID(id).SetQuantity(1).ExecX(f.Context)
		typ, err := f.Repos.EntityTypes.GetDefault(f.Context, f.GroupID, false)
		require.NoError(f.T, err)
		parent := f.db.Entity.GetX(f.Context, f.EntityID).QueryParent().OnlyIDX(f.Context)
		other, err := f.Repos.Entities.Create(f.Context, f.GroupID, repo.EntityCreate{Name: "Earlier purchase", EntityTypeID: typ.ID, ParentID: parent})
		require.NoError(f.T, err)
		f.db.ReceiptClaim.Create().SetGroupID(f.GroupID).SetLineID(id).SetEntityID(other.ID).SetQuantity(1).SetExtra(0).SetAmountMinor(2700).ExecX(f.Context)
		require.Len(f.T, f.result(selection(id)).Asked, 1)
		require.Equal(f.T, other.ID, f.db.ReceiptClaim.Query().OnlyX(f.Context).EntityID)
		require.Empty(f.T, f.item().PurchaseFrom)
	})
}

func TestPurchaseRule_ParentAlreadyIncludesPart(t *testing.T) {
	for label, dry := range map[string]bool{"apply": false, "preview": true} {
		t.Run(label, func(t *testing.T) {
			writerTest(t, StagePurchase, dry, func(f *writerFixture) {
				id := seedReceipt(f, "invoice")
				item := f.item()
				parent, err := f.Repos.Entities.Create(repo.WithoutHistory(f.Context), f.GroupID, repo.EntityCreate{Name: "Camera kit", EntityTypeID: item.EntityType.ID, ParentID: item.Parent.ID})
				require.NoError(f.T, err)
				f.edit(func(d *repo.EntityUpdate) { d.ParentID = parent.ID })
				ctx := repo.WithHistoryBasis(repo.WithActor(f.Context, repo.Actor{Kind: repo.ActorEnrichment, RunID: f.RunID, UserID: f.uid}), "inferred", `{"scope":"includes_children"}`)
				update, err := parent.AsUpdate()
				require.NoError(f.T, err)
				update.EstimatedMarketValue = new(100.0)
				_, err = f.Repos.Entities.UpdateByGroup(ctx, f.GroupID, update)
				require.NoError(f.T, err)
				f.snapshot()
				decision := f.result(selection(id))
				require.Len(f.T, decision.Asked, 1)
				require.Empty(f.T, decision.Applied)
				require.False(f.T, f.item().PurchasePriceKnown)
				if !dry {
					require.Contains(f.T, f.questions()[0].Prompt, parentWarning)
				}
			})
		})
	}
}

func TestPurchaseRule_ReceiptBeforeParentValue(t *testing.T) {
	for label, dry := range map[string]bool{"apply": false, "preview": true} {
		t.Run(label, func(t *testing.T) {
			writerTest(t, StagePurchase, dry, func(f *writerFixture) {
				id := seedReceipt(f, "invoice")
				item := f.item()
				parent, err := f.Repos.Entities.Create(repo.WithoutHistory(f.Context), f.GroupID, repo.EntityCreate{Name: "Camera kit", EntityTypeID: item.EntityType.ID, ParentID: item.Parent.ID})
				require.NoError(f.T, err)
				f.edit(func(d *repo.EntityUpdate) { d.ParentID = parent.ID })
				f.snapshot()
				require.Len(f.T, f.result(selection(id)).Applied, 3)
				rel, err := f.Repos.Enrich.ValueContext(f.Context, f.GroupID, f.BatchID, &parent, dry)
				require.NoError(f.T, err)
				require.Len(f.T, rel.Children, 1)
				require.NotNil(f.T, rel.Children[0].Worth)
				require.InDelta(f.T, 13.5, *rel.Children[0].Worth, 1e-7)
				v := Valuation{ValueProposal: ValueProposal{Scope: includesChildren}}
				key, reasons := valueReasons(v, snapshotForValue(parent, rel, f.registry), true)
				require.Equal(f.T, "children", key)
				require.Contains(f.T, reasons[0], "13.50 USD")
				child := f.item()
				_, err = f.Repos.Enrich.ValueContext(f.Context, f.GroupID, f.BatchID, &child, dry)
				require.NoError(f.T, err)
				require.InDelta(f.T, 13.5, child.PurchasePrice, 1e-7)
			})
		})
	}
}

func TestPurchaseRule_ClaimedLinesDoNotCrowdOutTheChosenOne(t *testing.T) {
	writerTest(t, StagePurchase, false, func(f *writerFixture) {
		ids := []uuid.UUID{seedReceipt(f, "invoice"), seedReceipt(f, "invoice"), seedReceipt(f, "invoice"), seedReceipt(f, "invoice")}
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		typ, err := f.Repos.EntityTypes.GetDefault(f.Context, f.GroupID, false)
		require.NoError(f.T, err)
		parent := f.db.Entity.GetX(f.Context, f.EntityID).QueryParent().OnlyIDX(f.Context)
		// The three lines that sort first are used up; only the last can be claimed.
		for _, id := range ids[:3] {
			other, err := f.Repos.Entities.Create(f.Context, f.GroupID, repo.EntityCreate{Name: "Earlier purchase", EntityTypeID: typ.ID, ParentID: parent})
			require.NoError(f.T, err)
			f.db.ReceiptLine.UpdateOneID(id).SetQuantity(1).ExecX(f.Context)
			f.db.ReceiptClaim.Create().SetGroupID(f.GroupID).SetLineID(id).SetEntityID(other.ID).SetQuantity(1).SetExtra(0).SetAmountMinor(2700).ExecX(f.Context)
		}
		require.Len(f.T, f.result(selection(ids[3])).Asked, 1)
		_, err = f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: "line1"})
		require.NoError(f.T, err)
		require.Equal(f.T, 1, f.db.ReceiptClaim.Query().Where(receiptclaim.EntityID(f.EntityID), receiptclaim.LineID(ids[3])).CountX(f.Context))
	})
}
