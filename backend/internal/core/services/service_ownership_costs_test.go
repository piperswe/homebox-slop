package services

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const ownershipTestDay = "2025-03-16"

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

func garageOwnershipFixture(t *testing.T, f garageFixture) (Context, repo.EntityOut) {
	t.Helper()
	ctx, item := usageFixture(t, f)
	_, err := f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, VIN: fixtureVIN, RequestKey: "cost-profile"}, usageTestNow)
	require.NoError(t, err)
	return ctx, item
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
	supply := newGaragePartItem(t, f, ctx, "Previously purchased supply", 4)
	require.NoError(t, f.client.Entity.UpdateOneID(supply.ID).SetPurchasePrice(100).Exec(ctx))
	originalPart := newGaragePartItem(t, f, ctx, "Retained factory component", 1)
	_, err = g.SaveComponent(ctx, originalPart.ID, repo.ComponentInput{RequestKey: "retained-original", Kind: "part", Origin: "factory",
		OriginalHostID: &item.ID, Confidence: "confirmed", Source: "Build plate"}, usageTestNow)
	require.NoError(t, err)

	invoice := repo.ServiceInvoiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "cost-invoice"}, Currency: "usd", TotalMinor: 240_000,
		Items: []repo.ServiceInvoiceItem{{ItemID: item.ID, Visit: ownershipVisit("Private buyer phone +1-555", "usd", 210_000)},
			{ItemID: other.ID, Visit: ownershipVisit("Second allocation", "usd", 30_000)}}}
	invoice.Items[0].Visit.Lines = []repo.ServiceLineInput{serviceLine("engine_oil.replace", nil), serviceLine("brake_caliper.repair", nil)}
	invoice.Items[0].Visit.Lines[0].AmountMinor = new(int64(10_000))
	invoice.Items[0].Visit.Lines[0].Stock = &[]repo.ServiceStockUse{{ItemID: supply.ID, Quantity: "1", ExistingPurchase: true}}
	invoice.Items[0].Visit.Lines[1].AmountMinor = new(int64(200_000))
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
	stock := repo.GarageExpenseInput{Date: ownershipTestDay, Title: "=Stored stock purchase", Category: garage.CostConsumables,
		Kind: garage.ExpenseCharge, AmountMinor: new(int64(10_000)), RequestKey: "stored-stock", PurchaseItemID: &supply.ID}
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
		GarageCoverageFields: repo.GarageCoverageFields{Kind: "factory", Name: "Original component",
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
	checklist, err := g.GarageSaleChecklist(ctx, item.ID, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, checklist.RetainedParts)
	out, err := g.SaveOwnershipTransaction(ctx, item.ID, repo.OwnershipTransactionInput{Date: "2025-08-31",
		AmountMinor: new(int64(2_500_000)), ExpectedUpdatedAt: checklist.UpdatedAt, RequestKey: "sold", ReviewSale: true}, true, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "realized", out.Lifecycle.Basis)
	require.Equal(t, "7000.00", out.Lifecycle.Ownership[0].Amount)
	portfolio, err := g.OwnershipCosts(ctx, uuid.Nil, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, portfolio.Portfolio.Vehicles)
	require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: "7000.00"}}, portfolio.Portfolio.Realized)
	require.Empty(t, portfolio.Portfolio.MarketValue)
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

func checkOwnershipRestore(t *testing.T, f garageFixture, ctx Context, item repo.EntityOut) {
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
	out, err := f.svc.Garage.OwnershipCosts(ctx, restored.ID, repo.OwnershipFilter{}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, "7000.00", out.Lifecycle.Ownership[0].Amount)
	require.Len(t, out.Valuations, 1)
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
	for _, row := range rows {
		if row.ServiceVisitID != nil && *row.ServiceVisitID == saved.ID {
			require.True(t, row.LegacyCostOmitted)
			require.False(t, row.CountsAsSpend)
			require.Zero(t, row.Cost)
		}
	}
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
