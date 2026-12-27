package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureImportRefsReservesExistingReferences(t *testing.T) {
	ctx := context.Background()
	collection, err := tRepos.Groups.GroupCreate(ctx, "csv-ref-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	kind, err := tRepos.EntityTypes.GetDefault(ctx, collection.ID, false)
	require.NoError(t, err)
	first, err := tRepos.Entities.Create(ctx, collection.ID, EntityCreate{Name: "No reference", EntityTypeID: kind.ID})
	require.NoError(t, err)
	second, err := tRepos.Entities.Create(ctx, collection.ID, EntityCreate{Name: "Existing reference", EntityTypeID: kind.ID})
	require.NoError(t, err)
	ref := first.ID.String()
	require.NoError(t, tRepos.Entities.Patch(ctx, collection.ID, second.ID, EntityPatch{ImportRef: &ref}))
	_, err = tRepos.Entities.EnsureImportRefs(ctx, collection.ID)
	require.NoError(t, err)

	assigned, err := tClient.Entity.Get(ctx, first.ID)
	require.NoError(t, err)
	assert.NotEmpty(t, assigned.ImportRef)
	assert.NotEqual(t, ref, assigned.ImportRef)
	unchanged, err := tClient.Entity.Get(ctx, second.ID)
	require.NoError(t, err)
	assert.Equal(t, ref, unchanged.ImportRef)
	got, err := tRepos.Entities.GetByRef(ctx, collection.ID, assigned.ImportRef)
	require.NoError(t, err)
	assert.Equal(t, first.ID, got.ID)
	count, err := tRepos.Entities.EnsureImportRefs(ctx, collection.ID)
	require.NoError(t, err)
	assert.Zero(t, count)
}
