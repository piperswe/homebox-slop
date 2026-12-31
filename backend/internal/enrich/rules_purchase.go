package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const purchasePrivate = "_purchase"

func purchasePrivateInputs(item repo.EntityOut, currency string, reg *currencies.CurrencyRegistry) json.RawMessage {
	exp, ok := reg.Decimals(currency)
	return writerJSON([]any{item.Quantity, currency, exp, ok, item.ProductBarcode})
}

const (
	purchaseFrom = "purchaseFrom"
	purchaseDate = "purchaseDate"
	receiptBasis = "receipt"
	noProof      = "Not proof of purchase"
)

var proofCategory = map[string]string{"paid_receipt": receiptBasis, "invoice": "invoice", "order_confirmation": "order_confirmation"}

type receiptOption struct {
	ID          string                  `json:"id"`
	ReceiptID   uuid.UUID               `json:"receiptId"`
	LineID      uuid.UUID               `json:"lineId"`
	Merchant    string                  `json:"merchant"`
	Date        string                  `json:"date"`
	Kind        string                  `json:"kind"`
	Description string                  `json:"description"`
	SKU         string                  `json:"sku"`
	Quantity    float64                 `json:"quantity"`
	Amount      *float64                `json:"amount"`
	Currency    string                  `json:"currency"`
	Eligible    bool                    `json:"eligible"`
	Reason      string                  `json:"reason"`
	Allocation  spec.PurchaseAllocation `json:"allocation"`
}
type receiptProposal struct {
	Revision   int64           `json:"revision"`
	Candidates []receiptOption `json:"candidates"`
}

func purchaseSnapshot(item repo.EntityOut) json.RawMessage {
	return writerJSON(map[string]any{purchaseFrom: item.PurchaseFrom, purchaseDate: item.PurchaseDate, repo.HistoryFieldPurchasePrice: item.PurchasePrice, "known": item.PurchasePriceKnown, "quantity": item.Quantity, "model": item.ModelNumber, "barcode": item.ProductBarcode})
}
func exactToken(text, token string) bool {
	words := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	}
	key := words(token)
	return key != "" && strings.Contains(" "+words(text)+" ", " "+key+" ")
}
func exactReceipt(row repo.ReceiptEvidence, item repo.EntityOut, id *Identity) bool {
	if id == nil || len(id.Conflicts) > 0 || id.Level != "exact" {
		return false
	}
	text := row.Line.Description + " " + row.Line.Sku
	if id.Variant != "" && !exactToken(text, id.Variant) {
		return false
	}
	if id.Model != "" && item.ModelNumber != "" && !strings.EqualFold(id.Model, item.ModelNumber) {
		return false
	}
	if exactToken(text, id.Model) || exactToken(text, item.ModelNumber) {
		return true
	}
	for _, v := range []string{id.ProductCode, item.ProductBarcode} {
		if code, err := repo.NormalizeProductBarcode(v); err == nil && exactToken(text, code) {
			return true
		}
	}
	return false
}
func optionFor(row repo.ReceiptEvidence, item repo.EntityOut, currency string, registry *currencies.CurrencyRegistry, retired []string) receiptOption {
	h, l := row.Header, row.Line
	o := receiptOption{ReceiptID: h.ID, LineID: l.ID, Merchant: h.Merchant, Date: h.OrderDate, Kind: h.Kind, Description: l.Description, SKU: l.Sku, Quantity: item.Quantity, Currency: h.Currency}
	exp, known := registry.Decimals(h.Currency)
	a, err := row.Allocation(item.Quantity)
	switch {
	case h.Kind == "delivery_notice":
		o.Reason = "A delivery notice never supplies a price"
	case proofCategory[h.Kind] == "":
		o.Reason = noProof
	case !known:
		o.Reason = "Unknown currency"
	case exp != h.CurrencyExponent:
		o.Reason = "Currency precision has changed"
	case err != nil:
		o.Reason = "The line has no available whole units or price"
	case h.OrderDate == "" || h.Merchant == "":
		o.Reason = "Missing order date or merchant"
	case slices.Contains(retired, purchaseFrom) || slices.Contains(retired, purchaseDate) || slices.Contains(retired, repo.HistoryFieldPurchasePrice) || slices.Contains(retired, "attachment:"+proofCategory[h.Kind]):
		o.Reason = "Purchase field retired"
	default:
		amount := float64(a.AmountMinor) / math.Pow10(exp)
		o.Allocation = a
		o.Amount = &amount
		switch {
		case !strings.EqualFold(currency, h.Currency):
			o.Reason = "Different currency"
		case int64(math.Round(amount*math.Pow10(exp))) != a.AmountMinor:
			o.Reason = "Amount cannot be represented"
		default:
			o.Eligible = true
		}
	}
	return o
}
func (w *Writer) purchase(s *stageWrite, run repo.EnrichRun, res Result) error {
	out := Result{State: StateUnresolved, Reason: "Needed: a receipt for this item"}
	if s.rc.Model == nil || !s.rc.Model.Allows(receiptClass) || len(res.Claims) > 1 {
		return s.finish(run, out)
	}
	rev, currency, err := s.tx.ReceiptContext()
	if err != nil {
		return err
	}
	s.in.ReceiptRevision = rev
	if prior := s.in.Values[purchasePrivate]; prior != nil && !bytes.Equal(prior, purchasePrivateInputs(s.item, currency, w.registry)) {
		s.stale = true
	}
	rows, err := s.tx.PurchaseLines(s.rc.DryRun)
	if err != nil {
		return err
	}
	var selected uuid.UUID
	if len(res.Claims) == 1 {
		selected = res.Claims[0].LineID
	}
	var matches []repo.ReceiptEvidence
	for _, r := range rows {
		seen := s.rc.Retrieved.seenReceipt(r.Header.ID, r.Line.ID)
		proposed := selected == r.Line.ID || slices.Contains(res.Candidates, r.Line.ID)
		if proposed && !seen {
			s.reject(Change{Field: repo.HistoryFieldPurchasePrice}, "Line not retrieved")
			continue
		}
		if !proposed && !exactReceipt(r, s.item, s.rc.Identity) {
			continue
		}
		if proofCategory[r.Header.Kind] == "" {
			if proposed {
				s.reject(Change{Field: repo.HistoryFieldPurchasePrice}, optionFor(r, s.item, currency, w.registry, s.retired).Reason)
			}
			continue
		}
		matches = append(matches, r)
	}
	if !slices.ContainsFunc(matches, func(r repo.ReceiptEvidence) bool {
		return r.Line.ID == selected || slices.Contains(res.Candidates, r.Line.ID)
	}) {
		return s.finish(run, out)
	}
	return w.resolvePurchase(s, run, matches, selected, res, currency)
}

func (w *Writer) resolvePurchase(s *stageWrite, run repo.EnrichRun, rows []repo.ReceiptEvidence, selected uuid.UUID, res Result, currency string) error {
	item := s.item
	current, err := s.tx.PurchaseClaim()
	if err != nil {
		return err
	}
	p := receiptProposal{Revision: s.in.ReceiptRevision}
	var choices []Choice
	var evidence []Evidence
	slots := []string{"line1", "line2", "line3"}
	// Only three lines fit in the question. The line the model chose and the
	// lines that can still be claimed come first, so a fully claimed line
	// never pushes a usable one out.
	rank := func(r repo.ReceiptEvidence) int {
		switch {
		case r.Line.ID == selected:
			return 0
		case optionFor(r, item, currency, w.registry, s.retired).Eligible:
			return 1
		}
		return 2
	}
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(a, b repo.ReceiptEvidence) int { return rank(a) - rank(b) })
	for _, row := range rows[:min(3, len(rows))] {
		o := optionFor(row, item, currency, w.registry, s.retired)
		if s.rc.Guard.Check(string(writerJSON(o))) != nil {
			continue
		}
		o.ID = slots[len(p.Candidates)]
		if o.Eligible {
			if err = s.tx.CheckPurchaseDate(o.Date); errors.Is(err, repo.ErrDispositionConflict) {
				s.reject(Change{Field: purchaseDate}, err.Error())
				continue
			} else if err != nil {
				return err
			}
			choices = append(choices, Choice{o.ID, o.Description})
		}
		p.Candidates = append(p.Candidates, o)
		evidence = append(evidence, Evidence{Kind: heldItem, ReceiptID: &o.ReceiptID})
	}
	out := Result{State: StateVerified}
	if len(p.Candidates) == 0 {
		return s.finish(run, Result{State: StateUnresolved, Reason: "No eligible proof"})
	}
	o := p.Candidates[0]
	auto := len(rows) == 1 && current == nil && automaticPurchase(s, rows[0], o, selected, res)
	prompt := "Which receipt line belongs to this item?"
	if auto && item.EstimatedMarketValue == nil {
		rel, err := s.tx.ValueContext(&item, s.rc.DryRun)
		if err != nil {
			return err
		}
		if item.EstimatedMarketValue == nil && rel.Parent != nil && rel.Parent.Scope == includesChildren {
			auto = false
			prompt += " " + parentWarning
		}
	}
	if auto {
		if err = applyPurchase(s.tx, item, rows[0], o, &s.decision, false); err != nil {
			return err
		}
		if !s.rc.DryRun {
			s.in.ReceiptRevision++
		}
	} else {
		choices = append(choices, Choice{"none", "None of these"})
		s.decision.Asked = append(s.decision.Asked, classified(Change{Field: repo.HistoryFieldPurchasePrice, Source: evidence[0]}, string(spec.QuestionReceiptChoice)))
		if !s.rc.DryRun {
			_, err = s.tx.AskQuestion(repo.EnrichQuestion{Stage: string(StagePurchase), AttemptID: s.rc.AttemptID, Kind: spec.QuestionReceiptChoice, Subject: "match", Prompt: prompt, Choices: writerJSON(choices), Current: purchaseSnapshot(item), Proposed: writerJSON(p), Change: writerJSON(p), Evidence: writerJSON(evidence)})
			if err != nil {
				return err
			}
		}
	}
	return s.finish(run, out)
}

func applyPurchase(tx *repo.EnrichWrite, item repo.EntityOut, row repo.ReceiptEvidence, o receiptOption, d *Decision, answer bool) error {
	source := Evidence{Kind: heldItem, ReceiptID: &o.ReceiptID}
	basis := Basis(receiptBasis)
	if answer {
		basis = "enrich_answer"
	}
	d.Purchase = &o.Allocation
	if !d.Simulated {
		if err := tx.ClaimReceiptLine(o.Allocation); err != nil {
			return err
		}
		tx.HistoryBasis(string(basis), writerJSON(source))
	}
	for _, v := range []struct {
		field string
		value any
	}{{purchaseFrom, o.Merchant}, {purchaseDate, o.Date}, {repo.HistoryFieldPurchasePrice, *o.Amount}} {
		c := Change{Field: v.field, Value: writerJSON(v.value), Source: source, Basis: basis}
		d.Applied = append(d.Applied, classified(c, ""))
		if !d.Simulated {
			if err := setValue(tx, item, c, false); err != nil {
				return err
			}
		}
	}
	file := spec.FileOutcome{FileProposal: FileProposal{Category: proofCategory[o.Kind], Source: source, Title: row.Header.Filename}, SHA256: row.Header.Sha256, Size: row.Header.Size}
	if !d.Simulated {
		id, err := tx.AttachReceipt(row.Header, file.Category)
		if err != nil {
			return err
		}
		file.AttachmentID = &id
	}
	d.Files = append(d.Files, file)
	return nil
}
func (w *Writer) answerPurchase(tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion, id string) error {
	if id == "none" {
		return nil
	}
	var p receiptProposal
	if json.Unmarshal(q.Change, &p) != nil || !bytes.Equal(q.Current, purchaseSnapshot(item)) {
		return repo.ErrLineClaimed
	}
	_, currency, err := tx.ReceiptContext()
	if err != nil {
		return err
	}
	settings, err := tx.Settings()
	if err != nil {
		return err
	}
	rows, err := tx.PurchaseLines(false)
	if err != nil {
		return err
	}
	for _, old := range p.Candidates {
		if old.ID != id || !old.Eligible {
			continue
		}
		for _, r := range rows {
			if r.Line.ID != old.LineID || r.Header.ID != old.ReceiptID {
				continue
			}
			o := optionFor(r, item, currency, w.registry, settings.RetiredFields)
			o.ID = id
			if !o.Eligible || !bytes.Equal(writerJSON(old), writerJSON(o)) || tx.CheckPurchaseDate(o.Date) != nil {
				return repo.ErrLineClaimed
			}
			d := Decision{}
			if err = applyPurchase(tx, item, r, o, &d, true); err != nil {
				return err
			}
			return tx.SaveStage(q.Stage, repo.EnrichStageUpdate{State: string(StateVerified), Decision: writerJSON(d), Applied: true})
		}
	}
	return repo.ErrLineClaimed
}

// RefreshReceiptChoices projects availability without changing the stored offer.
func (w *Writer) RefreshReceiptChoices(ctx context.Context, repos *repo.AllRepos, g uuid.UUID, q *repo.EnrichQuestion) error {
	var p receiptProposal
	if err := json.Unmarshal(q.Change, &p); err != nil {
		return err
	}
	item, err := repos.Entities.GetOneByGroup(ctx, g, q.EntityID)
	if err != nil {
		return err
	}
	_, currency, err := repos.Receipts.ReceiptContext(ctx, g)
	if err != nil {
		return err
	}
	rows, err := repos.Receipts.OptionsForItem(ctx, g, item.ID)
	if err != nil {
		return err
	}
	settings, err := repos.Enrich.Settings(ctx, g)
	if err != nil {
		return err
	}
	var choices []Choice
	for i, old := range p.Candidates {
		if !old.Eligible {
			continue
		}
		current := false
		for _, r := range rows {
			if r.Line.ID != old.LineID {
				continue
			}
			o := optionFor(r, item, currency, w.registry, settings.RetiredFields)
			o.ID = old.ID
			current = bytes.Equal(q.Current, purchaseSnapshot(item)) && bytes.Equal(writerJSON(o), writerJSON(old))
		}
		if current {
			choices = append(choices, Choice{old.ID, old.Description})
		} else {
			p.Candidates[i].Eligible = false
			p.Candidates[i].Reason = "That line is no longer available"
		}
	}
	q.Proposed = writerJSON(p)
	q.Choices = writerJSON(append(choices, Choice{"none", "None of these"}))
	return nil
}

func automaticPurchase(s *stageWrite, row repo.ReceiptEvidence, o receiptOption, selected uuid.UUID, res Result) bool {
	h, item := row.Header, s.item
	if !o.Eligible || selected != o.LineID || len(res.Candidates) != 1 || res.Candidates[0] != selected || s.stale {
		return false
	}
	if h.Discount != nil && *h.Discount > 0 && (strings.Contains(h.Notes, receipts.TruncatedNote) || strings.Contains(h.Notes, "could not be allocated")) {
		return false
	}
	if item.PurchaseFrom != "" || item.PurchaseDate.String() != "" || item.PurchasePrice != 0 || item.PurchasePriceKnown {
		return false
	}
	return s.rc.Retrieved.seenReceipt(h.ID, selected) && exactReceipt(row, item, s.rc.Identity)
}
