package services

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/searchfold"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

func TestPostgresSearchFoldUpgradeAndRestore(t *testing.T) {
	const previousMigration = 20261231000037
	var scope Context
	var originalID uuid.UUID
	var fieldID uuid.UUID
	streamSafe := "a" + strings.Repeat("\u1b44", 31)
	f := newGarageFixtureFrom(t, config.DriverPostgres, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), previousMigration,
		func(prior garageFixture) {
			ctx, item := usageFixture(t, prior)
			scope, originalID = ctx, item.ID
			client := prior.client
			tag := client.Tag.Create().SetID(uuid.Nil).SetName("Maße").SetGroupID(scope.GID).SaveX(repo.FixtureCtx(scope))
			field := client.EntityField.Create().SetName("Custom").SetType("text").
				SetTextValue("Καφές").SaveX(repo.FixtureCtx(scope))
			fieldID = field.ID
			client.Entity.UpdateOneID(originalID).SetName("Étage Straße 50%_").
				SetDescription("\U00011385").SetModelNumber(streamSafe).SetNotes("").AddTag(tag).AddFields(field).SaveX(repo.FixtureCtx(scope))
		})

	client := f.client
	repair := func(expected int) {
		t.Helper()
		count, err := searchfold.RepairPostgres(scope, client.Sql())
		require.NoError(t, err)
		require.Equal(t, expected, count)
	}
	repair(3)
	repair(0)

	engine := search.NewDatabaseEngine(client)
	match := func(gid uuid.UUID, query string, expected ...uuid.UUID) {
		t.Helper()
		p, err := engine.Predicate(scope, gid, query)
		require.NoError(t, err)
		got, err := client.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), p).IDs(scope)
		require.NoError(t, err)
		require.ElementsMatch(t, expected, got, query)
	}
	for _, query := range []string{"etage strasse", "50%_", "\U00011384", streamSafe, "masse καφεσ"} {
		match(scope.GID, query, originalID)
	}
	match(scope.GID, "50_")
	var stored []byte
	require.NoError(t, client.Sql().QueryRowContext(scope,
		"SELECT search_fold_model_number FROM entities WHERE id = $1", originalID).Scan(&stored))
	require.Equal(t, textutils.Fold(streamSafe), string(stored))
	tags, err := engine.SearchTags(scope, scope.GID, "masse")
	require.NoError(t, err)
	require.Equal(t, []search.TagFacet{{Name: "Maße", Count: 1}}, tags)
	values, err := engine.SearchFieldValues(scope, scope.GID, "Custom", "καφεσ")
	require.NoError(t, err)
	require.Equal(t, []search.FieldFacet{{Value: "Καφές", Count: 1}}, values)

	// Simulate a stopped legacy writer making one change before a new startup.
	_, err = client.Sql().ExecContext(scope, "UPDATE entities SET name = $1 WHERE id = $2", "Bücher", originalID)
	require.NoError(t, err)
	repair(1)
	match(scope.GID, "bucher", originalID)
	match(scope.GID, "strasse")

	_, err = client.Entity.Update().Where(entity.ID(originalID)).SetName("BUCHER").Save(repo.FixtureCtx(scope))
	require.NoError(t, err)
	repair(0)
	match(scope.GID, "bücher", originalID)

	// A collection archive carries source text and recomputes the folds.
	archive := exportReminderFixture(t, f, scope)
	exportedTables := 0
	archive = rewriteGarageArchive(t, archive, func(name string, data []byte) []byte {
		if name == "entities.json" || name == "tags.json" || name == "entity_fields.json" {
			exportedTables++
			require.False(t, bytes.Contains(data, []byte(`"search_fold_`)))
		}
		return data
	})
	require.Equal(t, 3, exportedTables)
	dest, err := f.repos.Groups.GroupCreate(scope, "Search archive destination", scope.UID)
	require.NoError(t, err)
	destinationScope := scope
	destinationScope.GID = dest.ID
	job := importReminderFixture(t, f, destinationScope, archive)
	require.Equal(t, "completed", job.Status, job.Error)
	restored, err := client.Entity.Query().Where(entity.HasGroupWith(group.ID(dest.ID)), entity.Name("BUCHER")).Only(scope)
	require.NoError(t, err)
	match(dest.ID, "bücher masse καφεσ", restored.ID)
	repair(0)

	// Updating a custom text value to an empty string keeps its fold populated.
	client.EntityField.UpdateOneID(fieldID).SetTextValue("").SaveX(repo.FixtureCtx(scope))
	repair(0)
	match(scope.GID, "καφεσ")
	match(dest.ID, "καφεσ", restored.ID)

	itemType, err := f.repos.EntityTypes.GetDefault(scope, scope.GID, false)
	require.NoError(t, err)
	bulk := client.Entity.CreateBulk(
		client.Entity.Create().SetName("Große").SetGroupID(scope.GID).SetEntityTypeID(itemType.ID),
	).SaveX(repo.FixtureCtx(scope))
	match(scope.GID, "grosse", bulk[0].ID)
}
