package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSearchIndexProgressAPI(t *testing.T) {
	o := newMCPOwner(t)
	const path = "/groups/statistics/search-index"
	require.Equal(t, http.StatusUnauthorized, o.rest(http.MethodGet, path, "", nil).Code)
	res := o.rest(http.MethodGet, path, o.token, nil)
	require.Equal(t, http.StatusOK, res.Code)
	var status search.IndexProgress
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &status))
	require.False(t, status.Enabled)
	installSearchFixtureMigrations(t, o)
	ctx := context.Background()
	other, err := o.a.repos.Groups.GroupCreate(ctx, "Other household", uuid.Nil)
	require.NoError(t, err)
	et, err := o.a.repos.EntityTypes.GetDefault(ctx, other.ID, false)
	require.NoError(t, err)
	_, err = o.a.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Private item", EntityTypeID: et.ID})
	require.NoError(t, err)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Input []string }
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(strings.Join(req.Input, " "), "Private item") {
			http.Error(w, "synthetic foreign provider error", http.StatusForbidden)
			return
		}
		out := make([]map[string]any, len(req.Input))
		for i := range req.Input {
			out[i] = map[string]any{"index": i, "embedding": []float32{1, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer mock.Close()
	engine, err := search.NewEmbeddingEngine(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL, Model: "test", Dimensions: 2, Experimental: true}, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "mem://"}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	// The continuous worker can legitimately transition while we poll. Wait for
	// our collection's successful pass and another collection's failure, so
	// the query-parameter test below compares a stable, scoped snapshot.
	require.Eventually(t, func() bool {
		foreign, err := engine.Progress(ctx, other.ID)
		return err == nil && foreign.Text.Worker != nil && foreign.Text.Worker.State == "blocked" && foreign.Text.Worker.Failure == "provider_access"
	}, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool {
		res = o.rest(http.MethodGet, path, o.token, nil)
		status = search.IndexProgress{}
		return res.Code == http.StatusOK && json.Unmarshal(res.Body.Bytes(), &status) == nil && status.Text.Ready && status.Text.Worker != nil && status.Text.Worker.State == "idle" && status.Text.Worker.LastSuccessAt != nil
	}, 5*time.Second, 10*time.Millisecond)
	require.True(t, status.Enabled)
	require.True(t, status.Experimental)
	require.Positive(t, status.Text.Total)
	require.Equal(t, status.Text.Total, status.Text.Indexed)
	require.False(t, status.Photos.Enabled)
	require.Nil(t, status.Photos.Worker)
	require.Empty(t, status.Text.Worker.Failure)
	require.Nil(t, status.Text.Worker.NextRetryAt)
	require.NotContains(t, res.Body.String(), "synthetic foreign provider error")
	// Unknown collection must not be accepted as a query parameter; authorized
	// collection identity comes from auth middleware, never the request body.
	res = o.rest(http.MethodGet, path+"?groupId="+other.ID.String(), o.token, nil)
	require.Equal(t, http.StatusOK, res.Code)
	var scoped search.IndexProgress
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &scoped))
	require.Equal(t, status, scoped)
}
