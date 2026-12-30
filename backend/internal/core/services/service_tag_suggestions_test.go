package services

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type fakeDecider struct{ calls, fail int }

func (f *fakeDecider) Score(_ context.Context, _ string, paths []string, _ [][]byte) ([]float64, error) {
	f.calls++
	if f.calls == f.fail {
		return nil, decisions.ErrProvider
	}
	scores := make([]float64, len(paths))
	for i := range scores {
		scores[i] = 0.8
	}
	scores[len(paths)-1] = 0.99
	return scores, nil
}

func TestDecisionBatches(t *testing.T) {
	auth := Context{Context: t.Context(), GID: uuid.New(), UID: uuid.New()}
	for _, n := range []int{64, 65, 500} {
		candidates := make([]candidate, n)
		for i := range candidates {
			candidates[i] = candidate{id: uuid.New(), path: "Tools"}
		}
		first := candidates[63].id
		s := TagSuggestions{budget: newInferenceBudget(60)}
		client := &fakeDecider{}
		ids, err := s.rank(t.Context(), auth, client, "item", nil, candidates)
		require.NoError(t, err)
		require.Len(t, ids, 8)
		require.Equal(t, first, ids[0])
		require.Equal(t, (n+63)/64, client.calls)
		if n == 500 {
			client.calls = 0
			_, err = s.rank(t.Context(), auth, client, "item", nil, candidates)
			require.ErrorIs(t, err, docextract.ErrBusy)
			require.Zero(t, client.calls)
			require.Equal(t, 8, s.budget.requests)
		}
		if n == 65 {
			ids, err = s.rank(t.Context(), auth, &fakeDecider{fail: 2}, "item", nil, candidates)
			require.ErrorIs(t, err, decisions.ErrProvider)
			require.Nil(t, ids)
		}
	}
}

func TestDecisionCapacity(t *testing.T) {
	_, err := tagCandidates(make([]repo.TagSummary, 501), nil)
	require.ErrorIs(t, err, ErrDecisionCapacity)
	auth := Context{Context: t.Context(), GID: uuid.New(), UID: uuid.New()}
	for _, tc := range []struct{ size, calls int }{{16383, 1}, {16384, 2}, {16385, 0}} {
		client := &fakeDecider{}
		svc := TagSuggestions{budget: newInferenceBudget(60)}
		_, err := svc.rank(auth, auth, client, "item", nil, []candidate{{path: strings.Repeat("a", tc.size)}, {path: "b"}})
		if tc.calls == 0 {
			require.ErrorIs(t, err, ErrDecisionCapacity)
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, tc.calls, client.calls)
	}
}

func TestDecisionCandidates(t *testing.T) {
	parent := repo.TagSummary{ID: uuid.New(), Name: "Tools"}
	child := repo.TagSummary{ID: uuid.New(), Name: "Cameras", ParentID: parent.ID}
	out, err := tagCandidates([]repo.TagSummary{parent, child}, []uuid.UUID{parent.ID})
	require.NoError(t, err)
	require.Equal(t, []candidate{{id: child.ID, path: `["Tools","Cameras"]`}}, out)
}

type draftFixture struct {
	withheld bool
	t        *testing.T
	calls    int
}

func (f *draftFixture) Score(_ context.Context, state string, paths []string, photos [][]byte) ([]float64, error) {
	f.calls++
	require.Equal(f.t, []string{`["Photography"]`}, paths)
	require.Contains(f.t, state, "Mirrorless")
	if f.withheld {
		require.Empty(f.t, photos)
		return []float64{.95}, nil
	}
	require.Len(f.t, photos, 1)
	require.True(f.t, bytes.HasPrefix(photos[0], []byte{0xff, 0xd8}))
	return []float64{0.95}, nil
}

func TestDecisionDraftIsolation(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx := t.Context()
	group, err := f.repos.Groups.GroupCreate(ctx, "Studio", uuid.Nil)
	require.NoError(t, err)
	other, err := f.repos.Groups.GroupCreate(ctx, "Other studio", uuid.Nil)
	require.NoError(t, err)
	_, err = f.repos.Tags.Create(ctx, other.ID, repo.TagCreate{Name: "Private"})
	require.NoError(t, err)
	tag, err := f.repos.Tags.Create(ctx, group.ID, repo.TagCreate{Name: "Photography"})
	require.NoError(t, err)
	selected, err := f.repos.Tags.Create(ctx, group.ID, repo.TagCreate{Name: "Selected"})
	require.NoError(t, err)
	auth := Context{Context: ctx, GID: group.ID, UID: uuid.New()}
	client := &draftFixture{t: t}
	svc := f.svc.TagSuggestions
	svc.client = client
	svc.model.Vision = true
	draft := TagDraft{Name: "Mirrorless", Selected: []uuid.UUID{selected.ID}}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 16, 16))))
	files := [][]byte{buf.Bytes()}
	ids, err := svc.Suggest(auth, draft, files)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{tag.ID}, ids)
	_, _, err = f.repos.Receipts.Upload(ctx, group.ID, auth.UID, "receipt.png", buf.Bytes())
	require.NoError(t, err)
	client.withheld = true
	_, err = svc.Suggest(auth, draft, files)
	require.NoError(t, err)
	svc.model.Vision = false
	_, err = svc.Suggest(auth, draft, files)
	require.ErrorIs(t, err, docextract.ErrFile)
	draft.ItemID = uuid.New()
	_, err = svc.Suggest(auth, draft, nil)
	require.ErrorIs(t, err, repo.ErrTagNotFound)
	require.Equal(t, 2, client.calls)
}

type selectedFixture struct{}

func (selectedFixture) Score(context.Context, string, []string, [][]byte) ([]float64, error) {
	return []float64{.3, .1, .1, .31}, nil
}

func TestSelectedTagReview(t *testing.T) {
	auth := Context{Context: t.Context(), GID: uuid.New(), UID: uuid.New()}
	var tags []repo.TagSummary
	var selected []uuid.UUID
	for i := 0; i < 5; i++ {
		id := uuid.New()
		tags = append(tags, repo.TagSummary{ID: id, Name: "Tools"})
		if i < 4 {
			selected = append(selected, id)
		}
	}
	_, err := selectCandidates(tags, []uuid.UUID{uuid.New()}, true)
	require.ErrorIs(t, err, repo.ErrTagNotFound)
	rows, err := selectCandidates(tags, selected, true)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	svc := TagSuggestions{review: true, budget: newInferenceBudget(60)}
	got, err := svc.rank(auth, auth, selectedFixture{}, "item", nil, rows)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{selected[1], selected[2], selected[0]}, got)
}
