package services

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// A collection transfer may include source documents and user-confirmed
// records, never credentials, private catalogs or configuration history.
func TestAIArchiveExclusion(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, _ := usageFixture(t, f)
			db := f.client.Sql()
			for _, query := range []string{
				`INSERT INTO ai_settings(group_id,draft) VALUES($1,'{"connections":[{"name":"ai-private-draft"}]}')`,
				`INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,1,1,'{"profiles":[{"model":"ai-private-model"}]}')`,
				`INSERT INTO ai_secrets(group_id,connection_id,version,destination,ciphertext) VALUES($1,'test',1,'ai-private-destination','ai-private-ciphertext')`,
				`INSERT INTO ai_catalogs(group_id,connection_id,scope,snapshot) VALUES($1,'test','test','[{"id":"ai-private-catalog"}]')`,
				`INSERT INTO ai_probes(group_id,profile_id,scope,evidence,tested_at) VALUES($1,'test','test','{"profile":"ai-private-probe"}',1)`,
			} {
				_, err := db.ExecContext(ctx, query, ctx.GID)
				require.NoError(t, err)
			}
			archive := exportReminderFixture(t, f, ctx)
			entries := 0
			rewriteGarageArchive(t, archive, func(name string, data []byte) []byte {
				require.NotContains(t, name, "ai-private-")
				require.NotContains(t, string(data), "ai-private-", name)
				entries++
				return data
			})
			require.Positive(t, entries)
			group, err := f.repos.Groups.GroupCreate(ctx, "Import without AI", ctx.UID)
			require.NoError(t, err)
			dst := ctx
			dst.GID = group.ID
			job := importReminderFixture(t, f, dst, archive)
			require.Equal(t, "completed", job.Status, job.Error)
			var count int
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ai_settings WHERE group_id=$1", dst.GID).Scan(&count))
			require.Zero(t, count)
			require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ai_secrets WHERE group_id=$1", ctx.GID).Scan(&count))
			require.Equal(t, 1, count)
		})
	}
}
