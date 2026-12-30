package repo

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"

	"entgo.io/ent/dialect/sql"
)

// names returns every page of a listing, joined.
func (env testEnv) names(t *testing.T, q EntityQuery, pageSize int) []string {
	t.Helper()
	var names []string
	seen := map[uuid.UUID]bool{}
	for page := 1; ; page++ {
		q.Page, q.PageSize = page, pageSize
		res, err := env.repos.Entities.QueryByGroup(context.Background(), env.group.ID, q)
		require.NoError(t, err)
		if len(res.Items) == 0 {
			require.Len(t, names, res.Total)
			return names
		}
		for _, item := range res.Items {
			require.False(t, seen[item.ID], "%s is on two pages", item.Name)
			seen[item.ID] = true
			names = append(names, item.Name)
		}
	}
}

func TestEntityQuery_NaturalNameOrder(t *testing.T) {
	sorted := []string{
		"natural 5 x 9", "natural 5 x 10", "natural 12 x 2",
		"natural box", "Natural box 1", "natural box 02", "natural box 2", "natural box 2a", "Natural Box 10", "natural box 100",
		"natural serial 99999999999999999999", "natural serial 100000000000000000000", "natural serial 1234567890123456789012345",
		"natural zip",
	}
	onBothDialects(t, func(t *testing.T, env testEnv) {
		shuffled := slices.Clone(sorted)
		slices.Reverse(shuffled)
		for _, name := range append(shuffled, "natural box 2") {
			item := env.item(t, name)
			t.Cleanup(func() { _ = env.client.Entity.DeleteOneID(item.ID).Exec(context.Background()) })
		}
		items, err := env.repos.EntityTypes.GetDefault(context.Background(), env.group.ID, false)
		require.NoError(t, err)
		q := EntityQuery{Search: "natural", OrderBy: "name", EntityTypeIDs: []uuid.UUID{items.ID}}

		all := env.names(t, q, 3)
		// "02" and "2" are the same number, so the text decides, and then the ID.
		want := slices.Insert(slices.Clone(sorted), slices.Index(sorted, "natural box 2"), "natural box 2")
		assert.Equal(t, want, all)

		q.OrderDirection = "desc"
		slices.Reverse(want)
		assert.Equal(t, want, env.names(t, q, 3))
		slices.Reverse(want)

		// The A–Z jump counts what comes before a value to find its page.
		q.OrderDirection = "asc"
		for _, name := range sorted {
			before := q
			before.NameBefore, before.Page, before.PageSize = name, 1, 1
			res, err := env.repos.Entities.QueryByGroup(context.Background(), env.group.ID, before)
			require.NoError(t, err)
			assert.Equal(t, slices.Index(want, name), res.Total, "names before %q", name)
		}
	})
}

// Both databases have to build the key that the tree and the tag list use.
func TestNaturalKeyIsTheSameInSQL(t *testing.T) {
	names := []string{
		"Plain", "Box 2", "Box 010", "000", "M8x20 (4)", "Kabel 1.25 m", "7", "a0b00c", `back\1slash 5`, "it's 3",
		"n 12345678901234567890", "n 001234567890123456789012345",
	}
	onBothDialects(t, func(t *testing.T, env testEnv) {
		ctx := context.Background()
		for _, name := range names {
			item := env.location(t, name)
			same, err := env.client.Entity.Query().Where(entity.ID(item.ID), func(s *sql.Selector) {
				s.Where(sql.P(func(b *sql.Builder) {
					writeNaturalKey(b, nameColumn(s.C(entity.FieldName)))
					b.WriteString(" = ").Arg(textutils.NaturalKey(name))
				}))
			}).Exist(ctx)
			require.NoError(t, err)
			assert.True(t, same, name)
			require.NoError(t, env.client.Entity.DeleteOneID(item.ID).Exec(ctx))
		}
	})
}

func TestNaturalOrderOfPlacesAndTags(t *testing.T) {
	onBothDialects(t, func(t *testing.T, env testEnv) {
		ctx := context.Background()
		for _, name := range []string{"Zznat shelf 10", "zznat shelf 2", "Zznat shelf 1"} {
			location := env.location(t, name)
			t.Cleanup(func() { _ = env.client.Entity.DeleteOneID(location.ID).Exec(ctx) })
			child, err := env.repos.Entities.Create(ctx, env.group.ID, EntityCreate{
				Name: "zznat inside " + name, ParentID: location.ID,
				EntityTypeID: lo.Must(env.repos.EntityTypes.GetDefault(ctx, env.group.ID, false)).ID,
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = env.client.Entity.DeleteOneID(child.ID).Exec(ctx) })
			tag, err := env.repos.Tags.Create(ctx, env.group.ID, TagCreate{Name: name})
			require.NoError(t, err)
			t.Cleanup(func() { _ = env.repos.Tags.DeleteByGroup(ctx, env.group.ID, tag.ID) })
		}
		want := []string{"Zznat shelf 1", "zznat shelf 2", "Zznat shelf 10"}
		ours := func(name string, _ int) bool { return slices.Contains(want, name) }

		tree, err := env.repos.Entities.Tree(ctx, env.group.ID, TreeQuery{})
		require.NoError(t, err)
		assert.Equal(t, want, lo.Filter(lo.Map(tree, func(n TreeItem, _ int) string { return n.Name }), ours))

		places, err := env.repos.Entities.GetAllContainers(ctx, env.group.ID, ContainerQuery{})
		require.NoError(t, err)
		assert.Equal(t, want, lo.Filter(lo.Map(places, func(n EntityOutCount, _ int) string { return n.Name }), ours))

		tags, err := env.repos.Tags.GetAll(ctx, env.group.ID)
		require.NoError(t, err)
		assert.Equal(t, want, lo.Filter(lo.Map(tags, func(n TagSummary, _ int) string { return n.Name }), ours))

		q := EntityQuery{Search: "zznat inside", OrderBy: "location"}
		assert.Equal(t, []string{"zznat inside Zznat shelf 1", "zznat inside zznat shelf 2", "zznat inside Zznat shelf 10"}, env.names(t, q, 2))
		q.OrderDirection = "desc"
		assert.Equal(t, []string{"zznat inside Zznat shelf 10", "zznat inside zznat shelf 2", "zznat inside Zznat shelf 1"}, env.names(t, q, 2))
	})
}
