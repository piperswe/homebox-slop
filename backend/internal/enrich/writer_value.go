package enrich

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const listingEvidence = "retrieved"
const marketKey = repo.HistoryFieldMarketValue

// ValueSnapshot stays outside model inputs. Only its digest enters memory.
type ValueSnapshot struct {
	Currency        string
	Exponent        int
	Parent          *repo.ValueRelative
	Children        []repo.ValueRelative
	Quantity, Price float64
	Known           bool
	Amount          *float64
	Justification   string
	Day             types.Date
	Latest          uuid.UUID
	Scope           string
}

func snapshotForValue(item repo.EntityOut, rel repo.ValueRelatives, reg *currencies.CurrencyRegistry) ValueSnapshot {
	exp, ok := reg.Decimals(rel.Currency)
	if !ok {
		exp = -1
	}
	s := ValueSnapshot{Currency: rel.Currency, Exponent: exp, Parent: rel.Parent, Children: rel.Children, Quantity: item.Quantity, Price: item.PurchasePrice, Known: item.PurchasePriceKnown || item.PurchasePrice != 0, Amount: item.EstimatedMarketValue, Justification: item.EstimatedMarketValueJustification, Day: item.EstimatedMarketValueDate, Latest: rel.Latest.ID}
	h := rel.Latest
	if !h.Imported && MatchesHistory(item, h) {
		var v Valuation
		if json.Unmarshal(h.Source, &v) == nil {
			switch h.Basis {
			case "inferred", "enrich_answer":
				s.Scope = v.Scope
			case "enrich_undo":
				s.Scope = v.PreviousScope
			}
		}
	}
	return s
}

func (s ValueSnapshot) digest(settings repo.EnrichSettings) string {
	s.Day = types.Date{}
	s.Latest = uuid.Nil
	var sources []string
	for k, c := range settings.Sources {
		if c.Enabled && slices.Contains(c.Stages, string(StageValue)) {
			sources = append(sources, k)
		}
	}
	slices.Sort(sources)
	return inputDigest(writerJSON([]any{s, sources, settings.SearchBackend, settings.Sources["ebay"].Options["marketplace"]}))
}

func (w *Writer) lockedSnapshot(tx *repo.EnrichWrite, item repo.EntityOut, dry bool) (ValueSnapshot, error) {
	rel, err := tx.ValueContext(&item, dry)
	if err != nil {
		return ValueSnapshot{}, err
	}
	return snapshotForValue(item, rel, w.registry), nil
}

func childWarning(s ValueSnapshot) (string, string) {
	var total int64
	count := 0
	for _, child := range s.Children {
		if child.Worth == nil || *child.Worth == 0 {
			continue
		}
		n, ok := valueMinor(repo.HistoryValue(child.Worth), s.Exponent)
		if !ok || n > math.MaxInt64-total {
			return "children_unknown", "The total value of this item's parts could not be calculated."
		}
		total += n
		count++
	}
	if count == 0 {
		return "", ""
	}
	sum := sources.Listing{AmountMinor: total, Exponent: s.Exponent}
	return "children", fmt.Sprintf("This value includes the item's parts. %d child records also carry values totalling %s %s.", count, sum.Amount(), s.Currency)
}

func valueReasons(v Valuation, s ValueSnapshot, quantity bool) (string, []string) {
	var key string
	var reasons []string
	add := func(k, text string) {
		if k == "" {
			return
		}
		if key == "" {
			key = k
		}
		reasons = append(reasons, text)
	}
	if v.Limitation != "" {
		add("limitation", v.Limitation)
	}
	if s.Known {
		if n, ok := valueMinor(repo.HistoryValue(s.Price), s.Exponent); !ok {
			add("comparison_unknown", "The purchase price could not be compared with this estimate.")
		} else if n == v.Minor {
			add("same_as_purchase", "The estimate equals the purchase price.")
		}
	}
	if v.Scope == includesChildren {
		add(childWarning(s))
	}
	if v.Minor > 0 && s.Parent != nil && s.Parent.Scope == includesChildren {
		add("parent_includes", parentWarning)
	}
	if s.Quantity > 1 && !quantity {
		add("quantity", fmt.Sprintf("This record holds %g units; the estimate may be for one.", s.Quantity))
	}
	return key, reasons
}

type valueApproval struct {
	Record Valuation
	Digest string
	Inputs Inputs
}

func (s *stageWrite) valueFailure(run repo.EnrichRun, reason string) error {
	s.reject(Change{Field: marketKey}, reason)
	return s.finish(run, retry(reason))
}

func validValueResult(r Result) bool {
	return len(r.Changes)+len(r.Asks)+len(r.Files)+len(r.Claims)+len(r.Candidates)+len(r.Platforms)+len(r.Notes) == 0 && r.Warranty == nil && r.Identity == nil && (r.State == StateVerified) == (r.Value != nil)
}

func (w *Writer) writeValue(s *stageWrite, run repo.EnrichRun, r Result, queued *bool) error {
	if !validValueResult(r) {
		return s.valueFailure(run, "Invalid value result")
	}
	switch r.State {
	case StateRetry, StateNotApplicable:
		return s.finish(run, r)
	case StateSearchExhausted:
		if strings.TrimSpace(r.Reason) == "" || utf8.RuneCountInString(r.Reason) > 300 || !s.rc.Retrieved.SuccessfulSearch() {
			return s.valueFailure(run, "A successful search and explanation are required")
		}
	case StateVerified:
	default:
		return s.valueFailure(run, "Invalid value state")
	}
	snap, err := w.lockedSnapshot(s.tx, s.item, s.rc.DryRun)
	if err != nil {
		return err
	}
	s.stale = s.inputChanged(r) || s.in.PrivateDigest != snap.digest(s.rc.Settings) || snap.Latest != s.rc.value.Latest || snap.Day != s.rc.value.Day
	if s.stale && !retried(run, StageValue) {
		*queued = true
		return s.queueInputRetry()
	}
	if r.State == StateSearchExhausted {
		if s.stale {
			return s.valueFailure(run, "Value inputs changed")
		}
		return s.finish(run, r)
	}
	if why := fieldAllowed(s.def, s.retired, Change{Field: marketKey}); why != "" {
		return s.valueFailure(run, why)
	}
	v, err := CheckValue(*r.Value, snap, s.rc)
	if err != nil {
		return s.valueFailure(run, err.Error())
	}
	v.Day = s.rc.researchDay
	v.PreviousScope = snap.Scope
	if v.Day.Time().IsZero() {
		return s.valueFailure(run, "Missing research date")
	}
	return w.classifyValue(s, run, r, snap, v)
}

func (w *Writer) classifyValue(s *stageWrite, run repo.EnrichRun, r Result, snap ValueSnapshot, v Valuation) error {
	text, err := ComposeJustification(v, v.Day, "")
	if err != nil {
		return s.valueFailure(run, err.Error())
	}
	key, reasons := valueReasons(v, snap, s.rc.Model != nil && s.rc.Model.Allows("quantity"))
	if key != "" {
		if _, err = ComposeJustification(v, v.Day, strings.Repeat("x", 20)); err != nil {
			return s.valueFailure(run, "No room for an explanation")
		}
	}
	c := Change{Field: marketKey, Basis: "inferred", Value: writerJSON(map[string]any{"amount": v.amount(), "currency": v.Currency, "scope": v.Scope, "basis": v.Label(), "day": v.Day, "justification": text})}
	old := currentText(s.item, c)
	same := snap.Amount != nil && *snap.Amount == v.amount() && snap.Day == v.Day && snap.Justification == text
	own, err := ownsCurrent(s.tx, c, old)
	if err != nil {
		return err
	}
	switch {
	case key == "" && same && !s.stale:
		s.decision.Agreed = append(s.decision.Agreed, classified(c, "unchanged"))
	case key != "" || s.stale || old != "" && (!own || v.Family):
		if s.stale {
			reasons = append(reasons, "The item changed during research.")
		}
		if old != "" && (!own || v.Family) {
			reasons = append(reasons, "This replaces an existing estimate.")
		}
		if err = s.askValue(c, key, reasons, v, snap); err != nil {
			return err
		}
	default:
		s.decision.Applied = append(s.decision.Applied, classified(c, ""))
		if !s.rc.DryRun {
			s.tx.HistoryBasis("inferred", writerJSON(v))
			if err = s.tx.SetMarketValue(v.amount(), v.Day, text); err != nil {
				return err
			}
			snap, err = w.lockedSnapshot(s.tx, updatedValue(s.item, v, text), false)
			if err != nil {
				return err
			}
			s.in.PrivateDigest = snap.digest(s.rc.Settings)
		}
	}
	return s.finish(run, r)
}

func updatedValue(item repo.EntityOut, v Valuation, text string) repo.EntityOut {
	amount := v.amount()
	item.EstimatedMarketValue = &amount
	item.EstimatedMarketValueDate = v.Day
	item.EstimatedMarketValueJustification = text
	return item
}

func (s *stageWrite) askValue(c Change, key string, reasons []string, v Valuation, snap ValueSnapshot) error {
	kind := spec.QuestionValueNote
	if key == "" {
		kind = spec.QuestionOverwrite
		key = marketKey
	}
	prompt, choices := wording(kind)
	prompt = strings.Join(append(reasons, prompt), " ")
	s.decision.Asked = append(s.decision.Asked, classified(c, prompt))
	if s.rc.DryRun {
		return nil
	}
	var evidence []Evidence
	for _, l := range v.Records {
		evidence = append(evidence, Evidence{Kind: listingEvidence, URL: l.URL, Title: l.Amount() + " " + l.Currency + " (" + l.Kind + ")"})
	}
	p := valueApproval{Record: v, Digest: inputDigest(writerJSON(snap)), Inputs: s.in}
	_, err := s.tx.AskQuestion(repo.EnrichQuestion{Stage: string(StageValue), AttemptID: s.rc.AttemptID, Kind: kind, Subject: key, Prompt: prompt, Choices: writerJSON(choices), Current: writerJSON(snap.Amount), Proposed: c.Value, Change: writerJSON(p), Evidence: writerJSON(evidence)})
	return err
}

func (w *Writer) approveValue(tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion, note string) error {
	var p valueApproval
	if json.Unmarshal(q.Change, &p) != nil {
		return ErrProposalChanged
	}
	settings, err := tx.Settings()
	if err != nil {
		return err
	}
	snap, err := w.lockedSnapshot(tx, item, false)
	if err != nil {
		return err
	}
	v := p.Record
	n, ok := valueMinor(v.Amount, snap.Exponent)
	if !ok || n != v.Minor || snap.Currency != v.Currency || snap.Exponent != v.Exponent || inputDigest(writerJSON(snap)) != p.Digest || inputsChanged(item, p.Inputs, nil) || fieldAllowed(answerDefinition(StageValue), settings.RetiredFields, Change{Field: marketKey}) != "" {
		return fmt.Errorf("%w: The item changed since this value was researched", ErrProposalChanged)
	}
	text, err := ComposeJustification(v, v.Day, note)
	if err != nil {
		return fmt.Errorf("%w: Shorten the note", repo.ErrEnrichInvalid)
	}
	tx.HistoryBasis("enrich_answer", writerJSON(v))
	if err = tx.SetMarketValue(v.amount(), v.Day, text); err != nil {
		return err
	}
	run, err := tx.Run()
	if err != nil {
		return err
	}
	var id *Identity
	if len(run.Identity) > 0 {
		if err = json.Unmarshal(run.Identity, &id); err != nil {
			return err
		}
	}
	snap, err = w.lockedSnapshot(tx, updatedValue(item, v, text), false)
	if err != nil {
		return err
	}
	p.Inputs.PrivateDigest = snap.digest(settings)
	return tx.Remember(repo.EnrichMemory{Stage: q.Stage, AttemptID: &q.AttemptID, State: string(StateVerified), Output: writerJSON(Result{State: StateVerified}), Fingerprint: Fingerprint(StageValue, p.Inputs, id, settings.Conventions)})
}
