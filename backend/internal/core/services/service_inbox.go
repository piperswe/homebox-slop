package services

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/inbox"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// InboxSource builds entries for one caller, including their access restrictions.
type InboxSource func(context.Context, EnrichCaller, time.Time) ([]inbox.Entry, error)

// InboxService combines caller-projected sources with the collection's dismissals.
type InboxService struct {
	repos   *repo.AllRepos
	garage  *GarageService
	enrich  *EnrichService
	sources []InboxSource
}

// NewInboxService registers collection sources.
func NewInboxService(repos *repo.AllRepos, enrichment *EnrichService, garage *GarageService) *InboxService {
	s := &InboxService{repos: repos, garage: garage, enrich: enrichment}
	s.sources = []InboxSource{s.questions, s.failures, s.maintenance, s.reminders, s.warranties, s.capture}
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
		if !canAnswerQuestion(c, q) {
			e.Actions = []inbox.Action{{Kind: "open", ID: "open", Label: "inbox.actions.open", Href: "/item/" + q.EntityID.String()}}
			e.RequiresNote = false
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func (s *InboxService) failures(ctx context.Context, c EnrichCaller, _ time.Time) ([]inbox.Entry, error) {
	runs, err := s.repos.Inbox.FailedRuns(ctx, c.GroupID)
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
	hidden, err := s.repos.Inbox.Dismissed(ctx, c.GroupID, now)
	if err != nil {
		return nil, err
	}
	out, err := duplicates(ctx, s.repos.Inbox, c, hidden)
	if err != nil {
		return nil, err
	}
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

// ErrInboxStale signals that an entry or its advertised action is no longer available.
var ErrInboxStale = repo.ErrInboxStale

func privateGarage(ctx context.Context, c EnrichCaller) bool {
	return c.Initiator.CredentialKind != "workload" && RequireGaragePrivateAccess(ctx) == nil
}

// Duplicates is the same collection projection for the item panel, without
// fetching unrelated questions, deadlines or private drafts.
func (s *InboxService) Duplicates(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	if err := s.enrich.member(ctx, c); err != nil {
		return nil, err
	}
	hidden, err := s.repos.Inbox.Dismissed(ctx, c.GroupID, now)
	if err != nil {
		return nil, err
	}
	return duplicates(ctx, s.repos.Inbox, c, hidden)
}

func duplicates(ctx context.Context, r *repo.InboxRepository, c EnrichCaller, hidden map[string]bool) ([]inbox.Entry, error) {
	out := []inbox.Entry{}
	if !privateGarage(ctx, c) {
		return out, nil
	}
	for pair, err := range r.Twins(ctx, c.GroupID) {
		if err != nil {
			return nil, err
		}
		if pair.Vehicle && !c.identifiers() {
			continue
		}
		entry := inbox.Duplicate(pair)
		if !hidden[entry.ID] {
			out = append(out, entry)
		}
		if len(out) == 200 {
			break
		}
	}
	return out, nil
}

func (s *InboxService) maintenance(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	rows, err := s.repos.MaintEntry.GetAllMaintenanceAt(ctx, c.GroupID, repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatusScheduled}, now)
	var out []inbox.Entry
	for _, r := range rows {
		if entry, ok := inbox.Maintenance(r, now.UTC().Format(time.DateOnly)); ok {
			out = append(out, entry)
		}
	}
	return out, err
}

func (s *InboxService) reminders(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	if !privateGarage(ctx, c) || s.garage == nil {
		return nil, nil
	}
	allowed, err := s.garage.RemindersAllowed(ctx, c.GroupID)
	if err != nil || !allowed {
		return nil, err
	}
	rows, err := s.repos.Garage.ReminderNotices(ctx, c.GroupID, now)
	var out []inbox.Entry
	for _, r := range rows {
		out = append(out, inbox.Garage(r))
	}
	return out, err
}

func (s *InboxService) warranties(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	return warrantyEntries(ctx, s.repos.Inbox, c, now)
}

func warrantyEntries(ctx context.Context, r *repo.InboxRepository, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	rows, terms, from, to, err := r.Warranties(ctx, c.GroupID, now, privateGarage(ctx, c))
	if err != nil {
		return nil, err
	}
	return inbox.Warranties(rows, terms, from, to), nil
}

func (s *InboxService) capture(ctx context.Context, c EnrichCaller, now time.Time) ([]inbox.Entry, error) {
	if !privateGarage(ctx, c) || s.garage == nil || s.garage.emergencyStop {
		return nil, nil
	}
	rows, err := s.repos.Garage.CaptureDraftsForGroup(ctx, c.GroupID, now)
	var out []inbox.Entry
	for _, r := range rows {
		out = append(out, inbox.Capture(r))
	}
	return out, err
}

func (s *InboxService) resolve(ctx context.Context, c EnrichCaller, id, action string, now time.Time) (inbox.Entry, error) {
	entries, err := s.List(ctx, c, now)
	if err != nil {
		return inbox.Entry{}, err
	}
	for _, entry := range entries {
		if entry.ID != id {
			continue
		}
		for _, a := range entry.Actions {
			if a.ID == action && a.Kind == action {
				return entry, nil
			}
		}
	}
	return inbox.Entry{}, ErrInboxStale
}

// Act resolves a visible action before handing it to its owning service or repository.
func (s *InboxService) Act(ctx context.Context, c EnrichCaller, id, action string, now time.Time) error {
	entry, err := s.resolve(ctx, c, id, action, now)
	if err != nil {
		return err
	}
	key, err := uuid.Parse(strings.TrimPrefix(id, entry.Source+":"))
	if err != nil {
		return ErrInboxStale
	}
	switch action {
	case "complete":
		return s.repos.MaintEntry.CompleteDue(ctx, c.GroupID, key, now)
	case "discard":
		auth := NewContext(ctx)
		auth.UID, auth.GID = c.Initiator.UserID, c.GroupID
		return s.garage.DismissCaptureDraft(auth, *entry.ItemID, key, now)
	default:
		return ErrInboxStale
	}
}

// Dismiss hides a dismissible entry permanently for the collection.
func (s *InboxService) Dismiss(ctx context.Context, c EnrichCaller, id string, now time.Time) error {
	return s.hide(ctx, c, id, "dismiss", nil, now)
}

// Snooze hides a visible entry until an instant within the next thirty days.
func (s *InboxService) Snooze(ctx context.Context, c EnrichCaller, id string, until, now time.Time) error {
	if !until.After(now) || until.After(now.Add(30*24*time.Hour)) {
		return ErrInboxStale
	}
	return s.hide(ctx, c, id, "snooze", &until, now)
}

func (s *InboxService) hide(ctx context.Context, c EnrichCaller, id, action string, until *time.Time, now time.Time) error {
	e, err := s.resolve(ctx, c, id, action, now)
	if err != nil {
		return err
	}
	return s.repos.Inbox.Hide(ctx, c.GroupID, c.Initiator.UserID, id, until, now, func(r *repo.InboxRepository) error {
		return recheckInbox(ctx, r, c, e, now)
	})
}

func recheckInbox(ctx context.Context, r *repo.InboxRepository, c EnrichCaller, e inbox.Entry, now time.Time) error {
	var entries []inbox.Entry
	var err error
	switch e.Source {
	case "maintenance":
		_, err = r.DueMaintenance(ctx, c.GroupID, uuid.MustParse(strings.TrimPrefix(e.ID, "maintenance:")), now)
		return err
	case "garage":
		rows, err := r.Reminders(ctx, c.GroupID, now)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if inbox.Garage(row).ID == e.ID {
				return nil
			}
		}
	case "warranty":
		entries, err = warrantyEntries(ctx, r, c, now)
	case "enrichment":
		hidden, readErr := r.Dismissed(ctx, c.GroupID, now)
		if readErr != nil {
			return readErr
		}
		entries, err = duplicates(ctx, r, c, hidden)
	case "enrichment_failed":
		rows, err := r.FailedRuns(ctx, c.GroupID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if failure, ok := inbox.Failure(row, c.cables()); ok && failure.ID == e.ID {
				return nil
			}
		}
	}
	if err != nil {
		return err
	}
	if slices.ContainsFunc(entries, func(row inbox.Entry) bool { return row.ID == e.ID }) {
		return nil
	}
	return ErrInboxStale
}
