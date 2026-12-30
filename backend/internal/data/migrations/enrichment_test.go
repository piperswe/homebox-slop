package migrations_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEnrichmentFresh(t *testing.T)   { testEnrichment(t, false) }
func TestEnrichmentUpgrade(t *testing.T) { testEnrichment(t, true) }
func testEnrichment(t *testing.T, upgrade bool) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := prepareEnrichMigration(t, driver)
			if upgrade {
				require.NoError(t, goose.UpTo(db, driver, enrichSettingsMigration))
			} else {
				require.NoError(t, goose.Up(db, driver))
			}
			g, e := insertMigrationItem(t, db, "camera")
			if upgrade {
				require.NoError(t, goose.UpTo(db, driver, 20261231000052))
			}
			insert := func(table, cols, values string, args ...any) uuid.UUID {
				t.Helper()
				id := uuid.New()
				_, err := db.Exec("INSERT INTO enrich_"+table+" (id,created_at,updated_at,group_id,"+cols+") VALUES ($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2,"+values+")", append([]any{id, g}, args...)...)
				require.NoError(t, err)
				return id
			}
			b := insert("batches", "initiator_user_id", "$3", uuid.New())
			r := insert("runs", "batch_id,entity_id,position,state", "$3,$4,1,'running'", b, e)
			_, err := db.Exec("INSERT INTO enrich_runs(id,created_at,updated_at,group_id,batch_id,entity_id,position,state) VALUES ($1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$2,$3,$4,2,'running')", uuid.New(), g, b, e)
			require.Error(t, err)
			insert("stage_rows", "run_id,stage", "$3,'identify'", r)
			a := insert("attempts", "run_id,entity_id,stage", "$3,$4,'identify'", r, e)
			insert("transcript_events", "attempt_id,kind", "$3,'message'", a)
			insert("questions", "run_id,entity_id,attempt_id,stage,key", "$3,$4,$5,'identify','rename'", r, e, a)
			insert("memory", "entity_id,stage", "$3,'identify'", e)
			insert("reservations", "batch_id,run_id,attempt_id,kind", "$3,$4,$5,'model'", b, r, a)
			insert("notifications", "batch_id,notifier_id", "$3,$4", b, uuid.New())
			_, err = db.Exec("DELETE FROM entities WHERE id=$1", e)
			require.NoError(t, err)
			for table, want := range map[string]int{"runs WHERE entity_id IS NULL": 1, "stage_rows": 1, "attempts": 0, "questions": 0, "memory": 0, "transcript_events": 0, "reservations": 1, "notifications": 1} {
				var n int
				require.NoError(t, db.QueryRow("SELECT count(*) FROM enrich_"+table).Scan(&n))
				require.Equal(t, want, n, table)
			}
			if upgrade {
				require.NoError(t, goose.DownTo(db, driver, enrichSettingsMigration))
				_, err = db.Exec("SELECT * FROM enrich_runs")
				require.Error(t, err)
				require.NoError(t, goose.UpTo(db, driver, 20261231000052))
			}
		})
	}
}
