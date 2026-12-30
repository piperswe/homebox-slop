package services

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/inbox"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// InboxSource builds entries for one caller, including their access restrictions.
type InboxSource func(context.Context, EnrichCaller, time.Time) ([]inbox.Entry, error)

// InboxService combines caller-projected sources with personal dismissals.
type InboxService struct {
	repo    *repo.InboxRepository
	enrich  *EnrichService
	sources []InboxSource
}

// NewInboxService registers the question and failed-run sources.
func NewInboxService(repos *repo.AllRepos, enrichment *EnrichService) *InboxService {
	s := &InboxService{repo: repos.Inbox, enrich: enrichment}
	s.sources = []InboxSource{s.questions, s.failures}
	return s
}

func (s *InboxService) questions(ctx context.Context, c EnrichCaller, _ time.Time) ([]inbox.Entry, error) {
	qs, err := s.enrich.Questions(ctx, c, repo.EnrichQuestionFilter{State: "open"})
	if err != nil {
		return nil, err
	}
	entries := make([]inbox.Entry, 0, len(qs))
	for _, q := range qs {
		e, err := inbox.Question(q)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func (s *InboxService) failures(ctx context.Context, c EnrichCaller, _ time.Time) ([]inbox.Entry, error) {
	runs, err := s.repo.FailedRuns(ctx, c.GroupID)
	if err != nil {
		return nil, err
	}
	entries := make([]inbox.Entry, 0, len(runs))
	for _, run := range runs {
		if entry, ok := inbox.Failure(run, c.cables()); ok {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// List returns visible entries newest first, breaking ties by source-qualified ID.
func (s *InboxService) List(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	if err := s.enrich.member(ctx, c); err != nil {
		return nil, err
	}
	hidden, err := s.repo.Dismissed(ctx, c.GroupID, c.Initiator.UserID)
	if err != nil {
		return nil, err
	}
	out := []inbox.Entry{}
	for _, source := range s.sources {
		entries, err := source(ctx, c, now)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !hidden[entry.ID] {
				out = append(out, entry)
			}
		}
	}
	slices.SortFunc(out, func(a, b inbox.Entry) int {
		if n := b.At.Compare(a.At); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// Count uses the same visibility and dismissal rules as List.
func (s *InboxService) Count(ctx context.Context, c EnrichCaller, now time.Time) (int, error) {
	entries, err := s.List(ctx, c, now)
	return len(entries), err
}

// Dismiss accepts only source IDs visible to this member in this collection.
func (s *InboxService) Dismiss(ctx context.Context, c EnrichCaller, id string) error {
	entries, err := s.List(ctx, c, time.Now())
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.ID == id {
			return s.repo.Dismiss(ctx, c.GroupID, c.Initiator.UserID, id)
		}
	}
	return &ent.NotFoundError{}
}
