package main

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestInventorySelectionAndPaging(t *testing.T) {
	o := newContactOwner(t)
	room := o.location("Room", uuid.Nil)
	first := o.item("Cable", room)
	typ := o.entity(first).EntityType.ID
	for range 5 {
		builders := make([]*ent.EntityCreate, 51)
		for i := range builders {
			builders[i] = o.a.db.Entity.Create().SetGroupID(o.gid).SetEntityTypeID(typ).SetParentID(room).SetName("Cable").SetQuantity(1)
		}
		require.NoError(t, o.a.db.Entity.CreateBulk(builders...).Exec(repo.FixtureCtx(t.Context())))
	}
	var listed repo.EntityListResult
	o.get("/entities", &listed)
	require.Len(t, listed.Items, 50)
	require.Equal(t, 256, listed.Total)
	var ids, rest repo.EntityIDPage
	o.get("/entities/ids?pageSize=250&orderBy=quantity", &ids)
	o.get("/entities/ids?pageSize=250&orderBy=quantity&page=2", &rest)
	require.Len(t, ids.IDs, 250)
	require.Len(t, rest.IDs, 6)
	var matches []repo.EntitySelection
	o.get("/entities/selection?orderBy=quantity", &matches)
	require.Len(t, matches, 256)
	for i, id := range append(ids.IDs, rest.IDs...) {
		require.Equal(t, id, matches[i].ID)
		require.False(t, matches[i].IsLocation)
	}
	o.get("/entities/selection?isLocation=true", &matches)
	require.Contains(t, matches, repo.EntitySelection{ID: room, IsLocation: true})
	o.get("/entities/selection?q=Cable&exclude="+first.String(), &matches)
	require.Len(t, matches, 255)
	for _, m := range matches {
		require.NotEqual(t, first, m.ID)
	}
	for _, path := range []string{"/entities?pageSize=501", "/entities?page=0", "/entities/selection?exclude=bad", "/entities/selection?tags=bad", "/entities/ids?fields=no", "/entities/selection?insured=bad", "/entities/selection?typo=true", "/entities/selection?q=%ZZ"} {
		require.Equal(t, http.StatusBadRequest, o.rest(http.MethodGet, path, o.token, nil).Code, path)
	}
}

func TestDashboardCacheAfterCommit(t *testing.T) {
	o := newContactOwner(t)
	room := o.location("Shelf", uuid.Nil)
	id := o.item("Book", room)
	o.a.repos.Groups.EnableStatsCache()
	var stats repo.GroupStatistics
	o.get("/groups/statistics", &stats)
	require.Equal(t, 1, stats.TotalItems)
	tx, err := o.a.db.Tx(t.Context())
	require.NoError(t, err)
	require.NoError(t, tx.Entity.UpdateOneID(id).SetArchived(true).Exec(t.Context()))
	require.NoError(t, tx.Commit())
	o.get("/groups/statistics", &stats)
	require.Zero(t, stats.TotalItems)
}
