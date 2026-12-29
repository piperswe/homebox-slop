package repo

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func TestCopyBarcodesFromField(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		env = env.inNewGroup(t)
		copied := legacyItem(t, env, "A", "", textField(historyFieldUPC, " 012345678905 "), textField("Colour", "Red"))
		hasOne := legacyItem(t, env, "B", barcodeA, textField(historyFieldUPC, barcodeB))
		noField := legacyItem(t, env, "C", "")
		invalid := legacyItem(t, env, "D", "", textField(historyFieldUPC, "999"))
		disagree := legacyItem(t, env, "E", "", textField(historyFieldUPC, barcodeA), textField(historyFieldUPC, barcodeB))
		tooLong := legacyItem(t, env, "F", "", textField(historyFieldUPC, "0123456789012345678901234567890123456789012345678901234567890123456789"))

		n, err := env.repos.Entities.CopyBarcodesFromField(historyActorCtx(env), env.group.ID, " "+historyFieldUPC+" ")
		require.NoError(t, err)
		assert.Equal(t, 1, n)

		got := env.reload(t, copied.ID)
		assert.Equal(t, barcodeB, got.ProductBarcode)
		kept := fieldsNamed(got, historyFieldUPC)
		require.Len(t, kept, 1, "the custom field is left in place")
		assert.Equal(t, " 012345678905 ", kept[0].TextValue)
		changes := env.history(t, copied.ID)
		require.Len(t, changes, 1)
		assert.Equal(t, HistoryFieldKind, changes[0].Kind)
		assert.Equal(t, "productBarcode", changes[0].Field)
		assert.JSONEq(t, `"012345678905"`, string(changes[0].New))
		assert.Equal(t, historyTestUser, changes[0].Actor.Label)

		assert.Equal(t, barcodeA, env.reload(t, hasOne.ID).ProductBarcode, "an item that has a barcode keeps it")
		for _, skipped := range []EntityOut{noField, invalid, disagree, tooLong} {
			assert.Empty(t, env.reload(t, skipped.ID).ProductBarcode, skipped.Name)
			assert.Empty(t, env.history(t, skipped.ID), skipped.Name)
		}
		assert.Len(t, fieldsNamed(env.reload(t, invalid.ID), historyFieldUPC), 1)
		assert.Len(t, fieldsNamed(env.reload(t, disagree.ID), historyFieldUPC), 2)

		// Nothing is left to copy.
		n, err = env.repos.Entities.CopyBarcodesFromField(historyActorCtx(env), env.group.ID, historyFieldUPC)
		require.NoError(t, err)
		assert.Zero(t, n)
	})
}

func TestCopyBarcodesFromField_NeedsAFieldName(t *testing.T) {
	env := sqliteEnv()
	_, err := env.repos.Entities.CopyBarcodesFromField(context.Background(), env.group.ID, "  ")
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
}

func TestCopyBarcodesFromField_StaysInItsCollection(t *testing.T) {
	env := sqliteEnv()
	mine := env.inNewGroup(t)
	other := env.inNewGroup(t)
	theirs := legacyItem(t, other, "Theirs", "", textField(historyFieldUPC, barcodeA))
	n, err := mine.repos.Entities.CopyBarcodesFromField(context.Background(), mine.group.ID, historyFieldUPC)
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Empty(t, other.reload(t, theirs.ID).ProductBarcode)
}
