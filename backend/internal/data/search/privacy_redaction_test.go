package search

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const privacyTestLegacyStrategy = "legacy"

func TestSemanticTextRedactsOverlappingPrivateValues(t *testing.T) {
	const redactedLabel = "Public label [redacted]"
	for _, tc := range []struct {
		name   string
		input  string
		values []string
		want   string
	}{
		{"prefix", "Public label AlphaBetaSuffix", []string{"Alpha", "AlphaBetaSuffix"}, redactedLabel},
		{"reversed prefix", "Public label AlphaBetaSuffix", []string{"AlphaBetaSuffix", "Alpha"}, redactedLabel},
		{"crossing", "Public label AlphaBetaGamma", []string{"AlphaBeta", "BetaGamma"}, redactedLabel},
		{"repeated overlap", "Public label ababa", []string{"aba"}, redactedLabel},
		{"case and metacharacters", "Public label TÉST.+TAIL", []string{"tést.+", ".+tail"}, redactedLabel},
		{"heuristic also protects original input", "Public label; password: Synthetic-Suffix", []string{"password"}, "Public label; [redacted]"},
		{"nonoverlap", "Public label Alpha / Beta", []string{"Alpha", "Beta"}, "Public label [redacted] / [redacted]"},
		{"empty values", "Public label", []string{"", " ", "\t"}, "Public label"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, semanticText(tc.input, tc.values...))
		})
	}
}

func TestExperimentalPrivateValueOverlapNeverReachesProvider(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	group, entityType := newTestFixture(t, db)
	item, err := db.Entity.Create().
		SetName("Synthetic camera").
		SetSerialNumber("TESTALPHA").
		SetDescription("A synthetic camera; TESTALPHAPRIVATESUFFIX").
		SetGroup(group).SetEntityType(entityType).Save(ctx)
	require.NoError(t, err)
	_, err = db.EntityField.Create().SetName("Private fixture").
		SetType(entityfield.TypeText).SetTextValue("TESTALPHAPRIVATESUFFIX").SetEntity(item).Save(ctx)
	require.NoError(t, err)
	for _, strategy := range []string{privacyTestLegacyStrategy, "recommended"} {
		t.Run(strategy, func(t *testing.T) {
			provider := &fakeEmbedProvider{name: "fake", model: "privacy-fixture-" + strategy, dims: 2, maxBatch: 4, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
			engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: strategy}, db, nil, false)
			t.Cleanup(func() { _ = engine.Close() })
			require.NoError(t, engine.ReindexGroup(ctx, group.ID))
			submitted := strings.Join(provider.docTexts, "\n")
			require.Contains(t, submitted, "A synthetic camera")
			require.Contains(t, submitted, "[redacted]")
			require.NotContains(t, submitted, "TESTALPHA")
			require.NotContains(t, submitted, "PRIVATESUFFIX")
		})
	}
}

// Locations rejected by the raw-name policy must not become searchable
// placeholder location names merely because the text sanitizer ran first.
func TestExperimentalOmitsPrivateLocationNamesBeforeSanitization(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	lt, err := db.EntityType.Create().SetName("Room").SetGroup(g).SetIsLocation(true).Save(ctx)
	require.NoError(t, err)
	root, err := db.Entity.Create().SetName("Fixture root").SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	room, err := db.Entity.Create().SetName("Workshop").SetParent(root).SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	// A chain of invalid names tests omission without losing useful room
	// ancestors. Each location also gets an independently indexed document.
	parent := room
	for _, name := range []string{"https://fixture.invalid/private", "fixture@example.invalid", "123456789", "42 Fixture Street"} {
		parent, err = db.Entity.Create().SetName(name).SetParent(parent).SetGroup(g).SetEntityType(lt).Save(ctx)
		require.NoError(t, err)
	}
	_, err = db.Entity.Create().SetName("Synthetic camera").SetParent(parent).SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	// A syntactically valid location can still contain a known private value
	// of the item, so avoid replacing it with a synthetic location label.
	privateRoom, err := db.Entity.Create().SetName("Synthetic private room").SetParent(room).SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	_, err = db.Entity.Create().SetName("Synthetic box").SetSerialNumber("private room").
		SetParent(privateRoom).SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)

	for _, strategy := range []string{privacyTestLegacyStrategy, "recommended"} {
		t.Run(strategy, func(t *testing.T) {
			provider := &fakeEmbedProvider{name: "fake", model: "location-privacy-" + strategy, dims: 2, maxBatch: 4, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
			engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: strategy}, db, nil, false)
			t.Cleanup(func() { _ = engine.Close() })
			require.NoError(t, engine.ReindexGroup(ctx, g.ID))
			submitted := strings.Join(provider.docTexts, "\n")
			require.Contains(t, submitted, "Inventory location")
			require.Contains(t, submitted, "Location: Workshop")
			require.NotContains(t, submitted, "[redacted]")
			for _, name := range []string{"fixture.invalid/private", "fixture@example.invalid", "123456789", "42 Fixture Street"} {
				require.NotContains(t, submitted, name)
			}
		})
	}
}
