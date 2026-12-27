package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// queryNames returns the names matched by q, in order.
func queryNames(t *testing.T, q EntityQuery) []string {
	t.Helper()
	q.Page, q.PageSize = -1, -1
	res, err := tRepos.Entities.QueryByGroup(context.Background(), tGroup.ID, q)
	require.NoError(t, err)
	return lo.Map(res.Items, func(e EntitySummary, _ int) string { return e.Name })
}

func TestEntityQuery_Insured(t *testing.T) {
	insured := useSearchableItem(t, "Insuredfilter yes", func(u *EntityUpdate) { u.Insured = true })
	uninsured := useSearchableItem(t, "Insuredfilter no", func(u *EntityUpdate) {})

	all := searchIDs(t, EntityQuery{Search: "Insuredfilter"})
	assert.True(t, all[insured.ID])
	assert.True(t, all[uninsured.ID])

	only := searchIDs(t, EntityQuery{Search: "Insuredfilter", Insured: lo.ToPtr(true)})
	assert.Equal(t, map[uuid.UUID]bool{insured.ID: true}, only)

	without := searchIDs(t, EntityQuery{Search: "Insuredfilter", Insured: lo.ToPtr(false)})
	assert.Equal(t, map[uuid.UUID]bool{uninsured.ID: true}, without)
}

func TestEntityQuery_NameOrderIgnoresCaseAndCountsBefore(t *testing.T) {
	for _, name := range []string{"Zzorder cherry", "zzorder Banana", "ZZORDER apple", "zzorder date"} {
		useSearchableItem(t, name, nil)
	}
	q := EntityQuery{Search: "zzorder", OrderBy: "name"}

	assert.Equal(t,
		[]string{"ZZORDER apple", "zzorder Banana", "Zzorder cherry", "zzorder date"},
		queryNames(t, q))

	q.OrderDirection = "desc"
	assert.Equal(t,
		[]string{"zzorder date", "Zzorder cherry", "zzorder Banana", "ZZORDER apple"},
		queryNames(t, q))

	// NameBefore narrows the search result, ignoring the case of both sides.
	q.OrderDirection = "asc"
	q.NameBefore = "ZZorder C"
	assert.Equal(t, []string{"ZZORDER apple", "zzorder Banana"}, queryNames(t, q))

	q.PageSize, q.Page = 1, 1
	res, err := tRepos.Entities.QueryByGroup(context.Background(), tGroup.ID, q)
	require.NoError(t, err)
	assert.Equal(t, 2, res.Total, "total is the position of the first name at or after NameBefore")
}

func TestTagRepository_GetAll_ItemCount(t *testing.T) {
	ctx := context.Background()
	newTag := func(parent uuid.UUID) TagOut {
		data := tagFactory()
		data.ParentID = parent
		tg, err := tRepos.Tags.Create(ctx, tGroup.ID, data)
		require.NoError(t, err)
		t.Cleanup(func() { _ = tRepos.Tags.DeleteByGroup(context.Background(), tGroup.ID, tg.ID) })
		return tg
	}
	parent := newTag(uuid.Nil)
	child := newTag(parent.ID)
	unused := newTag(uuid.Nil)

	useSearchableItem(t, "Tagcount both", func(u *EntityUpdate) {
		u.TagIDs = []uuid.UUID{parent.ID, child.ID}
	})
	useSearchableItem(t, "Tagcount child, none left", func(u *EntityUpdate) {
		u.TagIDs = []uuid.UUID{child.ID}
		u.Quantity = 0
	})
	useSearchableItem(t, "Tagcount archived", func(u *EntityUpdate) {
		u.TagIDs = []uuid.UUID{child.ID}
		u.Archived = true
	})

	tags, err := tRepos.Tags.GetAll(ctx, tGroup.ID)
	require.NoError(t, err)
	counts := lo.SliceToMap(tags, func(tg TagSummary) (uuid.UUID, int) { return tg.ID, tg.ItemCount })

	assert.Equal(t, 2, counts[parent.ID], "distinct items in the subtree, whatever their quantity")
	assert.Equal(t, 2, counts[child.ID])
	assert.Zero(t, counts[unused.ID])
}
