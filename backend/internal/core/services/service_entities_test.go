package services

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestEntityService_CsvImport_AssetIDIdempotent verifies that re-importing the
// same CSV file (rows matched by their existing import ref) does not consume a
// new auto-incremented asset ID on every run.
//
// Regression test for https://github.com/sysadminsmedia/homebox/issues/1100
// ("Importing a File with import_ref increments asset-id"): the first import
// assigns an asset ID, and subsequent imports of the unchanged file must leave
// that asset ID untouched.
func TestEntityService_CsvImport_AssetIDIdempotent(t *testing.T) {
	ctx := context.Background()

	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-assetid-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	csv := "HB.import_ref,HB.location,HB.name,HB.quantity\n" +
		"ref-1,Loc A,Widget,1\n"

	// First import: creates the item and assigns an auto-incremented asset ID.
	n, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(csv))
	require.NoError(t, err)
	require.Equal(t, 1, n)

	first, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)
	require.False(t, first.AssetID.Nil(), "first import should assign an asset ID")

	// Re-import the exact same file. The row is matched by its import ref and
	// updated in place, so the asset ID must remain stable.
	n, err = tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(csv))
	require.NoError(t, err)
	require.Equal(t, 1, n)

	second, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-1")
	require.NoError(t, err)

	require.Equal(t, second.ID, first.ID, "re-import must update the same entity")
	require.Equal(t, first.AssetID, second.AssetID, "re-import must not change the asset ID")
}

// TestEntityService_CsvImport_AssetIDAutoIncrement guards the auto-increment
// path that issue #1100's fix must preserve: genuinely new items imported in a
// single file still receive distinct, sequential asset IDs.
func TestEntityService_CsvImport_AssetIDAutoIncrement(t *testing.T) {
	ctx := context.Background()

	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-assetid-inc-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	csv := "HB.import_ref,HB.location,HB.name,HB.quantity\n" +
		"ref-a,Loc A,Widget A,1\n" +
		"ref-b,Loc A,Widget B,1\n"

	n, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(csv))
	require.NoError(t, err)
	require.Equal(t, 2, n)

	a, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-a")
	require.NoError(t, err)
	b, err := tRepos.Entities.GetByRef(ctx, grp.ID, "ref-b")
	require.NoError(t, err)

	require.False(t, a.AssetID.Nil())
	require.False(t, b.AssetID.Nil())
	require.NotEqual(t, a.AssetID, b.AssetID, "distinct new items must get distinct asset IDs")
}

// A rejection after provisional rows and relationships have been written must
// still leave the collection unchanged on retry.
func TestCSVImportAtomicRollback(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "csv-atomic-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	for _, input := range []string{
		"HB.name,HB.location,HB.tags,HB.quantity\nDrill,Workshop,Tools,-1\n",
		"HB.import_ref,HB.parent_import_ref,HB.name,HB.location,HB.tags\nbox,,Box,Workshop,Tools\nchild,missing,Child,Workshop,Tools\n",
	} {
		for range 2 {
			n, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(input))
			require.Error(t, err)
			require.Zero(t, n)
			items, err := tRepos.Entities.GetAll(ctx, grp.ID)
			require.NoError(t, err)
			require.Empty(t, items)
			tags, err := tRepos.Tags.GetAll(ctx, grp.ID)
			require.NoError(t, err)
			require.Empty(t, tags)
		}
	}
}

func TestCSVImportReservesExplicitIDs(t *testing.T) {
	ctx := context.Background()
	for _, rows := range []string{"explicit,001-501,Widget\nauto,,Other", "auto,,Other\nexplicit,001-501,Widget"} {
		grp, err := tRepos.Groups.GroupCreate(ctx, "csv-reserved-"+fk.Str(4), uuid.Nil)
		require.NoError(t, err)
		input := "HB.import_ref,HB.asset_id,HB.name,HB.location\n" + strings.ReplaceAll(rows, "\n", ",Office\n") + ",Office\n"
		n, err := tSvc.Entities.CsvImport(ctx, grp.ID, strings.NewReader(input))
		require.NoError(t, err)
		require.Equal(t, 2, n)
		explicit, err := tRepos.Entities.GetByRef(ctx, grp.ID, "explicit")
		require.NoError(t, err)
		auto, err := tRepos.Entities.GetByRef(ctx, grp.ID, "auto")
		require.NoError(t, err)
		require.Equal(t, "001-501", explicit.AssetID.String())
		require.Equal(t, "001-502", auto.AssetID.String())
	}
}
