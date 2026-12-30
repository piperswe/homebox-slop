package services

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/searchfold"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func restoredFieldNames(item repo.EntityOut) []string {
	names := make([]string, 0, len(item.Fields))
	for _, field := range item.Fields {
		names = append(names, field.Name)
	}
	return names
}

// An archive written before items had a barcode of their own carries the
// barcode in a custom field. Restoring it moves the barcode, once, inside the
// restore. A newer archive is restored as it is.
func TestRestoreMovesLegacyBarcodes(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			// The item as an old collection holds it: the code in the custom
			// field, typed with dashes, and no raw-scan field beside it.
			source, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, item.ID)
			require.NoError(t, err)
			update, err := source.AsUpdate()
			require.NoError(t, err)
			update.Fields = []repo.EntityFieldData{{Name: repo.ProductBarcodeFieldName, Type: "text", TextValue: "0360-0029-1452"}}
			_, err = f.repos.Entities.UpdateByGroup(repo.WithoutHistory(sc), sc.GID, update)
			require.NoError(t, err)
			raw := exportReminderFixture(t, f, sc)

			t.Run("an archive that has the barcode column moves nothing", func(t *testing.T) {
				dest := historyArchiveDestination(t, f, sc, "Current archive target")
				job := importReminderFixture(t, f, dest, raw)
				require.Equal(t, "completed", job.Status, job.Error)
				restored, _ := restoredHistory(t, f, dest)
				out, err := f.repos.Entities.GetOneByGroup(dest, dest.GID, restored.ID)
				require.NoError(t, err)
				assert.Empty(t, out.ProductBarcode)
				assert.Equal(t, []string{repo.ProductBarcodeFieldName}, restoredFieldNames(out),
					"a field of that name in a current archive is the owner's own")
				n, err := f.client.ItemHistory.Query().Where(itemhistory.GroupID(dest.GID), itemhistory.Imported(false)).Count(dest)
				require.NoError(t, err)
				assert.Zero(t, n, "the restore wrote no history of its own")
				g, err := f.client.Group.Get(dest, dest.GID)
				require.NoError(t, err)
				assert.NotNil(t, g.LegacyBarcodesMovedAt)
			})

			t.Run("an older archive is moved inside the restore", func(t *testing.T) {
				oldRaw := garageArchiveForVersion(t, raw, itemHistoryArchiveVersion-1)
				dest := historyArchiveDestination(t, f, sc, "Legacy archive target")
				// A new collection is marked moved when it is made. The restore
				// moves the archive's barcodes all the same.
				g, err := f.client.Group.Get(dest, dest.GID)
				require.NoError(t, err)
				require.NotNil(t, g.LegacyBarcodesMovedAt)

				job := importReminderFixture(t, f, dest, oldRaw)
				require.Equal(t, "completed", job.Status, job.Error)
				restored, rows := restoredHistory(t, f, dest)
				assert.Equal(t, historyFixtureBarcode, restored.ProductBarcode)
				assert.Equal(t, searchfold.FoldBytes(historyFixtureBarcode), restored.SearchFoldProductBarcode,
					"the folded copy that search reads is written with the barcode")
				out, err := f.repos.Entities.GetOneByGroup(dest, dest.GID, restored.ID)
				require.NoError(t, err)
				assert.Empty(t, restoredFieldNames(out), "the field that held the code is gone")

				require.Len(t, rows, 2)
				for _, row := range rows {
					assert.Equal(t, repo.ActorSystem, row.ActorKind)
					assert.False(t, row.Imported, "the move happened here, it was not in the archive")
					assert.Equal(t, rows[0].ChangeSet, row.ChangeSet)
				}

				// Free text finds it straight away, with nothing rebuilt first.
				found, err := f.repos.Entities.QueryByGroup(dest, dest.GID, repo.EntityQuery{Search: historyFixtureBarcode, Page: -1, PageSize: -1})
				require.NoError(t, err)
				require.Len(t, found.Items, 1)
				assert.Equal(t, restored.ID, found.Items[0].ID)
				exact, err := f.repos.Entities.QueryByGroup(dest, dest.GID, repo.EntityQuery{ProductBarcodes: []string{historyFixtureBarcode}, Page: -1, PageSize: -1})
				require.NoError(t, err)
				require.Len(t, exact.Items, 1)

				g, err = f.client.Group.Get(dest, dest.GID)
				require.NoError(t, err)
				assert.NotNil(t, g.LegacyBarcodesMovedAt)
				again, err := f.repos.Entities.MoveLegacyBarcodes(dest, dest.GID)
				require.NoError(t, err)
				assert.Zero(t, again, "the move runs once")
			})
		})
	}
}
