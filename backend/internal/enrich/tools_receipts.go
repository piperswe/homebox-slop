package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const (
	receiptSearchTool = "receipt_search"
	receiptGetTool    = "receipt_get"
	receiptClass      = "receipts"
)

var errReceiptUnavailable = errors.New("receipt unavailable")

func (r *Retrieved) addReceipt(receipt, line uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.receiptLines == nil {
		r.receiptLines = map[uuid.UUID]uuid.UUID{}
	}
	r.receiptLines[line] = receipt
}
func (r *Retrieved) seenReceipt(id, line uuid.UUID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if line != uuid.Nil {
		return r.receiptLines[line] == id
	}
	for _, v := range r.receiptLines {
		if v == id {
			return true
		}
	}
	return false
}
func canReadReceipts(rc *RunContext) bool {
	return rc.purchase && rc.Model != nil && rc.Model.Allows(receiptClass) && rc.Repos != nil && rc.Repos.Receipts != nil
}

func receiptSearch(ctx context.Context, rc *RunContext, _ json.RawMessage) (ToolOutput, error) {
	if !canReadReceipts(rc) || rc.Identity == nil {
		return ToolOutput{}, errReceiptUnavailable
	}
	id := rc.Identity
	query := strings.TrimSpace(strings.Join([]string{id.Brand, id.Model, id.PartNumber, id.ProductCode}, " "))
	if rc.Guard.Check(query) != nil {
		return ToolOutput{}, ErrPrivateOutbound
	}
	svc := receipts.NewService(rc.Repos, rc.Runtime, rc.Currencies)
	hits, err := svc.Search(rc.WithEmbeddingMeter(ctx), rc.GroupID, rc.Caller.UserID, query, 10)
	if err != nil {
		return ToolOutput{}, err
	}
	rows := make([]repo.ReceiptEvidence, len(hits))
	for i, h := range hits {
		rows[i] = h.Evidence
	}
	return receiptPage(rc, rows, 0), nil
}
func receiptGet(ctx context.Context, rc *RunContext, args json.RawMessage) (ToolOutput, error) {
	var a struct {
		ReceiptID uuid.UUID
		Offset    int
	}
	if !canReadReceipts(rc) || json.Unmarshal(args, &a) != nil || a.Offset < 0 || a.ReceiptID == uuid.Nil || !rc.Retrieved.seenReceipt(a.ReceiptID, uuid.Nil) {
		return ToolOutput{}, errReceiptUnavailable
	}
	rows, err := rc.Repos.Receipts.SearchLines(ctx, rc.GroupID)
	if err != nil {
		return ToolOutput{}, err
	}
	selected := rows[:0]
	for _, r := range rows {
		if r.Header.ID == a.ReceiptID {
			selected = append(selected, r)
		}
	}
	return receiptPage(rc, selected, a.Offset), nil
}
func receiptPage(rc *RunContext, rows []repo.ReceiptEvidence, offset int) ToolOutput {
	out := []any{}
	page := map[string]any{"lines": out}
	for i := offset; i < len(rows); i++ {
		r := rows[i]
		l, h := r.Line, r.Header
		var unit *float64
		if l.LineTotal != nil && l.Quantity > 0 {
			n := float64(*l.LineTotal-l.AllocatedDiscount) / math.Pow10(h.CurrencyExponent) / l.Quantity
			unit = &n
		}
		row := map[string]any{"receiptId": h.ID, "lineId": l.ID, "kind": h.Kind, "merchant": h.Merchant, "date": h.OrderDate, "currency": h.Currency, "description": l.Description, "sku": l.Sku, "quantity": l.Quantity, "unclaimed": l.Quantity - float64(r.Taken), "netUnitPrice": unit}
		if rc.Guard.Check(string(writerJSON(row))) != nil {
			continue
		}
		out = append(out, row)
		if len(out) > 10 || len(writerJSON(out)) > toolResultLimit-100 {
			page["nextOffset"] = i
			break
		}
		page["lines"] = out
		rc.Retrieved.addReceipt(h.ID, l.ID)
	}
	return ToolOutput{Value: page}
}
