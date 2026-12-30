package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// addToGarage gives an item a vehicle profile and nothing else.
func (f valueFixture) addToGarage(id uuid.UUID) {
	f.t.Helper()
	require.NoError(f.t, tClient.VehicleProfile.Create().SetEntityID(id).
		SetKind("automobile").SetDefinitionVersion(1).SetRevision(1).SetIdentifierFormat("vin").
		SetWheelLayout("x").SetPropulsion("x").SetFinalDrive("x").SetSuspension("x").SetBattery("x").
		SetRegistration(true).SetDistanceUnit("km").SetRidingHours(false).
		Exec(FixtureCtx(context.Background())))
}

func TestItemValue(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	for name, tc := range map[string]struct {
		estimate  *float64
		price     float64
		known     bool
		want      *float64
		fromPrice bool
	}{
		"estimate only":                {estimate: v(5), want: v(5)},
		"estimate over a price":        {estimate: v(5), price: 9, want: v(5)},
		"zero estimate over a price":   {estimate: v(0), price: 9, known: true, want: v(0)},
		"price only":                   {price: 9, want: v(9), fromPrice: true},
		"a price known to be zero":     {known: true, want: v(0), fromPrice: true},
		"a zero price is not recorded": {},
	} {
		t.Run(name, func(t *testing.T) {
			got, fromPrice := itemValue(tc.estimate, tc.price, tc.known)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.fromPrice, fromPrice)
		})
	}
}

func TestValueSumIsExact(t *testing.T) {
	sum := func(values ...float64) float64 {
		var s ValueSum
		for i := range values {
			s.Add(&values[i])
		}
		return s.Float()
	}
	// The frontend's exactSum is checked against the same file.
	raw, err := os.ReadFile("testdata/exact_sums.json")
	require.NoError(t, err)
	var cases []struct {
		Name     string    `json:"name"`
		Values   []float64 `json:"values"`
		Sum      float64   `json:"sum"`
		Decimals int       `json:"decimals"`
		Text     string    `json:"text"`
	}
	require.NoError(t, json.Unmarshal(raw, &cases))
	require.NotEmpty(t, cases)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			// Plain addition depends on the order of these.
			for range max(1, len(c.Values)) {
				assert.Equal(t, c.Sum, sum(c.Values...)) //nolint:testifylint // exact on purpose
				if len(c.Values) > 0 {
					c.Values = append(c.Values[1:], c.Values[0])
				}
			}
			slices.Reverse(c.Values)
			assert.Equal(t, c.Text, fmt.Sprintf("%.*f", c.Decimals, sum(c.Values...)))
		})
	}

	var none ValueSum
	assert.Nil(t, none.known())
	zero := 0.0
	none.Add(&zero)
	require.NotNil(t, none.known())
}

// ownedFixture is a collection with one item of every kind that has been
// counted on one page and not on another.
type ownedFixture struct {
	valueFixture
	house, attic, garage, shelf uuid.UUID
}

// What newOwnedFixture holds that is still owned.
const (
	ownedFixtureItems = 12
	ownedFixtureTotal = 1000 + 250 + 400 + 0 + 75 + 60 + 12.345 + 45.03 + 100.02 + 18900 + 8
)

func newOwnedFixture(t *testing.T) ownedFixture {
	t.Helper()
	ctx := context.Background()
	f := ownedFixture{valueFixture: newValueFixture(t)}
	other := newValueFixture(t)
	other.item("elsewhere", 5000)

	f.house = f.location("house", uuid.Nil)
	f.garage = f.location("garage", f.house)
	f.shelf = f.location("shelf", f.garage)
	f.attic = f.location("attic", uuid.Nil)

	add := func(name string, parent uuid.UUID, set func(*ent.EntityUpdateOne)) uuid.UUID {
		id := f.create(name, f.itemType, parent, uuid.Nil)
		update := tClient.Entity.UpdateOneID(id)
		set(update)
		require.NoError(t, update.Exec(FixtureCtx(ctx)))
		return id
	}
	sold := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)

	add("estimate", f.house, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(1000) })
	add("price", f.garage, func(u *ent.EntityUpdateOne) { u.SetPurchasePrice(250).SetQuantity(6) })
	add("both", f.attic, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(400).SetPurchasePrice(900) })
	add("zero estimate", f.attic, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(0).SetPurchasePrice(900) })
	add("neither", f.attic, func(*ent.EntityUpdateOne) {})
	add("legacy date", f.shelf, func(u *ent.EntityUpdateOne) {
		u.SetPurchasePrice(75).SetSoldDate(time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC))
	})

	archived := add("archived", f.house, func(u *ent.EntityUpdateOne) { u.SetArchived(true).SetEstimatedMarketValue(7000) })
	add("in archived", archived, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(60) })
	soldItem := add("sold", f.garage, func(u *ent.EntityUpdateOne) { u.SetPurchasePrice(1100).SetSoldDate(sold) })
	add("in sold", soldItem, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(12.345) })
	add("given away", f.garage, func(u *ent.EntityUpdateOne) {
		u.SetPurchasePrice(3000).SetGarageDispositionKind("gift").SetGarageDispositionPrecision("unknown")
	})

	box := add("box", f.shelf, func(u *ent.EntityUpdateOne) { u.SetPurchasePrice(45.03) })
	add("in box", box, func(u *ent.EntityUpdateOne) { u.SetPurchasePrice(100.02) })
	inner := f.create("stored elsewhere", f.itemType, box, f.attic)
	require.NoError(t, tClient.Entity.UpdateOneID(inner).SetEstimatedMarketValue(8).Exec(FixtureCtx(ctx)))

	car := add("car", f.garage, func(u *ent.EntityUpdateOne) { u.SetEstimatedMarketValue(18900) })
	f.addToGarage(car)
	return f
}

// Home, Value, Insurance, the statistics and the location pages must give the
// same total and count for the same collection.
func TestOwnedItems_EveryTotalAgrees(t *testing.T) {
	ctx := context.Background()
	f := newOwnedFixture(t)
	same := func(name string, got float64) {
		t.Helper()
		assert.InDelta(t, ownedFixtureTotal, got, 1e-9, name)
	}

	home, err := tRepos.Groups.StatsGroup(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, ownedFixtureItems, home.TotalItems)
	same("home", home.TotalItemPrice)

	coverage, err := tRepos.Entities.Coverage(ctx, f.gid)
	require.NoError(t, err)
	assert.Len(t, coverage.Items, ownedFixtureItems)
	var insurance ValueSum
	for i := range coverage.Items {
		insurance.Add(&coverage.Items[i].Value)
	}
	assert.Equal(t, home.TotalItemPrice, insurance.Float()) //nolint:testifylint // to the last bit

	report, items := f.report()
	assert.Len(t, report.Items, ownedFixtureItems)
	value := Totals(report.Items)
	assert.Equal(t, home.TotalItemPrice, value.Total) //nolint:testifylint // to the last bit
	assert.InDelta(t, 18900, value.Vehicles, 1e-9)
	assert.InDelta(t, ownedFixtureTotal-18900, value.Household, 1e-9)
	assert.InDelta(t, 1000+400+60+12.345+18900+8, value.Estimated, 1e-9)
	for name, source := range map[string]string{"estimate": "estimate", "price": "purchase_price", "both": "estimate", "zero estimate": "estimate", "neither": ""} {
		assert.Equal(t, source, items[name].ValueSource, name)
	}

	overTime, err := tRepos.Groups.StatsPurchasePrice(ctx, f.gid, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, home.TotalItemPrice, overTime.PriceAtEnd) //nolint:testifylint // to the last bit
	assert.Len(t, overTime.Entries, ownedFixtureItems)

	// Every item has a location here, so the two roots hold everything.
	var roots float64
	for _, id := range []uuid.UUID{f.house, f.attic} {
		root, err := tRepos.Entities.GetOneByGroup(ctx, f.gid, id)
		require.NoError(t, err)
		require.NotNil(t, root.TotalPrice)
		roots += *root.TotalPrice
	}
	same("locations", roots)

	byLocation, err := tRepos.Groups.StatsLocationsByPurchasePrice(ctx, f.gid)
	require.NoError(t, err)
	var direct float64
	for _, l := range byLocation {
		direct += l.Total
	}
	same("location statistics", direct)

	isLocation := true
	locations, err := tRepos.Entities.QueryByGroup(ctx, f.gid, EntityQuery{IsLocation: &isLocation, Page: -1, PageSize: -1})
	require.NoError(t, err)
	counts := map[uuid.UUID]int{}
	for _, l := range locations.Items {
		require.NotNil(t, l.ContainedItemCount, l.Name)
		counts[l.ID] = *l.ContainedItemCount
	}
	assert.Equal(t, map[uuid.UUID]int{f.house: 8, f.garage: 6, f.shelf: 3, f.attic: 4}, counts)
	assert.Equal(t, home.TotalItems, counts[f.house]+counts[f.attic])

	// A location's list and its own total are the same figure too.
	for _, id := range []uuid.UUID{f.shelf, f.attic} {
		listed, err := tRepos.Entities.QueryByGroup(ctx, f.gid, EntityQuery{ParentIDs: []uuid.UUID{id}, Page: -1, PageSize: -1})
		require.NoError(t, err)
		own, err := tRepos.Entities.GetOneByGroup(ctx, f.gid, id)
		require.NoError(t, err)
		total, known := OwnedValue(listed.Items)
		assert.Equal(t, *own.TotalPrice, total) //nolint:testifylint // to the last bit
		assert.Equal(t, *own.TotalPriceKnown, known)
	}
}

// gone names the fixture's items that the tree lists and no count includes.
var gone = map[string]bool{"archived": true, "sold": true, "given away": true}

func TestOwnedItems_TreeShowsWhatItCounts(t *testing.T) {
	ctx := context.Background()
	f := newOwnedFixture(t)

	// A child of an overridden item is not where that item is, as its own page
	// says. The tree used to show it there.
	require.NoError(t, tClient.Entity.UpdateOneID(f.create("nested below", f.itemType, f.nested(t, "stored elsewhere"), uuid.Nil)).
		SetPurchasePrice(1).Exec(FixtureCtx(ctx)))

	parent := f.house
	for i := range 12 {
		parent = f.create(fmt.Sprintf("level %d", i), f.itemType, parent, uuid.Nil)
	}
	deep := f.attic
	for i := range 66 {
		deep = f.location(fmt.Sprintf("deep %d", i), deep)
	}
	f.create("at the bottom", f.itemType, deep, uuid.Nil)
	a, b := f.location("loop a", uuid.Nil), f.location("loop b", uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(a).SetParentID(b).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(b).SetParentID(a).Exec(FixtureCtx(ctx)))
	f.create("in the loop", f.itemType, a, uuid.Nil)

	// Naming the place it is in anyway does not take an item out of its box.
	named := f.create("same place by name", f.itemType, f.nested(t, "box"), uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(named).SetLocationID(f.shelf).Exec(FixtureCtx(ctx)))
	// Items inside each other are all in the attic by name. None may vanish.
	c, d := f.create("ring c", f.itemType, uuid.Nil, f.attic), f.create("ring d", f.itemType, uuid.Nil, f.attic)
	require.NoError(t, tClient.Entity.UpdateOneID(c).SetParentID(d).SetLocationID(f.attic).Exec(FixtureCtx(ctx)))
	require.NoError(t, tClient.Entity.UpdateOneID(d).SetParentID(c).SetLocationID(f.attic).Exec(FixtureCtx(ctx)))
	f.create("in ring c", f.itemType, c, f.attic)

	empty := f.location("empty", f.attic)
	history := f.location("history", f.attic)
	for _, name := range []string{"archived only", "sold only"} {
		id := f.create(name+" item", f.itemType, f.location(name, history), uuid.Nil)
		update := tClient.Entity.UpdateOneID(id)
		if name == "archived only" {
			update.SetArchived(true)
		} else {
			update.SetSoldDate(time.Now())
		}
		require.NoError(t, update.Exec(FixtureCtx(ctx)))
	}

	tree, err := tRepos.Entities.Tree(ctx, f.gid, TreeQuery{WithItems: true})
	require.NoError(t, err)
	parents := map[string]string{}
	var walk func(node *TreeItem, parent string) int
	walk = func(node *TreeItem, parent string) int {
		_, dup := parents[node.Name]
		assert.False(t, dup, "%s is listed twice", node.Name)
		parents[node.Name] = parent
		owned := 0
		for _, child := range node.Children {
			owned += walk(child, node.Name)
		}
		if node.Type == "item" {
			assert.Nil(t, node.ContainedItemCount, node.Name)
			if !gone[node.Name] && node.Name != "archived only item" && node.Name != "sold only item" {
				owned++
			}
			return owned
		}
		require.NotNil(t, node.ContainedItemCount, node.Name)
		assert.Equal(t, owned, *node.ContainedItemCount, node.Name)
		return owned
	}
	total := 0
	for i := range tree {
		total += walk(&tree[i], "")
	}
	assert.Equal(t, ownedFixtureItems+1+12+1+4, total)
	assert.Equal(t, "attic", parents["stored elsewhere"])
	assert.Equal(t, "shelf", parents["nested below"])
	assert.Equal(t, "box", parents["in box"])
	assert.Equal(t, "box", parents["same place by name"])
	assert.Equal(t, "attic", parents["ring c"])
	assert.Equal(t, "attic", parents["ring d"])
	assert.Equal(t, "ring c", parents["in ring c"])
	assert.Equal(t, "level 10", parents["level 11"])
	assert.Equal(t, "deep 65", parents["at the bottom"])
	assert.Equal(t, "garage", parents["given away"], "items that are gone stay reachable")
	assert.NotContains(t, parents, "loop a")

	without, err := tRepos.Entities.Tree(ctx, f.gid, TreeQuery{})
	require.NoError(t, err)
	listed := map[uuid.UUID]bool{}
	var check func(*TreeItem, bool) bool
	check = func(node *TreeItem, summary bool) bool {
		if node.Type == "item" {
			assert.False(t, summary)
			assert.Nil(t, node.HasListedItems)
			return true
		}
		has := false
		for _, child := range node.Children {
			has = check(child, summary) || has
		}
		if summary {
			require.Contains(t, listed, node.ID)
			has = listed[node.ID]
			delete(listed, node.ID)
		} else {
			listed[node.ID] = has
		}
		require.NotNil(t, node.HasListedItems)
		assert.Equal(t, has, *node.HasListedItems, node.Name)
		return has
	}
	for i := range tree {
		check(&tree[i], false)
	}
	assert.True(t, listed[history])
	assert.False(t, listed[empty])
	for i := range without {
		check(&without[i], true)
	}
	assert.Empty(t, listed)
	require.Len(t, without, 2)
	assert.Equal(t, "house", without[1].Name)
	assert.Equal(t, 8+1+12+1, *without[1].ContainedItemCount)
}

// Old data can have a location inside an item, with a location of its own.
func TestOwnedItems_LocationWithAnOverride(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	a, b := f.location("room a", uuid.Nil), f.location("room b", uuid.Nil)
	box := f.create("box", f.itemType, a, uuid.Nil)
	drawer := f.location("drawer", uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(drawer).SetParentID(box).SetLocationID(b).Exec(FixtureCtx(ctx)))
	cable := f.create("cable", f.itemType, drawer, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(cable).SetPurchasePrice(25).Exec(FixtureCtx(ctx)))

	report, items := f.report()
	assert.Equal(t, &drawer, items["cable"].LocationID)
	for _, l := range report.Locations {
		if l.ID == drawer {
			assert.Equal(t, &b, l.ParentID, "Value")
		}
	}
	for id, want := range map[uuid.UUID]float64{a: 0, b: 25} {
		room, err := tRepos.Entities.GetOneByGroup(ctx, f.gid, id)
		require.NoError(t, err)
		require.NotNil(t, room.TotalPrice)
		assert.InDelta(t, want, *room.TotalPrice, 1e-9, room.Name)
	}
	counts, err := tRepos.Entities.ownedItemCounts(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]int{a: 1, b: 1, drawer: 1}, counts)
}

func (f ownedFixture) nested(t *testing.T, name string) uuid.UUID {
	t.Helper()
	_, items := f.report()
	require.Contains(t, items, name)
	return items[name].ID
}

func TestValueReport_Vehicles(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	marked := true
	parent, err := tRepos.Tags.Create(ctx, f.gid, TagCreate{Name: "vehicles"})
	require.NoError(t, err)
	_, err = tRepos.Tags.UpdateByGroup(ctx, f.gid, TagUpdate{ID: parent.ID, Name: "vehicles", IsVehicle: &marked})
	require.NoError(t, err)
	child, err := tRepos.Tags.Create(ctx, f.gid, TagCreate{Name: "boats", ParentID: parent.ID})
	require.NoError(t, err)

	canoe := f.item("canoe", 800)
	require.NoError(t, tClient.Entity.UpdateOneID(canoe).AddTagIDs(child.ID).Exec(FixtureCtx(ctx)))
	car := f.item("car", 18900)
	f.addToGarage(car)
	f.item("sofa", 100)

	report, items := f.report()
	assert.True(t, items["canoe"].IsVehicle, "tagged, without Garage")
	assert.True(t, items["car"].IsVehicle, "in Garage, without a tag")
	assert.False(t, items["sofa"].IsVehicle)
	totals := Totals(report.Items)
	assert.InDelta(t, 19700, totals.Vehicles, 1e-9)
	assert.InDelta(t, 100, totals.Household, 1e-9)
}

// Points recorded before purchase prices were included keep their figures.
func TestValueRecordMonthly_ChangeOfRule(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	old := func(date string, total float64) {
		require.NoError(t, tClient.ValueSnapshot.Create().SetGroupID(f.gid).SetDate(date).SetTotal(total).
			SetHousehold(total).SetEstimated(total).SetItemCount(2).SetAutomatic(true).Exec(ctx))
	}
	record := func(month time.Month, day int) {
		require.NoError(t, tRepos.Value.RecordMonthly(ctx, f.gid, time.Date(2026, month, day, 12, 0, 0, 0, time.UTC)))
	}
	old("2026-01-31", 90)
	old("2026-02-10", 100)
	require.NoError(t, tRepos.Value.ImportSnapshot(ctx, f.gid, ValueSnapshot{Date: "2025-12-31", Total: 70, ItemCount: 1}))
	f.item("estimated", 100)
	priced := f.create("priced", f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(priced).SetPurchasePrice(40).Exec(FixtureCtx(ctx)))

	type point struct {
		date, basis string
		total       float64
	}
	points := func() (out []point) {
		for _, h := range f.history() {
			out = append(out, point{h.Date, h.Basis, h.Total})
		}
		return out
	}
	before := []point{{"2025-12-31", "imported", 70}, {"2026-01-31", "estimates", 90}, {"2026-02-10", "estimates", 100}}

	record(time.February, 10)
	assert.Equal(t, before, points(), "an old point dated today is left alone")
	record(time.February, 11)
	assert.Equal(t, append(before, point{"2026-02-11", "value", 140}), points())
	record(time.February, 12)
	assert.Equal(t, append(before, point{"2026-02-12", "value", 140}), points(), "only the new point moves")
	record(time.March, 1)
	assert.Equal(t, append(before, point{"2026-02-12", "value", 140}, point{"2026-03-01", "value", 140}), points())

	last := f.history()[4]
	require.NotNil(t, last.Estimated)
	assert.InDelta(t, 100, *last.Estimated, 1e-9)
	assert.Nil(t, f.history()[0].Estimated)
}

func TestValueReport_PriceHasNoEstimateDate(t *testing.T) {
	f := newValueFixture(t)
	id := f.create("priced", f.itemType, uuid.Nil, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(id).SetPurchasePrice(40).
		SetEstimatedMarketValueDate(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)).Exec(FixtureCtx(context.Background())))
	_, items := f.report()
	assert.Equal(t, types.Date(time.Time{}), items["priced"].AsOf)
}

func TestOwnedItems_NothingOwnedIsAnEmptyList(t *testing.T) {
	ctx := context.Background()
	f := newValueFixture(t)
	byLocation, err := tRepos.Groups.StatsLocationsByPurchasePrice(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, []TotalsByOrganizer{}, byLocation)
	byTag, err := tRepos.Groups.StatsTagsByPurchasePrice(ctx, f.gid)
	require.NoError(t, err)
	assert.Equal(t, []TotalsByOrganizer{}, byTag)
}

func TestMatchingValueAcrossPages(t *testing.T) {
	ctx := context.Background()
	f := newOwnedFixture(t)
	for _, location := range []uuid.UUID{f.house, f.attic, f.garage, f.shelf} {
		q := EntityQuery{ParentIDs: []uuid.UUID{location}, Page: 1, PageSize: 500, IncludeArchived: true}
		all, err := tRepos.Entities.QueryByGroup(ctx, f.gid, q)
		require.NoError(t, err)
		want, known := OwnedValue(all.Items)
		for _, size := range []int{1, 500} {
			q.PageSize = size
			q.Page = 2
			got, ok, err := tRepos.Entities.MatchingValue(ctx, f.gid, q)
			require.NoError(t, err)
			assert.Equal(t, known, ok)
			assert.InDelta(t, want, got, 1e-9)
		}
	}
	room := f.location("free", uuid.Nil)
	f.create("unknown", f.itemType, room, uuid.Nil)
	id := f.create("zero", f.itemType, room, uuid.Nil)
	require.NoError(t, tClient.Entity.UpdateOneID(id).SetGaragePurchasePriceKnown(true).Exec(FixtureCtx(ctx)))
	q := EntityQuery{ParentIDs: []uuid.UUID{room}, Page: 1, PageSize: 1, OrderBy: "knownPurchasePrice"}
	got, known, err := tRepos.Entities.MatchingValue(ctx, f.gid, q)
	require.NoError(t, err)
	assert.True(t, known)
	assert.Zero(t, got)
	first, err := tRepos.Entities.QueryByGroup(ctx, f.gid, q)
	require.NoError(t, err)
	require.Len(t, first.Items, 1)
	assert.Equal(t, id, first.Items[0].ID)
}
