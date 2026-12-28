package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageNestedMountedUsagePrefersCompleteAncestor(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, _ := usageFixture(t, f)
			ancestor := newGaragePartItem(t, f, sc, "Fixture complete ancestor", 1)
			host := newGaragePartItem(t, f, sc, "Fixture partial host", 1)
			part := newGaragePartItem(t, f, sc, "Fixture mounted child", 1)
			g := f.svc.Garage
			now := time.Date(2025, 2, 11, 18, 0, 0, 0, time.UTC)
			const measure = "Fixture mounted distance"
			settings := repo.MeterUpdate{RequestKey: "ancestor-meter", MeterSettings: repo.MeterSettings{Name: measure, Dimension: garage.Distance, Mode: garage.Counter, DisplayUnit: "km", Primary: true}}
			ancestorMeter, err := g.SaveMeter(sc, ancestor.ID, uuid.Nil, settings, now)
			require.NoError(t, err)
			settings.RequestKey = "direct-meter"
			directMeter, err := g.SaveMeter(sc, host.ID, uuid.Nil, settings, now)
			require.NoError(t, err)
			const start, end = "2025-02-01", "2025-02-10"
			read := func(itemID, meterID uuid.UUID, date, value, key string) uuid.UUID {
				t.Helper()
				reading, err := g.RecordReading(sc, testCounterReading(itemID, meterID, date, value, "km", key), now)
				require.NoError(t, err)
				return reading.ID
			}
			first := read(ancestor.ID, ancestorMeter.ID, start, "1000", "ancestor-first")
			last := read(ancestor.ID, ancestorMeter.ID, end, "1100", "ancestor-last")
			read(host.ID, directMeter.ID, "2025-02-03", "10", "partial-first")
			read(host.ID, directMeter.ID, "2025-02-04", "20", "partial-last")
			fit := func(key string, partID, hostID uuid.UUID, links []repo.InstallationReadingInput) repo.InstallationView {
				t.Helper()
				action, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: key, Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: partID, HostID: &hostID, At: garage.UsagePoint{Date: start, Order: 1}, FitReadings: links}}}, false, now)
				require.NoError(t, err)
				return action.Changes[0]
			}
			ancestorFit := fit("fit-host", host.ID, ancestor.ID, []repo.InstallationReadingInput{{MeterID: ancestorMeter.ID, ReadingID: first}})
			partFit := fit("fit-child", part.ID, host.ID, nil)
			remove := func(key string, partID uuid.UUID, current repo.InstallationView, links []repo.InstallationReadingInput) {
				t.Helper()
				_, err := g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: key, Changes: []repo.InstallationChangeInput{{Kind: garage.RemovePart, PartID: partID, InstallationID: &current.ID, ExpectedRevision: current.Revision, At: garage.UsagePoint{Date: end, Order: 1}, RemovalReadings: links}}}, false, now)
				require.NoError(t, err)
			}
			remove("remove-child", part.ID, partFit, nil)
			remove("remove-host", host.ID, ancestorFit, []repo.InstallationReadingInput{{MeterID: ancestorMeter.ID, ReadingID: last}})
			usage, err := g.ComponentUsage(sc, part.ID, garage.Distance, measure, "km", now)
			require.NoError(t, err)
			require.Equal(t, "100", usage.Known)
			require.Equal(t, "100", usage.KnownNormalized)
			require.Equal(t, end, usage.MeasuredThrough)
			require.Empty(t, usage.GapPeriods)
			require.Empty(t, usage.Gaps)
		})
	}
}
