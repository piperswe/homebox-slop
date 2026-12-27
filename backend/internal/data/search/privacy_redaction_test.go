package search

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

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
	for _, strategy := range []string{"legacy", "recommended"} {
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
