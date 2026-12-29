package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

const maintenanceDescription = "Maintenance description"

// get the previous month from the current month, accounts for errors when run
// near the beginning or end of the month/year
func getPrevMonth(now time.Time) time.Time {
	t := now.AddDate(0, -1, 0)

	// avoid infinite loop
	max := 15
	for t.Month() == now.Month() {
		t = t.AddDate(0, 0, -1)

		max--
		if max == 0 {
			panic("max exceeded")
		}
	}

	return t
}

func TestMaintenanceEntryRepository_GetLog(t *testing.T) {
	item := useEntities(t, 1)[0]

	// Create 11 maintenance entries for the item
	created := make([]MaintenanceEntryCreate, 11)

	thisMonth := time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)
	lastMonth := getPrevMonth(thisMonth)

	for i := 0; i < 10; i++ {
		dt := lastMonth
		if i%2 == 0 {
			dt = thisMonth
		}

		created[i] = MaintenanceEntryCreate{
			CompletedDate: types.DateFromTime(dt),
			Name:          "Maintenance",
			Description:   maintenanceDescription,
			Cost:          10,
		}
	}

	// Add an entry completed in the future
	created[10] = MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(thisMonth.AddDate(0, 0, 1)),
		Name:          "Maintenance",
		Description:   maintenanceDescription,
		Cost:          10,
	}

	for _, entry := range created {
		_, err := tRepos.MaintEntry.Create(context.Background(), tGroup.ID, item.ID, entry)
		if err != nil {
			t.Fatalf("failed to create maintenance entry: %v", err)
		}
	}

	// Get the log for the item
	log, err := tRepos.MaintEntry.GetMaintenanceByItemID(context.Background(), tGroup.ID, item.ID, MaintenanceFilters{Status: MaintenanceFilterStatusCompleted, LocalDate: thisMonth.Format(time.DateOnly)})
	if err != nil {
		t.Fatalf("failed to get maintenance log: %v", err)
	}

	assert.Len(t, log, 10)

	for _, entry := range log {
		err := tRepos.MaintEntry.Delete(context.Background(), tGroup.ID, entry.ID)
		require.NoError(t, err)
	}
}

func TestMaintenanceEntryRepository_GetAllMaintenance_FutureCompletedDate(t *testing.T) {
	group := useEmptyTestGroup(t)
	item, err := tRepos.Entities.Create(t.Context(), group.ID, EntityCreate{Name: "maintenance fixture", Quantity: 1})
	require.NoError(t, err)
	day := time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC)

	past := MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(getPrevMonth(day)),
		Name:          "Past maintenance",
		Description:   maintenanceDescription,
		Cost:          10,
	}
	future := MaintenanceEntryCreate{
		CompletedDate: types.DateFromTime(day.AddDate(0, 0, 1)),
		Name:          "Future maintenance",
		Description:   maintenanceDescription,
		Cost:          10,
	}

	for _, entry := range []MaintenanceEntryCreate{past, future} {
		created, err := tRepos.MaintEntry.Create(context.Background(), group.ID, item.ID, entry)
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, tRepos.MaintEntry.Delete(context.Background(), group.ID, created.ID))
		})
	}

	completed, err := tRepos.MaintEntry.GetAllMaintenance(context.Background(), group.ID, MaintenanceFilters{Status: MaintenanceFilterStatusCompleted, LocalDate: day.Format(time.DateOnly)})
	require.NoError(t, err)
	require.Len(t, completed, 1)
	assert.Equal(t, "Past maintenance", completed[0].Name)

	scheduled, err := tRepos.MaintEntry.GetAllMaintenance(context.Background(), group.ID, MaintenanceFilters{Status: MaintenanceFilterStatusScheduled, LocalDate: day.Format(time.DateOnly)})
	require.NoError(t, err)
	require.Len(t, scheduled, 1)
	assert.Equal(t, "Future maintenance", scheduled[0].Name)

	all, err := tRepos.MaintEntry.GetAllMaintenance(context.Background(), group.ID, MaintenanceFilters{LocalDate: day.Format(time.DateOnly)})
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

func TestMaintenanceCollectionMidnight(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2025, 1, 2, 0, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		zone   string
		status MaintenanceFilterStatus
	}{
		{"Pacific/Honolulu", MaintenanceFilterStatusScheduled},
		{"Pacific/Auckland", MaintenanceFilterStatusCompleted},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			g, err := tRepos.Groups.GroupCreate(ctx, tc.zone, uuid.Nil)
			require.NoError(t, err)
			_, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{
				Name: g.Name, Currency: g.Currency, Garage: &GarageSettingsUpdate{TimeZone: &tc.zone},
			})
			require.NoError(t, err)
			item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Calendar fixture", Quantity: 1})
			require.NoError(t, err)
			_, err = tRepos.MaintEntry.Create(ctx, g.ID, item.ID, MaintenanceEntryCreate{
				Name: "Date-only entry", CompletedDate: types.DateFromString("2025-01-02"),
			})
			require.NoError(t, err)
			rows, err := tRepos.MaintEntry.listMaintenance(ctx, g.ID, &item.ID, MaintenanceFilters{Status: tc.status}, now)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Equal(t, tc.status, rows[0].EffectiveStatus)
		})
	}
}

func TestMaintenanceNullCompletionRemainsScheduled(t *testing.T) {
	ctx := t.Context()
	g, err := tRepos.Groups.GroupCreate(ctx, "Legacy null completion", uuid.Nil)
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Legacy scheduled item", Quantity: 1})
	require.NoError(t, err)
	day := types.DateFromString("2025-03-01")
	entry, err := tRepos.MaintEntry.Create(ctx, g.ID, item.ID, MaintenanceEntryCreate{Name: "Legacy service", ScheduledDate: day})
	require.NoError(t, err)
	require.NoError(t, tRepos.MaintEntry.db.MaintenanceEntry.UpdateOneID(entry.ID).ClearDate().Exec(ctx))
	rows, err := tRepos.MaintEntry.listMaintenance(ctx, g.ID, &item.ID, MaintenanceFilters{Status: MaintenanceFilterStatusScheduled}, day.Time())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].Today)
	due, err := tRepos.MaintEntry.GetScheduled(ctx, g.ID, day)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, entry.ID, due[0].ID)
}

func TestLegacyMaintenanceUsesSuppliedBrowserDay(t *testing.T) {
	ctx := t.Context()
	g, err := tRepos.Groups.GroupCreate(ctx, "Legacy browser calendar", uuid.Nil)
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Legacy local date", Quantity: 1})
	require.NoError(t, err)
	_, err = tRepos.MaintEntry.Create(ctx, g.ID, item.ID, MaintenanceEntryCreate{
		Name: "Completed in Sydney", CompletedDate: types.DateFromString("2026-12-26"),
	})
	require.NoError(t, err)
	utc := time.Date(2026, 12, 25, 21, 0, 0, 0, time.UTC)
	filter := MaintenanceFilters{Status: MaintenanceFilterStatusCompleted, LocalDate: "2026-12-26"}
	rows, err := tRepos.MaintEntry.listMaintenance(ctx, g.ID, &item.ID, filter, utc)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].Today)
	require.Equal(t, MaintenanceFilterStatusCompleted, rows[0].EffectiveStatus)

	// Enabling the collection calendar makes browser time irrelevant.
	_, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{
		Name: g.Name, Currency: g.Currency, Garage: &GarageSettingsUpdate{Enabled: new(true), TimeZone: new("UTC")},
	})
	require.NoError(t, err)
	rows, err = tRepos.MaintEntry.listMaintenance(ctx, g.ID, &item.ID, filter, utc)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestLegacyMaintenanceCostUsesCollectionDay(t *testing.T) {
	ctx := t.Context()
	g := useEmptyTestGroup(t)
	_, err := tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{
		Name: g.Name, Currency: g.Currency,
		Garage: &GarageSettingsUpdate{Enabled: new(true), TimeZone: new("Australia/Sydney")},
	})
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{Name: "Local maintenance costs", Quantity: 1})
	require.NoError(t, err)
	now := time.Date(2026, time.December, 25, 21, 0, 0, 0, time.UTC)
	today := types.DateFromString("2026-12-26")
	repository := tRepos.MaintEntry
	created, err := repository.create(ctx, g.ID, item.ID, MaintenanceEntryCreate{
		Name: "Recorded locally", CompletedDate: today, Cost: 125,
	}, now)
	require.NoError(t, err)
	require.True(t, created.LegacyCostEligible)
	scheduled, err := repository.create(ctx, g.ID, item.ID, MaintenanceEntryCreate{
		Name: "Completed locally", ScheduledDate: today,
	}, now)
	require.NoError(t, err)
	updated, err := repository.patch(ctx, g.ID, scheduled.ID, MaintenanceEntryPatch{
		CompletedDate: &today, Cost: new(float64(75)),
	}, now)
	require.NoError(t, err)
	require.True(t, updated.LegacyCostEligible)
	future, err := repository.create(ctx, g.ID, item.ID, MaintenanceEntryCreate{
		Name: "Future cost", CompletedDate: types.DateFromString("2026-12-27"), Cost: 25,
	}, now)
	require.NoError(t, err)
	require.False(t, future.LegacyCostEligible)
	rows, err := repository.listMaintenance(ctx, g.ID, &item.ID, MaintenanceFilters{Status: MaintenanceFilterStatusCompleted}, now)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	amounts := make(map[uuid.UUID]*float64)
	for _, row := range rows {
		require.True(t, row.CountsAsSpend)
		amounts[row.ID] = row.SpendAmount
	}
	require.Equal(t, map[uuid.UUID]*float64{
		created.ID: new(float64(125)), updated.ID: new(float64(75)),
	}, amounts)
}
