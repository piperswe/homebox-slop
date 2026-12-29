package search

import (
	"context"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const maxHitRecommendedStrategy = "recommended"

func TestExperimentalMaxHitsAppliesToLocalEarlyReturns(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	otherGroup, otherET := newTestFixture(t, db)
	create := func(group *ent.Group, kind *ent.EntityType) uuid.UUID {
		t.Helper()
		row, err := db.Entity.Create().SetName("Camera fixture").SetModelNumber("MODEL-42").
			SetDescription("Collectible optics").SetAssetID(123).SetSerialNumber("PRIVATE123").
			SetGroup(group).SetEntityType(kind).Save(ctx)
		require.NoError(t, err)
		return row.ID
	}
	// Duplicate asset identifiers can exist in a historical/imported record
	// even though normal allocation uses unique values.
	a, b, c := create(g, et), create(g, et), create(g, et)
	cross := create(otherGroup, otherET)
	eligible := []uuid.UUID{b, c, cross}
	expected := []uuid.UUID{b, c}
	sort.Slice(expected, func(i, j int) bool { return expected[i].String() < expected[j].String() })
	provider := &fakeEmbedProvider{name: "fake", model: "max-hits-fixture", dims: 2, maxBatch: 4, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
	for _, strategy := range []string{privacyTestLegacyStrategy, maxHitRecommendedStrategy} {
		t.Run(strategy, func(t *testing.T) {
			engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: strategy, MaxHits: 1}, db, nil, false)
			t.Cleanup(func() { _ = engine.Close() })
			queries := []string{"MODEL-42", "PRIVATE123", "MODEL-4", "\"Collectible optics\""}
			if strategy == maxHitRecommendedStrategy {
				queries = append(queries, "Camera fixture", "000-123")
			}
			for _, query := range queries {
				t.Run(query, func(t *testing.T) {
					before := provider.queryCalls
					predicate, ids, err := engine.RankEligible(ctx, g.ID, query, eligible)
					require.NoError(t, err)
					require.Equal(t, expected[:1], ids)
					require.NotContains(t, ids, a)
					require.NotContains(t, ids, cross)
					found, err := db.Entity.Query().Where(predicate).IDs(ctx)
					require.NoError(t, err)
					require.Equal(t, ids, found)
					require.Equal(t, before, provider.queryCalls, "local-only query must not use a model")
				})
			}
		})
	}
}

func TestExperimentalRetainsExplicitZeroWeights(t *testing.T) {
	ctx := t.Context()
	db := openMigratedTestDB(t)
	g, kind := newTestFixture(t, db)
	_, err := db.Entity.Create().SetName("Camera fixture").SetDescription("Collectible optics").
		SetGroup(g).SetEntityType(kind).Save(ctx)
	require.NoError(t, err)
	provider := &fakeEmbedProvider{
		name: "fake", model: fakeEmbedModel, dims: 2, maxBatch: 4,
		vecFor: func(string) []float32 { return []float32{1, 0} },
	}
	engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{
		Experimental: true, ExperimentalStrategy: privacyTestLegacyStrategy, LexicalWeight: 0, SemanticWeight: 0,
	}, db, nil, false)
	t.Cleanup(func() { _ = engine.Close() })
	require.NoError(t, engine.ReindexGroup(ctx, g.ID))

	_, ids, err := engine.RankEligible(ctx, g.ID, "optics", nil)
	require.NoError(t, err)
	require.Empty(t, ids)
	require.Zero(t, provider.queryCalls)
}
