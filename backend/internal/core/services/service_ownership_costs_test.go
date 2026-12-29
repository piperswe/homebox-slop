package services

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const ownershipTestDay = "2025-03-16"

func TestHistoricalRegistrationOwnershipCosts(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			const day = "2026-12-10"
			issue := repo.ServiceLineInput{OperationKey: "registration.record", OperationRevision: 1}
			renew := repo.ServiceLineInput{OperationKey: "registration.service", OperationRevision: 1}
			record := func(title string, total *int64, lines ...repo.ServiceLineInput) uuid.UUID {
				t.Helper()
				cost := garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}
				if total != nil {
					cost.CostKind, cost.Currency, cost.TotalMinor = "actual", "usd", total
				}
				row, err := g.SaveHistoricalService(ctx, item.ID, uuid.Nil, repo.HistoricalServiceInput{
					ServiceCommand: repo.ServiceCommand{RequestKey: title}, Title: title,
					HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: day, DateTo: day},
					ServiceCost:    cost, Confidence: verifiedServiceEvidence, Provenance: "invoice", Lines: lines,
				}, usageTestNow)
				require.NoError(t, err)
				return row.ID
			}
			issued := record("Registration issuance", new(int64(2500)), issue)
			renewed := record("Registration renewal", new(int64(4000)), renew)
			unknown := record("Registration with unknown payment", nil, renew)
			renew.AmountMinor = new(int64(1200))
			mixed := record("Mixed registration and maintenance", new(int64(5000)), renew,
				repo.ServiceLineInput{OperationKey: "vehicle.inspect", OperationRevision: 1})

			report := func(category garage.CostCategory) repo.OwnershipReport {
				t.Helper()
				out, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{Category: category}, usageTestNow)
				require.NoError(t, err)
				return out
			}
			all := report("")
			require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "38.00"}}, all.MaintenanceYTD.Amounts)
			require.Zero(t, all.MaintenanceYTD.MissingAmounts)
			byID := make(map[uuid.UUID][]garage.CostPortion)
			for _, event := range all.Events {
				byID[event.ID] = event.Portions
			}
			registration := func(amount int64) garage.CostPortion {
				return garage.CostPortion{Category: garage.CostRegistration,
					Amount: &garage.CostAmount{Currency: "usd", Exponent: 2, Minor: amount}}
			}
			require.Equal(t, []garage.CostPortion{registration(2500)}, byID[issued])
			require.Equal(t, []garage.CostPortion{registration(4000)}, byID[renewed])
			require.Equal(t, []garage.CostPortion{{Category: garage.CostRegistration}}, byID[unknown])
			require.ElementsMatch(t, []garage.CostPortion{registration(1200), {
				Category: garage.CostMaintenance, Amount: &garage.CostAmount{Currency: "usd", Exponent: 2, Minor: 3800},
			}}, byID[mixed])

			filtered := report(garage.CostRegistration)
			require.Len(t, filtered.Events, 4)
			require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "77.00"}}, filtered.Totals.Amounts)
			require.Equal(t, 1, filtered.Totals.MissingAmounts)
			maintenance := report(garage.CostMaintenance)
			require.Len(t, maintenance.Events, 1)
			require.Equal(t, mixed, maintenance.Events[0].ID)

			_, err := g.SaveDisposition(ctx, item.ID, repo.DispositionInput{
				DispositionFields: garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionDay, Date: "2026-12-15"},
				ExpectedUpdatedAt: *all.ItemUpdatedAt, RequestKey: "sell registered vehicle", ReviewDisposition: true,
			}, usageTestNow)
			require.NoError(t, err)
			former := report(garage.CostRegistration)
			require.NotNil(t, former.Disposition)
			require.Equal(t, filtered.Events, former.Events)
			require.Equal(t, filtered.Totals, former.Totals)
		})
	}
}

func TestOwnershipDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), catalogPreviousMigration)
			ctx, item := garageOwnershipFixture(t, f)
			checkOwnershipLifecycle(t, f, ctx, item)
			checkOwnershipBuyerAndCSV(t, f, ctx, item)
			checkOwnershipRestore(t, f, ctx, item)
			checkForeignVisitAndInvoicePrecision(t, f, ctx, item)
			checkConcurrentExpense(t, f, ctx, item)
			checkExpenseNullableEdits(t, f, ctx, item)
		})
	}
}

func TestOwnershipInventoryMaintenanceSpend(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			cost := func(value float64) repo.OptionalMaintenanceCost {
				return repo.OptionalMaintenanceCost{Present: true, Value: &value}
			}
			completed := types.DateFromString(ownershipTestDay)
			create := func(input repo.MaintenanceEntryCreate) repo.MaintenanceEntry {
				t.Helper()
				row, err := f.repos.MaintEntry.Create(ctx, ctx.GID, item.ID, input)
				require.NoError(t, err)
				return row
			}
			actual := create(repo.MaintenanceEntryCreate{Name: "Actual cost", CompletedDate: completed,
				MaintenanceCostUpdate: repo.MaintenanceCostUpdate{ActualCost: cost(125)}})
			scheduled := create(repo.MaintenanceEntryCreate{Name: "Historical cost", ScheduledDate: completed})
			historical, err := f.repos.MaintEntry.Update(ctx, ctx.GID, scheduled.ID, repo.MaintenanceEntryUpdate{
				Name: scheduled.Name, CompletedDate: completed, Cost: new(float64(75)),
			})
			require.NoError(t, err)
			require.True(t, historical.LegacyCostEligible)
			estimate := create(repo.MaintenanceEntryCreate{Name: "Estimate only", CompletedDate: completed,
				MaintenanceCostUpdate: repo.MaintenanceCostUpdate{EstimatedCost: cost(50)}})
			create(repo.MaintenanceEntryCreate{Name: "Scheduled work", ScheduledDate: types.DateFromString("2035-06-01"),
				MaintenanceCostUpdate: repo.MaintenanceCostUpdate{EstimatedCost: cost(50)}})
			patch := func(update repo.MaintenanceCostUpdate) {
				t.Helper()
				_, err := f.repos.MaintEntry.Patch(ctx, ctx.GID, historical.ID,
					repo.MaintenanceEntryPatch{MaintenanceCostUpdate: update})
				require.NoError(t, err)
			}
			check := func(historicalMinor *int64, total string, missing int) {
				t.Helper()
				report, err := f.svc.Garage.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{Category: garage.CostLegacy}, usageTestNow)
				require.NoError(t, err)
				require.Len(t, report.Events, 3)
				amounts := make(map[uuid.UUID]*garage.CostAmount)
				for _, event := range report.Events {
					require.Len(t, event.Portions, 1)
					amounts[event.ID] = event.Portions[0].Amount
				}
				require.Equal(t, &garage.CostAmount{Currency: "usd", Exponent: 2, Minor: 12500}, amounts[actual.ID])
				require.Contains(t, amounts, estimate.ID)
				require.Nil(t, amounts[estimate.ID])
				require.Contains(t, amounts, historical.ID)
				if historicalMinor == nil {
					require.Nil(t, amounts[historical.ID])
				} else {
					require.Equal(t, &garage.CostAmount{Currency: "usd", Exponent: 2, Minor: *historicalMinor}, amounts[historical.ID])
				}
				require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: total}}, report.Totals.Amounts)
				require.Equal(t, missing, report.Totals.MissingAmounts)
			}
			patch(repo.MaintenanceCostUpdate{EstimatedCost: cost(50)})
			check(new(int64(7500)), "200.00", 1)
			patch(repo.MaintenanceCostUpdate{ActualCost: cost(90)})
			check(new(int64(9000)), "215.00", 1)
			patch(repo.MaintenanceCostUpdate{ActualCost: cost(0)})
			check(new(int64(0)), "125.00", 1)
			patch(repo.MaintenanceCostUpdate{ActualCost: repo.OptionalMaintenanceCost{Present: true}})
			check(nil, "125.00", 2)
		})
	}
}

func TestOwnershipInventoryPricePresence(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			soldDay := types.DateFromString("2025-09-01")
			current, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			transaction := func(sale bool, amount int64, key string) {
				t.Helper()
				day := ownershipTestDay
				if sale {
					day = soldDay.String()
				}
				current, err = g.SaveOwnershipTransaction(ctx, item.ID, repo.OwnershipTransactionInput{
					Date: day, AmountMinor: &amount, ExpectedUpdatedAt: *current.ItemUpdatedAt, RequestKey: key, ReviewSale: sale,
				}, sale, usageTestNow)
				require.NoError(t, err)
			}
			inventory := repo.EntityUpdate{ID: item.ID, Name: item.Name, Quantity: 1, PurchasePrice: 30000,
				PurchaseDate: types.DateFromString(ownershipTestDay), ConfirmGarageResume: true}
			saveInventory := func() {
				t.Helper()
				_, err := f.repos.Entities.UpdateByGroup(ctx, ctx.GID, inventory)
				require.NoError(t, err)
				current, err = g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
				require.NoError(t, err)
			}
			transaction(false, 3_000_000, "confirmed-purchase-price")
			transaction(true, 2_500_000, "confirmed-sale-price")
			require.Equal(t, "5000.00", current.Lifecycle.Ownership[0].Amount)
			saveInventory()
			require.Nil(t, current.Sale)
			inventory.SoldDate = soldDay
			saveInventory()
			require.Nil(t, current.Sale)
			require.True(t, current.Lifecycle.Partial)
			require.Empty(t, current.Lifecycle.Ownership)
			inventory.PurchasePrice = 0
			saveInventory()
			require.Nil(t, current.Purchase)

			transaction(false, 0, "confirmed-free-purchase")
			transaction(true, 0, "confirmed-free-sale")
			inventory.Name = "Ownership item after rename"
			saveInventory()
			require.NotNil(t, current.Purchase)
			require.Zero(t, current.Purchase.Minor)
			require.NotNil(t, current.Sale)
			require.Zero(t, current.Sale.Minor)
			require.False(t, current.Lifecycle.Partial)
			inventory.SoldDate = types.Date{}
			saveInventory()
			require.Nil(t, current.Sale)
			// The way field sync, merge and MCP save: read the item and write it back.
			stored, err := f.repos.Entities.GetOneByGroup(ctx, ctx.GID, item.ID)
			require.NoError(t, err)
			roundTrip, err := stored.AsUpdate()
			require.NoError(t, err)
			_, err = f.repos.Entities.UpdateByGroup(ctx, ctx.GID, roundTrip)
			require.NoError(t, err)
			inventory.SoldDate = soldDay
			saveInventory()
			require.NotNil(t, current.Sale, "a sale without its date still sold for nothing")
			require.Zero(t, current.Sale.Minor)
			require.False(t, current.Lifecycle.Partial)
			// Another price, and back to a zero nobody confirmed.
			inventory.SoldPrice = 5
			saveInventory()
			inventory.SoldPrice = 0
			saveInventory()
			require.Nil(t, current.Sale)
			require.NotNil(t, current.Purchase)
			require.True(t, current.Lifecycle.Partial)
			portfolio, err := g.OwnershipCosts(ctx, uuid.Nil, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, 1, portfolio.Portfolio.Incomplete)
			require.Empty(t, portfolio.Portfolio.Realized)
			item.Name = inventory.Name
			restoredCtx, restoredID := restoreOwnershipFixture(t, f, ctx, item)
			restored, err := g.OwnershipCosts(restoredCtx, restoredID, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			require.Nil(t, restored.Sale)
			require.Equal(t, current.Purchase, restored.Purchase)
			require.True(t, restored.Lifecycle.Partial)
		})
	}
}

func TestOwnershipValuationMirrorPrecision(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			setPrecision := func(exponent int) {
				g.currencies = currencies.NewCurrencyService([]currencies.Currency{{Code: "USD", Decimals: exponent}})
			}
			setPrecision(3)
			initial, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			_, err = g.SaveOwnershipTransaction(ctx, item.ID, repo.OwnershipTransactionInput{Date: ownershipTestDay,
				AmountMinor: new(int64(20_000)), ExpectedUpdatedAt: *initial.ItemUpdatedAt, RequestKey: "precision-purchase"}, false, usageTestNow)
			require.NoError(t, err)
			saved, err := g.OwnershipValuationSave(ctx, item.ID, uuid.Nil, repo.OwnershipValuationInput{Date: "2025-04-01",
				AmountMinor: 10_123, Source: "Dated appraisal", ServiceCommand: repo.ServiceCommand{RequestKey: "precision-appraisal"}}, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, 3, saved.Price.Exponent)

			check := func(scope Context, id uuid.UUID, exponent int, expectedMarket string) repo.OwnershipReport {
				t.Helper()
				report, err := g.OwnershipCosts(scope, id, repo.OwnershipFilter{}, usageTestNow)
				require.NoError(t, err)
				require.Equal(t, exponent, report.CurrencyExponent)
				require.NotNil(t, report.Valuation)
				portfolio, err := g.OwnershipCosts(scope, uuid.Nil, repo.OwnershipFilter{}, usageTestNow)
				require.NoError(t, err)
				require.NotNil(t, portfolio.Portfolio)
				require.Equal(t, []garage.CurrencyTotal{{Currency: saved.Price.Currency, Amount: expectedMarket}}, portfolio.Portfolio.MarketValue)
				require.Equal(t, report.Lifecycle.Ownership, portfolio.Portfolio.Estimated)
				return report
			}

			setPrecision(2)
			restoredCtx, restoredID := restoreOwnershipFixture(t, f, ctx, item)
			for _, precision := range []struct {
				exponent  int
				ownership string
			}{{2, "9.877"}, {4, "9.8770"}} {
				setPrecision(precision.exponent)
				for _, report := range []repo.OwnershipReport{
					check(ctx, item.ID, precision.exponent, "10.123"), check(restoredCtx, restoredID, precision.exponent, "10.123"),
				} {
					require.Equal(t, saved.Price, report.Valuation.Price)
					require.NotNil(t, report.Valuation.ID)
					require.Len(t, report.Valuations, 1)
					require.Equal(t, precision.ownership, report.Lifecycle.Ownership[0].Amount)
				}
			}
			setPrecision(2)
			olderInput := repo.OwnershipValuationInput{Date: ownershipTestDay, AmountMinor: 900, Source: "Earlier appraisal",
				ServiceCommand: repo.ServiceCommand{RequestKey: "earlier-valuation"}}
			older, err := g.OwnershipValuationSave(ctx, item.ID, uuid.Nil, olderInput, usageTestNow)
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetEstimatedMarketValue(11.25).
				SetEstimatedMarketValueJustification("Independent inventory appraisal").Exec(repo.FixtureCtx(ctx)))
			olderInput.AmountMinor = 950
			olderInput.ServiceCommand = repo.ServiceCommand{RequestKey: "correct-earlier-valuation", ExpectedRevision: older.Revision}
			corrected, err := g.OwnershipValuationSave(ctx, item.ID, *older.ID, olderInput, usageTestNow)
			require.NoError(t, err)
			report := check(ctx, item.ID, 2, "11.25")
			require.Nil(t, report.Valuation.ID)
			require.Equal(t, int64(1125), report.Valuation.Price.Minor)
			require.Equal(t, "Independent inventory appraisal", report.Valuation.Source)
			require.Len(t, report.Valuations, 3)
			require.Equal(t, saved.Price, report.Valuations[1].Price)
			require.Equal(t, corrected.Price, report.Valuations[2].Price)

			current, err := g.OwnershipValuationSave(ctx, item.ID, *saved.ID, repo.OwnershipValuationInput{Date: saved.Date,
				AmountMinor: 12_345, Source: "Corrected current appraisal",
				ServiceCommand: repo.ServiceCommand{RequestKey: "correct-current-valuation", ExpectedRevision: saved.Revision}}, usageTestNow)
			require.NoError(t, err)
			report = check(ctx, item.ID, 2, "12.345")
			require.Equal(t, current.ID, report.Valuation.ID)
			require.Equal(t, current.Price, report.Valuation.Price)
		})
	}
}

func TestOwnershipBuyerProvenanceAndTaskDateBounds(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			const earlier = "2024-01-09"
			project, err := g.SaveRestorationProject(ctx, item.ID, uuid.Nil, repo.RestorationProjectInput{
				Name: "Archived work", Status: "planned", IssueRequest: repo.IssueRequest{RequestKey: "buyer-date-test-project"},
			}, usageTestNow)
			require.NoError(t, err)
			recordVisit := func(day string) uuid.UUID {
				t.Helper()
				visit := ownershipVisit("Work on restoration", "usd", 100)
				visit.Date, visit.RequestKey = day, "buyer-date-test-"+day
				saved, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, visit, false, usageTestNow)
				require.NoError(t, err)
				return saved.ID
			}
			priorVisit, currentVisit := recordVisit(earlier), recordVisit(ownershipTestDay)
			provenance := func(title, day string) *ent.GarageProvenanceCreate {
				return f.client.GarageProvenance.Create().SetEntityID(item.ID).SetKind("configuration").
					SetOriginality(unknownOriginality).SetConfidence(reportedClaim).SetSource("Archive").
					SetPrecision("day").SetDateFrom(day).SetDateTo(day).SetSubject(title)
			}
			task := func(title string, visitID *uuid.UUID, position int) *ent.GarageRestorationTaskCreate {
				return f.client.GarageRestorationTask.Create().SetProjectID(project.ID).SetNillableVisitID(visitID).
					SetPosition(position).SetName(title).SetPhase("work").SetStatus("completed").SetProgress(100)
			}
			const earlierCount = 1502
			for start := 0; start < earlierCount; start += 40 {
				var priorProvenance []*ent.GarageProvenanceCreate
				var priorTasks []*ent.GarageRestorationTaskCreate
				for i := start; i < min(start+40, earlierCount); i++ {
					priorProvenance = append(priorProvenance, provenance("Prior provenance", earlier))
					priorTasks = append(priorTasks, task("Prior restoration work", &priorVisit, i))
				}
				require.NoError(t, f.client.GarageProvenance.CreateBulk(priorProvenance...).Exec(ctx))
				require.NoError(t, f.client.GarageRestorationTask.CreateBulk(priorTasks...).Exec(ctx))
			}
			const currentProvenance, currentTask = "Current configuration evidence", "Current restoration work"
			require.NoError(t, provenance(currentProvenance, ownershipTestDay).Exec(ctx))
			require.NoError(t, task(currentTask, &currentVisit, earlierCount).Exec(ctx))
			require.NoError(t, task("Unlinked completed task", nil, earlierCount+1).Exec(ctx))
			require.NoError(t, provenance("Partially overlapping provenance", ownershipTestDay).
				SetPrecision("range").SetDateTo("2025-03-18").Exec(ctx))

			fields := garage.BuyerHistorySelection{Build: true, Provenance: true, Titles: true,
				CostPeriod: garage.CostPeriod{From: ownershipTestDay, To: ownershipTestDay}}
			report, err := g.GarageBuyerHistory(ctx, item.ID, fields, usageTestNow)
			require.NoError(t, err)
			require.Len(t, report.Entries, 3)
			require.Equal(t, "build", report.Entries[0].Kind)
			require.Equal(t, currentTask, report.Entries[0].Title)
			require.Equal(t, "provenance", report.Entries[1].Kind)
			require.Equal(t, currentProvenance, report.Entries[1].Title)
			for _, selection := range []garage.BuyerHistorySelection{{Build: true}, {Provenance: true}} {
				_, err := g.GarageBuyerHistory(ctx, item.ID, selection, usageTestNow)
				require.ErrorIs(t, err, garage.ErrOwnershipCost)
				require.ErrorContains(t, err, "choose a shorter date range")
			}
		})
	}
}

func TestOwnershipBuyerInstallationDateBounds(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			part := newGaragePartItem(t, f, ctx, "Time-bounded component", 1)
			g := f.svc.Garage
			action, err := f.client.GarageInstallationAction.Create().SetGroupID(ctx.GID).SetKind("change").SetActorLabel("Test owner").Save(ctx)
			require.NoError(t, err)

			add := func(starts, ends []string) {
				t.Helper()
				builders := make([]*ent.GarageInstallationCreate, len(starts))
				for i := range builders {
					builders[i] = f.client.GarageInstallation.Create().SetGroupID(ctx.GID).SetHostID(item.ID).SetPartID(part.ID)
				}
				installations, err := f.client.GarageInstallation.CreateBulk(builders...).Save(ctx)
				require.NoError(t, err)
				revisions := make([]*ent.GarageInstallationRevisionCreate, len(installations))
				for i, installed := range installations {
					revision := f.client.GarageInstallationRevision.Create().SetInstallationID(installed.ID).SetActionID(action.ID).
						SetStartDate(starts[i]).SetStartOrder(1).SetRevision(1)
					if ends[i] != "" {
						revision.SetEndDate(ends[i]).SetEndOrder(2)
					}
					revisions[i] = revision
				}
				require.NoError(t, f.client.GarageInstallationRevision.CreateBulk(revisions...).Exec(ctx))
			}
			epoch := time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC)
			for start := 0; start < 1502; start += 40 {
				var starts, ends []string
				for i := start; i < min(start+40, 1502); i++ {
					starts = append(starts, epoch.AddDate(0, 0, 2*i).Format(time.DateOnly))
					ends = append(ends, epoch.AddDate(0, 0, 2*i+1).Format(time.DateOnly))
				}
				add(starts, ends)
			}
			const removeOnFrom, fitOnTo = "2025-02-10", "2025-02-20"
			add([]string{"2025-01-03", fitOnTo, "2025-03-03"}, []string{removeOnFrom, "2025-03-02", ""})

			selection := garage.BuyerHistorySelection{Build: true, CostPeriod: garage.CostPeriod{From: removeOnFrom, To: fitOnTo}}
			report, err := g.GarageBuyerHistory(ctx, item.ID, selection, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, []garage.BuyerHistoryEntry{
				{Kind: "build", Date: removeOnFrom, DateTo: removeOnFrom, Operations: []string{"Component removed"}},
				{Kind: "build", Date: fitOnTo, DateTo: fitOnTo, Operations: []string{"Component fitted"}},
			}, report.Entries)
			html, _, _, err := g.GarageBuyerExport(ctx, item.ID, GarageBuyerDownload{
				BuyerHistorySelection: selection, PreviewToken: report.PreviewToken,
			}, usageTestNow)
			require.NoError(t, err)
			require.Contains(t, string(html), removeOnFrom)
			require.Contains(t, string(html), fitOnTo)
			require.NotContains(t, string(html), "2025-03-02")

			for _, bound := range []struct {
				period      garage.CostPeriod
				first, last string
			}{
				{garage.CostPeriod{From: "2025-03-02"}, "2025-03-02", "2025-03-03"},
				{garage.CostPeriod{To: "2015-01-02"}, "2015-01-01", "2015-01-02"},
			} {
				report, err := g.GarageBuyerHistory(ctx, item.ID, garage.BuyerHistorySelection{Build: true, CostPeriod: bound.period}, usageTestNow)
				require.NoError(t, err)
				require.Len(t, report.Entries, 2)
				require.Equal(t, bound.first, report.Entries[0].Date)
				require.Equal(t, bound.last, report.Entries[1].Date)
			}
			overflow := garage.BuyerHistorySelection{Build: true}
			_, err = g.GarageBuyerHistory(ctx, item.ID, overflow, usageTestNow)
			require.ErrorIs(t, err, garage.ErrOwnershipCost)
			require.ErrorContains(t, err, "choose a shorter date range")
			_, _, _, err = g.GarageBuyerExport(ctx, item.ID, GarageBuyerDownload{BuyerHistorySelection: overflow}, usageTestNow)
			require.ErrorIs(t, err, garage.ErrOwnershipCost)
			require.ErrorContains(t, err, "choose a shorter date range")
		})
	}
}

func garageOwnershipFixture(t *testing.T, f garageFixture) (Context, repo.EntityOut) {
	t.Helper()
	ctx, item := usageFixture(t, f)
	_, err := f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, VIN: fixtureVIN, RequestKey: "cost-profile"}, usageTestNow)
	require.NoError(t, err)
	return ctx, item
}

func TestOwnershipWritesRejectPreInventoryDates(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			before, err := f.client.Entity.Get(sc, item.ID)
			require.NoError(t, err)
			const invalidDate = "0050-01-01"
			const earliestDate = "0100-01-01"
			for _, sale := range []bool{false, true} {
				_, err := g.SaveOwnershipTransaction(sc, item.ID, repo.OwnershipTransactionInput{Date: invalidDate, ReviewSale: sale,
					AmountMinor: new(int64(100)), ExpectedUpdatedAt: before.UpdatedAt, RequestKey: "invalid-transaction-date"}, sale, usageTestNow)
				require.ErrorIs(t, err, garage.ErrOwnershipCost)
			}
			input := repo.OwnershipValuationInput{Date: invalidDate, AmountMinor: 100, Source: "Inventory record",
				ServiceCommand: repo.ServiceCommand{RequestKey: "invalid-valuation-date"}}
			_, err = g.OwnershipValuationSave(sc, item.ID, uuid.Nil, input, usageTestNow)
			require.ErrorIs(t, err, garage.ErrOwnershipCost)
			after, err := f.client.Entity.Get(sc, item.ID)
			require.NoError(t, err)
			require.Equal(t, before.UpdatedAt, after.UpdatedAt)
			require.Equal(t, before.PurchaseDate, after.PurchaseDate)
			require.InDelta(t, before.PurchasePrice, after.PurchasePrice, 0)
			require.Equal(t, before.SoldDate, after.SoldDate)
			require.InDelta(t, before.SoldPrice, after.SoldPrice, 0)
			require.Equal(t, before.EstimatedMarketValue, after.EstimatedMarketValue)
			require.Zero(t, f.client.GarageValuationPoint.Query().CountX(sc))

			input.Date, input.RequestKey = earliestDate, "earliest-valuation"
			_, err = g.OwnershipValuationSave(sc, item.ID, uuid.Nil, input, usageTestNow)
			require.NoError(t, err)
			for _, sale := range []bool{false, true} {
				current, err := f.client.Entity.Get(sc, item.ID)
				require.NoError(t, err)
				_, err = g.SaveOwnershipTransaction(sc, item.ID, repo.OwnershipTransactionInput{Date: earliestDate, ReviewSale: sale,
					AmountMinor: new(int64(100)), ExpectedUpdatedAt: current.UpdatedAt, RequestKey: "earliest-transaction-date"}, sale, usageTestNow)
				require.NoError(t, err)
			}
		})
	}
}

func checkOwnershipLifecycle(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	original, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	purchase, err := g.SaveOwnershipTransaction(ctx, item.ID, repo.OwnershipTransactionInput{Date: "2025-01-01",
		AmountMinor: new(int64(3_000_000)), ExpectedUpdatedAt: *original.ItemUpdatedAt, RequestKey: "purchase"}, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, int64(3_000_000), purchase.Purchase.Minor)
	valuation, err := g.OwnershipValuationSave(ctx, item.ID, uuid.Nil, repo.OwnershipValuationInput{Date: "2025-04-01",
		AmountMinor: 2_800_000, Source: "Dated market estimate", ServiceCommand: repo.ServiceCommand{RequestKey: "valuation"}}, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, valuation.ID)
	other, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Second item", Quantity: 1})
	require.NoError(t, err)
	_, err = g.SaveVehicle(ctx, other.ID, repo.VehicleUpdate{Kind: "motorcycle", RequestKey: "second-cost-profile"}, usageTestNow)
	require.NoError(t, err)
	supply := newGaragePartItem(t, f, ctx, "Previously purchased supply", 4)
	require.NoError(t, f.client.Entity.UpdateOneID(supply.ID).SetPurchasePrice(100).Exec(repo.FixtureCtx(ctx)))
	originalPart := newGaragePartItem(t, f, ctx, "Retained factory component", 1)
	originalComponent, err := g.SaveComponent(ctx, originalPart.ID, repo.ComponentInput{RequestKey: "retained-original", Kind: "part", Origin: garage.OriginFactory,
		OriginalHostID: &item.ID, Confidence: "confirmed", Source: "Build plate"}, usageTestNow)
	require.NoError(t, err)

	invoice := repo.ServiceInvoiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "cost-invoice"}, Currency: "usd", TotalMinor: 240_000,
		Items: []repo.ServiceInvoiceItem{{ItemID: item.ID, Visit: ownershipVisit("Private buyer phone +1-555", "usd", 210_000)},
			{ItemID: other.ID, Visit: ownershipVisit("Second allocation", "usd", 30_000)}}}
	invoice.Items[0].Visit.Lines = []repo.ServiceLineInput{
		serviceLine("engine_oil.replace", nil), serviceLine("brake_caliper.repair", nil), serviceLine("exterior_finish.clean", nil),
	}
	invoice.Items[0].Visit.Lines[0].AmountMinor = new(int64(10_000))
	invoice.Items[0].Visit.Lines[0].Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1", ExistingPurchase: true}}
	invoice.Items[0].Visit.Lines[1].AmountMinor = new(int64(195_000))
	invoice.Items[0].Visit.Lines[2].AmountMinor = new(int64(5_000))
	invoice.Items[0].Visit.Notes = "Private invoice notes"
	saved, err := g.SaveServiceInvoice(ctx, uuid.Nil, invoice, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveServiceInvoice(ctx, uuid.Nil, invoice, usageTestNow)
	require.NoError(t, err)
	var visitID uuid.UUID
	for _, visit := range saved.Visits {
		if visit.ItemID == item.ID {
			visitID = visit.ID
		}
	}
	projectID := ownershipProjectFixture(t, g, ctx, item.ID, visitID)
	stock := repo.GarageExpenseInput{Date: ownershipTestDay, Title: "=Stored stock purchase", Category: garage.CostConsumables,
		Kind: garage.ExpenseCharge, AmountMinor: new(int64(10_000)), RequestKey: "stored-stock", PurchaseItemID: &supply.ID, ProjectID: &projectID}
	first, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, stock, usageTestNow)
	require.NoError(t, err)
	retry, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, stock, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, first.ID, retry.ID)
	stock.Title = "Changed retry"
	_, err = g.SaveGarageExpense(ctx, item.ID, uuid.Nil, stock, usageTestNow)
	require.ErrorIs(t, err, repo.ErrGarageRequestConflict)
	coverage, err := g.SaveGarageCoverage(ctx, originalPart.ID, uuid.Nil, repo.GarageCoverageUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "cost-warranty"},
		GarageCoverageFields: repo.GarageCoverageFields{Kind: testFactoryCoverage, Name: "Original component",
			WarrantyTerms: garage.WarrantyTerms{Lifetime: true}},
	}, usageTestNow)
	require.NoError(t, err)
	credit := repo.GarageExpenseInput{Date: ownershipTestDay, Title: "Warranty reimbursement", Category: garage.CostRepair,
		Kind: garage.ExpenseCredit, AmountMinor: new(int64(20_000)), CreditVisitID: &visitID, CoverageTermID: &coverage.ID, RequestKey: "warranty-credit"}
	reimbursement, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, credit, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, &coverage.ID, reimbursement.CoverageTermID)
	before, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{Year: 2025}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, before.Events, 3)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "2000.00"}}, before.Totals.Amounts)
	require.Equal(t, "estimated", before.Lifecycle.Basis)
	require.Equal(t, "4000.00", before.Lifecycle.Ownership[0].Amount)
	maintenance, err := g.OwnershipCosts(ctx, item.ID, repo.OwnershipFilter{Year: 2025, Category: garage.CostMaintenance}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "150.00"}}, maintenance.Totals.Amounts)
	require.Len(t, before.Projects, 1)
	require.Equal(t, int64(300_000), before.Projects[0].Budget.Minor)
	require.Equal(t, "2000.00", before.Projects[0].Estimates[0].Amount)
	require.Equal(t, "600.00", before.Projects[0].Commitments[0].Amount)
	require.Equal(t, "600.00", before.Projected[0].Amount)
	require.Equal(t, before.Totals.Amounts, before.Projects[0].Actual.Amounts)
	checkOwnershipTravel(t, g, ctx, item.ID)
	collection, err := f.repos.Groups.GroupByID(ctx, ctx.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(ctx, ctx.GID, repo.GroupUpdate{Name: collection.Name, Currency: collection.Currency,
		Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)}})
	require.NoError(t, err)
	reminderStore := f.repos.Garage.ReminderStore(false)
	upcoming, _, err := reminderStore.Page(ctx, ctx.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Len(t, upcoming, 1)
	require.Equal(t, item.ID, upcoming[0].ID)
	require.Len(t, upcoming[0].Notices, 1)
	checklist, err := g.GarageSaleChecklist(ctx, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, checklist.RetainedParts)
	require.Equal(t, 1, checklist.OpenIssues)
	sale := repo.OwnershipTransactionInput{Date: "2025-08-31", AmountMinor: new(int64(2_500_000)),
		ExpectedUpdatedAt: checklist.UpdatedAt, RequestKey: "sold", ReviewSale: true}
	_, err = g.SaveOwnershipTransaction(ctx, item.ID, sale, true, usageTestNow)
	require.ErrorIs(t, err, repo.ErrPartsSale)
	sale.GarageSaleKeeps = []repo.RetainedComponent{{PartID: originalPart.ID, Revision: originalComponent.Revision}}
	out, err := g.SaveOwnershipTransaction(ctx, item.ID, sale, true, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "realized", out.Lifecycle.Basis)
	require.Empty(t, out.Projected)
	require.Empty(t, out.Projects[0].Projected)
	upcoming, _, err = reminderStore.Page(ctx, ctx.GID, uuid.Nil, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, upcoming)
	require.Equal(t, "7000.00", out.Lifecycle.Ownership[0].Amount)
	portfolio, err := g.OwnershipCosts(ctx, uuid.Nil, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, portfolio.Portfolio.Vehicles)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "2300.00"}}, portfolio.Totals.Amounts)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "7000.00"}}, portfolio.Portfolio.Realized)
	require.Empty(t, portfolio.Portfolio.MarketValue)
	require.Empty(t, portfolio.Projected)
	outside, _ := usageFixture(t, f)
	_, err = g.GarageExpense(outside, item.ID, first.ID)
	require.True(t, ent.IsNotFound(err))
}

func ownershipVisit(title, currency string, amount int64) repo.ServiceVisitInput {
	return repo.ServiceVisitInput{Title: title, Date: ownershipTestDay,
		ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: testServiceActual, Currency: currency, TotalMinor: &amount}}
}

func checkOwnershipBuyerAndCSV(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	var csv bytes.Buffer
	require.NoError(t, g.OwnershipCSV(ctx, &csv, item.ID, repo.OwnershipFilter{Category: garage.CostConsumables}, usageTestNow))
	require.Contains(t, csv.String(), "'=Stored stock purchase,consumables,expense,100.00,USD")
	require.NotContains(t, csv.String(), "Warranty reimbursement")
	itemData, err := f.svc.Entities.AttachmentAdd(ctx, item.ID, "Shared receipt.txt", attachment.TypeReceipt, false, bytes.NewBufferString("selected original"))
	require.NoError(t, err)
	require.Len(t, itemData.Attachments, 1)
	selected := itemData.Attachments[0].ID
	itemWithProof := newGaragePartItem(t, f, ctx, "Part holding indexed proof", 1)
	otherFile, err := f.repos.Attachments.Create(ctx, itemWithProof.ID, repo.ItemCreateAttachment{
		Title: "Build proof.txt", Content: bytes.NewBufferString("selected indexed proof"),
	}, attachment.TypeReceipt, false)
	require.NoError(t, err)
	_, err = g.SaveGarageDocument(ctx, item.ID, uuid.Nil, repo.GarageDocumentUpdate{
		ServiceCommand:       repo.ServiceCommand{RequestKey: "buyer-indexed-proof"},
		GarageDocumentFields: repo.GarageDocumentFields{AttachmentID: otherFile.ID, Category: "other", Title: "Indexed proof"},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveGarageProvenance(ctx, item.ID, uuid.Nil, repo.GarageProvenanceUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "buyer-provenance"},
		GarageProvenanceFields: repo.GarageProvenanceFields{HistoricalDate: garage.HistoricalDate{
			Precision: "year", DateFrom: "1980-01-01", DateTo: "1980-12-31"},
			Kind: "matching_numbers", Subject: "Prior owner reference", Source: "Private proof source",
			Confidence: reportedClaim, Originality: unknownOriginality},
	}, usageTestNow)
	require.NoError(t, err)
	_, err = f.svc.Entities.AttachmentAdd(ctx, item.ID, "Unselected receipt.txt", attachment.TypeReceipt, false, bytes.NewBufferString("private original"))
	require.NoError(t, err)
	selection := garage.BuyerHistorySelection{}
	preview, err := g.GarageBuyerHistory(ctx, item.ID, selection, usageTestNow)
	require.NoError(t, err)
	require.Len(t, preview.Entries, 1)
	require.Empty(t, preview.Entries[0].Title)
	require.Empty(t, preview.Entries[0].Notes)
	require.Empty(t, preview.Vehicle.VIN)
	withParts, err := g.GarageBuyerHistory(ctx, item.ID, garage.BuyerHistorySelection{RetainedParts: true}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, withParts.Entries, 2)
	require.Equal(t, "retained_part", withParts.Entries[0].Kind)
	require.Empty(t, withParts.Entries[0].Title)
	rangedParts, err := g.GarageBuyerHistory(ctx, item.ID, garage.BuyerHistorySelection{
		RetainedParts: true, CostPeriod: garage.CostPeriod{From: "2025-05-01"},
	}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, withParts.Entries[:1], rangedParts.Entries)
	build, err := g.GarageBuyerHistory(ctx, item.ID, garage.BuyerHistorySelection{Build: true}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, build.Entries, 2)
	for _, entry := range build.Entries {
		require.Empty(t, entry.Title)
	}
	data, name, _, err := g.GarageBuyerExport(ctx, item.ID, GarageBuyerDownload{BuyerHistorySelection: selection, PreviewToken: preview.PreviewToken}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "service-history.html", name)
	require.NotContains(t, string(data), "555")
	require.NotContains(t, string(data), "Private")
	selectedProvenance, err := g.GarageBuyerHistory(ctx, item.ID, garage.BuyerHistorySelection{Provenance: true}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "provenance", selectedProvenance.Entries[0].Kind)
	require.Contains(t, selectedProvenance.Entries[0].Provenance, reportedClaim)
	require.Empty(t, selectedProvenance.Entries[0].Notes)
	require.Empty(t, selectedProvenance.Files)
	selection.AttachmentIDs = []uuid.UUID{selected, otherFile.ID}
	unexpected, _, _, err := g.GarageBuyerExport(ctx, item.ID, GarageBuyerDownload{BuyerHistorySelection: selection, PreviewToken: preview.PreviewToken}, usageTestNow)
	require.Empty(t, unexpected)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	preview, err = g.GarageBuyerHistory(ctx, item.ID, selection, usageTestNow)
	require.NoError(t, err)
	zipBytes, name, _, err := g.GarageBuyerExport(ctx, item.ID, GarageBuyerDownload{BuyerHistorySelection: selection, PreviewToken: preview.PreviewToken}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "service-history.zip", name)
	zipped, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	require.NoError(t, err)
	require.Len(t, zipped.File, 3)
	for i, expected := range []string{"selected original", "selected indexed proof"} {
		original, err := zipped.File[i+1].Open()
		require.NoError(t, err)
		content, err := io.ReadAll(original)
		require.NoError(t, err)
		require.NoError(t, original.Close())
		require.Equal(t, expected, string(content))
	}
}

func restoreOwnershipFixture(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) (Context, uuid.UUID) {
	t.Helper()
	destination, err := f.repos.Groups.GroupCreate(ctx, "Restore ownership costs", ctx.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(ctx, ctx.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(ctx, job.ID, ctx.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(key), data, nil))
	imp, err := f.repos.Exports.CreateImport(ctx, destination.ID, key, int64(len(data)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(ctx, destination.ID, ctx.UID, imp.ID)
	completed, err := f.repos.Exports.Get(ctx, destination.ID, imp.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", completed.Status, completed.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(ctx)
	require.NoError(t, err)
	require.NotEqual(t, item.ID, restored.ID)
	ctx.GID = destination.ID
	return ctx, restored.ID
}

func checkOwnershipRestore(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	ctx, restoredID := restoreOwnershipFixture(t, f, ctx, item)
	out, err := f.svc.Garage.OwnershipCosts(ctx, restoredID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "7000.00", out.Lifecycle.Ownership[0].Amount)
	require.Len(t, out.Valuations, 1)
	require.Len(t, out.Projects, 1)
	require.Equal(t, "2000.00", out.Projects[0].Actual.Amounts[0].Amount)
	require.Empty(t, out.Projected)
}

func checkForeignVisitAndInvoicePrecision(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	original := g.currencies
	t.Cleanup(func() { g.currencies = original })
	g.currencies = currencies.NewCurrencyService(append(original.Slice(), currencies.Currency{Code: "COIN", Decimals: 9}))
	foreign := ownershipVisit("Foreign service", "cad", 4500)
	foreign.RequestKey = "foreign-visit"
	saved, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, foreign, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "cad", saved.Currency)
	rows, err := f.repos.MaintEntry.GetAllMaintenance(ctx, ctx.GID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	found := false
	for _, row := range rows {
		if row.ServiceVisitID != nil && *row.ServiceVisitID == saved.ID {
			found = true
			require.True(t, row.LegacyCostOmitted)
			require.False(t, row.CountsAsSpend)
			require.Zero(t, row.Cost)
		}
	}
	require.True(t, found, "the service visit must have a maintenance mirror")
	foreign.RequestKey, foreign.ExpectedRevision = "converted-visit", saved.Revision
	foreign.Converted, foreign.ConversionSource = &garage.CostAmount{Currency: "usd", Exponent: 2, Minor: 3400}, "Card receipt"
	_, err = g.SaveServiceVisit(ctx, item.ID, saved.ID, foreign, false, usageTestNow)
	require.NoError(t, err)
	entry, err := f.client.MaintenanceEntry.Get(ctx, saved.EntryID)
	require.NoError(t, err)
	require.InDelta(t, 34, entry.Cost, 0.000001)
	other, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: "Foreign invoice vehicle", Quantity: 1})
	require.NoError(t, err)
	_, err = g.SaveServiceInvoice(ctx, uuid.Nil, repo.ServiceInvoiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "unsupported-precision-invoice"},
		Currency: "coin", TotalMinor: 2, Items: []repo.ServiceInvoiceItem{{ItemID: item.ID, Visit: ownershipVisit("First", "coin", 1)},
			{ItemID: other.ID, Visit: ownershipVisit("Second", "coin", 1)}}}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
	_, err = g.SaveGarageExpense(ctx, item.ID, uuid.Nil, repo.GarageExpenseInput{Date: ownershipTestDay, Currency: "coin", Title: "Unsupported precision",
		Category: garage.CostFuel, Kind: garage.ExpenseCharge, AmountMinor: new(int64(1)), RequestKey: "unsupported-precision-expense"}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
}

func checkConcurrentExpense(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	in := repo.GarageExpenseInput{Kind: garage.ExpenseCharge, Category: garage.CostFuel, RequestKey: "same-request", Date: ownershipTestDay,
		Title: "Test fill", AmountMinor: new(int64(0))}
	var wait sync.WaitGroup
	var ids [2]uuid.UUID
	var errs [2]error
	for i := range ids {
		wait.Go(func() {
			result, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, in, usageTestNow)
			ids[i], errs[i] = result.ID, err
		})
	}
	wait.Wait()
	for i, err := range errs {
		require.NoError(t, err, strconv.Itoa(i))
	}
	require.Equal(t, ids[0], ids[1])
	require.NotEqual(t, uuid.Nil, ids[0])
	in.ExpectedRevision, in.AmountMinor, in.RequestKey = 1, nil, "missing-price-correction"
	missing, err := g.SaveGarageExpense(ctx, item.ID, ids[0], in, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, missing.AmountMinor)
	in.RequestKey = "stale-price-correction"
	_, err = g.SaveGarageExpense(ctx, item.ID, ids[0], in, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
}

func checkExpenseNullableEdits(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
	t.Helper()
	g := f.svc.Garage
	part := func(name string) uuid.UUID {
		result, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: name, Quantity: 1})
		require.NoError(t, err)
		return result.ID
	}
	addFile := func(name string) uuid.UUID {
		result, err := f.svc.Entities.AttachmentAdd(ctx, item.ID, name, attachment.TypeReceipt, false, bytes.NewBufferString(name))
		require.NoError(t, err)
		for _, a := range result.Attachments {
			if a.Title == name {
				return a.ID
			}
		}
		t.Fatalf("missing %s after attachment upload", name)
		return uuid.Nil
	}
	firstPart, secondPart := part("First cost part"), part("Second cost part")
	firstFile, secondFile := addFile("original-expense.txt"), addFile("corrected-expense.txt")
	update := repo.GarageExpenseInput{Kind: garage.ExpenseCharge, Category: garage.CostConsumables, RequestKey: "edit-setup",
		Date: ownershipTestDay, Title: "Paid amount to correct", Currency: "cad", AmountMinor: new(int64(1000)),
		ConvertedMinor: new(int64(900)), ConversionSource: "Initial receipt", AttachmentID: &firstFile, PurchaseItemID: &firstPart}
	created, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, update, usageTestNow)
	require.NoError(t, err)
	save := func(expected int, key string) GarageExpenseView {
		update.ExpectedRevision, update.RequestKey = expected, key
		row, err := g.SaveGarageExpense(ctx, item.ID, created.ID, update, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, expected+1, row.Revision)
		return row
	}
	row := save(1, "retain-non-null")
	require.Equal(t, &firstFile, row.AttachmentID)
	require.Equal(t, &firstPart, row.PurchaseItemID)
	require.Equal(t, new(int64(1000)), row.AmountMinor)
	require.Equal(t, int64(900), row.Converted.Minor)
	update.AmountMinor, update.ConvertedMinor = new(int64(2000)), new(int64(1800))
	update.AttachmentID, update.PurchaseItemID = &secondFile, &secondPart
	row = save(2, "replace-non-null")
	require.Equal(t, &secondFile, row.AttachmentID)
	require.Equal(t, &secondPart, row.PurchaseItemID)
	require.Equal(t, new(int64(2000)), row.AmountMinor)
	require.Equal(t, int64(1800), row.Converted.Minor)

	visit := ownershipVisit("Credit source", "usd", 500)
	visit.RequestKey = "nullable-credit-source"
	savedVisit, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, visit, false, usageTestNow)
	require.NoError(t, err)
	update.Kind, update.CreditVisitID, update.PurchaseItemID = garage.ExpenseCredit, &savedVisit.ID, nil
	update.AmountMinor, update.ConvertedMinor = new(int64(0)), new(int64(0))
	row = save(3, "confirmed-zero-credit")
	require.Equal(t, &savedVisit.ID, row.CreditVisitID)
	require.Nil(t, row.PurchaseItemID)
	require.Equal(t, new(int64(0)), row.AmountMinor)
	require.Zero(t, row.Converted.Minor)
	row = save(4, "retain-non-null-visit")
	require.Equal(t, &savedVisit.ID, row.CreditVisitID)

	update.AmountMinor, update.ConvertedMinor, update.ConversionSource = nil, nil, ""
	update.AttachmentID, update.CreditVisitID = nil, nil
	row = save(5, "clear-optionals")
	require.Nil(t, row.AmountMinor)
	require.Nil(t, row.Converted)
	require.Nil(t, row.AttachmentID)
	require.Nil(t, row.CreditVisitID)
	update.RequestKey = "deny-stale-edit"
	_, err = g.SaveGarageExpense(ctx, item.ID, created.ID, update, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
}

func ownershipProjectFixture(t *testing.T, g *GarageService, ctx Context, itemID, visitID uuid.UUID) uuid.UUID {
	t.Helper()
	const activeStatus = "active"
	project, err := g.SaveRestorationProject(ctx, itemID, uuid.Nil, repo.RestorationProjectInput{
		IssueRequest: repo.IssueRequest{RequestKey: "ownership-project"},
		Name:         "Restoration of a classic", Status: activeStatus, BudgetMinor: new(int64(300_000)),
	}, usageTestNow)
	require.NoError(t, err)
	issue, err := g.SaveIssue(ctx, itemID, uuid.Nil, repo.IssueEdit{
		IssueRequest: repo.IssueRequest{RequestKey: "ownership-project-issue"},
		Title:        "Repeat vibration", Severity: "moderate", FirstDate: ownershipTestDay,
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.LinkIssueVisit(ctx, itemID, issue.ID, repo.IssueVisitInput{
		IssueRequest: repo.IssueRequest{RequestKey: "ownership-project-link"}, VisitID: visitID,
	}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveIssueFollowup(ctx, itemID, issue.ID, uuid.Nil, repo.IssueFollowupInput{
		IssueRequest: repo.IssueRequest{RequestKey: "ownership-project-followup"},
		Title:        "Review remaining work", DueDate: "2026-12-25",
	}, usageTestNow)
	require.NoError(t, err)
	tasks := []repo.RestorationTaskInput{
		{IssueRequest: repo.IssueRequest{RequestKey: "ownership-project-completed"},
			Name: "Recorded restoration work", Status: "completed", Phase: "work", Progress: 100,
			VisitID: &visitID, IssueID: &issue.ID, EstimateMinor: new(int64(115_000))},
		{IssueRequest: repo.IssueRequest{RequestKey: "ownership-project-active"},
			Name: "Continue restoration", Status: activeStatus, Phase: "work", Position: 1,
			VisitID: &visitID, IssueID: &issue.ID, EstimateMinor: new(int64(85_000)), CommitmentMinor: new(int64(60_000))},
	}
	for _, task := range tasks {
		_, err := g.SaveRestorationTask(ctx, itemID, project.ID, uuid.Nil, task, usageTestNow)
		require.NoError(t, err)
	}
	return project.ID
}

func checkOwnershipTravel(t *testing.T, g *GarageService, ctx Context, itemID uuid.UUID) {
	t.Helper()
	meter, err := g.SaveMeter(ctx, itemID, uuid.Nil, repo.MeterUpdate{
		RequestKey: "ownership-travel-meter",
		MeterSettings: repo.MeterSettings{Name: "Trip history", Dimension: garage.Distance, Mode: garage.Counter,
			DisplayUnit: "mi", Primary: true, PriorKnown: true},
	}, usageTestNow)
	require.NoError(t, err)
	from, to := "2025-03-01", "2025-04-01"
	for _, point := range []struct{ day, value string }{{from, "100"}, {to, "200"}} {
		_, err := g.RecordReading(ctx, testCounterReading(itemID, meter.ID, point.day, point.value, "mi", "ownership-travel-"+point.day), usageTestNow)
		require.NoError(t, err)
	}
	filter := repo.OwnershipFilter{From: from, To: to}
	report, err := g.OwnershipCosts(ctx, itemID, filter, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, report.Measurement)
	require.Equal(t, "mi", report.Measurement.Unit)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "20.000000"}}, report.Measurement.Rate)
	group, err := g.OwnershipCosts(ctx, uuid.Nil, filter, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, group.Portfolio.RateVehicles)
	require.Equal(t, report.Measurement.Rate, group.Portfolio.Rates[0].Rates)
	filter.To = "2025-04-02"
	report, err = g.OwnershipCosts(ctx, itemID, filter, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, report.Measurement)
	require.Contains(t, report.Warnings, "usage_gap")
}

func TestGarageItemBackedCurrencyAndActiveInventory(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			initial, err := g.OwnershipCosts(sc, item.ID, repo.OwnershipFilter{}, usageTestNow)
			require.NoError(t, err)
			purchase, err := g.SaveOwnershipTransaction(sc, item.ID, repo.OwnershipTransactionInput{
				Date: m13SeasonalFirstFit, AmountMinor: new(int64(3_000_055)), ExpectedUpdatedAt: *initial.ItemUpdatedAt,
				RequestKey: "currency-purchase",
			}, false, usageTestNow)
			require.NoError(t, err)
			collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
			require.NoError(t, err)
			_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: "JPY"})
			require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
			sale, err := g.SaveOwnershipTransaction(sc, item.ID, repo.OwnershipTransactionInput{
				Date: "2025-08-31", AmountMinor: new(int64(2_500_000)), ExpectedUpdatedAt: *purchase.ItemUpdatedAt,
				RequestKey: "currency-sale", ReviewSale: true,
			}, true, usageTestNow)
			require.NoError(t, err)
			_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: "JPY"})
			require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
			require.Equal(t, int64(500_055), sale.Purchase.Minor-sale.Sale.Minor)
			group, err := f.repos.Groups.GroupByID(sc, sc.GID)
			require.NoError(t, err)
			require.Equal(t, collection.Currency, group.Currency)

			verifyDisposedInventoryStats(t, f)
		})
	}
}

func verifyDisposedInventoryStats(t *testing.T, f garageFixture) {
	t.Helper()
	sc, item := garageOwnershipFixture(t, f)
	g := f.svc.Garage
	require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetEstimatedMarketValue(25000).SetLifetimeWarranty(true).Exec(repo.FixtureCtx(sc)))
	stats, err := f.repos.Groups.StatsGroup(sc, sc.GID)
	require.NoError(t, err)
	require.Equal(t, 1, stats.TotalItems)
	require.InDelta(t, 25000, stats.TotalItemPrice, 0.001)
	require.Equal(t, 1, stats.TotalWithWarranty)
	report, err := g.OwnershipCosts(sc, item.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	_, err = g.SaveDisposition(sc, item.ID, repo.DispositionInput{
		DispositionFields: garage.DispositionFields{Kind: garage.DispositionGift, Precision: garage.DispositionUndated},
		AmountMinor:       new(int64(0)), ExpectedUpdatedAt: *report.ItemUpdatedAt, RequestKey: "gift-vehicle", ReviewDisposition: true,
	}, usageTestNow)
	require.NoError(t, err)
	stats, err = f.repos.Groups.StatsGroup(sc, sc.GID)
	require.NoError(t, err)
	require.Zero(t, stats.TotalItems)
	require.Zero(t, stats.TotalItemPrice)
	require.Zero(t, stats.TotalWithWarranty)
	value, err := f.repos.Value.Report(sc, sc.GID)
	require.NoError(t, err)
	require.Empty(t, value.Items)
	collection, err := f.repos.Groups.GroupByID(sc, sc.GID)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: collection.Name, Currency: "JPY"})
	require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
}

func TestOwnershipReportBoundsDatabaseParity(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			checkSameDayOwnershipMeasurements(t, f.svc.Garage, sc, item.ID)
			checkOwnershipYearAndDispositionBounds(t, f, sc, item.ID)
		})
	}
}

func checkSameDayOwnershipMeasurements(t *testing.T, g *GarageService, sc Context, item uuid.UUID) {
	t.Helper()
	_, err := g.SaveGarageExpense(sc, item, uuid.Nil, repo.GarageExpenseInput{
		Date: ownershipTestDay, Category: garage.CostMaintenance, Kind: garage.ExpenseCharge,
		Title: "Measured day expense", AmountMinor: new(int64(1000)), Currency: "USD",
		RequestKey: "ownership-same-day-expense",
	}, usageTestNow)
	require.NoError(t, err)
	for _, fixture := range []struct {
		dimension garage.Dimension
		unit      string
	}{
		{garage.Distance, "km"},
		{garage.Volume, "L"},
		{garage.Cycles, "cycles"},
	} {
		name := string(fixture.dimension)
		meter, err := g.SaveMeter(sc, item, uuid.Nil, repo.MeterUpdate{
			RequestKey: "ownership-same-day-meter-" + name,
			MeterSettings: repo.MeterSettings{
				Name: name, DisplayUnit: fixture.unit, Mode: garage.Counter, Dimension: fixture.dimension,
				Primary: fixture.dimension == garage.Distance, PriorKnown: true,
			},
		}, usageTestNow)
		require.NoError(t, err)
		filter := repo.OwnershipFilter{From: ownershipTestDay, To: ownershipTestDay, MeterID: &meter.ID}
		for i, total := range []string{"5", "9"} {
			reading := testCounterReading(item, meter.ID, ownershipTestDay, total, fixture.unit, name+"-reading-"+total)
			reading.Update.At.Order = i + 1
			_, err = g.RecordReading(sc, reading, usageTestNow)
			require.NoError(t, err)
			report, err := g.OwnershipCosts(sc, item, filter, usageTestNow)
			require.NoError(t, err)
			if i == 0 {
				require.Nil(t, report.Measurement)
			} else {
				require.NotNil(t, report.Measurement)
				require.Equal(t, "4", report.Measurement.Quantity)
				require.Equal(t, fixture.unit, report.Measurement.Unit)
				require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "2.500000"}}, report.Measurement.Rate)
			}
		}
	}
	report, err := g.OwnershipCosts(sc, uuid.Nil, repo.OwnershipFilter{From: ownershipTestDay, To: ownershipTestDay}, usageTestNow)
	require.NoError(t, err)
	require.NotNil(t, report.Portfolio)
	require.Equal(t, 1, report.Portfolio.RateVehicles)
}

func checkOwnershipYearAndDispositionBounds(t *testing.T, f garageFixture, sc Context, item uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	_, err := g.SaveHistoricalService(sc, item, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "cross-year-report-fixture"},
		Title:          "Workshop cost spanning two years",
		HistoricalDate: garage.HistoricalDate{Precision: "range", DateFrom: "2024-12-30", DateTo: "2025-01-02"},
		Confidence:     verifiedServiceEvidence,
		Provenance:     testInvoiceSource,
		ServiceCost: garage.ServiceCost{
			Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "USD", TotalMinor: new(int64(2500)),
		},
		Lines: []repo.ServiceLineInput{serviceLine(scheduleOil, nil)},
	}, usageTestNow)
	require.NoError(t, err)
	report, err := g.OwnershipCosts(sc, item, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, report.Warnings, "annual_date_exclusions")
	require.NotContains(t, report.Warnings, "partial_period")
	require.Len(t, report.Annual, 1)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "10.00"}}, report.Annual[0].Totals.Amounts)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "35.00"}}, report.Totals.Amounts)
	crossYear, err := g.OwnershipCosts(sc, item, repo.OwnershipFilter{From: "2024-12-30", To: "2025-01-02"}, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, crossYear.Annual)
	require.Contains(t, crossYear.Warnings, "annual_date_exclusions")
	partial, err := g.OwnershipCosts(sc, item, repo.OwnershipFilter{From: "2024-01-01"}, usageTestNow)
	require.NoError(t, err)
	require.Contains(t, partial.Warnings, "partial_period")

	report, err = g.SaveDisposition(sc, item, repo.DispositionInput{
		DispositionFields: garage.DispositionFields{Kind: garage.DispositionSale, Precision: garage.DispositionUndated},
		AmountMinor:       new(int64), ExpectedUpdatedAt: *report.ItemUpdatedAt,
		RequestKey: "ownership-undated-sale", ReviewDisposition: true,
	}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "0.00"}}, report.DispositionProceeds.Amounts)
	var csv bytes.Buffer
	require.NoError(t, g.OwnershipCSV(sc, &csv, item, repo.OwnershipFilter{}, usageTestNow))
	require.Contains(t, csv.String(), "Workshop cost spanning two years")

	require.NoError(t, f.client.Entity.UpdateOneID(item).SetGarageDispositionDate("2025-02-31").Exec(repo.FixtureCtx(sc)))
	for _, id := range []uuid.UUID{item, uuid.Nil} {
		_, err = g.OwnershipCosts(sc, id, repo.OwnershipFilter{Category: garage.CostMaintenance}, usageTestNow)
		require.ErrorIs(t, err, garage.ErrOwnershipCost)
		csv.Reset()
		err = g.OwnershipCSV(sc, &csv, id, repo.OwnershipFilter{Category: garage.CostMaintenance}, usageTestNow)
		require.ErrorIs(t, err, garage.ErrOwnershipCost)
		require.Zero(t, csv.Len())
	}
}
