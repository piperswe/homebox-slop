package services

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// TagSuggestions is read-only and shares provider backoff with search and capture.
type TagSuggestions struct {
	runtime *ai.Runtime
	binding *ai.Binding
	review  bool
	repos   *repo.AllRepos
	model   config.CaptureModel
	client  decisions.Client
	budget  *inferenceBudget
}

func newTagSuggestions(repos *repo.AllRepos, cfg config.DecisionsConf, auth config.EmbeddingConf, limits *embed.InferenceLimits) *TagSuggestions {
	model := cfg.TagModel()
	client := decisions.New(model, auth, limits)
	if client == nil {
		model = config.CaptureModel{}
	}
	return &TagSuggestions{repos: repos, model: model, client: client, budget: newInferenceBudget(cfg.RequestsPerDay)}
}

// Model describes the server-wide destination, or an empty model when disabled.
func (s *TagSuggestions) Model() config.CaptureModel { return s.model }

// TagDraft holds unsaved identity fields. IDs never leave HomeBox.
type TagDraft struct {
	Flow         string      `json:"flow,omitempty"`
	ItemID       uuid.UUID   `json:"itemId"`
	Selected     []uuid.UUID `json:"selected"`
	Name         string      `json:"name"`
	Manufacturer string      `json:"manufacturer"`
	ModelNumber  string      `json:"modelNumber"`
	Description  string      `json:"description"`
}

type candidate struct {
	id    uuid.UUID
	path  string
	score float64
}

func tagCandidates(tags []repo.TagSummary, selected []uuid.UUID) ([]candidate, error) {
	return selectCandidates(tags, selected, false)
}
func selectCandidates(tags []repo.TagSummary, selected []uuid.UUID, review bool) ([]candidate, error) {
	if len(tags) > 500 || len(selected) > 500 {
		return nil, ErrDecisionCapacity
	}
	byID := map[uuid.UUID]repo.TagSummary{}
	for _, t := range tags {
		byID[t.ID] = t
	}
	for _, id := range selected {
		if _, ok := byID[id]; !ok {
			return nil, repo.ErrTagNotFound
		}
	}
	var out []candidate
	for _, tag := range tags {
		if slices.Contains(selected, tag.ID) != review {
			continue
		}
		names := []string{tag.Name}
		for parent := tag.ParentID; parent != uuid.Nil; {
			p, ok := byID[parent]
			if !ok || len(names) > 5 {
				return nil, ErrDecisionCapacity
			}
			names = append(names, p.Name)
			parent = p.ParentID
		}
		slices.Reverse(names)
		path, _ := json.Marshal(names)
		out = append(out, candidate{id: tag.ID, path: string(path)})
	}
	return out, nil
}

// Suggest scores only the current collection's unselected tags, without saving the draft.
func (s *TagSuggestions) Suggest(auth Context, in TagDraft, files [][]byte) ([]uuid.UUID, error) {
	return s.Decide(auth, in, files, false)
}

// TagModel identifies the specific data flow shown before each user action.
type TagModel struct {
	config.CaptureModel
	Flow      string   `json:"flow,omitempty"`
	Recipient string   `json:"recipient,omitempty"`
	Fields    []string `json:"fields,omitempty"`
	Review    bool     `json:"review,omitempty"`
}

func scopeFor(ctx Context) ai.Scope { return ai.Scope{Group: ctx.GID, Actor: ctx.UID} }

func (s *TagSuggestions) effective(auth Context) (TagModel, *ai.Binding, error) {
	snap, err := s.runtime.Resolve(auth, scopeFor(auth))
	if err != nil {
		return TagModel{}, nil, docextract.ErrModel
	}
	if !snap.Managed {
		return TagModel{CaptureModel: s.model}, nil, nil
	}
	b, err := snap.Lookup(auth, ai.FeatureTags, "")
	if err != nil {
		return TagModel{}, nil, docextract.ErrModel
	}
	return TagModel{CaptureModel: b.Model(), Flow: b.FlowID(), Recipient: b.Recipient(), Fields: snap.Settings.Assignments[ai.FeatureTags].Data, Review: b.Profile().ReviewSelected}, &b, nil
}

// EffectiveModel returns only the current collection's member-visible descriptor.
func (s *TagSuggestions) EffectiveModel(auth Context) TagModel {
	m, _, _ := s.effective(auth)
	return m
}

// Decide evaluates one explicit action against the displayed recipient. The
// service copy prevents concurrent members from sharing a binding or mode.
func (s TagSuggestions) Decide(auth Context, in TagDraft, files [][]byte, review bool) ([]uuid.UUID, error) {
	m, b, err := s.effective(auth)
	if err != nil {
		return nil, err
	}
	if m.Flow != in.Flow || review && !m.Review {
		return nil, ErrCaptureConsent
	}
	s.binding, s.review, s.model = b, review, m.CaptureModel
	client := s.client
	if b == nil && client == nil {
		return nil, docextract.ErrModel
	}
	vision := s.model.Vision
	if len(files) > 3 || len(files) > 0 && (!vision || in.ItemID != uuid.Nil) || strings.TrimSpace(in.Name) == "" {
		return nil, docextract.ErrFile
	}
	fields := map[string]string{"name": in.Name, "manufacturer": in.Manufacturer, "modelNumber": in.ModelNumber, "description": in.Description}
	if b != nil {
		for field := range fields {
			if !b.Allows(field) {
				delete(fields, field)
			}
		}
	}
	state, _ := json.Marshal(fields)
	if len(state) > 4096 {
		return nil, ErrDecisionCapacity
	}
	ctx, release, err := s.budget.acquire(auth)
	if err != nil {
		return nil, err
	}
	defer release()
	var photos [][]byte
	if in.ItemID != uuid.Nil {
		photos, err = s.repos.Entities.DecisionPhotos(ctx, auth.GID, in.ItemID, vision)
		if ent.IsNotFound(err) {
			return nil, repo.ErrTagNotFound
		}
		if err != nil {
			return nil, docextract.ErrFile
		}
	}
	for _, file := range files {
		digest := sha256.Sum256(file)
		found, err := s.repos.Receipts.IsReceiptDigest(ctx, auth.GID, hex.EncodeToString(digest[:]))
		if err != nil || found {
			continue
		}
		photo, err := embed.DecisionPhoto(file)
		if err != nil {
			return nil, docextract.ErrFile
		}
		photos = append(photos, photo)
	}
	tags, err := s.repos.Tags.DecisionTags(ctx, auth.GID, 501)
	if err != nil {
		return nil, err
	}
	candidates, err := selectCandidates(tags, in.Selected, review)
	if err != nil {
		return nil, err
	}
	return s.rank(ctx, auth, client, string(state), photos, candidates)
}

func (s *TagSuggestions) rank(ctx context.Context, auth Context, client decisions.Client, state string, photos [][]byte, candidates []candidate) ([]uuid.UUID, error) {
	if len(candidates) == 0 {
		return []uuid.UUID{}, nil
	}
	var batches [][]string
	for i := 0; i < len(candidates); {
		var paths []string
		size := 0
		for i < len(candidates) && len(paths) < 64 {
			path := candidates[i].path
			if size+len(path) > 16<<10 {
				break
			}
			paths = append(paths, path)
			size += len(path)
			i++
		}
		if len(paths) == 0 {
			return nil, ErrDecisionCapacity
		}
		batches = append(batches, paths)
	}
	if s.binding != nil {
		var err error
		client, err = s.binding.Decisions(ctx, len(batches))
		if err != nil {
			return nil, managedError(err)
		}
	} else if err := s.budget.reserve(auth.GID, auth.UID, time.Now(), len(batches)); err != nil {
		return nil, err
	}
	offset := 0
	for _, batch := range batches {
		scores, err := client.Score(ctx, state, batch, photos)
		if err != nil && s.binding != nil && errors.Is(managedError(err), docextract.ErrBusy) {
			return nil, docextract.ErrBusy
		}
		if err != nil || len(scores) != len(batch) {
			return nil, decisions.ErrProvider
		}
		for _, score := range scores {
			candidates[offset].score = score
			offset++
		}
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		if s.review {
			return cmp.Compare(a.score, b.score)
		}
		return cmp.Compare(b.score, a.score)
	})
	ids := []uuid.UUID{}
	for _, c := range candidates {
		if s.review && c.score > 0.30 || !s.review && c.score < 0.7 || len(ids) == 8 {
			break
		}
		ids = append(ids, c.id)
	}
	return ids, nil
}

func managedError(err error) error {
	// Usage records that could not be written stop a request before it is
	// sent, so trying again later is right for them too.
	if errors.Is(err, ai.ErrQuota) || errors.Is(err, ai.ErrCapacity) || errors.Is(err, ai.ErrBudget) || embed.IsRateLimited(err) ||
		errors.Is(err, ai.ErrReservation) || errors.Is(err, ai.ErrAccounting) {
		return docextract.ErrBusy
	}
	return docextract.ErrProvider
}
