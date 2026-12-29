package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func eachItemPageDatabase(t *testing.T, run func(*testing.T, string, garageFixture, Context, repo.EntityOut)) {
	t.Helper()
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := usageFixture(t, f)
			run(t, driver, f, ctx, item)
		})
	}
}

func TestItemDetailRecords(t *testing.T) {
	eachItemPageDatabase(t, func(t *testing.T, _ string, f garageFixture, sc Context, item repo.EntityOut) {
		g := f.svc.Garage
		records := func(ctx Context, id uuid.UUID) repo.DetailRecords {
			detail, err := g.ItemDetail(ctx, id)
			require.NoError(t, err)
			return detail.Records
		}
		create := func(name string) uuid.UUID {
			row, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: 1, EntityTypeID: item.EntityType.ID})
			require.NoError(t, err)
			return row.ID
		}
		require.Equal(t, repo.DetailRecords{}, records(sc, item.ID), "a plain item offers no optional sections")

		metered := create("Metered")
		_, err := g.SaveMeter(sc, metered, uuid.Nil, repo.MeterUpdate{
			MeterSettings: repo.MeterSettings{Name: "Run time", Dimension: garage.Duration, Mode: garage.Counter, DisplayUnit: "h", PriorKnown: true}, RequestKey: "hours"}, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, repo.DetailRecords{Equipment: true}, records(sc, metered))

		covered := create("Covered")
		_, err = g.SaveGarageCoverage(sc, covered, uuid.Nil, repo.GarageCoverageUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "coverage"},
			GarageCoverageFields: repo.GarageCoverageFields{Name: "Engine plan", Kind: "powertrain", WarrantyTerms: garage.WarrantyTerms{ExpiresOn: "2030-01-01"}}}, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, repo.DetailRecords{Ownership: true, Warranties: 1}, records(sc, covered))

		// The item's own warranty, once linked, is not an additional contract.
		linked := create("Linked")
		require.NoError(t, f.client.GarageCoverageTerm.Create().SetEntityID(linked).SetName("Item warranty").SetKind("legacy").SetLegacyLinked(true).Exec(sc))
		require.Equal(t, repo.DetailRecords{Ownership: true}, records(sc, linked))

		// Every kind of schedule record keeps the service plans reachable.
		planned, noted := create("Planned"), create("Noted")
		require.NoError(t, f.client.SchedulePlan.Create().SetEntityID(planned).SetName("Yearly").SetBasis("preventive").Exec(sc))
		require.Equal(t, repo.DetailRecords{Schedules: true}, records(sc, planned))
		entry := f.client.MaintenanceEntry.Create().SetEntityID(noted).SetName("Checkup").SetScheduledDate(usageTestNow).SaveX(sc)
		require.NoError(t, f.client.ServiceAppointment.Create().SetEntityID(noted).SetEntryID(entry.ID).Exec(sc))
		require.Equal(t, repo.DetailRecords{Schedules: true}, records(sc, noted))

		// Ports count only for a member who may read the cable library.
		ported := create("Ported")
		require.NoError(t, f.client.CablePort.Create().SetGroupID(sc.GID).SetEntityID(ported).SetLabel("USB").SetConnectorKey("usb.c").
			SetTermination("receptacle").SetRole("bidirectional").SetDetails("").SetRevision(1).Exec(sc))
		require.Equal(t, repo.DetailRecords{}, records(sc, ported), "cable library off")
		_, err = f.repos.Groups.GroupUpdate(repo.WithCableActor(sc.Context, sc.UID, repo.CableWrite), sc.GID, repo.GroupUpdate{Name: "Usage household", Currency: "usd", CablesEnabled: new(true)})
		require.NoError(t, err)
		require.Equal(t, repo.DetailRecords{}, records(sc, ported), "no access to the cable library")
		reader := sc
		reader.Context = repo.WithCableActor(sc.Context, sc.UID, repo.CableRead)
		require.Equal(t, repo.DetailRecords{Equipment: true}, records(reader, ported))

		// Another collection sees neither the item nor its records.
		other, stranger := usageFixture(t, f)
		_, err = g.ItemDetail(other, metered)
		require.Error(t, err)
		require.Equal(t, repo.DetailRecords{}, records(other, stranger.ID))

		// Turning Garage off keeps old records reachable.
		_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: "Usage household", Currency: "usd", Garage: &repo.GarageSettingsUpdate{Enabled: new(false)}})
		require.NoError(t, err)
		require.True(t, records(sc, metered).Equipment)
	})
}

type saleFacts struct {
	To, Notes, Day, Kind string
	Price                float64
	Known                bool
}

func readSale(t *testing.T, f garageFixture, sc Context, id uuid.UUID) saleFacts {
	t.Helper()
	row, err := f.client.Entity.Get(sc, id)
	require.NoError(t, err)
	return saleFacts{To: row.SoldTo, Notes: row.SoldNotes, Day: types.DateFromDBTime(row.SoldDate).String(), Kind: row.GarageDispositionKind,
		Price: row.SoldPrice, Known: row.GarageSalePriceKnown}
}

func editItem(t *testing.T, f garageFixture, sc Context, id uuid.UUID, change func(*repo.EntityUpdate)) error {
	t.Helper()
	item, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, id)
	require.NoError(t, err)
	update, err := item.AsUpdate()
	require.NoError(t, err)
	change(&update)
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	return err
}

// The item form owns the buyer and sale notes; the Garage form owns date, price
// and kind. Neither may rewrite what the other holds.
func TestVehicleSaleKeepsIndependentFacts(t *testing.T) {
	eachItemPageDatabase(t, func(t *testing.T, _ string, f garageFixture, sc Context, _ repo.EntityOut) {
		g := f.svc.Garage
		key := uuid.NewString
		car := func(name string) uuid.UUID { return dispositionVehicle(t, f, sc, name).ID }
		version := func(id uuid.UUID) time.Time {
			report, err := g.OwnershipCosts(sc, id, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			return *report.ItemUpdatedAt
		}
		buyer := func(id uuid.UUID, to, notes string) {
			require.NoError(t, editItem(t, f, sc, id, func(u *repo.EntityUpdate) { u.SoldTo, u.SoldNotes = to, notes }))
		}
		dispose := func(id uuid.UUID, fields garage.DispositionFields, minor *int64, keep bool) error {
			_, err := g.SaveDisposition(sc, id, repo.DispositionInput{DispositionFields: fields, AmountMinor: minor, KeepAmount: keep,
				ExpectedUpdatedAt: version(id), ReviewDisposition: true, RequestKey: key()}, usageTestNow)
			return err
		}
		sell := func(id uuid.UUID, day string, minor *int64, keep bool) error {
			_, err := g.SaveOwnershipTransaction(sc, id, repo.OwnershipTransactionInput{Date: day, AmountMinor: minor, KeepAmount: keep,
				ExpectedUpdatedAt: version(id), ReviewSale: true, RequestKey: key()}, true, usageTestNow)
			return err
		}
		undo := func(id uuid.UUID) {
			_, err := g.ClearDisposition(sc, id, repo.DispositionClear{ExpectedUpdatedAt: version(id), RequestKey: key(), ConfirmGarageResume: true}, usageTestNow)
			require.NoError(t, err)
			detail, err := g.Vehicle(sc, id, false, true)
			require.NoError(t, err)
			require.Equal(t, garage.Active, detail.Lifecycle)
		}

		gift := car("Gift")
		require.NoError(t, dispose(gift, garage.DispositionFields{Kind: garage.DispositionGift, Precision: garage.DispositionYear, Date: "2025", Notes: "Handover"}, nil, false))
		buyer(gift, "A neighbor", "Keys in the drawer")
		require.NoError(t, dispose(gift, garage.DispositionFields{Kind: garage.DispositionGift, Precision: garage.DispositionYear, Date: "2024", Notes: "Handover"}, nil, true))
		require.Equal(t, saleFacts{To: "A neighbor", Notes: "Keys in the drawer", Kind: "gift"}, readSale(t, f, sc, gift))
		undo(gift)
		require.Equal(t, saleFacts{To: "A neighbor", Notes: "Keys in the drawer"}, readSale(t, f, sc, gift))

		sold := car("Sold then given")
		buyer(sold, "A cousin", "Paid by check")
		require.NoError(t, dispose(sold, garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionDay, Date: "2025-05-01"}, new(int64(1200)), false))
		require.NoError(t, dispose(sold, garage.DispositionFields{Kind: garage.DispositionGift, Precision: garage.DispositionDay, Date: "2025-05-01"}, nil, true))
		require.Equal(t, saleFacts{To: "A cousin", Notes: "Paid by check", Kind: "gift", Price: 12, Known: true}, readSale(t, f, sc, sold))

		// A sale recorded on the item is only a date until someone says more.
		for name, price := range map[string]struct {
			stored float64
			known  bool
		}{"fraction": {9000.125, false}, "unknown": {0, false}, "confirmed zero": {0, true}, "whole": {50, false}} {
			id := car("Inventory sale " + name)
			require.NoError(t, editItem(t, f, sc, id, func(u *repo.EntityUpdate) {
				u.SoldTo, u.SoldNotes, u.SoldPrice, u.SoldDate = "Buyer", "Notes", price.stored, types.DateFromString("2025-06-01")
				u.SetSoldPriceKnown = &price.known
			}))
			want := saleFacts{To: "Buyer", Notes: "Notes", Day: "2025-06-01", Price: price.stored, Known: price.known}
			require.Equal(t, want, readSale(t, f, sc, id), name)
			buyer(id, "Other buyer", "Notes")
			want.To = "Other buyer"
			require.Equal(t, want, readSale(t, f, sc, id), name)
			require.NoError(t, sell(id, "2025-06-02", nil, true))
			want.Day = "2025-06-02"
			require.Equal(t, want, readSale(t, f, sc, id), name)
			undo(id)
			want.Day = ""
			require.Equal(t, want, readSale(t, f, sc, id), name)
			require.NoError(t, editItem(t, f, sc, id, func(u *repo.EntityUpdate) { u.Description = "Unrelated" }))
			require.Equal(t, want, readSale(t, f, sc, id), name)
			report, err := g.OwnershipCosts(sc, id, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			require.Nil(t, report.Sale)
			require.False(t, report.DispositionRecorded)
			require.False(t, report.RecordedSalePriceInvalid, name)
			require.Equal(t, price.known || price.stored > 0, report.RecordedSalePrice != nil, name)
			require.NoError(t, dispose(id, garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionMonth, Date: "2025-06"}, nil, true))
			want.Kind = "sale"
			require.Equal(t, want, readSale(t, f, sc, id), name)
		}

		// A kept amount must be one that a backup can be restored with.
		broken := car("Broken price")
		for _, price := range []float64{-5, 1e18} {
			require.NoError(t, f.client.Entity.UpdateOneID(broken).SetSoldPrice(price).Exec(repo.FixtureCtx(sc)))
			report, err := g.OwnershipCosts(sc, broken, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			require.True(t, report.RecordedSalePriceInvalid)
			require.ErrorIs(t, sell(broken, "2025-06-01", nil, true), garage.ErrOwnershipCost)
			require.ErrorIs(t, dispose(broken, garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionUndated}, nil, true), garage.ErrOwnershipCost)
			require.InDelta(t, price, readSale(t, f, sc, broken).Price, 0)
		}
		require.ErrorIs(t, sell(broken, "2025-06-01", new(int64(100)), true), garage.ErrOwnershipCost, "a new and a kept amount contradict each other")
		require.NoError(t, sell(broken, "2025-06-01", new(int64(100)), false))
		cleared := car("Cleared price")
		require.NoError(t, f.client.Entity.UpdateOneID(cleared).SetSoldPrice(-5).Exec(repo.FixtureCtx(sc)))
		require.NoError(t, sell(cleared, "2025-06-01", nil, false))
		require.Zero(t, readSale(t, f, sc, cleared).Price)
	})
}

func TestKeptFractionalSaleRestores(t *testing.T) {
	eachItemPageDatabase(t, func(t *testing.T, driver string, f garageFixture, sc Context, placeholder repo.EntityOut) {
		require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, placeholder.ID, true))
		car := dispositionVehicle(t, f, sc, "Fractional sale")
		require.NoError(t, f.client.Entity.UpdateOneID(car.ID).SetSoldPrice(9000.125).Exec(repo.FixtureCtx(sc)))
		report, err := f.svc.Garage.OwnershipCosts(sc, car.ID, repo.OwnershipFilter{}, usageTestNow)
		require.NoError(t, err)
		_, err = f.svc.Garage.SaveDisposition(sc, car.ID, repo.DispositionInput{DispositionFields: garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionYear, Date: "2025"},
			KeepAmount: true, ExpectedUpdatedAt: *report.ItemUpdatedAt, ReviewDisposition: true, RequestKey: "keep"}, usageTestNow)
		require.NoError(t, err)
		backup := exportReminderFixture(t, f, sc)
		dst := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
		dc, other := usageFixture(t, dst)
		require.NoError(t, dst.repos.Entities.DeleteWithGarageConfirmation(dc, dc.GID, other.ID, true))
		job := importReminderFixture(t, dst, dc, backup)
		require.Equal(t, "completed", job.Status, job.Error)
		require.Equal(t, saleFacts{Kind: "sale", Price: 9000.125}, readSale(t, dst, dc, releaseFindItem(t, dst, dc, "Fractional sale")))
	})
}

func TestItemEditSaysWhetherZeroIsAPrice(t *testing.T) {
	eachItemPageDatabase(t, func(t *testing.T, _ string, f garageFixture, sc Context, item repo.EntityOut) {
		known := func() bool {
			row, err := f.client.Entity.Get(sc, item.ID)
			require.NoError(t, err)
			return row.GaragePurchasePriceKnown
		}
		set := func(price float64, flag *bool) {
			require.NoError(t, editItem(t, f, sc, item.ID, func(u *repo.EntityUpdate) {
				require.Nil(t, u.SetPurchasePriceKnown, "reading an item never states a price")
				u.PurchasePrice, u.SetPurchasePriceKnown = price, flag
			}))
		}
		set(0, new(true))
		require.True(t, known())
		set(0, nil)
		require.True(t, known(), "an unrelated edit keeps a confirmed zero")
		set(0, new(false))
		require.False(t, known())
		set(0, new(true))
		set(25, nil)
		require.False(t, known(), "a new price drops an old confirmation")
	})
}
