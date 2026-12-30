package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func startEnrich(t *testing.T, e testEnv, in EnrichBatchCreate) EnrichBatch {
	t.Helper()
	b, err := e.repos.Enrich.CreateBatch(t.Context(), e.group.ID, EnrichInitiator{UserID: e.user.ID, CredentialKind: "session"}, in)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, e.client.EnrichBatch.DeleteOneID(b.ID).Exec(context.Background())) })
	return b
}
func selected(ids ...uuid.UUID) EnrichBatchCreate { return EnrichBatchCreate{ItemIDs: ids} }
func TestCreateBatch_FreezesSelection(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		var ids []uuid.UUID
		for range 5 {
			ids = append(ids, e.item(t, "camera").ID)
		}
		b := startEnrich(t, e, selected(ids...))
		e.item(t, "late")
		require.NoError(t, e.repos.Entities.DeleteByGroup(ctx, e.group.ID, ids[0]))
		got, err := e.repos.Enrich.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.Equal(t, 5, got.Total)
		require.Equal(t, map[string]int{"removed": 1, "queued": 4}, got.Counts)
	})
}
func TestCreateBatch_CollapsesDuplicates(t *testing.T) {
	e := sqliteEnv()
	id := e.item(t, "camera").ID
	in := selected(id, id)
	in.DryRun = true
	in.Profiles = map[string]string{"identify": "test"}
	b := startEnrich(t, e, in)
	require.Equal(t, 1, b.Total)
	require.Equal(t, in.Profiles, b.Profiles)
}
func TestCreateBatch_RejectsForeignItem(t *testing.T) {
	e := sqliteEnv()
	ctx := t.Context()
	before := e.client.EnrichBatch.Query().CountX(ctx)
	_, err := e.repos.Enrich.CreateBatch(ctx, e.group.ID, EnrichInitiator{UserID: e.user.ID}, selected(e.item(t, "camera").ID, uuid.New()))
	require.Error(t, err)
	require.Equal(t, before, e.client.EnrichBatch.Query().CountX(ctx))
}
func TestCreateBatch_SkipsLocations(t *testing.T) {
	e := sqliteEnv()
	id := e.location(t, "attic").ID
	b := startEnrich(t, e, selected(id))
	require.Equal(t, "finished", b.State)
	require.NotNil(t, b.NotifiedAt)
	r, ok, err := e.repos.Enrich.LatestRunForItem(t.Context(), e.group.ID, id)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotEmpty(t, r.SkipReason)
	require.NotEqual(t, "null", string(r.Outcome))
	require.Len(t, r.Stages, 10)
	for _, s := range r.Stages {
		require.Equal(t, "not_applicable", s.State)
	}
}
func TestCreateBatch_SkipsArchivedUnlessExplicit(t *testing.T) {
	e := sqliteEnv()
	id := e.item(t, "old").ID
	require.NoError(t, e.client.Entity.UpdateOneID(id).SetArchived(true).Exec(FixtureCtx(t.Context())))
	in := selected(id)
	require.Equal(t, 1, startEnrich(t, e, in).Counts["done"])
	in.Explicit = true
	require.Equal(t, 1, startEnrich(t, e, in).Counts["queued"])
}
func TestCreateBatch_RejectsOverLimit(t *testing.T) {
	e := sqliteEnv()
	ids := make([]uuid.UUID, EnrichBatchMaxItems+1)
	for i := range ids {
		ids[i] = uuid.New()
	}
	_, err := e.repos.Enrich.CreateBatch(t.Context(), e.group.ID, EnrichInitiator{UserID: e.user.ID}, selected(ids...))
	require.ErrorIs(t, err, ErrEnrichInvalid)
}
