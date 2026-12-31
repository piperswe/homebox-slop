package inbox

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func TestMaintenanceCalendar(t *testing.T) {
	r := repo.MaintenanceEntryWithDetails{Today: "2026-12-30", EffectiveStatus: repo.MaintenanceFilterStatusScheduled}
	for _, day := range []string{"", "2026-12-31"} {
		r.ScheduledDate = types.DateFromString(day)
		_, ok := Maintenance(r, "2000-01-01")
		require.False(t, ok)
	}
	r.ScheduledDate = types.DateFromString(r.Today)
	e, ok := Maintenance(r, "2000-01-01")
	require.True(t, ok)
	require.Equal(t, "complete", e.Actions[0].Kind)
	// Without a collection calendar the caller's date decides.
	bare := repo.MaintenanceEntryWithDetails{EffectiveStatus: repo.MaintenanceFilterStatusScheduled}
	bare.ScheduledDate = types.DateFromString("2026-12-28")
	_, ok = Maintenance(bare, "2026-12-30")
	require.True(t, ok)
	_, ok = Maintenance(bare, "2026-12-27")
	require.False(t, ok)
	r.AppointmentID = &r.ID
	e, ok = Maintenance(r, "2000-01-01")
	require.True(t, ok)
	require.Equal(t, "open", e.Actions[0].Kind)
	r.CompletedDate = r.ScheduledDate
	_, ok = Maintenance(r, "2000-01-01")
	require.False(t, ok)
}

func TestDuplicateID(t *testing.T) {
	e := Duplicate(repo.SerialTwin{LowID: uuid.New(), HighID: uuid.New(), Key: "0123456789abcdef"})
	require.Len(t, e.ID, 92)
	require.Len(t, e.Actions, 3)
}

func TestWarrantyLinkedOnlyOnce(t *testing.T) {
	item, term := uuid.New(), uuid.New()
	day := types.DateFromString("2026-12-25")
	rows := []repo.WarrantyRow{{ID: item, Name: "Trail bike", Expires: day}}
	overview := repo.GarageWarrantyOverview{Warranties: []repo.GarageWarrantyOverviewRow{
		{ItemID: item, ID: term, LegacyLinked: true, ExpiresOn: day.String(), State: "active"},
		{ItemID: item, ID: uuid.New(), ExpiresOn: day.String(), State: "expired"},
	}}
	entries := Warranties(rows, overview, day, day)
	require.Len(t, entries, 1)
	require.Equal(t, "warranty:"+term.String()+":"+day.String(), entries[0].ID)
	require.Equal(t, "/item/"+item.String(), entries[0].Actions[0].Href)
}
