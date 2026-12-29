package migrations_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	beforeEntityAIFields = int64(20261231000047)
	entityAIFields       = int64(20261231000048)
)

func openMigrationDB(t *testing.T, dialect string) *sql.DB {
	t.Helper()
	if dialect == config.DriverPostgres {
		return openMigrationPostgres(t)
	}
	db, err := sql.Open(config.DriverSqlite3, "file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout=5000&_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

func useMigrations(t *testing.T, dialect string) {
	t.Helper()
	fsys, err := migrations.Migrations(dialect)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(dialect))
}

// insertMigrationItem writes a collection with one item using only the columns
// that exist before migration 45.
func insertMigrationItem(t *testing.T, db *sql.DB, name string) (groupID, itemID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	groupID, itemID = uuid.New(), uuid.New()
	typeID := uuid.New()
	now := time.Now()
	_, err := db.ExecContext(ctx, "INSERT INTO groups (id, created_at, updated_at, name) VALUES ($1, $2, $2, 'Fixture group')", groupID, now)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO entity_types (id, created_at, updated_at, name, group_entity_types) VALUES ($1, $2, $2, 'Fixture type', $3)", typeID, now, groupID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO entities (id, created_at, updated_at, name, group_entities, entity_type_entities)
		VALUES ($1, $2, $2, $3, $4, $5)`, itemID, now, name, groupID, typeID)
	require.NoError(t, err)
	return groupID, itemID
}

func TestEntityAIFieldsUpgrade(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			ctx := context.Background()
			db := openMigrationDB(t, dialect)
			useMigrations(t, dialect)
			require.NoError(t, goose.UpTo(db, dialect, beforeEntityAIFields))
			groupID, itemID := insertMigrationItem(t, db, "Existing item")
			_, err := db.ExecContext(ctx, `INSERT INTO entity_fields (id, created_at, updated_at, name, type, text_value, number_value, boolean_value, time_value, entity_fields)
				VALUES ($1, $2, $2, 'Product Barcode', 'text', '036000291452', 0, FALSE, $2, $3)`, uuid.New(), time.Now(), itemID)
			require.NoError(t, err)

			require.NoError(t, goose.UpTo(db, dialect, entityAIFields))

			// Existing rows get empty values, and the migration moves nothing itself.
			var barcode, description string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT product_barcode, ai_description FROM entities WHERE id = $1", itemID).Scan(&barcode, &description))
			require.Empty(t, barcode)
			require.Empty(t, description)
			var legacy int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM entity_fields WHERE entity_fields = $1 AND name = 'Product Barcode'", itemID).Scan(&legacy))
			require.Equal(t, 1, legacy)

			// A collection that predates the migration is still to be moved.
			var moved sql.NullTime
			require.NoError(t, db.QueryRowContext(ctx, "SELECT legacy_barcodes_moved_at FROM groups WHERE id = $1", groupID).Scan(&moved))
			require.False(t, moved.Valid)

			if dialect == config.DriverPostgres {
				// Folds of the two new sources are present for existing rows, and a
				// writer that changes a source without its fold invalidates the fold.
				var foldedDescription, foldedBarcode []byte
				const folds = "SELECT search_fold_ai_description, search_fold_product_barcode FROM entities WHERE id = $1"
				require.NoError(t, db.QueryRowContext(ctx, folds, itemID).Scan(&foldedDescription, &foldedBarcode))
				require.NotNil(t, foldedDescription)
				require.NotNil(t, foldedBarcode)
				_, err = db.ExecContext(ctx, "UPDATE entities SET ai_description = 'Thunderbolt dock', product_barcode = '036000291452' WHERE id = $1", itemID)
				require.NoError(t, err)
				require.NoError(t, db.QueryRowContext(ctx, folds, itemID).Scan(&foldedDescription, &foldedBarcode))
				require.Nil(t, foldedDescription)
				require.Nil(t, foldedBarcode)
			}

			_, err = db.ExecContext(ctx, "UPDATE entities SET product_barcode = '012345678905' WHERE id = $1", itemID)
			require.NoError(t, err)
			require.NoError(t, db.QueryRowContext(ctx, "SELECT product_barcode FROM entities WHERE id = $1", itemID).Scan(&barcode))
			require.Equal(t, "012345678905", barcode, "leading zero kept")

			// Down removes the columns and restores the previous trigger; Up applies again.
			require.NoError(t, goose.Down(db, dialect))
			_, err = db.ExecContext(ctx, "SELECT product_barcode FROM entities")
			require.Error(t, err)
			_, err = db.ExecContext(ctx, "UPDATE entities SET name = 'Renamed' WHERE id = $1", itemID)
			require.NoError(t, err)
			require.NoError(t, goose.UpTo(db, dialect, entityAIFields))
			require.NoError(t, db.QueryRowContext(ctx, "SELECT product_barcode FROM entities WHERE id = $1", itemID).Scan(&barcode))
			require.Empty(t, barcode)
		})
	}
}

func TestEntityAIFieldsFreshInstall(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			ctx := context.Background()
			db := openMigrationDB(t, dialect)
			useMigrations(t, dialect)
			require.NoError(t, goose.UpTo(db, dialect, entityAIFields))
			_, itemID := insertMigrationItem(t, db, "New item")
			var barcode, description string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT product_barcode, ai_description FROM entities WHERE id = $1", itemID).Scan(&barcode, &description))
			require.Empty(t, barcode)
			require.Empty(t, description)
		})
	}
}
