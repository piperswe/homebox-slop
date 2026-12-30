package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
)

// valueFixture is a collection of its own, so totals are not shared.
type valueFixture struct {
	t                 *testing.T
	gid               uuid.UUID
	itemType, locType uuid.UUID
}

func newValueFixture(t *testing.T) valueFixture {
	t.Helper()
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "value-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	item, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	loc, err := tRepos.EntityTypes.GetDefault(ctx, g.ID, true)
	require.NoError(t, err)
	return valueFixture{t: t, gid: g.ID, itemType: item.ID, locType: loc.ID}
}

func (f valueFixture) create(name string, typeID, parent, location uuid.UUID) uuid.UUID {
	f.t.Helper()
	out, err := tRepos.Entities.Create(context.Background(), f.gid, EntityCreate{
		Name: name, EntityTypeID: typeID, ParentID: parent, LocationID: location,
	})
	require.NoError(f.t, err)
	return out.ID
}

func (f valueFixture) location(name string, parent uuid.UUID) uuid.UUID {
	return f.create(name, f.locType, parent, uuid.Nil)
}

func (f valueFixture) item(name string, value float64) uuid.UUID {
	f.t.Helper()
	id := f.create(name, f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(f.t, tClient.Entity.UpdateOneID(id).SetEstimatedMarketValue(value).Exec(FixtureCtx(context.Background())))
	return id
}

func (f valueFixture) report() (ValueReport, map[string]ValueItem) {
	f.t.Helper()
	r, err := tRepos.Value.Report(context.Background(), f.gid)
	require.NoError(f.t, err)
	byName := map[string]ValueItem{}
	for _, it := range r.Items {
		byName[it.Name] = it
	}
	return r, byName
}

func (f valueFixture) history() []ValueSnapshot {
	r, _ := f.report()
	return r.History
}

func TestValueReport_ItemSelection(t *testing.T) {
	ctx := context.Background()
	f, other := newValueFixture(t), newValueFixture(t)

	other.item("elsewhere", 1)
	f.location("shed", uuid.Nil)
	f.create("blank", f.itemType, uuid.Nil, uuid.Nil)
	f.item("zero", 0)
	archived := f.item("archived", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(archived).SetArchived(true).Exec(FixtureCtx(ctx)))
	sold := f.item("sold", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(sold).SetSoldDate(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(FixtureCtx(ctx)))
	legacy := f.item("legacy", 5)
	require.NoError(t, tClient.Entity.UpdateOneID(legacy).SetSoldDate(time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)).Exec(FixtureCtx(ctx)))

	r, items := f.report()
	assert.Len(t, r.Items, 3)
	assert.Nil(t, items["blank"].Value)
	require.NotNil(t, items["zero"].Value)
	assert.Zero(t, *items["zero"].Value)
	assert.Contains(t, items, "legacy")
}

func TestValueReport_Locations(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)

	home := f.location("home", uuid.Nil)
	garage := f.location("garage", home)
	attic := f.location("attic", home)
	box := f.create("box", f.itemType, garage, uuid.Nil)
	f.create("in box", f.itemType, box, uuid.Nil)
	f.create("stored elsewhere", f.itemType, box, attic)
	f.create("loose", f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(attic).SetArchived(true).Exec(FixtureCtx(ctx)))

	r, items := f.report()
	locationOf := func(name string) uuid.UUID {
		require.NotNil(t, items[name].LocationID, name)
		return *items[name].LocationID
	}
	assert.Equal(t, garage, locationOf("box"))
	assert.Equal(t, garage, locationOf("in box"))
	assert.Equal(t, attic, locationOf("stored elsewhere"), "override wins, archived or not")
	assert.Nil(t, items["loose"].LocationID)

	parents := map[uuid.UUID]*uuid.UUID{}
	for _, l := range r.Locations {
		parents[l.ID] = l.ParentID
	}
	require.Len(t, parents, 3)
	assert.Nil(t, parents[home])
	require.NotNil(t, parents[garage])
	assert.Equal(t, home, *parents[garage])
}

func TestValueReport_SubItemTotals(t *testing.T) {
	ctx := context.Background()
	f, other := newValueFixture(t), newValueFixture(t)
	parent := f.item("kit", 100)
	connector := f.create("archived case", f.itemType, parent, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(connector).SetArchived(true).SetEstimatedMarketValue(900).Exec(FixtureCtx(ctx)))
	part := f.create("part", f.itemType, connector, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(part).
		SetQuantity(3).SetEstimatedMarketValue(25).SetLocationID(f.location("shelf", uuid.Nil)).Exec(FixtureCtx(ctx)))

	soldOnly := f.item("sold only", 10)
	sold := f.create("sold", f.itemType, soldOnly, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(sold).
		SetSoldDate(time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)).SetEstimatedMarketValue(600).Exec(FixtureCtx(ctx)))

	unknown := f.create("unknown", f.itemType, uuid.Nil, uuid.Nil)
	f.create("unknown child", f.itemType, unknown, uuid.Nil)
	zero := f.create("zero", f.itemType, uuid.Nil, uuid.Nil)
	zeroChild := f.create("zero child", f.itemType, zero, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(zeroChild).SetEstimatedMarketValue(0).Exec(FixtureCtx(ctx)))

	// Legacy relations bypass the write-time checks. Neither a location nor a
	// foreign item can connect the kit to another branch.
	nestedLocation := f.location("nested location", uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(nestedLocation).SetParentID(parent).Exec(FixtureCtx(ctx)))
	locationItem := f.create("located item", f.itemType, nestedLocation, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(locationItem).SetEstimatedMarketValue(5).Exec(FixtureCtx(ctx)))
	foreign := other.item("foreign", 700)
	require.NoError(t, tClient.Entity.UpdateOneID(foreign).SetParentID(parent).Exec(FixtureCtx(ctx)))
	local := f.item("local below foreign", 2)
	require.NoError(t, tClient.Entity.UpdateOneID(local).SetParentID(foreign).Exec(FixtureCtx(ctx)))

	report, items := f.report()
	require.NotNil(t, items["kit"].WithSubItems)
	require.NotNil(t, items["kit"].WithSubItems.Value)
	assert.InDelta(t, 125, *items["kit"].WithSubItems.Value, 0.001)
	assert.InDelta(t, 100, *items["kit"].Value, 0.001)
	assert.Nil(t, items["part"].WithSubItems)
	assert.Nil(t, items["sold only"].WithSubItems)
	require.NotNil(t, items["unknown"].WithSubItems)
	assert.Nil(t, items["unknown"].WithSubItems.Value)
	require.NotNil(t, items["zero"].WithSubItems)
	require.NotNil(t, items["zero"].WithSubItems.Value)
	assert.Zero(t, *items["zero"].WithSubItems.Value)
	assert.Equal(t, ValueTotals{Total: 142, Household: 142, Estimated: 142, ItemCount: 9, ValuedCount: 6}, Totals(report.Items))

	require.NoError(t, tRepos.Value.RecordMonthly(ctx, f.gid, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)))
	history := f.history()
	require.Len(t, history, 1)
	assert.InDelta(t, 142, history[0].Total, 0.001)
	assert.Equal(t, 9, history[0].ItemCount)
}

func TestValueReport_SubItemTotalsWithCycle(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	first := f.item("first", 10)
	second := f.create("second", f.itemType, first, uuid.Nil)
	branch := f.create("branch", f.itemType, first, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(first).SetParentID(second).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(second).SetEstimatedMarketValue(20).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(branch).SetEstimatedMarketValue(1).Exec(FixtureCtx(ctx)))

	_, items := f.report()
	for _, name := range []string{"first", "second"} {
		require.NotNil(t, items[name].WithSubItems, name)
		require.NotNil(t, items[name].WithSubItems.Value, name)
		assert.InDelta(t, 31, *items[name].WithSubItems.Value, 0.001, name)
	}
	assert.Nil(t, items["branch"].WithSubItems)
}

func TestValueReport_SubItemTotalsBeyondLocationDepthLimit(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	parent := f.item("root", 1)
	for i := range maxAncestorDepth + 1 {
		child := f.create(fmt.Sprintf("child %d", i), f.itemType, uuid.Nil, uuid.Nil)
		require.NoError(t, tClient.Entity.UpdateOneID(child).SetParentID(parent).Exec(FixtureCtx(ctx)))
		parent = child
	}
	require.NoError(t, tClient.Entity.UpdateOneID(parent).SetEstimatedMarketValue(42).Exec(FixtureCtx(ctx)))

	_, items := f.report()
	require.NotNil(t, items["root"].WithSubItems)
	require.NotNil(t, items["root"].WithSubItems.Value)
	assert.InDelta(t, 43, *items["root"].WithSubItems.Value, 0.001)
}

func TestValueTotals(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	items := []ValueItem{
		{Value: v(100), ValueSource: valueFromEstimate, IsVehicle: true},
		{Value: v(10), ValueSource: valueFromPrice, Quantity: 3},
		{Value: v(0), ValueSource: valueFromEstimate},
		{Value: nil, IsVehicle: true},
	}
	assert.Equal(t, ValueTotals{
		Total: 110, Household: 10, Vehicles: 100, Estimated: 100, ItemCount: 4, ValuedCount: 3,
	}, Totals(items))
}

func TestValueRecordMonthly(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	record := func(month time.Month, day int) {
		require.NoError(t, tRepos.Value.RecordMonthly(ctx, f.gid, time.Date(2026, month, day, 12, 0, 0, 0, time.UTC)))
	}

	f.create("blank", f.itemType, uuid.Nil, uuid.Nil)
	record(time.January, 1)
	assert.Empty(t, f.history(), "nothing valued, nothing to record")

	f.item("a", 10)
	record(time.January, 2)
	f.item("b", 5)
	record(time.January, 3)
	h := f.history()
	require.Len(t, h, 1)
	assert.Equal(t, "2026-01-03", h[0].Date)
	assert.InDelta(t, 15, h[0].Total, 0.001)
	assert.Equal(t, 3, h[0].ItemCount)
	require.NotNil(t, h[0].Household)
	assert.InDelta(t, 15, *h[0].Household, 0.001)

	record(time.February, 1)
	require.Len(t, f.history(), 2)

	// An imported point dated today is left alone, and so is the month's
	// automatic point.
	require.NoError(t, tRepos.Value.ImportSnapshot(ctx, f.gid, ValueSnapshot{Date: "2026-02-10", Total: 1, ItemCount: 1}))
	record(time.February, 10)
	h = f.history()
	require.Len(t, h, 3)
	assert.Equal(t, "2026-02-01", h[1].Date)
	assert.InDelta(t, 1, h[2].Total, 0.001)
	assert.Nil(t, h[2].Household)

	// Importing the same date again replaces it.
	require.NoError(t, tRepos.Value.ImportSnapshot(ctx, f.gid, ValueSnapshot{Date: "2026-02-10", Total: 2, ItemCount: 1}))
	h = f.history()
	require.Len(t, h, 3)
	assert.InDelta(t, 2, h[2].Total, 0.001)
}

func TestValueReport_StaleLocationOverrideFallsBack(t *testing.T) {
	ctx := context.Background()
	f, other := newValueFixture(t), newValueFixture(t)

	attic := f.location("attic", uuid.Nil)
	product := f.create("product", f.itemType, attic, uuid.Nil)
	part := f.create("part", f.itemType, product, f.location("basement", uuid.Nil))
	foreign := f.create("foreign", f.itemType, attic, uuid.Nil)

	// An override whose target stopped being a location, and one that points
	// into another collection.
	target, err := tClient.Entity.Query().Where(entity.ID(part)).QueryLocation().Only(ctx)
	require.NoError(t, err)
	require.NoError(t, tClient.Entity.UpdateOneID(target.ID).SetEntityTypeID(f.itemType).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(foreign).SetLocationID(other.location("theirs", uuid.Nil)).Exec(FixtureCtx(ctx)))

	_, items := f.report()
	for _, name := range []string{"part", "foreign"} {
		require.NotNil(t, items[name].LocationID, name)
		assert.Equal(t, attic, *items[name].LocationID, name)
	}
}
