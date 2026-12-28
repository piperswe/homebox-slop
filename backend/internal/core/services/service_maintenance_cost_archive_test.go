package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func TestMaintenanceCostArchiveDatabaseParity(t *testing.T) {
	for _, driver := range []string{"sqlite3", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			scope, item := usageFixture(t, f)
			date := types.DateFromString("2020-02-09")
			legacyPaid, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
				Name: "Older recorded expense", CompletedDate: date, Cost: 20,
			})
			require.NoError(t, err)
			legacyFuture, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
				Name: "Future at time of export", CompletedDate: types.DateFromString("2020-03-09"), Cost: 50,
			})
			require.NoError(t, err)
			typed, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
				Name: "Recorded zero", CompletedDate: date, MaintenanceCostUpdate: repo.MaintenanceCostUpdate{
					EstimatedCost: repo.OptionalMaintenanceCost{Present: true, Value: new(float64(30))},
					ActualCost:    repo.OptionalMaintenanceCost{Present: true, Value: new(float64(0))},
				},
			})
			require.NoError(t, err)
			archive := exportReminderFixture(t, f, scope)
			restore := func(data []byte) map[string]repo.MaintenanceEntryWithDetails {
				t.Helper()
				group, err := f.repos.Groups.GroupCreate(scope, "Maintenance expense destination", scope.UID)
				require.NoError(t, err)
				dest := scope
				dest.GID = group.ID
				job := importReminderFixture(t, f, dest, data)
				require.Equal(t, "completed", job.Status, job.Error)
				rows, err := f.repos.MaintEntry.GetAllMaintenance(dest, dest.GID, repo.MaintenanceFilters{})
				require.NoError(t, err)
				result := make(map[string]repo.MaintenanceEntryWithDetails)
				for _, row := range rows {
					result[row.Name] = row
				}
				return result
			}
			current := restore(archive)
			require.InDelta(t, 30, *current[typed.Name].EstimatedCost, 0.001)
			require.NotNil(t, current[typed.Name].ActualCost)
			require.Zero(t, *current[typed.Name].ActualCost)
			require.True(t, current[typed.Name].CountsAsSpend)

			old := garageArchiveForVersion(t, archive, wheelWarningsArchiveVersion)
			for _, tc := range []struct {
				name       string
				exportedAt string
				eligible   bool
			}{
				{name: "valid export date", exportedAt: "2020-03-01T08:00:00Z", eligible: true},
				{name: "missing export date"},
				{name: "invalid export date", exportedAt: "not a date"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					data := rewriteGarageArchive(t, old, func(name string, data []byte) []byte {
						if name != manifestFile {
							return data
						}
						var manifest map[string]any
						require.NoError(t, json.Unmarshal(data, &manifest))
						if tc.exportedAt == "" {
							delete(manifest, "exportedAt")
						} else {
							manifest["exportedAt"] = tc.exportedAt
						}
						result, err := json.Marshal(manifest)
						require.NoError(t, err)
						return result
					})
					rows := restore(data)
					require.InDelta(t, 20, rows[legacyPaid.Name].Cost, 0.001)
					require.Equal(t, tc.eligible, rows[legacyPaid.Name].CountsAsSpend)
					require.InDelta(t, 50, rows[legacyFuture.Name].Cost, 0.001)
					require.False(t, rows[legacyFuture.Name].CountsAsSpend)
					require.Nil(t, rows[typed.Name].ActualCost)
					require.False(t, rows[typed.Name].CountsAsSpend)
				})
			}
		})
	}
}
