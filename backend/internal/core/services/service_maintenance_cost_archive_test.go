package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"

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

func TestMaintenanceCostsRespectCopyAndCurrencyBoundaries(t *testing.T) {
	f := newGarageFixture(t, "sqlite3", "", 0)
	scope, item := usageFixture(t, f)
	const day = "2026-02-09"
	dated := types.DateFromString(day)
	legacy, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
		Name: "Actual inspection", CompletedDate: dated, MaintenanceCostUpdate: repo.MaintenanceCostUpdate{
			ActualCost: repo.OptionalMaintenanceCost{Present: true, Value: new(float64(0))},
		},
	})
	require.NoError(t, err)
	_, err = f.repos.Groups.PatchGroupSettings(scope, scope.GID, repo.GroupSettingsPatch{Currency: new("eur")})
	require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
	plain, err := f.repos.Entities.Duplicate(scope, scope.GID, item.ID, repo.DuplicateOptions{CopyMaintenance: true})
	require.NoError(t, err)
	plainRows, err := f.repos.MaintEntry.GetMaintenanceByItemID(scope, scope.GID, plain.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, plainRows, 1)
	require.NotNil(t, plainRows[0].ActualCost)
	require.Zero(t, *plainRows[0].ActualCost)

	_, err = f.svc.Garage.SaveServiceVisit(scope, item.ID, uuid.Nil, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "enrich-maintenance-price"},
		LegacyEntryID:  &legacy.ID, Title: "Structured inspection", Date: day, ConfirmLegacyDate: true,
		ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: "actual", Currency: "usd", TotalMinor: new(int64(10000))},
	}, false, usageTestNow)
	require.NoError(t, err)
	structured, err := f.repos.Entities.Duplicate(scope, scope.GID, item.ID, repo.DuplicateOptions{CopyMaintenance: true})
	require.NoError(t, err)
	structuredRows, err := f.repos.MaintEntry.GetMaintenanceByItemID(scope, scope.GID, structured.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Empty(t, structuredRows)
}

func TestMaintenanceCostEstimatePreservesLegacyAmounts(t *testing.T) {
	f := newGarageFixture(t, "sqlite3", "", 0)
	scope, item := usageFixture(t, f)
	_, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
		Name: "Scheduled legacy estimate", ScheduledDate: types.DateFromString("2035-06-01"), Cost: 50,
	})
	require.NoError(t, err)
	_, err = f.repos.Groups.PatchGroupSettings(scope, scope.GID, repo.GroupSettingsPatch{Currency: new("eur")})
	require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
	completed, err := f.repos.MaintEntry.Create(scope, scope.GID, item.ID, repo.MaintenanceEntryCreate{
		Name: "Historical repair", CompletedDate: types.DateFromString("2020-01-01"), Cost: 75,
	})
	require.NoError(t, err)
	update := func(input repo.MaintenanceCostUpdate) repo.MaintenanceEntry {
		t.Helper()
		entry, err := f.repos.MaintEntry.Patch(scope, scope.GID, completed.ID, repo.MaintenanceEntryPatch{
			MaintenanceCostUpdate: input,
		})
		require.NoError(t, err)
		return entry
	}
	revised := update(repo.MaintenanceCostUpdate{
		EstimatedCost: repo.OptionalMaintenanceCost{Present: true, Value: new(float64(50))},
	})
	require.True(t, revised.LegacyCostEligible)
	require.InDelta(t, 75, revised.Cost, 0.001)
	require.InDelta(t, 50, *revised.EstimatedCost, 0.001)
	cleared := update(repo.MaintenanceCostUpdate{ActualCost: repo.OptionalMaintenanceCost{Present: true}})
	require.False(t, cleared.LegacyCostEligible)
	require.Nil(t, cleared.ActualCost)
}

func TestMaintenanceCostUpgradeUsesUTCCompletionDate(t *testing.T) {
	const previousMigration = 20261231000036
	key := uuid.New()
	f := newGarageFixtureFrom(t, "postgres", os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), previousMigration,
		func(prior garageFixture) {
			scope, item := usageFixture(t, prior)
			db := prior.client.Sql()
			db.SetMaxOpenConns(1)
			_, err := db.ExecContext(scope, "SET TIME ZONE 'America/Los_Angeles'")
			require.NoError(t, err)
			_, err = db.ExecContext(scope, `INSERT INTO maintenance_entries
				(id, entity_id, name, date, cost, created_at, updated_at)
				VALUES ($1, $2, $3, date_trunc('day', CURRENT_TIMESTAMP AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' + interval '24 hours', 50, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
				key, item.ID, "Future legacy entry in a western time zone")
			require.NoError(t, err)
		})
	var status string
	var legacy float64
	err := f.client.Sql().QueryRowContext(t.Context(),
		"SELECT legacy_cost_status, cost FROM maintenance_entries WHERE id = $1", key).Scan(&status, &legacy)
	require.NoError(t, err)
	require.Equal(t, "unclassified", status)
	require.InDelta(t, 50, legacy, 0.001)
}
