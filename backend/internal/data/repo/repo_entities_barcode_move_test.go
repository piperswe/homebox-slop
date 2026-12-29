package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
)

const (
	barcodeA     = "036000291452"
	barcodeADash = "0360-0029-1452"
	barcodeB     = "012345678905"
)

// inNewGroup returns env with a collection of its own, so a test that acts on
// a whole collection meets only its own items.
func (env testEnv) inNewGroup(t *testing.T) testEnv {
	t.Helper()
	g, err := env.repos.Groups.GroupCreate(context.Background(), t.Name(), uuid.Nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = env.repos.Groups.GroupDelete(context.Background(), g.ID)
	})
	env.group = g
	return env
}

// legacyItem makes an item as it was before items had a barcode of their own:
// the given custom fields, and native as its barcode. It records no history.
func legacyItem(t *testing.T, env testEnv, name, native string, fields ...EntityFieldData) EntityOut {
	t.Helper()
	e := env.item(t, name)
	out, err := env.repos.Entities.UpdateByGroup(WithoutHistory(context.Background()), env.group.ID,
		updateFrom(t, e, func(u *EntityUpdate) {
			u.Fields = fields
			u.ProductBarcode = &native
		}))
	require.NoError(t, err)
	return out
}

// predate makes the collection look like one made before the barcode column.
func predate(t *testing.T, env testEnv) {
	t.Helper()
	require.NoError(t, env.client.Group.UpdateOneID(env.group.ID).ClearLegacyBarcodesMovedAt().Exec(context.Background()))
}

func fieldsNamed(e EntityOut, name string) []EntityFieldData {
	var out []EntityFieldData
	for _, f := range e.Fields {
		if f.Name == name {
			out = append(out, f)
		}
	}
	return out
}

func TestMoveLegacyBarcodes_MovesAValidCode(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		env = env.inNewGroup(t)
		e := legacyItem(t, env, "Kettle", "",
			textField(ProductBarcodeFieldName, barcodeADash),
			textField(ProductBarcodeRawFieldName, "]E0"+barcodeA),
			textField("Colour", "Red"))
		untouched := legacyItem(t, env, "Toaster", "", textField("Colour", "Blue"))
		predate(t, env)

		n, err := env.repos.Entities.MoveLegacyBarcodes(historyActorCtx(env), env.group.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, n)

		got := env.reload(t, e.ID)
		assert.Equal(t, barcodeA, got.ProductBarcode, "the code is stored in its canonical form")
		assert.Empty(t, fieldsNamed(got, ProductBarcodeFieldName))
		assert.Empty(t, fieldsNamed(got, LegacyProductBarcodeFieldName))
		require.Len(t, fieldsNamed(got, ProductBarcodeRawFieldName), 1, "the raw scan is not a barcode field")
		require.Len(t, fieldsNamed(got, "Colour"), 1)

		changes := env.history(t, e.ID)
		require.Len(t, changes, 2)
		set := changeFor(t, changes, HistoryFieldKind, "productBarcode")
		assert.JSONEq(t, `""`, string(set.Old))
		assert.JSONEq(t, `"036000291452"`, string(set.New))
		gone := changeFor(t, changes, HistoryCustomField, ProductBarcodeFieldName)
		assert.JSONEq(t, `{"name":"Product Barcode","type":"text","value":"0360-0029-1452"}`, string(gone.Old))
		assert.JSONEq(t, `null`, string(gone.New))
		for _, c := range changes {
			assert.Equal(t, ActorSystem, c.Actor.Kind, "the move is the system's, whoever was signed in")
			assert.Equal(t, OriginSystem, c.Actor.Origin)
			assert.Equal(t, set.ChangeSet, c.ChangeSet)
		}
		assert.Empty(t, env.history(t, untouched.ID), "an item with nothing to move records nothing")

		// The barcode is found by the lookup the scanner uses.
		found, err := env.repos.Entities.QueryByGroup(context.Background(), env.group.ID,
			EntityQuery{ProductBarcodes: []string{barcodeA}, Page: -1, PageSize: -1})
		require.NoError(t, err)
		require.Len(t, found.Items, 1)
		assert.Equal(t, e.ID, found.Items[0].ID)

		row, err := env.client.Group.Get(context.Background(), env.group.ID)
		require.NoError(t, err)
		assert.NotNil(t, row.LegacyBarcodesMovedAt)
	})
}

func TestMoveLegacyBarcodes_KeepsWhatItCannotMove(t *testing.T) {
	env := sqliteEnv().inNewGroup(t)
	number := EntityFieldData{Name: ProductBarcodeFieldName, Type: string(entityfield.TypeNumber), NumberValue: 42}
	disagree := legacyItem(t, env, "Two codes", "",
		textField(ProductBarcodeFieldName, barcodeA), textField(ProductBarcodeFieldName, barcodeB))
	different := legacyItem(t, env, "Other code", barcodeB, textField(ProductBarcodeFieldName, barcodeA))
	invalid := legacyItem(t, env, "Not a code", "", textField(ProductBarcodeFieldName, "999"))
	empty := legacyItem(t, env, "Empty", "", textField(ProductBarcodeFieldName, ""))
	numeric := legacyItem(t, env, "A number", "", number)
	same := legacyItem(t, env, "Same code", barcodeA, textField(ProductBarcodeFieldName, "0"+barcodeA))
	mixed := legacyItem(t, env, "Mixed", "",
		textField(ProductBarcodeFieldName, barcodeA), textField(ProductBarcodeFieldName, "see box"))
	predate(t, env)

	n, err := env.repos.Entities.MoveLegacyBarcodes(context.Background(), env.group.ID)
	require.NoError(t, err)
	assert.Equal(t, 7, n)

	t.Run("codes that disagree are both kept", func(t *testing.T) {
		got := env.reload(t, disagree.ID)
		assert.Empty(t, got.ProductBarcode)
		kept := fieldsNamed(got, LegacyProductBarcodeFieldName)
		require.Len(t, kept, 2)
		assert.ElementsMatch(t, []string{barcodeA, barcodeB}, []string{kept[0].TextValue, kept[1].TextValue})
		assert.Empty(t, fieldsNamed(got, ProductBarcodeFieldName))
		renames := changesOfKind(env.history(t, disagree.ID), HistoryCustomField)
		require.Len(t, renames, 2)
		assert.Equal(t, LegacyProductBarcodeFieldName, renames[0].Field)
		assert.Contains(t, string(renames[0].Old), `"name":"Product Barcode"`)
		assert.Contains(t, string(renames[0].New), `"name":"Legacy product barcode"`)
	})
	t.Run("a code that differs from the item's is kept beside it", func(t *testing.T) {
		got := env.reload(t, different.ID)
		assert.Equal(t, barcodeB, got.ProductBarcode)
		kept := fieldsNamed(got, LegacyProductBarcodeFieldName)
		require.Len(t, kept, 1)
		assert.Equal(t, barcodeA, kept[0].TextValue)
	})
	t.Run("a value that is not a code is kept", func(t *testing.T) {
		got := env.reload(t, invalid.ID)
		assert.Empty(t, got.ProductBarcode)
		kept := fieldsNamed(got, LegacyProductBarcodeFieldName)
		require.Len(t, kept, 1)
		assert.Equal(t, "999", kept[0].TextValue)
	})
	t.Run("an empty value is kept", func(t *testing.T) {
		got := env.reload(t, empty.ID)
		assert.Empty(t, got.ProductBarcode)
		assert.Len(t, fieldsNamed(got, LegacyProductBarcodeFieldName), 1)
	})
	t.Run("a number keeps its type and value", func(t *testing.T) {
		got := env.reload(t, numeric.ID)
		assert.Empty(t, got.ProductBarcode)
		kept := fieldsNamed(got, LegacyProductBarcodeFieldName)
		require.Len(t, kept, 1)
		assert.Equal(t, string(entityfield.TypeNumber), kept[0].Type)
		assert.Equal(t, 42, kept[0].NumberValue)
	})
	t.Run("a field equal to the item's code is dropped", func(t *testing.T) {
		got := env.reload(t, same.ID)
		assert.Equal(t, barcodeA, got.ProductBarcode)
		assert.Empty(t, fieldsNamed(got, ProductBarcodeFieldName))
		assert.Empty(t, fieldsNamed(got, LegacyProductBarcodeFieldName))
		changes := env.history(t, same.ID)
		require.Len(t, changes, 1, "the barcode did not change, only the field went")
		assert.Equal(t, HistoryCustomField, changes[0].Kind)
	})
	t.Run("a valid code moves and the rest is kept", func(t *testing.T) {
		got := env.reload(t, mixed.ID)
		assert.Equal(t, barcodeA, got.ProductBarcode)
		kept := fieldsNamed(got, LegacyProductBarcodeFieldName)
		require.Len(t, kept, 1)
		assert.Equal(t, "see box", kept[0].TextValue)
	})
}

// The move happens once. Afterwards a field with the old name is an ordinary
// custom field, so a barcode the owner cleared does not come back.
func TestMoveLegacyBarcodes_RunsOncePerCollection(t *testing.T) {
	env := sqliteEnv().inNewGroup(t)
	e := legacyItem(t, env, "Blender", "", textField(ProductBarcodeFieldName, barcodeA))
	predate(t, env)
	ctx := context.Background()

	moved, err := env.repos.Entities.MoveLegacyBarcodesAtStartup(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, moved[env.group.ID])
	require.Equal(t, barcodeA, env.reload(t, e.ID).ProductBarcode)

	// The owner clears the barcode and adds a field with the old name.
	_, err = env.repos.Entities.UpdateByGroup(WithoutHistory(ctx), env.group.ID,
		updateFrom(t, env.reload(t, e.ID), func(u *EntityUpdate) {
			u.ProductBarcode = ptr("")
			u.Fields = []EntityFieldData{textField(ProductBarcodeFieldName, barcodeB)}
		}))
	require.NoError(t, err)
	before := len(env.history(t, e.ID))

	moved, err = env.repos.Entities.MoveLegacyBarcodesAtStartup(ctx)
	require.NoError(t, err)
	assert.NotContains(t, moved, env.group.ID)
	n, err := env.repos.Entities.MoveLegacyBarcodes(ctx, env.group.ID)
	require.NoError(t, err)
	assert.Zero(t, n)

	got := env.reload(t, e.ID)
	assert.Empty(t, got.ProductBarcode)
	kept := fieldsNamed(got, ProductBarcodeFieldName)
	require.Len(t, kept, 1)
	assert.Equal(t, barcodeB, kept[0].TextValue)
	assert.Len(t, env.history(t, e.ID), before)
}

// A collection made after the barcode column never had a legacy field. A
// field of that name in it is the owner's own.
func TestMoveLegacyBarcodes_NewCollectionIsNeverMoved(t *testing.T) {
	env := sqliteEnv().inNewGroup(t)
	e := legacyItem(t, env, "Mixer", "", textField(ProductBarcodeFieldName, barcodeA))

	moved, err := env.repos.Entities.MoveLegacyBarcodesAtStartup(context.Background())
	require.NoError(t, err)
	assert.NotContains(t, moved, env.group.ID)
	got := env.reload(t, e.ID)
	assert.Empty(t, got.ProductBarcode)
	assert.Len(t, fieldsNamed(got, ProductBarcodeFieldName), 1)
	assert.Empty(t, env.history(t, e.ID))
}

// A collection with nothing to move is marked and nothing else changes, so a
// new collection that predates the column can still take a restore.
func TestMoveLegacyBarcodes_NothingToMoveRecordsNothing(t *testing.T) {
	env := sqliteEnv().inNewGroup(t)
	e := legacyItem(t, env, "Whisk", "", textField("Colour", "Steel"))
	predate(t, env)
	n, err := env.repos.Entities.MoveLegacyBarcodes(context.Background(), env.group.ID)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Empty(t, env.history(t, e.ID))
	row, err := env.client.Group.Get(context.Background(), env.group.ID)
	require.NoError(t, err)
	assert.NotNil(t, row.LegacyBarcodesMovedAt)
}
