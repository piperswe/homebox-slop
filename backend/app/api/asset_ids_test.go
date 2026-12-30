package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestAssetIDQueriesAndClear(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	room := o.location("Asset test room", uuid.Nil)
	first := o.item("Alpha asset fixture", room)
	second := o.item("Beta asset fixture", room)
	asset := o.entity(first).AssetID
	require.Positive(t, asset)
	require.NoError(t, o.a.db.Entity.UpdateOneID(second).SetAssetID(int64(asset)).Exec(repo.FixtureCtx(ctx)))

	request := func(method, path string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+o.token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		o.r.ServeHTTP(rec, req)
		return rec
	}
	query := func(path string) repo.PaginationResult[repo.EntitySummary] {
		t.Helper()
		rec := request(http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var result repo.PaginationResult[repo.EntitySummary]
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		return result
	}
	base := "/api/v1/entities?parentIds=" + room.String()
	bad := request(http.MethodGet, base+"&q="+url.QueryEscape("#000-000"), nil)
	require.Equal(t, http.StatusBadRequest, bad.Code, bad.Body.String())
	require.Len(t, query(base+"&q="+url.QueryEscape("#"+asset.String())).Items, 2)
	require.Len(t, query(base).Items, 2)
	assetPath := "/api/v1/assets/" + asset.String()
	for _, malformed := range []string{"-123", "123-", "12--3", "not-an-id"} {
		rec := request(http.MethodGet, "/api/v1/assets/"+malformed, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	for _, params := range []string{"?page=2", "?pageSize=1", "?page=1&pageSize=-2", "?page=-2&pageSize=1", "?page=2147483647&pageSize=3"} {
		rec := request(http.MethodGet, assetPath+params, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	require.Len(t, query(assetPath+"?page=-1&pageSize=-1").Items, 2)
	page := query(assetPath + "?page=2&pageSize=1")
	require.Equal(t, 2, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, second, page.Items[0].ID)
	all := query(assetPath + "?page=2&pageSize=-1")
	require.Equal(t, 2, all.Total)
	require.Equal(t, -1, all.Page)
	require.Len(t, all.Items, 2)
	require.Empty(t, query("/api/v1/assets/000-000").Items)

	update, err := o.entity(first).AsUpdate()
	require.NoError(t, err)
	update.AssetID = 0
	payload, err := json.Marshal(update)
	require.NoError(t, err)
	rec := request(http.MethodPut, "/api/v1/entities/"+first.String(), payload)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	row, err := o.a.db.Entity.Get(ctx, first)
	require.NoError(t, err)
	require.Zero(t, row.AssetID)
}
