package repo

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const (
	historyTestUser   = "Ada"
	historyTestMaker  = "Northwind"
	fieldManufacturer = "manufacturer"
)

func historyActorCtx(env testEnv) context.Context {
	return WithActor(context.Background(), Actor{Kind: ActorUser, UserID: env.user.ID, Label: historyTestUser})
}

// changesOfKind filters a page by kind.
func changesOfKind(changes []ItemChange, kind string) []ItemChange {
	var out []ItemChange
	for _, c := range changes {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

// changeFor returns the one change to a field, and fails when there is not
// exactly one.
func changeFor(t *testing.T, changes []ItemChange, kind, field string) ItemChange {
	t.Helper()
	var found []ItemChange
	for _, c := range changes {
		if c.Kind == kind && c.Field == field {
			found = append(found, c)
		}
	}
	require.Len(t, found, 1, "changes of %s %q in %v", kind, field, changes)
	return found[0]
}

func TestHistoryFields_EveryColumnIsClassified(t *testing.T) {
	for _, column := range entity.Columns {
		if strings.HasPrefix(column, "search_fold_") || historyUntracked[column] {
			continue
		}
		assert.True(t, historyColumnTracked(column), "entity column %q is neither recorded in history nor listed as untracked", column)
	}
	// Every recorded column is a real column, and every recorded field has a
	// value in the snapshot that the hook compares.
	valid := map[string]bool{}
	for _, column := range entity.Columns {
		valid[column] = true
	}
	values := (&entitySnapshot{row: &ent.Entity{}}).values()
	for column, field := range historyColumns {
		assert.True(t, valid[column], "historyColumns names %q, which is not an entity column", column)
		assert.Contains(t, values, field, "no snapshot value for history field %q", field)
	}
	for _, field := range historySoldPriceFields {
		assert.Contains(t, values, field)
	}
}

func TestHistoryFields_ChangeKeysRoundTrip(t *testing.T) {
	for _, key := range []string{
		"name", "aiDescription", fieldManufacturer, "modelNumber", "serialNumber", "productBarcode", "custom:Voltage",
		"purchaseFrom", "purchaseDate", "purchasePrice", "warrantyExpires", "warrantyDetails", "lifetimeWarranty",
		"marketValue", "attachment:manual", "link:support", "manifest:drivers", "cable:jacket", "vehicle:trim", "tags",
	} {
		kind, field := HistoryField(key)
		assert.Equal(t, key, ChangeField(kind, field), "change key %q through kind %q field %q", key, kind, field)
	}
	kind, field := HistoryField("custom:Voltage")
	assert.Equal(t, HistoryCustomField, kind)
	assert.Equal(t, "Voltage", field)
	assert.Equal(t, "tags", ChangeField(HistoryTagRemoved, ""))
	assert.Empty(t, ChangeField(HistoryCreated, ""))
	assert.Empty(t, ChangeField(HistoryMoved, HistoryFieldParent))
}

func TestHistoryValue(t *testing.T) {
	day := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	amount := 12.5
	// Added at run time: as constants, 0.1 + 0.2 is exactly 0.3.
	tenth, fifth := 0.1, 0.2
	for _, tc := range []struct {
		in   any
		want string
	}{
		{"text", "text"}, {"", ""}, {nil, ""}, {true, "true"}, {false, "false"},
		{12.50, "12.5"}, {float64(1200), "1200"}, {tenth + fifth, "0.30000000000000004"}, {int64(42), "42"},
		{day, "2026-03-09"}, {time.Time{}, ""}, {&day, "2026-03-09"}, {(*time.Time)(nil), ""},
		{types.DateFromTime(day), "2026-03-09"}, {types.Date{}, ""},
		{&amount, "12.5"}, {(*float64)(nil), ""},
	} {
		assert.Equal(t, tc.want, HistoryValue(tc.in), "%#v", tc.in)
	}
	assert.JSONEq(t, `{"amount":"0","known":false}`, historyPrice(0, false))
	assert.JSONEq(t, `{"amount":"0","known":true}`, historyPrice(0, true))
	assert.JSONEq(t, `{"amount":"12.5","known":true}`, historyPrice(12.5, false))
}

func TestHistory_UpdateRecordsChangedFieldsOnly(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Bench supply")
	ctx := historyActorCtx(env)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
	require.NoError(t, err)

	changes := env.history(t, e.ID)
	fields := changesOfKind(changes, HistoryFieldKind)
	require.Len(t, fields, 1)
	assert.Equal(t, fieldManufacturer, fields[0].Field)
	assert.JSONEq(t, `""`, string(fields[0].Old))
	assert.JSONEq(t, `"Northwind"`, string(fields[0].New))
	assert.Equal(t, Actor{Kind: ActorUser, Origin: OriginWeb, UserID: env.user.ID, Label: historyTestUser}, fields[0].Actor)
	assert.Len(t, changes, 1, "nothing but the changed field is recorded")
}

// An item with dates, a price with cents and a market value is saved back
// unchanged, twice, and nothing is recorded. Dates and floats are where a
// database round trip could look like a change.
func TestHistory_UnchangedSaveWritesNothing(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Label printer")
		ctx := historyActorCtx(env)
		// Added at run time, so the value is the float that does not print as 0.3.
		tenth, fifth := 0.1, 0.2
		value := tenth + fifth
		_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) {
			u.PurchaseDate = types.DateFromString("2025-11-30")
			u.PurchasePrice = 12.50
			u.WarrantyExpires = types.DateFromString("2027-11-30")
			u.EstimatedMarketValue = &value
			u.EstimatedMarketValueDate = types.DateFromString("2026-01-02")
			u.EstimatedMarketValueJustification = "Two sold listings"
			u.Quantity = 2.5
			u.Notes = "Kept in the hall cupboard"
		}))
		require.NoError(t, err)
		first := env.history(t, e.ID)
		require.NotEmpty(t, first)
		market := changeFor(t, first, HistoryFieldKind, HistoryFieldMarketValue)
		assert.JSONEq(t, `null`, string(market.Old))
		assert.JSONEq(t, `{"value":"0.30000000000000004","date":"2026-01-02","justification":"Two sold listings"}`, string(market.New))
		assert.JSONEq(t, `"2025-11-30"`, string(changeFor(t, first, HistoryFieldKind, "purchaseDate").New))
		assert.JSONEq(t, `{"amount":"12.5","known":true}`, string(changeFor(t, first, HistoryFieldKind, HistoryFieldPurchasePrice).New))

		for range 2 {
			_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, e.ID), nil))
			require.NoError(t, err)
		}
		assert.Len(t, env.history(t, e.ID), len(first), "saving an item back unchanged records nothing")
	})
}

func TestHistory_CreateWritesOneCreatedRow(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	itemType := useItemEntityType(t)
	tags := useTags(t, 2)
	created, err := env.repos.Entities.Create(ctx, env.group.ID, EntityCreate{
		Name: "Soldering station", Description: "70 W", EntityTypeID: itemType.ID, Quantity: 3,
		TagIDs: []uuid.UUID{tags[0].ID, tags[1].ID},
	})
	require.NoError(t, err)
	changes := env.history(t, created.ID)
	require.Len(t, changes, 1, "a create is one row, whatever it sets")
	assert.Equal(t, HistoryCreated, changes[0].Kind)
	assert.JSONEq(t, `"Soldering station"`, string(changes[0].New))
	assert.Equal(t, historyTestUser, changes[0].Actor.Label)
}

func TestHistory_MoveRecordsParents(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Torque wrench")
	shed := env.location(t, "Shed")
	ctx := historyActorCtx(env)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.ParentID = shed.ID }))
	require.NoError(t, err)

	moved := changeFor(t, env.history(t, e.ID), HistoryMoved, HistoryFieldParent)
	require.NotNil(t, moved.RefID)
	assert.Equal(t, shed.ID, *moved.RefID)
	assert.Equal(t, "Shed", moved.RefLabel)
	assert.JSONEq(t, `"Torque wrench shelf"`, string(moved.Old), "values hold names, never row IDs")
	assert.JSONEq(t, `"Shed"`, string(moved.New))
}

// The location override is recorded on its own: set, changed and cleared, and
// cleared for every child when the parent stops being an item.
func TestHistory_LocationOverride(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	box := env.item(t, "Parts box")
	attic, cellar := env.location(t, "Attic"), env.location(t, "Cellar")
	itemType := useItemEntityType(t)
	part, err := env.repos.Entities.Create(WithoutHistory(ctx), env.group.ID, EntityCreate{Name: "Spare belt", EntityTypeID: itemType.ID, ParentID: box.ID})
	require.NoError(t, err)

	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, part.ID), func(u *EntityUpdate) { u.LocationID = attic.ID }))
	require.NoError(t, err)
	set := changeFor(t, env.history(t, part.ID), HistoryMoved, HistoryFieldLocation)
	assert.JSONEq(t, `null`, string(set.Old))
	assert.JSONEq(t, `"Attic"`, string(set.New))
	require.NotNil(t, set.RefID)
	assert.Equal(t, attic.ID, *set.RefID)

	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, part.ID), func(u *EntityUpdate) { u.LocationID = cellar.ID }))
	require.NoError(t, err)
	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, part.ID), func(u *EntityUpdate) { u.LocationID = uuid.Nil }))
	require.NoError(t, err)
	moves := changesOfKind(env.history(t, part.ID), HistoryMoved)
	require.Len(t, moves, 3)
	assert.JSONEq(t, `"Attic"`, string(moves[1].Old))
	assert.JSONEq(t, `"Cellar"`, string(moves[1].New))
	assert.JSONEq(t, `"Cellar"`, string(moves[2].Old))
	assert.JSONEq(t, `null`, string(moves[2].New))
	assert.Nil(t, moves[2].RefID)

	// Bulk removal: two children with overrides lose them in one statement,
	// and each gets its own row with its own old value.
	second, err := env.repos.Entities.Create(WithoutHistory(ctx), env.group.ID, EntityCreate{Name: "Spare fuse", EntityTypeID: itemType.ID, ParentID: box.ID, LocationID: cellar.ID})
	require.NoError(t, err)
	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, part.ID), func(u *EntityUpdate) { u.LocationID = attic.ID }))
	require.NoError(t, err)
	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		n, err := clearChildLocationOverrides(ctx, tx.Entity, env.group.ID, box.ID)
		assert.Equal(t, 2, n)
		return err
	}))
	cleared := changesOfKind(env.history(t, part.ID), HistoryMoved)
	assert.JSONEq(t, `"Attic"`, string(cleared[len(cleared)-1].Old))
	assert.JSONEq(t, `null`, string(cleared[len(cleared)-1].New))
	other := changeFor(t, env.history(t, second.ID), HistoryMoved, HistoryFieldLocation)
	assert.JSONEq(t, `"Cellar"`, string(other.Old))
	assert.Equal(t, cleared[len(cleared)-1].ChangeSet, other.ChangeSet)
}

func TestHistory_TagsAddedAndRemoved(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Camping stove")
	tags := useTags(t, 2)
	ctx := historyActorCtx(env)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.TagIDs = []uuid.UUID{tags[0].ID, tags[1].ID} }))
	require.NoError(t, err)
	added := changesOfKind(env.history(t, e.ID), HistoryTagAdded)
	require.Len(t, added, 2)
	labels := []string{added[0].RefLabel, added[1].RefLabel}
	assert.ElementsMatch(t, []string{tags[0].Name, tags[1].Name}, labels)
	require.NotNil(t, added[0].RefID)

	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, e.ID), func(u *EntityUpdate) { u.TagIDs = []uuid.UUID{tags[1].ID} }))
	require.NoError(t, err)
	removed := changesOfKind(env.history(t, e.ID), HistoryTagRemoved)
	require.Len(t, removed, 1)
	assert.Equal(t, tags[0].Name, removed[0].RefLabel)
	require.NotNil(t, removed[0].RefID)
	assert.Equal(t, tags[0].ID, *removed[0].RefID)
	assert.Len(t, changesOfKind(env.history(t, e.ID), HistoryTagAdded), 2, "a tag that stays is not recorded again")
}

func TestHistory_TagDeleteRecordsRemoval(t *testing.T) {
	env := sqliteEnv()
	first, second := env.item(t, "Tent"), env.item(t, "Sleeping bag")
	untouched := env.item(t, "Lantern")
	tg, err := env.repos.Tags.Create(context.Background(), env.group.ID, TagCreate{Name: "Camping gear"})
	require.NoError(t, err)
	quiet := WithoutHistory(context.Background())
	for _, e := range []EntityOut{first, second} {
		_, err := env.repos.Entities.UpdateByGroup(quiet, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.TagIDs = []uuid.UUID{tg.ID} }))
		require.NoError(t, err)
	}
	require.NoError(t, env.repos.Tags.DeleteByGroup(historyActorCtx(env), env.group.ID, tg.ID))

	for _, e := range []EntityOut{first, second} {
		changes := env.history(t, e.ID)
		require.Len(t, changes, 1)
		assert.Equal(t, HistoryTagRemoved, changes[0].Kind)
		assert.Equal(t, "Camping gear", changes[0].RefLabel)
		assert.JSONEq(t, `"Camping gear"`, string(changes[0].Old))
		assert.Equal(t, historyTestUser, changes[0].Actor.Label)
	}
	assert.Empty(t, env.history(t, untouched.ID))
}

func TestHistory_BulkUpdateRecordsEachItem(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	itemType := useItemEntityType(t)
	const count = 200
	ids := make([]uuid.UUID, count)
	for i := range ids {
		e, err := env.repos.Entities.Create(WithoutHistory(ctx), env.group.ID, EntityCreate{Name: "Bulk " + fk.Str(6), EntityTypeID: itemType.ID})
		require.NoError(t, err)
		ids[i] = e.ID
	}
	// One of them already has the value, so it is not a change.
	_, err := env.repos.Entities.UpdateByGroup(WithoutHistory(ctx), env.group.ID, updateFrom(t, env.reload(t, ids[0]), func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
	require.NoError(t, err)

	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		n, err := tx.Entity.Update().Where(entity.IDIn(ids...)).SetManufacturer(historyTestMaker).Save(ctx)
		assert.Equal(t, count, n)
		return err
	}))
	rows, err := env.client.ItemHistory.Query().Where(itemhistory.EntityIDIn(ids...)).All(ctx)
	require.NoError(t, err)
	require.Len(t, rows, count-1)
	seen, sets := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, row := range rows {
		seen[row.EntityID], sets[row.ChangeSet] = true, true
		assert.Equal(t, fieldManufacturer, row.Field)
	}
	assert.Len(t, seen, count-1, "one row per changed item")
	assert.False(t, seen[ids[0]])
	assert.Len(t, sets, 1, "one statement is one change set")
}

func TestHistory_DeletedWithItem(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Old router")
	ctx := historyActorCtx(env)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Notes = "To recycle" }))
	require.NoError(t, err)
	require.NotEmpty(t, env.history(t, e.ID))
	require.NoError(t, env.repos.Entities.DeleteByGroup(ctx, env.group.ID, e.ID))
	assert.Empty(t, env.history(t, e.ID))
}

func TestHistory_KeptWhenArchived(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Film camera")
	ctx := historyActorCtx(env)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Notes = "Shutter sticks" }))
	require.NoError(t, err)
	_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, e.ID), func(u *EntityUpdate) { u.Archived = true }))
	require.NoError(t, err)
	changes := env.history(t, e.ID)
	require.Len(t, changes, 2)
	archived := changeFor(t, changes, HistoryFieldKind, "archived")
	assert.JSONEq(t, `"false"`, string(archived.Old))
	assert.JSONEq(t, `"true"`, string(archived.New))
}

func TestHistory_WithoutHistorySkips(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Demo kettle")
	_, err := env.repos.Entities.UpdateByGroup(WithoutHistory(historyActorCtx(env)), env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
	require.NoError(t, err)
	assert.Empty(t, env.history(t, e.ID))
	assert.Equal(t, historyTestMaker, env.reload(t, e.ID).Manufacturer)
}

// Production code cannot change a recorded field outside a transaction, and a
// change to an unrecorded column alone still can.
func TestHistory_RecordedChangeNeedsTransaction(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Desk lamp")
	ctx := context.Background()
	err := env.client.Entity.UpdateOneID(e.ID).SetManufacturer(historyTestMaker).Exec(ctx)
	require.ErrorIs(t, err, ErrHistoryNoTx)
	assert.Empty(t, env.reload(t, e.ID).Manufacturer)
	_, err = env.client.Entity.Create().SetName("No transaction").SetGroupID(env.group.ID).SetEntityTypeID(useItemEntityType(t).ID).Save(ctx)
	require.ErrorIs(t, err, ErrHistoryNoTx)

	require.NoError(t, env.client.Entity.UpdateOneID(e.ID).SetUpdatedAt(time.Now()).Exec(ctx))
	require.NoError(t, env.client.Entity.UpdateOneID(e.ID).SetManufacturer(historyTestMaker).Exec(FixtureCtx(ctx)))
	assert.Empty(t, env.history(t, e.ID))
}

// A history row and its change commit or fail together.
func TestHistory_AtomicWithTheChange(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Bike pump")
		ctx := historyActorCtx(env)

		// A save that fails after changing the row leaves no history.
		failing := errors.New("later step failed")
		err := env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			if err := tx.Entity.UpdateOneID(e.ID).SetManufacturer(historyTestMaker).Exec(ctx); err != nil {
				return err
			}
			return failing
		})
		require.ErrorIs(t, err, failing)
		assert.Empty(t, env.history(t, e.ID))
		assert.Empty(t, env.reload(t, e.ID).Manufacturer)

		// A history insert that fails takes the change down with it.
		broken := errors.New("history insert failed")
		historyWriteFault = func() error { return broken }
		t.Cleanup(func() { historyWriteFault = nil })
		_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
		historyWriteFault = nil
		require.ErrorIs(t, err, broken)
		assert.Empty(t, env.reload(t, e.ID).Manufacturer)
		assert.Empty(t, env.history(t, e.ID))

		_, err = env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
		require.NoError(t, err)
		assert.Len(t, env.history(t, e.ID), 1)
	})
}

// Deleting a location clears the reference of everything directly in it. Each
// of those items records that, in the transaction that deletes the location.
func TestHistory_DeleteRecordsSurvivingChildren(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		ctx := historyActorCtx(env)
		quiet := WithoutHistory(ctx)
		itemType, err := env.repos.EntityTypes.GetDefault(ctx, env.group.ID, false)
		require.NoError(t, err)
		loft := env.location(t, "Loft")
		var children []uuid.UUID
		for _, name := range []string{"Suitcase", "Ski boots", "Fan heater"} {
			child, err := env.repos.Entities.Create(quiet, env.group.ID, EntityCreate{Name: name, EntityTypeID: itemType.ID, ParentID: loft.ID})
			require.NoError(t, err)
			children = append(children, child.ID)
		}
		elsewhere := env.item(t, "Unrelated")

		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return tx.Entity.DeleteOneID(loft.ID).Exec(ctx)
		}))
		sets := map[uuid.UUID]bool{}
		for _, id := range children {
			require.Nil(t, env.reload(t, id).Parent, "the database cleared the reference")
			changes := env.history(t, id)
			require.Len(t, changes, 1)
			assert.Equal(t, HistoryMoved, changes[0].Kind)
			assert.Equal(t, HistoryFieldParent, changes[0].Field)
			assert.JSONEq(t, `"Loft"`, string(changes[0].Old))
			assert.JSONEq(t, `null`, string(changes[0].New))
			assert.Nil(t, changes[0].RefID)
			sets[changes[0].ChangeSet] = true
		}
		assert.Len(t, sets, 1)
		assert.Empty(t, env.history(t, elsewhere.ID))
	})
}

func TestHistory_RegisteringTwiceRecordsOnce(t *testing.T) {
	env := sqliteEnv()
	RegisterHistory(env.client)
	RegisterHistory(env.client)
	e := env.item(t, "Stapler")
	_, err := env.repos.Entities.UpdateByGroup(historyActorCtx(env), env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
	require.NoError(t, err)
	assert.Len(t, env.history(t, e.ID), 1)
}

// A price is recorded with whether it is known: a non-zero price is, and a
// zero only once it has been confirmed.
func TestHistory_PriceKnown(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	e := env.item(t, "Gifted radio")
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.PurchasePrice = 40 }))
	require.NoError(t, err)
	priced := changeFor(t, env.history(t, e.ID), HistoryFieldKind, HistoryFieldPurchasePrice)
	assert.JSONEq(t, `{"amount":"0","known":false}`, string(priced.Old), "an unconfirmed zero is not a known price")
	assert.JSONEq(t, `{"amount":"40","known":true}`, string(priced.New))

	// Confirming a zero changes no amount and is still one row.
	free := env.item(t, "Free sample")
	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		return tx.Entity.UpdateOneID(free.ID).SetGaragePurchasePriceKnown(true).Exec(ctx)
	}))
	changes := env.history(t, free.ID)
	require.Len(t, changes, 1)
	assert.Equal(t, HistoryFieldPurchasePrice, changes[0].Field)
	assert.JSONEq(t, `{"amount":"0","known":false}`, string(changes[0].Old))
	assert.JSONEq(t, `{"amount":"0","known":true}`, string(changes[0].New))
}

// The child-sync switch and the disposition are recorded, each as one value.
func TestHistory_SyncSwitchAndDisposition(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	e := env.item(t, "Tool chest")
	for i, on := range []bool{true, false} {
		_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, env.reload(t, e.ID), func(u *EntityUpdate) { u.SyncChildEntityLocations = on }))
		require.NoError(t, err)
		changes := env.history(t, e.ID)
		require.Len(t, changes, i+1, "changing only the switch is one row")
		assert.Equal(t, "syncChildEntityLocations", changes[i].Field)
	}

	gift := env.item(t, "Given-away bike")
	setDisposition := func(kind, date, note string) {
		t.Helper()
		precision := ""
		if kind != "" {
			precision = "day"
		}
		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return tx.Entity.UpdateOneID(gift.ID).SetGarageDispositionKind(kind).SetGarageDispositionPrecision(precision).
				SetGarageDispositionDate(date).SetGarageDispositionNotes(note).Exec(ctx)
		}))
	}
	setDisposition("gift", "2026-05-01", "To a neighbour")
	changes := env.history(t, gift.ID)
	require.Len(t, changes, 1)
	assert.Equal(t, HistoryFieldDisposition, changes[0].Field)
	assert.JSONEq(t, `null`, string(changes[0].Old))
	assert.JSONEq(t, `{"kind":"gift","date":"2026-05-01","note":"To a neighbour","price":"0","priceKnown":false}`, string(changes[0].New))

	setDisposition("gift", "2026-05-01", "To the neighbour at number 4")
	changes = env.history(t, gift.ID)
	require.Len(t, changes, 2, "editing only the note of an unpriced gift is one row")
	assert.Equal(t, HistoryFieldDisposition, changes[1].Field)

	setDisposition("", "", "")
	changes = env.history(t, gift.ID)
	require.Len(t, changes, 3, "clearing is one row")
	assert.JSONEq(t, `null`, string(changes[2].New))
}

// One operation is one change set: a patch that changes a column and a tag.
func TestHistory_PatchSharesOneChangeSet(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	e := env.item(t, "Extension lead")
	tags := useTags(t, 1)
	require.NoError(t, env.repos.Entities.Patch(ctx, env.group.ID, e.ID, EntityPatch{ID: e.ID, Quantity: ptr(4.0), TagIDs: []uuid.UUID{tags[0].ID}}))
	changes := env.history(t, e.ID)
	require.Len(t, changes, 2)
	assert.Equal(t, changes[0].ChangeSet, changes[1].ChangeSet)
	quantity := changeFor(t, changes, HistoryFieldKind, "quantity")
	assert.JSONEq(t, `"4"`, string(quantity.New))
	assert.Len(t, changesOfKind(changes, HistoryTagAdded), 1)

	// A later operation is a different change set.
	require.NoError(t, env.repos.Entities.Patch(ctx, env.group.ID, e.ID, EntityPatch{ID: e.ID, Quantity: ptr(5.0)}))
	changes = env.history(t, e.ID)
	require.Len(t, changes, 3)
	assert.NotEqual(t, changes[0].ChangeSet, changes[2].ChangeSet)
	assert.True(t, changes[2].At.After(changes[0].At))
}

// The basis and evidence for a change travel with the context.
func TestHistory_BasisAndSource(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Scanner")
	run, attempt := uuid.New(), uuid.New()
	ctx := WithActor(context.Background(), Actor{Kind: ActorEnrichment, Label: "Enrichment", RunID: run, AttemptID: attempt})
	ctx = WithHistoryBasis(ctx, "fill_empty", `{"kind":"photo"}`)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.ModelNumber = "SC-200" }))
	require.NoError(t, err)
	byRun, err := env.repos.ItemHistory.ByRun(ctx, env.group.ID, run)
	require.NoError(t, err)
	require.Len(t, byRun, 1)
	assert.Equal(t, "modelNumber", byRun[0].Field)
	assert.Equal(t, "fill_empty", byRun[0].Basis)
	assert.JSONEq(t, `{"kind":"photo"}`, string(byRun[0].Source))
	assert.Equal(t, Actor{Kind: ActorEnrichment, Origin: OriginEnrichment, Label: "Enrichment", RunID: run, AttemptID: attempt}, byRun[0].Actor)
}

// Assigning import references is recorded, one row per item it changes.
func TestHistory_ImportRefAssigned(t *testing.T) {
	env := sqliteEnv()
	first, second := env.item(t, "Unreferenced one"), env.item(t, "Unreferenced two")
	n, err := env.repos.Entities.EnsureImportRefs(historyActorCtx(env), env.group.ID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 2)
	for _, e := range []EntityOut{first, second} {
		changes := env.history(t, e.ID)
		require.Len(t, changes, 1)
		assert.Equal(t, "importRef", changes[0].Field)
		assert.JSONEq(t, `""`, string(changes[0].Old))
		assert.NotEqual(t, `""`, string(changes[0].New))
	}
	again, err := env.repos.Entities.EnsureImportRefs(historyActorCtx(env), env.group.ID)
	require.NoError(t, err)
	assert.Zero(t, again)
	assert.Len(t, env.history(t, first.ID), 1)
}

// A merge that moves a source's values to the target records that on the
// source as an event naming the target, whatever else happens to the source:
// kept, archived, or already archived.
func TestHistory_MergeValuesTransferred(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	priced := func(name string, archived bool) EntityOut {
		t.Helper()
		e := env.item(t, name)
		_, err := env.repos.Entities.UpdateByGroup(WithoutHistory(ctx), env.group.ID, updateFrom(t, e, func(u *EntityUpdate) {
			u.PurchasePrice = 25
			u.Archived = archived
		}))
		require.NoError(t, err)
		return env.reload(t, e.ID)
	}
	for _, tc := range []struct {
		name        string
		disposition string
		archived    bool
		alsoChanged []string
	}{
		{"kept source", "keep", false, nil},
		{"archived source", "archive", false, []string{"archived"}},
		{"already archived source", "archive", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, target := priced("Source "+tc.name, tc.archived), priced("Target "+tc.name, false)
			_, err := env.repos.Entities.Merge(ctx, env.group.ID, EntityMerge{
				SourceID: source.ID, TargetID: target.ID, CombineValues: true,
				AttachmentMode: "skip", FieldMode: "skip", SourceDisposition: tc.disposition,
			})
			require.NoError(t, err)

			changes := env.history(t, source.ID)
			event := changeFor(t, changes, HistoryMerged, HistoryFieldValuesTransferred)
			assert.Equal(t, "Target "+tc.name, event.RefLabel)
			assert.Nil(t, event.RefID)
			assert.JSONEq(t, `"false"`, string(event.Old), "the value holds no row ID")
			assert.JSONEq(t, `"true"`, string(event.New))
			var fields []string
			for _, c := range changesOfKind(changes, HistoryFieldKind) {
				fields = append(fields, c.Field)
			}
			assert.ElementsMatch(t, tc.alsoChanged, fields)

			// The target's new price is an ordinary change in the same set.
			price := changeFor(t, env.history(t, target.ID), HistoryFieldKind, HistoryFieldPurchasePrice)
			assert.JSONEq(t, `{"amount":"50","known":true}`, string(price.New))
			assert.Equal(t, event.ChangeSet, price.ChangeSet)
		})
	}
}

// A split creates one item and changes its source: one "created" row for the
// new item, and ordinary rows for what the source gave up.
func TestHistory_SplitRecordsCreationAndSource(t *testing.T) {
	env := sqliteEnv()
	ctx := historyActorCtx(env)
	e := env.item(t, "Box of filters")
	_, err := env.repos.Entities.UpdateByGroup(WithoutHistory(ctx), env.group.ID, updateFrom(t, e, func(u *EntityUpdate) {
		u.Quantity = 10
		u.PurchasePrice = 100
	}))
	require.NoError(t, err)
	source := env.reload(t, e.ID)

	update := updateFrom(t, source, func(u *EntityUpdate) {
		u.Quantity = 6
		u.PurchasePrice = 60
	})
	_, created, err := env.repos.Entities.SplitByGroup(ctx, env.group.ID, update, source.UpdatedAt, DuplicateOptions{CopyCustomFields: true}, func(_ EntityOut, part *EntityUpdate) error {
		part.Quantity = 4
		part.PurchasePrice = 40
		return nil
	})
	require.NoError(t, err)

	made := env.history(t, created.ID)
	require.Len(t, made, 1, "the new item has its creation and nothing else")
	assert.Equal(t, HistoryCreated, made[0].Kind)

	changed := env.history(t, source.ID)
	quantity := changeFor(t, changed, HistoryFieldKind, "quantity")
	assert.JSONEq(t, `"10"`, string(quantity.Old))
	assert.JSONEq(t, `"6"`, string(quantity.New))
	price := changeFor(t, changed, HistoryFieldKind, HistoryFieldPurchasePrice)
	assert.JSONEq(t, `{"amount":"60","known":true}`, string(price.New))
	assert.Empty(t, changesOfKind(changed, HistoryCreated))
	assert.Equal(t, made[0].ChangeSet, quantity.ChangeSet, "one operation, one change set")
}

// ---------------------------------------------------------------------------
// Custom fields, attachments and profiles

const (
	historyFieldUPC   = "UPC"
	historyFieldText  = "text"
	historyPhotoTitle = "front.jpg"
)

// dropDetails removes an item's custom fields and profiles when the test
// ends. The SQLite collection is shared, and other tests count its fields
// and wipe it without cable access.
func dropDetails(t *testing.T, env testEnv, id uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx := FixtureCtx(context.Background())
		_, _ = env.client.EntityField.Delete().Where(entityfield.HasEntityWith(entity.ID(id))).Exec(ctx)
		_, _ = env.client.CableProfile.Delete().Where(cableprofile.EntityID(id)).Exec(ctx)
		_, _ = env.client.VehicleProfile.Delete().Where(vehicleprofile.EntityID(id)).Exec(ctx)
	})
}

func textField(name, value string) EntityFieldData {
	return EntityFieldData{Name: name, Type: historyFieldText, TextValue: value}
}

// saveFields saves the item with fields as its custom fields. The fields
// keep the IDs the caller gives them, so a test chooses whether to send any.
func saveFields(t *testing.T, env testEnv, id uuid.UUID, fields ...EntityFieldData) EntityOut {
	t.Helper()
	dropDetails(t, env, id)
	out, err := env.repos.Entities.UpdateByGroup(historyActorCtx(env), env.group.ID,
		updateFrom(t, env.reload(t, id), func(u *EntityUpdate) { u.Fields = fields }))
	require.NoError(t, err)
	return out
}

func TestHistory_CustomFieldSetChangedCleared(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Barcode scanner")

		saved := saveFields(t, env, e.ID, textField(historyFieldUPC, "0123"))
		require.Len(t, saved.Fields, 1)
		rowID := saved.Fields[0].ID
		changes := env.history(t, e.ID)
		require.Len(t, changes, 1)
		added := changes[0]
		assert.Equal(t, HistoryCustomField, added.Kind)
		assert.Equal(t, historyFieldUPC, added.Field)
		assert.Equal(t, historyFieldUPC, added.RefLabel)
		require.NotNil(t, added.RefID)
		assert.Equal(t, rowID, *added.RefID)
		assert.JSONEq(t, `null`, string(added.Old))
		assert.JSONEq(t, `{"name":"UPC","type":"text","value":"0123"}`, string(added.New))

		changed := saved.Fields[0]
		changed.TextValue = "0456"
		saveFields(t, env, e.ID, changed)
		changes = env.history(t, e.ID)
		require.Len(t, changes, 2)
		assert.JSONEq(t, `{"name":"UPC","type":"text","value":"0123"}`, string(changes[1].Old))
		assert.JSONEq(t, `{"name":"UPC","type":"text","value":"0456"}`, string(changes[1].New))
		assert.Equal(t, rowID, *changes[1].RefID)

		saveFields(t, env, e.ID)
		changes = env.history(t, e.ID)
		require.Len(t, changes, 3)
		assert.Equal(t, HistoryCustomField, changes[2].Kind)
		assert.Equal(t, historyFieldUPC, changes[2].Field)
		assert.JSONEq(t, `{"name":"UPC","type":"text","value":"0456"}`, string(changes[2].Old))
		assert.JSONEq(t, `null`, string(changes[2].New))
		assert.Equal(t, rowID, *changes[2].RefID)
	})
}

// A time field keeps its default in the columns its type does not use, and a
// text field keeps a zero time. Neither is a change when the item is saved
// back.
func TestHistory_CustomFieldUnchangedWritesNothing(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Torque wrench")
		calibrated := FieldTime{Time: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
		saved := saveFields(t, env, e.ID,
			textField("Case", "Blue"),
			EntityFieldData{Name: "Calibrated", Type: "time", TimeValue: &calibrated},
			EntityFieldData{Name: "Range", Type: string(entityfield.TypeNumber), NumberValue: 60},
			EntityFieldData{Name: "Boxed", Type: "boolean", BooleanValue: true},
		)
		first := env.history(t, e.ID)
		require.Len(t, first, 4)
		var when ItemChange
		for _, c := range first {
			if c.Field == "Calibrated" {
				when = c
			}
		}
		assert.JSONEq(t, `{"name":"Calibrated","type":"time","value":"2026-03-04T05:06:07Z"}`, string(when.New),
			"a time keeps its full timestamp")

		for range 2 {
			again := saveFields(t, env, e.ID, env.reload(t, e.ID).Fields...)
			require.Len(t, again.Fields, len(saved.Fields))
		}
		assert.Len(t, env.history(t, e.ID), len(first), "saving the same custom fields records nothing")
	})
}

// A caller that sends its fields without IDs means the fields the item
// already has. They are updated in place, keep their rows, and an unchanged
// one records nothing.
func TestHistory_CustomFieldResaveWithoutIDs(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Bench vise")
	saved := saveFields(t, env, e.ID, textField(historyFieldUPC, "0123"), textField("Jaw", "100 mm"))
	before := env.history(t, e.ID)
	ids := map[string]uuid.UUID{}
	for _, f := range saved.Fields {
		ids[f.Name] = f.ID
	}

	again := saveFields(t, env, e.ID, textField(historyFieldUPC, "0123"), textField("Jaw", "100 mm"))
	assert.Len(t, env.history(t, e.ID), len(before), "an unchanged resave without IDs records nothing")
	for _, f := range again.Fields {
		assert.Equal(t, ids[f.Name], f.ID, "field %q keeps its row", f.Name)
	}

	saveFields(t, env, e.ID, textField(historyFieldUPC, "0456"), textField("Jaw", "100 mm"))
	after := env.history(t, e.ID)
	require.Len(t, after, len(before)+1)
	last := after[len(after)-1]
	assert.Equal(t, ids[historyFieldUPC], *last.RefID)
	assert.JSONEq(t, `{"name":"UPC","type":"text","value":"0456"}`, string(last.New))
}

// A field the editor just added carries a client reference. It is a new row
// even when a field of the same name was removed in the same save.
func TestHistory_CustomFieldWithClientRefIsNew(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Bench vise")
	saved := saveFields(t, env, e.ID, textField("Jaw", "100 mm"))
	ref := uuid.New()
	added := textField("Jaw", "100 mm")
	added.ClientRef = &ref
	again := saveFields(t, env, e.ID, added)
	require.Len(t, again.Fields, 1)
	assert.NotEqual(t, saved.Fields[0].ID, again.Fields[0].ID)
	assert.Equal(t, again.Fields[0].ID, again.CreatedFieldIDs[ref.String()])
}

// Two fields may share a name. Without IDs there is no telling which is
// which, so they are not paired with rows and both remain.
func TestHistory_CustomFieldsNamedAlikeStayTwo(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Patch panel")
	saved := saveFields(t, env, e.ID, textField("Port", "1"), textField("Port", "2"))
	require.Len(t, saved.Fields, 2)

	again := saveFields(t, env, e.ID, textField("Port", "1"), textField("Port", "2"))
	require.Len(t, again.Fields, 2)
	values := []string{again.Fields[0].TextValue, again.Fields[1].TextValue}
	assert.ElementsMatch(t, []string{"1", "2"}, values)

	// Addressed by ID, only that row changes.
	target := again.Fields[0]
	other := again.Fields[1]
	before := len(env.history(t, e.ID))
	target.TextValue = "9"
	saveFields(t, env, e.ID, target, other)
	after := env.history(t, e.ID)
	require.Len(t, after, before+1)
	assert.Equal(t, target.ID, *after[len(after)-1].RefID)
	for _, f := range env.reload(t, e.ID).Fields {
		if f.ID == other.ID {
			assert.Equal(t, other.TextValue, f.TextValue)
		}
	}
}

func TestHistory_CreateWithCustomFieldsWritesOneRow(t *testing.T) {
	env := sqliteEnv()
	fields := make([]EntityFieldData, 0, 5)
	for _, name := range []string{"A", "B", "C", "D", "E"} {
		fields = append(fields, textField(name, "x"))
	}
	created, err := env.repos.Entities.Create(historyActorCtx(env), env.group.ID, EntityCreate{
		Name: "Crimp tool", EntityTypeID: useItemEntityType(t).ID, Fields: fields,
	})
	require.NoError(t, err)
	dropDetails(t, env, created.ID)
	require.Len(t, env.reload(t, created.ID).Fields, 5)
	changes := env.history(t, created.ID)
	require.Len(t, changes, 1)
	assert.Equal(t, HistoryCreated, changes[0].Kind)
}

func TestHistory_ColumnAndCustomFieldShareAChangeSet(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Heat gun")
	dropDetails(t, env, e.ID)
	_, err := env.repos.Entities.UpdateByGroup(historyActorCtx(env), env.group.ID, updateFrom(t, e, func(u *EntityUpdate) {
		u.Manufacturer = historyTestMaker
		u.Fields = []EntityFieldData{textField(historyFieldUPC, "0123")}
	}))
	require.NoError(t, err)
	changes := env.history(t, e.ID)
	require.Len(t, changes, 2)
	assert.Equal(t, changes[0].ChangeSet, changes[1].ChangeSet)
	assert.NotEqual(t, uuid.Nil, changes[0].ChangeSet)
}

func TestHistory_CustomFieldRenameAndTypeChange(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Label tape")
	saved := saveFields(t, env, e.ID, textField("Width", "12"))
	field := saved.Fields[0]

	field.Name = "Tape width"
	saveFields(t, env, e.ID, field)
	changes := env.history(t, e.ID)
	require.Len(t, changes, 2)
	assert.Equal(t, "Tape width", changes[1].Field, "the row is filed under the name after the change")
	assert.JSONEq(t, `{"name":"Width","type":"text","value":"12"}`, string(changes[1].Old))
	assert.JSONEq(t, `{"name":"Tape width","type":"text","value":"12"}`, string(changes[1].New))

	field.Type, field.TextValue, field.NumberValue = string(entityfield.TypeNumber), "", 12
	saveFields(t, env, e.ID, field)
	changes = env.history(t, e.ID)
	require.Len(t, changes, 3)
	assert.JSONEq(t, `{"name":"Tape width","type":"number","value":"12"}`, string(changes[2].New))
	assert.Equal(t, field.ID, *changes[2].RefID)
}

func historyPhoto(t *testing.T, env testEnv, id uuid.UUID, title string) *ent.Attachment {
	t.Helper()
	att, err := env.repos.Attachments.Create(historyActorCtx(env), id,
		ItemCreateAttachment{Title: title, Content: bytes.NewReader(testPNGBytes(t))}, attachment.TypePhoto, false)
	require.NoError(t, err)
	return att
}

func TestHistory_AttachmentAddedAndRemoved(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Bench lamp")
		att := historyPhoto(t, env, e.ID, historyPhotoTitle)

		changes := env.history(t, e.ID)
		require.Len(t, changes, 1, "the thumbnail of a photo is not an attachment of its own")
		assert.Equal(t, HistoryAttachmentAdded, changes[0].Kind)
		assert.Equal(t, string(attachment.TypePhoto), changes[0].Field)
		assert.Equal(t, att.ID, *changes[0].RefID)
		assert.Equal(t, att.Title, changes[0].RefLabel)
		assert.JSONEq(t, `null`, string(changes[0].Old))
		assert.Equal(t, historyTestUser, changes[0].Actor.Label)

		require.NoError(t, env.repos.Attachments.Delete(historyActorCtx(env), env.group.ID, att.ID))
		changes = env.history(t, e.ID)
		require.Len(t, changes, 2)
		assert.Equal(t, HistoryAttachmentRemoved, changes[1].Kind)
		assert.Equal(t, att.ID, *changes[1].RefID)
		assert.Equal(t, att.Title, changes[1].RefLabel)
		assert.JSONEq(t, `null`, string(changes[1].New))
	})
}

func TestHistory_ThumbnailNotRecorded(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Desk fan")
	ctx := historyActorCtx(env)
	var thumb *ent.Attachment
	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		var err error
		thumb, err = tx.Attachment.Create().SetType(attachment.TypeThumbnail).SetTitle("thumb").
			SetPath("fixture/thumb.webp").SetMimeType("image/webp").SetEntityID(e.ID).Save(ctx)
		return err
	}))
	assert.Empty(t, env.history(t, e.ID))
	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		return tx.Attachment.DeleteOneID(thumb.ID).Exec(ctx)
	}))
	assert.Empty(t, env.history(t, e.ID))
}

// Editing an attachment's details is not a change to the item.
func TestHistory_AttachmentDetailsNotRecorded(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Router")
	att := historyPhoto(t, env, e.ID, historyPhotoTitle)
	title := "Front panel"
	_, err := env.repos.Attachments.UpdateMetadata(historyActorCtx(env), env.group.ID, e.ID, att.ID, &title, nil, nil)
	require.NoError(t, err)
	assert.Len(t, env.history(t, e.ID), 1)
}

func TestHistory_AttachmentMovedBetweenItems(t *testing.T) {
	env := sqliteEnv()
	from := env.item(t, "Old drill")
	to := env.item(t, "New drill")
	att := historyPhoto(t, env, from.ID, historyPhotoTitle)
	ctx := historyActorCtx(env)
	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
		return tx.Attachment.UpdateOneID(att.ID).SetEntityID(to.ID).Exec(ctx)
	}))
	left := env.history(t, from.ID)
	require.Len(t, left, 2)
	assert.Equal(t, HistoryAttachmentRemoved, left[1].Kind)
	assert.Equal(t, att.ID, *left[1].RefID)
	arrived := env.history(t, to.ID)
	require.Len(t, arrived, 1)
	assert.Equal(t, HistoryAttachmentAdded, arrived[0].Kind)
	assert.Equal(t, att.ID, *arrived[0].RefID)
}

// Deleting an item removes its attachments first. That writes nothing, and
// the delete itself still goes through.
func TestHistory_DeleteItemWithAttachment(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Broken kettle")
	historyPhoto(t, env, e.ID, historyPhotoTitle)
	require.NoError(t, env.repos.Entities.DeleteByGroup(historyActorCtx(env), env.group.ID, e.ID))
	n, err := env.client.ItemHistory.Query().Where(itemhistory.EntityID(e.ID)).Count(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n)
}

func historyVehicle(ctx context.Context, tx *ent.Tx, id uuid.UUID) error {
	return tx.VehicleProfile.Create().SetEntityID(id).
		SetKind("automobile").SetDefinitionVersion(1).SetRevision(1).SetIdentifierFormat("vin").
		SetWheelLayout("x").SetPropulsion("x").SetFinalDrive("x").SetSuspension("x").SetBattery("x").
		SetRegistration(true).SetDistanceUnit("km").SetRidingHours(false).
		SetTrim("Base").SetVin("1M8GDM9AXKP042788").Exec(ctx)
}

func TestHistory_VehicleProfileFields(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Hatchback")
		dropDetails(t, env, e.ID)
		ctx := historyActorCtx(env)
		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error { return historyVehicle(ctx, tx, e.ID) }))

		created := changesOfKind(env.history(t, e.ID), HistoryVehicleProfile)
		require.NotEmpty(t, created)
		assert.JSONEq(t, `"Base"`, string(changeFor(t, created, HistoryVehicleProfile, "trim").New))
		vin := changeFor(t, created, HistoryVehicleProfile, "vin")
		assert.JSONEq(t, `null`, string(vin.Old))
		assert.JSONEq(t, `null`, string(vin.New), "an identifier is recorded as changed, never with its value")
		for _, c := range created {
			assert.NotContains(t, string(c.New), "1M8GDM9AXKP042788")
			assert.NotContains(t, []string{"revision", "definitionVersion", "entityId", "id"}, c.Field)
		}

		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return tx.VehicleProfile.Update().Where(vehicleprofile.EntityID(e.ID)).SetTrim("Sport").AddRevision(1).Exec(ctx)
		}))
		after := changesOfKind(env.history(t, e.ID), HistoryVehicleProfile)
		require.Len(t, after, len(created)+1, "a trim-only save writes one row")
		trim := after[len(after)-1]
		assert.Equal(t, "trim", trim.Field)
		assert.JSONEq(t, `"Base"`, string(trim.Old))
		assert.JSONEq(t, `"Sport"`, string(trim.New))

		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return tx.VehicleProfile.Update().Where(vehicleprofile.EntityID(e.ID)).SetFrameNumber("FR-000123").Exec(ctx)
		}))
		after = changesOfKind(env.history(t, e.ID), HistoryVehicleProfile)
		frame := after[len(after)-1]
		assert.Equal(t, "frameNumber", frame.Field)
		assert.JSONEq(t, `null`, string(frame.New))
	})
}

func historyCable(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) error {
	return tx.CableProfile.Create().SetGroupID(gid).SetEntityID(id).SetDefinitionVersion(1).SetRevision(1).
		SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").
		SetJacket("").SetEnvironmentRating("").SetReserved(false).Exec(ctx)
}

func TestHistory_CableProfileFieldsAndVisibility(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		e := env.item(t, "Patch lead")
		dropDetails(t, env, e.ID)
		ctx := historyActorCtx(env)
		// An ordinary change beside the cable rows, so a page without them is
		// not empty.
		_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.Manufacturer = historyTestMaker }))
		require.NoError(t, err)
		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return historyCable(ctx, tx, env.group.ID, e.ID)
		}))
		created := changesOfKind(env.history(t, e.ID), HistoryCableProfile)
		require.NotEmpty(t, created)

		require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error {
			return tx.CableProfile.Update().Where(cableprofile.EntityID(e.ID)).SetJacket("PVC").AddRevision(1).Exec(ctx)
		}))
		after := changesOfKind(env.history(t, e.ID), HistoryCableProfile)
		require.Len(t, after, len(created)+1, "a jacket-only save writes one row")
		jacket := after[len(after)-1]
		assert.Equal(t, "jacket", jacket.Field)
		assert.JSONEq(t, `""`, string(jacket.Old))
		assert.JSONEq(t, `"PVC"`, string(jacket.New))

		hidden, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 0, ItemHistoryView{})
		require.NoError(t, err)
		assert.Empty(t, changesOfKind(hidden.Changes, HistoryCableProfile), "a caller without cable access does not see cable rows")
		assert.Len(t, changesOfKind(hidden.Changes, HistoryFieldKind), 1)

		// With one row per page the hidden rows are skipped, not returned as gaps.
		paged, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 1, ItemHistoryView{})
		require.NoError(t, err)
		require.Len(t, paged.Changes, 1)
		assert.Empty(t, paged.NextCursor)

		shown, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 0, ItemHistoryView{Cables: true})
		require.NoError(t, err)
		assert.Len(t, changesOfKind(shown.Changes, HistoryCableProfile), len(after))
	})
}

// The serial number of a vehicle is an identifier. Its history says that it
// changed. The value is for a caller allowed identifiers, and that includes
// the rows written before the item became a vehicle.
func TestHistory_SerialMaskedForVehicles(t *testing.T) {
	env := sqliteEnv()
	e := env.item(t, "Scooter")
	dropDetails(t, env, e.ID)
	ctx := WithHistoryBasis(historyActorCtx(env), "observed", `{"note":"SN-OLD-1"}`)
	_, err := env.repos.Entities.UpdateByGroup(ctx, env.group.ID, updateFrom(t, e, func(u *EntityUpdate) { u.SerialNumber = "SN-OLD-1" }))
	require.NoError(t, err)

	open, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 0, ItemHistoryView{})
	require.NoError(t, err)
	plain := changeFor(t, open.Changes, HistoryFieldKind, HistoryFieldSerialNumber)
	assert.JSONEq(t, `"SN-OLD-1"`, string(plain.New), "an ordinary item's serial number is not withheld")
	assert.False(t, plain.Masked)

	require.NoError(t, env.inTx(ctx, t, func(ctx context.Context, tx *ent.Tx) error { return historyVehicle(ctx, tx, e.ID) }))

	passive, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 0, ItemHistoryView{Cables: true})
	require.NoError(t, err)
	masked := changeFor(t, passive.Changes, HistoryFieldKind, HistoryFieldSerialNumber)
	assert.True(t, masked.Masked)
	assert.Empty(t, masked.Source)
	assert.JSONEq(t, `null`, string(masked.Old))
	assert.JSONEq(t, `null`, string(masked.New))
	assert.Equal(t, historyTestUser, masked.Actor.Label, "who changed it and when stay visible")
	assert.False(t, masked.At.IsZero())

	allowed, err := env.repos.ItemHistory.ListVisible(context.Background(), env.group.ID, e.ID, "", 0, ItemHistoryView{Identifiers: true})
	require.NoError(t, err)
	seen := changeFor(t, allowed.Changes, HistoryFieldKind, HistoryFieldSerialNumber)
	assert.False(t, seen.Masked)
	assert.Contains(t, string(seen.Source), "SN-OLD-1")
	assert.JSONEq(t, `"SN-OLD-1"`, string(seen.New))
}
