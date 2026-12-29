package services

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// TagSuggestions is read-only and shares provider backoff with search and capture.
type TagSuggestions struct {
	repos  *repo.AllRepos
	model  config.CaptureModel
	client decisions.Client
	budget *inferenceBudget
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
	if len(tags) > 500 || len(selected) > 500 {
		return nil, ErrDecisionCapacity
	}
	byID := map[uuid.UUID]repo.TagSummary{}
	for _, t := range tags {
		byID[t.ID] = t
	}
	var out []candidate
	for _, tag := range tags {
		if slices.Contains(selected, tag.ID) {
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
	client := s.client
	if client == nil {
		return nil, capture.ErrModel
	}
	vision := s.model.Vision
	if len(files) > 3 || len(files) > 0 && (!vision || in.ItemID != uuid.Nil) || strings.TrimSpace(in.Name) == "" {
		return nil, capture.ErrFile
	}
	state, _ := json.Marshal(map[string]string{"name": in.Name, "manufacturer": in.Manufacturer, "modelNumber": in.ModelNumber, "description": in.Description})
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
			return nil, capture.ErrFile
		}
	}
	for _, file := range files {
		photo, err := embed.DecisionPhoto(file)
		if err != nil {
			return nil, capture.ErrFile
		}
		photos = append(photos, photo)
	}
	tags, err := s.repos.Tags.DecisionTags(ctx, auth.GID, 501)
	if err != nil {
		return nil, err
	}
	candidates, err := tagCandidates(tags, in.Selected)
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
	if err := s.budget.reserve(auth.GID, auth.UID, time.Now(), len(batches)); err != nil {
		return nil, err
	}
	offset := 0
	for _, batch := range batches {
		scores, err := client.Score(ctx, state, batch, photos)
		if err != nil || len(scores) != len(batch) {
			return nil, decisions.ErrProvider
		}
		for _, score := range scores {
			candidates[offset].score = score
			offset++
		}
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return cmp.Compare(b.score, a.score) })
	ids := []uuid.UUID{}
	for _, c := range candidates {
		if c.score < 0.7 || len(ids) == 8 {
			break
		}
		ids = append(ids, c.id)
	}
	return ids, nil
}
