package enrich

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const (
	warrantyExpires  = "warrantyExpires"
	warrantyDetails  = "warrantyDetails"
	lifetimeWarranty = "lifetimeWarranty"
	warrantyKey      = "warranty"
)

// WarrantyProposal carries the published term. Only the writer computes dates.
type WarrantyProposal struct {
	TermMonths *int     `json:"termMonths,omitempty"`
	Lifetime   bool     `json:"lifetime"`
	Terms      string   `json:"terms"`
	Source     Evidence `json:"source"`
}

type coverage struct {
	Expires  string `json:"warrantyExpires"`
	Lifetime bool   `json:"lifetimeWarranty"`
	Details  string `json:"warrantyDetails"`
}

type warrantyInputs struct {
	PurchaseDate string   `json:"purchaseDate"`
	Current      coverage `json:"current"`
}

type warrantyOffer struct {
	WarrantyProposal
	warrantyInputs
	// Product is the digest of the item's manufacturer and model the coverage
	// was researched for. An answer is refused once they change.
	Product string `json:"product,omitempty"`
}

func warrantySnapshot(x repo.EntityOut) warrantyInputs {
	return warrantyInputs{x.PurchaseDate.String(), coverage{x.WarrantyExpires.String(), x.LifetimeWarranty, x.WarrantyDetails}}
}

func (v warrantyInputs) simulated(run repo.EnrichRun) (warrantyInputs, error) {
	for _, row := range run.Stages {
		if row.Stage != string(StagePurchase) || len(row.Decision) == 0 {
			continue
		}
		var d Decision
		if err := json.Unmarshal(row.Decision, &d); err != nil {
			return v, err
		}
		if d.Simulated {
			for _, c := range d.Applied {
				if c.Field == purchaseDate {
					v.PurchaseDate = asText(c.Value)
				}
			}
		}
	}
	return v, nil
}

func (p warrantyOffer) derive(retired []string) (coverage, string) {
	for _, field := range []string{warrantyExpires, warrantyDetails, lifetimeWarranty} {
		if slices.ContainsFunc(retired, func(s string) bool { return strings.EqualFold(s, field) }) {
			return coverage{}, "A warranty field is retired"
		}
	}
	u, ok := repo.ParseExternalAttachmentURL(p.Source.URL)
	if !ok || !sources.PublicHost(u.Hostname()) || p.Source.Kind != "retrieved" || strings.TrimSpace(p.Terms) == "" || p.Lifetime != (p.TermMonths == nil) {
		return coverage{}, "Invalid warranty terms"
	}
	out := coverage{Lifetime: p.Lifetime, Details: strings.TrimSpace(p.Terms) + "\nSource: " + p.Source.URL}
	if p.Lifetime {
		return out, ""
	}
	months := *p.TermMonths
	if months <= 0 || months > 9999*12 {
		return coverage{}, "Invalid warranty term"
	}
	date, err := time.Parse(time.DateOnly, p.PurchaseDate)
	if err != nil {
		return coverage{}, "Needed: the purchase date"
	}
	start := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, months, 0)
	if start.Year() > 9999 {
		return coverage{}, "Invalid warranty term"
	}
	last := start.AddDate(0, 1, -1).Day()
	out.Expires = start.AddDate(0, 0, min(last, date.Day())-1).Format(time.DateOnly)
	return out, ""
}

// SettleWarranty gates file publication and field writes on the same evidence.
func SettleWarranty(rc *RunContext, r Result, p *FilePlan) {
	if p.State != StateVerified {
		p.Outcomes = nil
		return
	}
	w := r.Warranty
	why := "Warranty source was not retrieved"
	if w != nil && rc.Retrieved != nil && rc.Retrieved.HasURL(w.Source.URL) && !rc.Retrieved.deniedURL(w.Source.URL) && rc.Guard.Check(w.Source.URL) == nil && rc.Guard.Check(w.Terms) == nil {
		_, why = (warrantyOffer{WarrantyProposal: *w, warrantyInputs: rc.warranty}).derive(rc.Settings.RetiredFields)
	}
	if why != "" {
		p.State, p.Reason, p.Outcomes = StateUnresolved, why, nil
	}
}

func (p warrantyOffer) changes(next coverage) []Change {
	var out []Change
	add := func(k string, v any) {
		out = append(out, Change{Field: k, Value: writerJSON(v), Basis: brandField, Source: p.Source})
	}
	if next.Expires != p.Current.Expires {
		add(warrantyExpires, next.Expires)
	}
	if next.Lifetime != p.Current.Lifetime {
		add(lifetimeWarranty, next.Lifetime)
	}
	if next.Details != p.Current.Details {
		add(warrantyDetails, next.Details)
	}
	return out
}

func (s *stageWrite) applyWarranty(r *Result) error {
	if r.State != StateVerified {
		if r.State == StateUnresolved && r.Warranty != nil {
			s.reject(Change{Field: warrantyKey}, r.Reason)
		}
		return nil
	}
	settings, err := s.tx.Settings()
	if err != nil {
		return err
	}
	offer := warrantyOffer{*r.Warranty, s.rc.warranty, identityBasis(s.item)}
	next, why := offer.derive(settings.RetiredFields)
	if why != "" {
		r.State, r.Reason = StateUnresolved, why
		s.reject(Change{Field: warrantyKey}, why)
		return nil
	}
	old := offer.Current
	if old.Expires != "" && old.Expires != next.Expires || old.Lifetime && !next.Lifetime || old.Details != "" && old.Details != next.Details {
		c := Change{Field: warrantyKey, Value: writerJSON(offer), Source: offer.Source, Basis: brandField}
		return s.ask(spec.QuestionOverwrite, warrantyKey, writerJSON(old), proposal{Change: c}, []Evidence{offer.Source})
	}
	for _, c := range offer.changes(next) {
		s.decision.Applied = append(s.decision.Applied, classified(c, ""))
		if !s.rc.DryRun {
			s.tx.HistoryBasis(string(c.Basis), writerJSON(c.Source))
			if err := setValue(s.tx, s.item, c, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func approveWarranty(tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion, p proposal, retired []string) error {
	var offer warrantyOffer
	if q.Kind != spec.QuestionOverwrite || p.Field != warrantyKey || json.Unmarshal(p.Value, &offer) != nil || offer.warrantyInputs != warrantySnapshot(item) || offer.Product != "" && offer.Product != identityBasis(item) || !bytes.Equal(writerJSON(offer.Current), q.Current) || !bytes.Equal(writerJSON(offer.Source), writerJSON(p.Source)) {
		return ErrProposalChanged
	}
	next, why := offer.derive(retired)
	if why != "" {
		return ErrProposalChanged
	}
	for _, c := range offer.changes(next) {
		tx.HistoryBasis("enrich_answer", writerJSON(c.Source))
		if err := setValue(tx, item, c, false); err != nil {
			return err
		}
	}
	return nil
}
