package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestUsageConvertedDisplayRoundTripDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			service := f.svc.Garage
			settings := repo.MeterUpdate{
				MeterSettings: repo.MeterSettings{Name: "Distance meter", Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", AnnualUse: new("1")},
				RequestKey:    "create distance meter",
			}
			meter, err := service.SaveMeter(sc, item.ID, uuid.Nil, settings, usageTestNow)
			require.NoError(t, err)
			reading, err := service.RecordReading(sc, testCounterReading(item.ID, meter.ID, "2026-08-05", "1", "km", "initial reading"), usageTestNow)
			require.NoError(t, err)
			require.Equal(t, "1", reading.Display)

			settings.RequestKey = "change display only"
			settings.ExpectedRevision = meter.Revision
			settings.DisplayUnit = "mi"
			settings.AnnualUse = nil
			meter, err = service.SaveMeter(sc, item.ID, meter.ID, settings, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, new("0.621371"), meter.AnnualUse)
			page, err := service.MeterHistory(sc, item.ID, meter.ID, uuid.Nil, 30, usageTestNow)
			require.NoError(t, err)
			require.Len(t, page.Readings, 1)
			require.Equal(t, "0.621371", page.Readings[0].Display)
			require.Equal(t, "1", page.Readings[0].RawValue)
			require.Equal(t, "km", page.Readings[0].Unit)
			storedReading, err := f.client.UsageReading.Get(sc, reading.ID)
			require.NoError(t, err)
			require.Equal(t, "1", storedReading.NormalizedValue)
			storedMeter, err := f.client.UsageMeter.Get(sc, meter.ID)
			require.NoError(t, err)
			require.Equal(t, new("1"), storedMeter.AnnualOverride)

			// Re-enter the displayed decimal as an independent observed
			// reading/annual override: accepted as the explicitly entered
			// approximate value without changing the original meter history.
			approximate := *meter.AnnualUse
			settings.Name = "Re-entered display"
			settings.RequestKey = "create another meter"
			settings.ExpectedRevision = 0
			settings.AnnualUse = &approximate
			other, err := service.SaveMeter(sc, item.ID, uuid.Nil, settings, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, &approximate, other.AnnualUse)
			copied, err := service.RecordReading(sc, testCounterReading(item.ID, other.ID, "2026-08-05", page.Readings[0].Display, "mi", "copy display"), usageTestNow)
			require.NoError(t, err)
			require.Equal(t, approximate, copied.RawValue)
			require.Equal(t, "mi", copied.Unit)
			require.Equal(t, approximate, copied.Display)
			original, err := f.client.UsageReading.Get(sc, reading.ID)
			require.NoError(t, err)
			require.Equal(t, storedReading.NormalizedValue, original.NormalizedValue)
		})
	}
}
