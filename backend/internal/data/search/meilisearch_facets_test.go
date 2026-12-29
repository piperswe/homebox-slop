package search

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/meilisearch/meilisearch-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestMeilisearchExactFacets(t *testing.T) {
	ctx := t.Context()
	db := newTestEntClient(t)
	engine := &MeilisearchEngine{facets: NewDatabaseEngine(db)}
	local := db.Group.Create().SetName("Local").SaveX(ctx)
	foreign := db.Group.Create().SetName("Foreign").SaveX(ctx)
	localType := db.EntityType.Create().SetName("Item").SetGroup(local).SaveX(ctx)
	foreignType := db.EntityType.Create().SetName("Item").SetGroup(foreign).SaveX(ctx)
	newTag := func(name string) *ent.Tag {
		return db.Tag.Create().SetName(name).SetGroup(local).SaveX(ctx)
	}
	newField := func(value string) *ent.EntityField {
		return db.EntityField.Create().SetName("Finish").SetType("text").SetTextValue(value).SaveX(ctx)
	}
	busy, sparse := newTag("Zeta Midpoint"), newTag("Alpha Midpoint")
	foreignOnly := newTag("Other Midpoint")
	db.Entity.Create().SetName("Foreign item").SetGroup(foreign).SetEntityType(foreignType).
		AddTag(sparse, foreignOnly).AddFields(newField("Foreign Midpoint")).SaveX(ctx)
	db.Entity.Create().SetName("Local item one").SetGroup(local).SetEntityType(localType).
		AddTag(busy, sparse).AddFields(newField("Zeta Midpoint"), newField("Zeta Midpoint"), newField("Alpha Midpoint")).SaveX(ctx)
	db.Entity.Create().SetName("Local item two").SetGroup(local).SetEntityType(localType).
		AddTag(busy).AddFields(newField("Zeta Midpoint")).SaveX(ctx)

	for i := range 101 {
		name := fmt.Sprintf("Value %03d", i)
		db.Entity.Create().SetName(name).SetGroup(local).SetEntityType(localType).
			AddTag(newTag(name)).AddFields(newField(name)).SaveX(ctx)
	}
	tags, err := engine.SearchTags(ctx, local.ID, "  PoInT ")
	require.NoError(t, err)
	require.Equal(t, []TagFacet{{Name: busy.Name, Count: 2}, {Name: sparse.Name, Count: 1}}, tags)
	tags, err = engine.SearchTags(ctx, local.ID, "")
	require.NoError(t, err)
	require.Len(t, tags, 103)

	values, err := engine.SearchFieldValues(ctx, local.ID, "Finish", "  PoInT ")
	require.NoError(t, err)
	require.Equal(t, []FieldFacet{{Value: "Zeta Midpoint", Count: 2}, {Value: "Alpha Midpoint", Count: 1}}, values)
	all, err := engine.FieldFacets(ctx, local.ID)
	require.NoError(t, err)
	require.Len(t, all["Finish"], 103)
	require.Contains(t, all["Finish"], FieldFacet{Value: "Zeta Midpoint", Count: 2})
	otherTags, err := engine.SearchTags(ctx, foreign.ID, "")
	require.NoError(t, err)
	require.Empty(t, otherTags)

	for _, name := range []string{"Finish 50% gloss", "Finish 50a gloss", "Finish A_B gloss", "Finish AxB gloss", `Finish A\B gloss`} {
		db.Entity.Create().SetName(name).SetGroup(local).SetEntityType(localType).
			AddTag(newTag(name)).AddFields(newField(name)).SaveX(ctx)
	}
	for _, query := range []string{"50%", "A_B", `A\B`} {
		expected := "Finish " + query + " gloss"
		tags, err := engine.SearchTags(ctx, local.ID, query)
		require.NoError(t, err)
		require.Equal(t, []TagFacet{{Name: expected, Count: 1}}, tags)
		values, err := engine.SearchFieldValues(ctx, local.ID, "Finish", query)
		require.NoError(t, err)
		require.Equal(t, []FieldFacet{{Value: expected, Count: 1}}, values)
	}
}

func TestMeilisearchDocumentPreservesDifferentValuesForOneField(t *testing.T) {
	row := &ent.Entity{Edges: ent.EntityEdges{Fields: []*ent.EntityField{
		{Name: "Finish", TextValue: "Red"},
		{Name: "Finish", TextValue: "Blue"},
		{Name: "Finish", TextValue: "Red"},
		{Name: "Empty"},
	}}}
	doc := buildMeiliDocument(row)
	require.Equal(t, map[string][]string{"Finish": {"Red", "Blue"}}, doc.FieldFacets)
	require.Len(t, doc.Fields, 3)
}

func TestMeilisearchKeepsSettingsAndHitLimitInSync(t *testing.T) {
	const limit = 2500
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/indexes":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":1}`))
		case "/tasks/1":
			_, _ = w.Write([]byte(`{"status":"failed","error":{"code":"index_already_exists","message":"fixture exists"}}`))
		case "/indexes/fixtures/settings":
			var settings meilisearch.Settings
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&settings))
			if assert.NotNil(t, settings.Pagination) {
				assert.EqualValues(t, limit, settings.Pagination.MaxTotalHits)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":2}`))
		case "/tasks/2":
			_, _ = w.Write([]byte(`{"status":"succeeded"}`))
		case "/indexes/fixtures/search":
			var request meilisearch.SearchRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			assert.EqualValues(t, limit, request.Limit)
			_, _ = w.Write([]byte(`{"hits":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := meilisearch.New(server.URL)
	engine := &MeilisearchEngine{client: client, index: client.Index("fixtures"), maxHits: limit}
	require.NoError(t, engine.ensureIndex(t.Context(), "fixtures"))
	_, err := engine.Predicate(t.Context(), uuid.New(), "fixture")
	require.NoError(t, err)
}

func TestMeilisearchCanceledTasksFail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/indexes":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":1}`))
		case "/tasks/1":
			_, _ = w.Write([]byte(`{"status":"canceled"}`))
		default:
			t.Errorf("canceled index should not send %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := meilisearch.New(server.URL)
	engine := &MeilisearchEngine{client: client, index: client.Index("fixtures")}
	require.ErrorContains(t, engine.ensureIndex(t.Context(), "fixtures"), "meilisearch create index: task canceled")
	require.ErrorContains(t, engine.waitForTask(t.Context(), &meilisearch.TaskInfo{TaskUID: 1}, "add documents"),
		"meilisearch add documents: task canceled")
}

func TestMeilisearchRejectsInvalidMaxHitsBeforeConnecting(t *testing.T) {
	for _, limit := range []int64{-1, 0, 10001} {
		_, err := NewMeilisearchEngine(config.MeilisearchConf{Host: "http://127.0.0.1:1", MaxHits: limit}, nil, nil)
		require.ErrorContains(t, err, "max_hits must be between 1 and 10000")
	}
	for _, limit := range []int64{1, 1000, 10000} {
		require.NoError(t, (config.MeilisearchConf{Host: "https://example.test", MaxHits: limit}).Validate())
	}
}
