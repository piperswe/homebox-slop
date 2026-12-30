package services

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Enrichment settings and source keys stay on the instance, as AI settings
// do: a collection backup carries neither, and a restore creates neither.
func TestEnrichArchiveExclusion(t *testing.T) {
	for _, spec := range exportTables {
		require.False(t, strings.HasPrefix(spec.name, "enrich_"), "%s must not be exported", spec.name)
	}
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, _ := usageFixture(t, f)
			db := f.client.Sql()
			for _, query := range []string{
				`INSERT INTO enrich_product_cache(id,created_at,updated_at,group_id,identity_key,stage,body) VALUES($2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$1,'enrich-private-key','documents','{}')`,
				`INSERT INTO enrich_settings(id,created_at,updated_at,group_id,body) VALUES($2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$1,'{"conventions":"enrich-private-conventions"}')`,
				`INSERT INTO enrich_secrets(id,created_at,updated_at,group_id,name,sealed) VALUES($2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,$1,'enrich-private-name',$3)`,
			} {
				args := []any{ctx.GID, uuid.New()}
				if strings.Contains(query, "$3") {
					args = append(args, []byte("enrich-private-sealed"))
				}
				_, err := db.ExecContext(ctx, query, args...)
				require.NoError(t, err)
			}
			archive := exportReminderFixture(t, f, ctx)
			entries := 0
			rewriteGarageArchive(t, archive, func(name string, data []byte) []byte {
				require.NotContains(t, name, "enrich")
				require.NotContains(t, string(data), "enrich-private-", name)
				require.NotContains(t, string(data), "enrich_settings", name)
				require.NotContains(t, string(data), "enrich_secrets", name)
				entries++
				return data
			})
			require.Positive(t, entries)
			group, err := f.repos.Groups.GroupCreate(ctx, "Import without enrichment", ctx.UID)
			require.NoError(t, err)
			dst := ctx
			dst.GID = group.ID
			job := importReminderFixture(t, f, dst, archive)
			require.Equal(t, "completed", job.Status, job.Error)
			var count int
			for _, table := range []string{"enrich_settings", "enrich_secrets", "enrich_product_cache"} {
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE group_id=$1", dst.GID).Scan(&count))
				require.Zero(t, count, table)
				require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE group_id=$1", ctx.GID).Scan(&count))
				require.Equal(t, 1, count, table)
			}
		})
	}
}
