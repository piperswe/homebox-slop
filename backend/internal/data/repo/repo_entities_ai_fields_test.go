package repo

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// updateFrom copies every writable field of an item into an update and lets the
// test change it.
func updateFrom(t *testing.T, e EntityOut, change func(*EntityUpdate)) EntityUpdate {
	t.Helper()
	u, err := e.AsUpdate()
	require.NoError(t, err)
	if change != nil {
		change(&u)
	}
	return u
}

func ptr[T any](v T) *T { return &v }

func TestEntity_UpdateKeepsAIDescription(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	require.NoError(t, tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, "AI text"))
	e, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Description = "mine" }))
	require.NoError(t, err)
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, "AI text", got.AIDescription)
	assert.Equal(t, "mine", got.Description)
}

func TestEntity_ClearAIDescription(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	require.NoError(t, tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, "AI text"))
	require.NoError(t, tRepos.Entities.ClearAIDescription(ctx, tGroup.ID, e.ID))
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Empty(t, got.AIDescription)
}

func TestEntity_SetAIDescriptionRejectsOver20000(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	require.NoError(t, tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, strings.Repeat("é", 20000)))
	err := tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, strings.Repeat("é", 20001))
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
}

func TestEntity_SetAIDescriptionRejectsOtherGroup(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	other, err := tRepos.Groups.GroupCreate(ctx, "ai-description-other", tUser.ID)
	require.NoError(t, err)
	require.Error(t, tRepos.Entities.SetAIDescription(ctx, other.ID, e.ID, "leak"))
	require.Error(t, tRepos.Entities.ClearAIDescription(ctx, other.ID, e.ID))
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Empty(t, got.AIDescription)
}

func TestEntity_ProductBarcodeKeepsLeadingZeros(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	const code = "012345678905"
	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, e, func(u *EntityUpdate) { u.ProductBarcode = ptr(code) }))
	require.NoError(t, err)
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.ProductBarcode)

	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ProductBarcode: ptr("")}))
	got, err = tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Empty(t, got.ProductBarcode)

	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ProductBarcode: ptr(code)}))
	got, err = tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.ProductBarcode)
}

func TestEntity_UpdateWithoutBarcodeKeepsIt(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	const code = "036000291452"
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ProductBarcode: ptr(code)}))
	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, e, func(u *EntityUpdate) {
		u.ProductBarcode = nil
		u.Notes = "a client that does not know the field"
	}))
	require.NoError(t, err)
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.ProductBarcode)

	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, Quantity: ptr(3.0)}))
	got, err = tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.ProductBarcode)
}

func TestEntity_ProductBarcodeIsValidatedAndCanonical(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]

	_, err := tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, e, func(u *EntityUpdate) { u.ProductBarcode = ptr("999") }))
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
	err = tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ProductBarcode: ptr("999")})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
	_, err = tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{Name: "bad barcode", ProductBarcode: "999", ParentID: e.Parent.ID})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))

	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, e, func(u *EntityUpdate) { u.ProductBarcode = ptr("0360-0029-1452") }))
	require.NoError(t, err)
	got, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, "036000291452", got.ProductBarcode)

	// The leading-zero EAN-13 spelling is the same code.
	created, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{Name: "ean spelling", ProductBarcode: " 0036000291452 ", ParentID: e.Parent.ID})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), created.ID) })
	assert.Equal(t, "036000291452", created.ProductBarcode)

	found, err := tRepos.Entities.QueryByGroup(ctx, tGroup.ID, EntityQuery{Page: 1, PageSize: 50, ProductBarcodes: []string{"0036000291452", "036000291452"}})
	require.NoError(t, err)
	ids := make([]string, 0, len(found.Items))
	for _, item := range found.Items {
		ids = append(ids, item.ID.String())
	}
	assert.ElementsMatch(t, []string{e.ID.String(), created.ID.String()}, ids)

	// Clearing or replacing leaves nothing behind for the old code to match.
	_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, updateFrom(t, got, func(u *EntityUpdate) { u.ProductBarcode = ptr("4006381333931") }))
	require.NoError(t, err)
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, created.ID, EntityPatch{ID: created.ID, ProductBarcode: ptr("")}))
	found, err = tRepos.Entities.QueryByGroup(ctx, tGroup.ID, EntityQuery{Page: 1, PageSize: 50, ProductBarcodes: []string{"0036000291452", "036000291452"}})
	require.NoError(t, err)
	assert.Empty(t, found.Items)
	reloaded, err := tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, created.ID)
	require.NoError(t, err)
	assert.Empty(t, reloaded.ProductBarcode)
}

func TestEntity_DuplicateCopiesBarcodeWithCustomFields(t *testing.T) {
	ctx := context.Background()
	e := useEntities(t, 1)[0]
	const code = "036000291452"
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ProductBarcode: ptr(code)}))
	require.NoError(t, tRepos.Entities.SetAIDescription(ctx, tGroup.ID, e.ID, "AI text"))

	with, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, e.ID, DuplicateOptions{CopyCustomFields: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), with.ID) })
	assert.Equal(t, code, with.ProductBarcode)
	assert.Equal(t, "AI text", with.AIDescription)

	without, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, e.ID, DuplicateOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), without.ID) })
	assert.Empty(t, without.ProductBarcode)
	assert.Equal(t, "AI text", without.AIDescription)
}

func TestGroup_NewCollectionsAreNeverMovedForLegacyBarcodes(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "legacy-marker", tUser.ID)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = tRepos.Groups.GroupDelete(context.Background(), g.ID) })
	row, err := tClient.Group.Get(ctx, g.ID)
	require.NoError(t, err)
	require.NotNil(t, row.LegacyBarcodesMovedAt, "a new collection starts with the one-time move marked done")
}
