package services

import (
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageNestedAssemblyClockRejectsContradiction(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, host := usageFixture(t, f)
			child := newGaragePartItem(t, f, sc, "Nested child", 1)
			middle := newGaragePartItem(t, f, sc, "Nested middle", 1)
			ancestor := newGaragePartItem(t, f, sc, "Nested ancestor", 1)
			fit := func(key string, part, host repo.EntityOut, clock string, order int) repo.InstallationCommandInput {
				return repo.InstallationCommandInput{RequestKey: key, Changes: []repo.InstallationChangeInput{{Kind: garage.FitPart, PartID: part.ID, HostID: &host.ID, At: garage.UsagePoint{Date: "2025-02-05", Time: clock, Order: order}}}}
			}
			g := f.svc.Garage
			_, err := g.ChangeInstallations(sc, fit("clock-child", child, middle, "11:00", 1), false, usageTestNow)
			require.NoError(t, err)
			mid, err := g.ChangeInstallations(sc, fit("clock-middle", middle, ancestor, "", 2), false, usageTestNow)
			require.NoError(t, err)
			require.Empty(t, mid.Changes[0].Start.Time)
			count := f.client.GarageInstallation.Query().CountX(sc)
			actions := f.client.GarageInstallationAction.Query().CountX(sc)
			receipts := f.client.GarageCommandReceipt.Query().CountX(sc)
			bad := fit("clock-ancestor", ancestor, host, "10:00", 3)
			for _, preview := range []bool{true, false} {
				_, err = g.ChangeInstallations(sc, bad, preview, usageTestNow)
				require.ErrorIs(t, err, garage.ErrInstallationInput)
				require.Equal(t, count, f.client.GarageInstallation.Query().CountX(sc))
				require.Equal(t, actions, f.client.GarageInstallationAction.Query().CountX(sc))
				require.Equal(t, receipts, f.client.GarageCommandReceipt.Query().CountX(sc))
			}
			bad.Changes[0].At.Time = "12:00"
			valid, err := g.ChangeInstallations(sc, bad, false, usageTestNow)
			require.NoError(t, err)
			fitted := valid.Changes[0]
			require.Equal(t, "12:00", fitted.Start.Time)
			correction := repo.InstallationCommandInput{RequestKey: "clock-ancestor-correction", Changes: []repo.InstallationChangeInput{{Kind: garage.CorrectFit, PartID: ancestor.ID, InstallationID: &fitted.ID, ExpectedRevision: fitted.Revision, At: garage.UsagePoint{Date: fitted.Start.Date, Time: "10:00", Order: fitted.Start.Order}}}}
			_, err = g.ChangeInstallations(sc, correction, false, usageTestNow)
			require.ErrorIs(t, err, garage.ErrInstallationInput)
			page, err := g.Installations(sc, middle.ID, uuid.Nil, 10)
			require.NoError(t, err)
			middleIndex := slices.IndexFunc(page.Installations, func(row repo.InstallationView) bool { return row.ID == mid.Changes[0].ID })
			require.GreaterOrEqual(t, middleIndex, 0)
			require.Empty(t, page.Installations[middleIndex].Start.Time)
			page, err = g.Installations(sc, ancestor.ID, uuid.Nil, 10)
			require.NoError(t, err)
			ancestorIndex := slices.IndexFunc(page.Installations, func(row repo.InstallationView) bool { return row.ID == fitted.ID })
			require.GreaterOrEqual(t, ancestorIndex, 0)
			require.Equal(t, fitted.Start, page.Installations[ancestorIndex].Start)
			require.Equal(t, fitted.Revision, page.Installations[ancestorIndex].Revision)
		})
	}
}
