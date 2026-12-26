package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const (
	garageM3MigrationID     = 20261231000007
	testServiceCurrentOwner = "current_owner"
	testServiceUnknown      = "unknown"
)

func TestGaragePartsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), garageM3MigrationID)
			sc, host := usageFixture(t, f)
			part := newGaragePartItem(t, f, sc, "Replacement amplifier", 1)
			supply := newGaragePartItem(t, f, sc, "Wiring supplies", 4)
			checkPartsStockService(t, f, sc, host, supply)
			checkPartsInstallations(t, f, sc, host, part)
			checkPartsRoundTrip(t, f, sc, host, supply)
			checkInstallDuringService(t, f, sc, host, supply)
		})
	}
}

func checkInstallDuringService(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	role, err := g.SaveEquipmentRole(sc, host.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "m6-service-role"}, Component: "brake_pad", Position: "front", Name: "Front brake pads",
	}, usageTestNow)
	require.NoError(t, err)
	line := serviceLine("brake_pad.replace", nil)
	line.RoleID = &role.ID
	line.PartActions = []repo.ServicePartAction{{Kind: garage.FitPart, Order: 1, NewPart: &repo.NewServicePart{Name: "Service-created front pads"}}}
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1"}}
	visit := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "m6-atomic-service-fit"}, Title: "Replace pads", Date: "2025-02-15",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, Lines: []repo.ServiceLineInput{line}}
	_, err = g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, true, usageTestNow)
	require.NoError(t, err)
	count, err := f.client.Entity.Query().Where(entity.Name("Service-created front pads")).Count(sc)
	require.NoError(t, err)
	require.Zero(t, count)
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	saved, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 3)
	part, err := f.client.Entity.Query().Where(entity.Name("Service-created front pads")).Only(sc)
	require.NoError(t, err)
	page, err := g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 1)
	require.Equal(t, saved.Lines[0].ID, *page.Installations[0].FitLineID)
	removal := repo.ServiceCommand{RequestKey: "remove-service-with-installation", ExpectedRevision: saved.Revision}
	require.ErrorIs(t, g.DeleteServiceVisit(sc, host.ID, saved.ID, removal, usageTestNow), garage.ErrInstallationConflict)
	checkGarageStockBalance(t, f, sc, supply.ID, 3)
	inspect := serviceLine("brake_pad.inspect", nil)
	inspect.RoleID = &role.ID
	inspect.PhysicalTarget = &repo.ServiceComponentTarget{PartID: part.ID, InstallationID: &page.Installations[0].ID}
	visit.Date, visit.Title, visit.RequestKey, visit.Lines = "2025-02-16", "Inspect fitted pads", "m6-inspect-physical-part", []repo.ServiceLineInput{inspect}
	checked, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, inspect.PhysicalTarget, checked.Lines[0].PhysicalTarget)
	_, err = g.ChangeInstallations(sc, repo.InstallationCommandInput{RequestKey: "undo-fit-with-later-service",
		UndoOfID: page.Installations[0].ActionID, Reason: "Would invalidate dependent inspection"}, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrInstallationConflict)
}

func newGaragePartItem(t *testing.T, f garageFixture, sc Context, name string, quantity float64) repo.EntityOut {
	t.Helper()
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: quantity})
	require.NoError(t, err)
	return item
}

func checkPartsStockService(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	require.NoError(t, f.client.Entity.UpdateOneID(supply.ID).SetPurchasePrice(20).Exec(sc))
	g := f.svc.Garage
	line := serviceLine("engine_oil.replace", nil)
	line.Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1.125", ExistingPurchase: true}}
	in := repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: "m6-stock-first"}, Title: "Stock service", Date: "2025-02-01",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: "no_charge", Currency: "USD", TotalMinor: new(int64)},
		Lines:       []repo.ServiceLineInput{line}}
	_, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, true, usageTestNow)
	require.NoError(t, err)
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	visit, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)
	duplicate, err := g.SaveServiceVisit(sc, host.ID, uuid.Nil, in, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, visit.ID, duplicate.ID)
	require.Equal(t, "1.125", (*visit.Lines[0].Stock)[0].Quantity)
	checkGarageStockBalance(t, f, sc, supply.ID, 2.875)
	line.LineID = &visit.Lines[0].ID
	in.Lines = []repo.ServiceLineInput{line}
	in.ExpectedRevision = visit.Revision
	in.RequestKey = "m6-stock-edit"
	(*line.Stock)[0].Quantity = "4.125"
	_, err = g.SaveServiceVisit(sc, host.ID, visit.ID, in, false, usageTestNow)
	require.ErrorIs(t, err, garage.ErrStockConflict)
	checkGarageStockBalance(t, f, sc, supply.ID, 2.875)
	(*line.Stock)[0].Quantity = "2"
	updated := updatePartsStockConcurrently(t, g, sc, host.ID, visit.ID, in)
	require.Equal(t, visit.Lines[0].ID, updated.Lines[0].ID)
	checkGarageStockBalance(t, f, sc, supply.ID, 2)
	remove := repo.ServiceCommand{RequestKey: "m6-stock-delete", ExpectedRevision: updated.Revision}
	require.NoError(t, g.DeleteServiceVisit(sc, host.ID, visit.ID, remove, usageTestNow))
	require.NoError(t, g.DeleteServiceVisit(sc, host.ID, visit.ID, remove, usageTestNow))
	checkGarageStockBalance(t, f, sc, supply.ID, 4)
	ledger, err := f.client.GarageStockMovement.Query().Where(garagestockmovement.GroupID(sc.GID)).All(sc)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	for _, row := range ledger {
		require.Nil(t, row.LineID)
		require.Equal(t, visit.Lines[0].ID, row.SourceLineID)
	}
}

func updatePartsStockConcurrently(t *testing.T, g *GarageService, sc Context, host, id uuid.UUID, in repo.ServiceVisitInput) repo.ServiceVisit {
	t.Helper()
	type attempt struct {
		visit repo.ServiceVisit
		err   error
	}
	result := make(chan attempt, 2)
	for _, key := range []string{in.RequestKey, in.RequestKey + "-competing"} {
		go func(key string) {
			input := in
			input.RequestKey = key
			visit, err := g.SaveServiceVisit(sc, host, id, input, false, usageTestNow)
			result <- attempt{visit, err}
		}(key)
	}
	first, second := <-result, <-result
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, repo.ErrServiceRevision)
	return first.visit
}

func checkGarageStockBalance(t *testing.T, f garageFixture, sc Context, id uuid.UUID, balance float64) {
	t.Helper()
	item, err := f.client.Entity.Get(sc, id)
	require.NoError(t, err)
	require.InDelta(t, balance, item.Quantity, 0.00000001)
}

func checkPartsInstallations(t *testing.T, f garageFixture, sc Context, host, part repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	other := newGaragePartItem(t, f, sc, "Second host", 1)
	fit := repo.InstallationCommandInput{RequestKey: "m6-fit", Changes: []repo.InstallationChangeInput{
		{Kind: garage.FitPart, PartID: part.ID, HostID: &host.ID, At: garage.UsagePoint{Date: "2025-02-10", Order: 1}},
	}}
	preview, err := g.ChangeInstallations(sc, fit, true, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, preview.ID)
	page, err := g.Installations(sc, host.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Empty(t, page.Installations)
	result, err := g.ChangeInstallations(sc, fit, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, result.Changes, 1)
	current := result.Changes[0]
	move := repo.InstallationCommandInput{RequestKey: "m6-transfer", Changes: []repo.InstallationChangeInput{
		{Kind: garage.TransferPart, PartID: part.ID, HostID: &other.ID, InstallationID: &current.ID,
			ExpectedRevision: current.Revision, At: garage.UsagePoint{Date: "2025-02-12", Order: 1}},
	}}
	moved, err := g.ChangeInstallations(sc, move, false, usageTestNow)
	require.NoError(t, err)
	require.Len(t, moved.Changes, 2)
	undo := repo.InstallationCommandInput{RequestKey: "m6-undo", UndoOfID: moved.ID, Reason: "Incorrect vehicle"}
	undone, err := g.ChangeInstallations(sc, undo, false, usageTestNow)
	require.NoError(t, err)
	duplicate, err := g.ChangeInstallations(sc, undo, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, undone.ID, duplicate.ID)
	page, err = g.Installations(sc, part.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 2)
	for _, installed := range page.Installations {
		if installed.HostID == host.ID {
			require.Nil(t, installed.End)
			require.False(t, installed.Voided)
		} else {
			require.True(t, installed.Voided)
		}
	}
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, part.ID, true), repo.ErrPartsHistory)
}

func checkPartsRoundTrip(t *testing.T, f garageFixture, sc Context, host, supply repo.EntityOut) {
	t.Helper()
	dst, err := f.repos.Groups.GroupCreate(sc, "Restored parts", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	archive, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	key := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), archive, nil))
	importJob, err := f.repos.Exports.CreateImport(sc, dst.ID, key, int64(len(archive)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, dst.ID, sc.UID, importJob.ID)
	result, err := f.repos.Exports.Get(sc, dst.ID, importJob.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	copyOfHost, err := f.client.Entity.Query().Where(entity.Name(host.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	copyOfSupply, err := f.client.Entity.Query().Where(entity.Name(supply.Name), entity.HasGroupWith(group.ID(dst.ID))).Only(sc)
	require.NoError(t, err)
	require.InDelta(t, 4.0, copyOfSupply.Quantity, 0.00000001)
	dest := sc
	dest.GID = dst.ID
	page, err := f.svc.Garage.Installations(dest, copyOfHost.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Installations, 1)
	require.Equal(t, copyOfHost.ID, page.Installations[0].HostID)
	ledger, err := f.client.GarageStockMovement.Query().Where(garagestockmovement.GroupID(dst.ID)).All(sc)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	for _, row := range ledger {
		require.Equal(t, copyOfSupply.ID, row.ItemID)
		require.Equal(t, ledger[0].SourceLineID, row.SourceLineID)
	}
}
