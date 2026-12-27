package search

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestExperimentalDocumentSearchesValuesNotGeneratedLabels(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	lt, err := db.EntityType.Create().SetName("Room").SetGroup(g).SetIsLocation(true).Save(ctx)
	require.NoError(t, err)
	root, err := db.Entity.Create().SetName("Fixture root").SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	room, err := db.Entity.Create().SetName("Workshop").SetParent(root).SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	ancestor, err := db.Tag.Create().SetName("Photography").SetGroup(g).Save(ctx)
	require.NoError(t, err)
	tag, err := db.Tag.Create().SetName("Lenses").SetParent(ancestor).SetGroup(g).Save(ctx)
	require.NoError(t, err)
	item, err := db.Entity.Create().SetName("Camera fixture").SetDescription("Optical assembly").
		SetGroup(g).SetEntityType(et).SetParent(room).AddTagIDs(tag.ID).Save(ctx)
	require.NoError(t, err)
	_, err = db.EntityField.Create().SetName("Aliases").SetType(entityfield.TypeText).
		SetTextValue("Zoom optic").SetEntity(item).Save(ctx)
	require.NoError(t, err)
	userText, err := db.Entity.Create().SetName("Fixture notes").SetDescription("Tag: manual annotation").
		SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	longName, err := db.Entity.Create().SetName("Fixture telescope").SetManufacturer(strings.Repeat("A", 255)).SetModelNumber(strings.Repeat("B", 255)).SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	for _, field := range []string{"Alias", "Aliases", "Alternate name", "Alternate names"} {
		_, err = db.EntityField.Create().SetName(field).SetType(entityfield.TypeText).
			SetTextValue(strings.Repeat("界", 166)).SetEntity(longName).Save(ctx)
		require.NoError(t, err)
	}

	provider := &fakeEmbedProvider{name: "fake", model: "document-values-fixture", dims: 2, maxBatch: 4, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0} }}
	engine := newEmbeddingEngineWithProvider(provider, config.EmbeddingConf{Experimental: true}, db, nil, false)
	t.Cleanup(func() { _ = engine.Close() })
	rows, err := db.Entity.Query().Where(entity.HasGroupWith(group.ID(g.ID))).WithFields().WithTag().WithEntityType().WithParent().WithLocation().All(ctx)
	require.NoError(t, err)
	docs, err := engine.experimentalDocs(ctx, g.ID, rows)
	require.NoError(t, err)
	byID := map[uuid.UUID]*ent.Entity{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	doc := docs[item.ID]
	row := byID[item.ID]
	for _, word := range []string{"manufacturer", "model", "name", "aliases", "tag", "location"} {
		t.Run("generated-"+word, func(t *testing.T) {
			require.Zero(t, lexicalScore(row, doc, word))
			require.Zero(t, candidateEvidence(robustIntent{query: word, terms: []string{normalTerm(word)}}, row, doc).detail)
		})
	}
	for _, word := range []string{"optical", "zoom", "lenses", "photography", "workshop"} {
		t.Run("value-"+word, func(t *testing.T) {
			require.Positive(t, lexicalScore(row, doc, word))
			require.InDelta(t, 1.0, candidateEvidence(robustIntent{query: word, terms: []string{normalTerm(word)}}, row, doc).detail, 1e-9)
		})
	}
	require.Positive(t, lexicalScore(byID[userText.ID], docs[userText.ID], "tag"), "keep actual user text even if it starts with a label")
	require.InDelta(t, 1.0, candidateEvidence(robustIntent{terms: []string{"tag"}}, byID[userText.ID], docs[userText.ID]).detail, 1e-9)
	// Remote model context remains labeled; local scoring alone excludes generated labels.
	require.Contains(t, doc.rich(), "Name: Camera fixture")
	require.Contains(t, doc.rich(), "Tag: Photography")
	require.Contains(t, doc.rich(), "Location: Workshop")
	require.Contains(t, doc.rich(), "Aliases: Zoom optic")

	telescope := docs[longName.ID]
	require.Equal(t, "Fixture telescope", groundingName(telescope.identity))
	require.True(t, strings.HasPrefix(telescope.rich(), "Name: Fixture telescope\n"))
	require.LessOrEqual(t, len(telescope.identity), 2048)
	require.True(t, utf8.ValidString(telescope.identity))
	require.NoError(t, engine.ReindexGroup(ctx, g.ID))
	require.Contains(t, strings.Join(provider.docTexts, "\n"), "Name: Fixture telescope")
}
