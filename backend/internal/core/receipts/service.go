package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// Service processes private originals independently of enrichment runs.
type Service struct {
	repo                *repo.ReceiptRepository
	runtime             *ai.Runtime
	registry            *currencies.CurrencyRegistry
	cursor, indexCursor atomic.Uint64
}

// NewService uses the same currency registry as item editing.
func NewService(r *repo.AllRepos, rt *ai.Runtime, registry *currencies.CurrencyRegistry) *Service {
	return &Service{repo: r.Receipts, runtime: rt, registry: registry}
}

// Run drains the queue and backs off when idle or blocked.
func (s *Service) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		worked, err := s.ParseNext(ctx)
		indexed, indexErr := s.IndexNext(ctx)
		if (worked || indexed) && err == nil && indexErr == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(30 * time.Second):
		}
	}
	return nil
}
func (s *Service) binding(ctx context.Context, j repo.ReceiptJob, feature string) (ai.Binding, repo.ReceiptFence, error) {
	actor, err := s.repo.ReceiptActor(ctx, j)
	if err != nil {
		return ai.Binding{}, nil, err
	}
	snap, err := s.runtime.Resolve(ctx, ai.Scope{Group: j.Group, Actor: actor})
	if err != nil {
		return ai.Binding{}, nil, err
	}
	b, err := snap.Lookup(ctx, feature, "")
	return b, func(ctx context.Context, tx ent.FenceTx) error { return snap.Fence(ctx, tx, feature) }, err
}

// ParseNext skips unassigned collections before trying to acquire a lease.
func (s *Service) ParseNext(ctx context.Context) (bool, error) {
	if s.runtime == nil {
		return false, nil
	}
	jobs, err := s.repo.ReceiptJobs(ctx, "uploaded")
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	skip := map[uuid.UUID]bool{}
	start := int((s.cursor.Add(1) - 1) % uint64(len(jobs)))
	for i := range jobs {
		j := jobs[(i+start)%len(jobs)]
		if skip[j.Group] {
			continue
		}
		b, f, e := s.binding(ctx, j, ai.FeatureReceipts)
		if e != nil || !b.Allows("receipts") || !b.Allows("documents") {
			skip[j.Group] = true
			continue
		}
		job, ok, e := s.repo.ClaimForParse(ctx, j.Group, j.ID, time.Now(), 5*time.Minute)
		if e != nil {
			return false, e
		}
		if ok {
			return true, s.parseJob(ctx, job, b.Extractor(), f)
		}
	}
	return false, nil
}
func (s *Service) parseJob(ctx context.Context, j repo.ReceiptJob, x docextract.Extractor, f repo.ReceiptFence) error {
	work, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	data, _, err := s.repo.Original(work, j.Group, j.ID)
	if err == nil {
		h, l, e := s.extract(work, data, x)
		if e == nil {
			return s.repo.SaveParsed(ctx, j, f, h, l)
		}
		err = e
	}
	blocked := blockedParse(err) || ctx.Err() != nil
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if e := s.repo.FailParse(finish, j, f, blocked); e != nil {
		return e
	}
	if blocked {
		return err
	}
	return nil
}

// blockedParse reports whether a parse stopped before any extraction was
// attempted: a spending limit, a quota, a policy, or a busy connection. Such a
// stop gives the attempt back, so a receipt does not fail for waiting its turn.
func blockedParse(err error) bool {
	for _, target := range []error{ai.ErrBudget, ai.ErrQuota, ai.ErrPolicy, ai.ErrCapacity, ai.ErrReservation, ai.ErrAccounting, docextract.ErrBusy} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func (s *Service) extract(ctx context.Context, data []byte, x docextract.Extractor) (repo.ReceiptParsedFields, []repo.ReceiptLineCreate, error) {
	var empty repo.ReceiptParsedFields
	kind, n, err := docextract.Describe(ctx, data, docextract.ReceiptLimits)
	if err != nil {
		return empty, nil, err
	}
	selected := make([]int, min(n, docextract.MaxSelectedPages))
	for i := range selected {
		selected[i] = i + 1
	}
	pages, err := docextract.Prepare(ctx, data, kind, selected, docextract.ReceiptLimits)
	if err != nil {
		return empty, nil, err
	}
	task := Task()
	raw, err := x.Extract(ctx, task, pages)
	if err != nil {
		return empty, nil, err
	}
	var p Parsed
	if task.Validate(raw, pages) != nil || json.Unmarshal(raw, &p) != nil {
		return empty, nil, docextract.ErrOutput
	}
	return Normalize(p, s.registry, n > len(selected))
}
