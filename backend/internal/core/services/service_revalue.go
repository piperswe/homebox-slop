package services

import (
	"context"
	"fmt"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// RevalueInput restricts the action to the current stale selection.
type RevalueInput struct {
	DryRun bool `json:"dryRun"`
	Silent bool `json:"silent"`
}

// RevaluePreview reports cost and eligibility for at most 5000 items.
type RevaluePreview struct {
	Count    int      `json:"count"`
	Capped   bool     `json:"capped"`
	Blocked  string   `json:"blocked"`
	Estimate Estimate `json:"estimate"`
}

func (s *EnrichService) revalueSelection(ctx context.Context, c EnrichCaller) (StartInput, RevaluePreview, error) {
	in := StartInput{Stages: []spec.Stage{spec.StageValue}}
	var p RevaluePreview
	if err := s.member(ctx, c); err != nil {
		return in, p, err
	}
	settings, err := s.repos.Enrich.Settings(ctx, c.GroupID)
	if err != nil || settings.RevaluationDays == 0 {
		return in, p, err
	}
	cutoff := types.DateFromTime(s.now().UTC().AddDate(0, 0, -settings.RevaluationDays))
	ids, err := s.repos.Entities.StaleValueIDs(ctx, c.GroupID, cutoff, 5001)
	if err != nil {
		return in, p, err
	}
	p.Count = min(len(ids), 5000)
	p.Capped = len(ids) > p.Count
	in.ItemIDs = ids[:p.Count]
	switch {
	case slices.Contains(settings.DisabledStages, string(spec.StageValue)):
		p.Blocked = "value_off"
	case !enrich.ValueSourceAvailable(settings):
		p.Blocked = "no_source"
	default:
		if _, _, err = enrich.NewModels(s.rt).For(ctx, c.GroupID, c.Initiator.UserID, ai.FeatureEnrichValue, "", false); err != nil {
			p.Blocked = "no_model"
		}
	}
	return in, p, nil
}

// PreviewRevaluation uses saved policy and does not reserve any spending.
func (s *EnrichService) PreviewRevaluation(ctx context.Context, c EnrichCaller) (RevaluePreview, error) {
	in, p, err := s.revalueSelection(ctx, c)
	if err == nil && p.Count > 0 && p.Blocked == "" {
		p.Estimate, err = s.Estimate(ctx, c, in)
		p.Blocked = p.Estimate.Blocked
	}
	return p, err
}

// StartRevaluation refreshes the selection at confirmation.
func (s *EnrichService) StartRevaluation(ctx context.Context, c EnrichCaller, opts RevalueInput) (repo.EnrichBatch, error) {
	in, p, err := s.revalueSelection(ctx, c)
	if err != nil {
		return repo.EnrichBatch{}, err
	}
	if p.Blocked == "no_source" {
		return repo.EnrichBatch{}, fmt.Errorf("%w: No value source is enabled", repo.ErrEnrichInvalid)
	}
	if p.Blocked != "" {
		return repo.EnrichBatch{}, fmt.Errorf("%w: Value is turned off or has no model", repo.ErrEnrichInvalid)
	}
	if p.Count == 0 {
		return repo.EnrichBatch{}, fmt.Errorf("%w: No stale estimates", repo.ErrEnrichInvalid)
	}
	in.DryRun, in.Silent = opts.DryRun, opts.Silent
	return s.Start(ctx, c, in)
}

// SavedValue shows the current estimate independently of the last attempt.
type SavedValue struct {
	Amount   float64  `json:"amount"`
	Currency string   `json:"currency"`
	Basis    string   `json:"basis"`
	Date     string   `json:"date"`
	Lines    []string `json:"lines"`
	Links    []string `json:"links"`
}
