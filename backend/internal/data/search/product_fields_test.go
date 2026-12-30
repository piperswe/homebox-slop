package search

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func searchIDs(t *testing.T, db *ent.Client, g *ent.Group, query string) []string {
	t.Helper()
	ctx := context.Background()
	pred, err := NewDatabaseEngine(db).Predicate(ctx, g.ID, query)
	require.NoError(t, err)
	require.NotNil(t, pred)
	rows, err := db.Entity.Query().Where(entity.HasGroupWith(group.ID(g.ID)), pred).All(ctx)
	require.NoError(t, err)
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

func assertFindsNewFields(t *testing.T, db *ent.Client) {
	t.Helper()
	ctx := context.Background()
	g, et := newTestFixture(t, db)
	_, err := db.Entity.Create().SetName("Dock").SetAiDescription("A Thunderbolt docking station").
		SetProductBarcode("036000291452").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	_, err = db.Entity.Create().SetName("Lamp").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	assert.Equal(t, []string{"Dock"}, searchIDs(t, db, g, "thunderbolt"))
	assert.Equal(t, []string{"Dock"}, searchIDs(t, db, g, "036000291452"))
	assert.Empty(t, searchIDs(t, db, g, "4006381333931"))

	// The stored fold follows the value: a new text is found, a cleared one is not.
	require.NoError(t, db.Entity.Update().Where(entity.HasGroupWith(group.ID(g.ID)), entity.Name("Dock")).
		SetAiDescription("A USB hub").SetProductBarcode("").Exec(ctx))
	assert.Empty(t, searchIDs(t, db, g, "thunderbolt"))
	assert.Empty(t, searchIDs(t, db, g, "036000291452"))
	assert.Equal(t, []string{"Dock"}, searchIDs(t, db, g, "hub"))
}

func TestSearch_FindsAIDescription(t *testing.T) {
	assertFindsNewFields(t, openMigratedTestDB(t))
}

func TestSearch_FindsAIDescriptionPostgres(t *testing.T) {
	assertFindsNewFields(t, newTestPostgresClient(t))
}

func TestBarcodeCandidates(t *testing.T) {
	const code = "036000291452"
	for _, query := range []string{
		"manual 036000291452",
		"manual 0360-0029-1452",
		"manual 0360 0029 1452",
		"manual 2024 0360 0029 1452",
		"manual 0360 0029 1452 2024",
		"manual 0360\t0029\u00a01452",
		"manual 0036000291452",
		`"036000291452" manual`,
		"0360 0029 1452",
	} {
		assert.Contains(t, barcodeCandidates(query), code, "query %q", query)
	}
	for _, query := range []string{
		"manual",
		"manual 036000291453",
		"0360 0029 x 1452",
		"0360/0029/1452",
		"12345",
		"",
	} {
		assert.NotContains(t, barcodeCandidates(query), code, "query %q", query)
	}
}

var barcodeQueries = []string{
	"manual 036000291452",
	"manual 0360-0029-1452",
	"manual 0360 0029 1452",
	"manual 2024 0360 0029 1452",
	"manual 0360 0029 1452 2024",
}

func barcodeFixture(t *testing.T, db *ent.Client) *ent.Group {
	t.Helper()
	ctx := context.Background()
	g, et := newTestFixture(t, db)
	// Only the native column holds the barcode; there is no custom field.
	_, err := db.Entity.Create().SetName("Label printer manual").SetDescription("Printed manual").
		SetProductBarcode("036000291452").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	_, err = db.Entity.Create().SetName("Kettle").SetDescription("Boils water").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	return g
}

func TestPrivateQuery_StandardRankerSendsNoBarcodeQuery(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g := barcodeFixture(t, db)
	prov := &fakeEmbedProvider{name: "fake", model: fakeEmbedModel, dims: 2, maxBatch: 8, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Hybrid: true}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	require.NotContains(t, strings.Join(prov.docTexts, "\n"), "036000291452")

	// The index is ready: an ordinary query reaches the provider.
	_, _, err := e.Rank(ctx, g.ID, "kettle")
	require.NoError(t, err)
	require.Equal(t, 1, prov.queryCalls)

	for _, query := range barcodeQueries {
		_, _, err := e.Rank(ctx, g.ID, query)
		require.NoError(t, err, query)
		require.Equal(t, 1, prov.queryCalls, "query %q reached the embedding provider", query)
	}
}

func TestPrivateQuery_ExperimentalRankerSendsNoBarcodeQuery(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g := barcodeFixture(t, db)
	prov := &fakeEmbedProvider{name: "fake", model: "private-query", dims: 2, maxBatch: 8, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: maxHitRecommendedStrategy, Hybrid: true, MinScore: -1, MaxHits: 5, IdentityWeight: .6, LexicalWeight: 1.2, SemanticWeight: 1}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	require.NotContains(t, strings.Join(prov.docTexts, "\n"), "036000291452")

	_, _, err := e.Rank(ctx, g.ID, "boils water")
	require.NoError(t, err)
	ready := prov.queryCalls
	require.Positive(t, ready, "the control query should reach the provider")

	for _, query := range barcodeQueries {
		_, _, err := e.Rank(ctx, g.ID, query)
		require.NoError(t, err, query)
		require.Equal(t, ready, prov.queryCalls, "query %q reached the embedding provider", query)
	}

	// An exact barcode lookup finds the item by its native column.
	_, ids, err := e.Rank(ctx, g.ID, "0360-0029-1452")
	require.NoError(t, err)
	require.Len(t, ids, 1)
	require.Equal(t, ready, prov.queryCalls)
}

func TestProjection_GatesAIDescriptionAndBarcode(t *testing.T) {
	row := &ent.Entity{Name: "Dock", Description: "Desk dock", AiDescription: "A Thunderbolt docking station", ProductBarcode: "036000291452"}
	grant := func(classes ...string) func(string) bool {
		return func(class string) bool {
			for _, c := range classes {
				if c == class {
					return true
				}
			}
			return false
		}
	}

	all := projectFields(grant("name", "description", "customFields"), row, nil).rich()
	assert.Contains(t, all, "Desk dock")
	assert.Contains(t, all, "Thunderbolt")
	// As when it was a custom field, the line is present and its digits are redacted.
	assert.Contains(t, all, "Product Barcode")
	assert.NotContains(t, all, "036000291452")

	// A profile denied `description` receives neither description.
	noDescription := projectFields(grant("name", "customFields"), row, nil).rich()
	assert.NotContains(t, noDescription, "Desk dock")
	assert.NotContains(t, noDescription, "Thunderbolt")

	// The barcode was a custom field, so that class still governs it.
	noFields := projectFields(grant("name", "description"), row, nil).rich()
	assert.Contains(t, noFields, "Thunderbolt")
	assert.NotContains(t, noFields, "Product Barcode")
	assert.NotContains(t, noFields, "036000291452")
}
