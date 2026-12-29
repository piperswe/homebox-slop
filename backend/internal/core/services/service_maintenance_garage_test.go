package services

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const testInvoiceSource = "invoice"

const meterMigrationID = 20261231000006
const testServiceActual = "actual"

const customOperationProperty = "custom"

func TestServiceVisitDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			var sc Context
			var item repo.EntityOut
			var meterID uuid.UUID
			f := newGarageFixtureFrom(t, dialect, dsn, meterMigrationID, func(f garageFixture) {
				sc, item = usageFixture(t, f)
				meterID = uuid.New()
				// Seed the M2 schema directly so future write guards need no access to uncreated tables.
				err := f.client.UsageMeter.Create().SetID(meterID).SetEntityID(item.ID).SetName(testOdometerLabel).
					SetDimension(usagemeter.DimensionDistance).SetMode(usagemeter.ModeCounter).SetDisplayUnit("mi").Exec(sc)
				require.NoError(t, err)
				err = f.client.MeterSegment.Create().SetMeterID(meterID).SetKind(metersegment.KindInitial).Exec(sc)
				require.NoError(t, err)
				_, err = f.svc.Garage.RecordReading(sc, testCounterReading(item.ID, meterID, "2025-01-01", "1000", "mi", "pre-m3-reading"), usageTestNow)
				require.NoError(t, err)
			})
			checkServiceVisitDateBounds(t, f, sc)
			checkServiceOperationDefinitionSize(t, f, sc, item)
			checkLegacyReminderCompletion(t, f, sc)
			checkStructuredService(t, f, sc, item, meterID)
			checkServiceInvoice(t, f, sc, item)
			checkServiceArchive(t, f, sc, item)
			checkPricedEditsAfterCurrencyOverride(t, f, sc)
		})
	}
}

func TestServicePackageKeepsExistingRetiredSteps(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	sc, _ := usageFixture(t, f)
	service := f.svc.Garage
	def := garage.OperationDefinition{
		Key: "custom.retired-package-step", Revision: 1, Label: "Imported operation",
		Component: customOperationProperty, Category: customOperationProperty, Action: customOperationProperty, Effect: customOperationProperty,
	}
	command := func(revision int) repo.ServiceCommand {
		return repo.ServiceCommand{RequestKey: uuid.NewString(), ExpectedRevision: revision}
	}
	operation, err := service.SaveServiceOperation(sc, repo.OperationUpdate{
		ServiceCommand: command(0), Definition: def,
	}, usageTestNow)
	require.NoError(t, err)
	step := repo.ServicePackageStep{Operation: def.Key, Quantity: 1}
	input := repo.ServicePackageInput{
		ServiceCommand: command(0), Name: "Original work",
		ServicePackageDefinition: repo.ServicePackageDefinition{Steps: []repo.ServicePackageStep{step}},
	}
	pkg, err := service.SaveServicePackage(sc, uuid.Nil, input, usageTestNow)
	require.NoError(t, err)
	_, err = service.SaveServiceOperation(sc, repo.OperationUpdate{
		ServiceCommand: command(operation.Revision), Definition: def, Retired: true,
	}, usageTestNow)
	require.NoError(t, err)

	input.Name = "Renamed original work"
	input.ServiceCommand = command(pkg.Revision)
	id := uuid.MustParse(pkg.ID)
	renamed, err := service.SaveServicePackage(sc, id, input, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, input.Name, renamed.Name)
	require.Equal(t, []repo.ServicePackageStep{step}, renamed.Steps)

	input.ServiceCommand = command(renamed.Revision)
	input.Steps = append(input.Steps, step)
	_, err = service.SaveServicePackage(sc, id, input, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)

	input.ServiceCommand = command(0)
	input.Steps = []repo.ServicePackageStep{step}
	_, err = service.SaveServicePackage(sc, uuid.Nil, input, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
}

func checkServiceOperationDefinitionSize(t *testing.T, f garageFixture, sc Context, item repo.EntityOut) {
	t.Helper()
	const maxBytes = 32_768
	g := f.svc.Garage
	def := garage.OperationDefinition{
		Key: "custom.definition-limit", Revision: 1, Label: "Definition limit",
		Component: customOperationProperty, Category: customOperationProperty, Action: customOperationProperty, Effect: customOperationProperty,
	}
	large := def
	for i := range 5 {
		field := garage.ServiceField{ID: "field_" + strconv.Itoa(i), Label: "Review result", Type: "enum"}
		for j := range 20 {
			field.Choices = append(field.Choices, strings.Repeat("<", 70)+strconv.Itoa(j))
		}
		large.Fields = append(large.Fields, field)
	}
	require.NoError(t, large.Validate())
	raw, err := json.Marshal(large)
	require.NoError(t, err)
	require.Greater(t, len(raw), maxBytes)
	var unescaped bytes.Buffer
	encoder := json.NewEncoder(&unescaped)
	encoder.SetEscapeHTML(false)
	require.NoError(t, encoder.Encode(large))
	require.Less(t, unescaped.Len(), maxBytes)

	command := repo.ServiceCommand{RequestKey: "definition-size-create"}
	_, err = g.SaveServiceOperation(sc, repo.OperationUpdate{ServiceCommand: command, Definition: large}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
	saved, err := g.SaveServiceOperation(sc, repo.OperationUpdate{ServiceCommand: command, Definition: def}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, saved.Revision)

	command = repo.ServiceCommand{RequestKey: "definition-size-edit", ExpectedRevision: saved.Revision}
	_, err = g.SaveServiceOperation(sc, repo.OperationUpdate{ServiceCommand: command, Definition: large}, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
	catalog, err := g.ServiceOperations(sc, item.ID)
	require.NoError(t, err)
	require.Contains(t, catalog, saved)

	def.Label = "Readable revised operation"
	revised, err := g.SaveServiceOperation(sc, repo.OperationUpdate{ServiceCommand: command, Definition: def}, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, revised.Revision)
}

func checkPricedEditsAfterCurrencyOverride(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g := f.svc.Garage
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second currency allocation", Quantity: 1})
	require.NoError(t, err)
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Currency precision fixture", Quantity: 1})
	require.NoError(t, err)
	input := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "precision-visit"}, Title: "Service with stored precision", Date: "2025-04-01",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(8251))},
		Lines:       []repo.ServiceLineInput{serviceLine("engine_oil.replace", new(int64(3504)))},
	}
	visit, err := g.SaveServiceVisit(sc, other.ID, uuid.Nil, input, false, usageTestNow)
	require.NoError(t, err)
	historyInput := repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "precision-history"}, Title: "Previous service amount",
		HistoricalDate: garage.HistoricalDate{Precision: testServiceUnknown}, Confidence: testServiceReported, Provenance: testInvoiceSource,
		ServiceCost: garage.ServiceCost{Payer: "previous_owner", CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(8251))},
		Lines:       []repo.ServiceLineInput{serviceLine("engine_oil.replace", new(int64(3504)))},
	}
	history, err := g.SaveHistoricalService(sc, other.ID, uuid.Nil, historyInput, usageTestNow)
	require.NoError(t, err)
	invoiceInput := repo.ServiceInvoiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "precision-invoice"}, Currency: "usd", TotalMinor: 16502,
		Items: []repo.ServiceInvoiceItem{{ItemID: item.ID, Visit: input}, {ItemID: other.ID, Visit: input}},
	}
	invoice, err := g.SaveServiceInvoice(sc, uuid.Nil, invoiceInput, usageTestNow)
	require.NoError(t, err)

	// Load the same case-insensitive override that a restart would apply,
	// keeping the existing records.
	data, err := currencies.CollectionCurrencies(currencies.CollectDefaults(), currencies.CollectJSON(strings.NewReader(`[{"code":"usd","decimals":1}]`)))
	require.NoError(t, err)
	original := g.currencies
	g.currencies = currencies.NewCurrencyService(data)
	t.Cleanup(func() { g.currencies = original })
	page, err := g.ServiceHistory(sc, other.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, page.CurrencyExponent)

	partial, err := g.SaveServiceVisit(sc, other.ID, visit.ID, repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "precision-visit-partial", ExpectedRevision: visit.Revision},
		EditFields:     map[string]bool{"notes": true}, Notes: "Price omitted",
	}, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, partial.CurrencyExponent)
	input.ServiceCommand = repo.ServiceCommand{RequestKey: "precision-visit-full", ExpectedRevision: partial.Revision}
	input.Lines[0].LineID = &visit.Lines[0].ID
	edited, err := g.SaveServiceVisit(sc, other.ID, visit.ID, input, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, edited.CurrencyExponent)
	require.Equal(t, visit.TotalMinor, edited.TotalMinor)
	require.Equal(t, visit.Lines, edited.Lines)

	historyInput.ServiceCommand = repo.ServiceCommand{RequestKey: "precision-history-edit", ExpectedRevision: history.Revision}
	historyInput.Lines[0].LineID = &history.Lines[0].ID
	updatedHistory, err := g.SaveHistoricalService(sc, other.ID, history.ID, historyInput, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, updatedHistory.CurrencyExponent)
	require.Equal(t, history.TotalMinor, updatedHistory.TotalMinor)
	require.Equal(t, history.Lines, updatedHistory.Lines)

	invoiceInput.ServiceCommand = repo.ServiceCommand{RequestKey: "precision-invoice-edit", ExpectedRevision: invoice.Revision}
	for _, allocation := range invoice.Visits {
		for i := range invoiceInput.Items {
			row := &invoiceInput.Items[i]
			if row.ItemID == allocation.ItemID {
				row.VisitID, row.Visit.ExpectedRevision = &allocation.ID, allocation.Revision
				row.Visit.Lines = []repo.ServiceLineInput{{LineID: &allocation.Lines[0].ID,
					OperationKey: "engine_oil.replace", OperationRevision: 1, ServiceBreakdown: garage.ServiceBreakdown{AmountMinor: new(int64(3504))}}}
			}
		}
	}
	updatedInvoice, err := g.SaveServiceInvoice(sc, invoice.ID, invoiceInput, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, updatedInvoice.CurrencyExponent)
	require.Equal(t, invoice.TotalMinor, updatedInvoice.TotalMinor)
	entries, err := f.repos.MaintEntry.GetMaintenanceByItemID(sc, sc.GID, other.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, entries, 2)
	for _, entry := range entries {
		require.InDelta(t, 82.51, entry.Cost, 0.000001)
	}
	for i, allocation := range updatedInvoice.Visits {
		require.Equal(t, 2, allocation.CurrencyExponent)
		require.Equal(t, invoice.Visits[i].TotalMinor, allocation.TotalMinor)
		require.Equal(t, invoice.Visits[i].Lines, allocation.Lines)
	}

	input.ServiceCommand = repo.ServiceCommand{RequestKey: "precision-visit-new"}
	input.TotalMinor, input.Lines = new(int64(825)), nil
	created, err := g.SaveServiceVisit(sc, other.ID, uuid.Nil, input, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 1, created.CurrencyExponent)
}

func checkServiceVisitDateBounds(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	item, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Completion date bounds fixture", Quantity: 1})
	require.NoError(t, err)
	input := repo.ServiceVisitInput{
		Title:       "Completion date bounds",
		ServiceCost: garage.ServiceCost{Payer: testServiceUnknown, CostKind: testServiceUnknown},
	}
	for _, day := range []string{"0001-01-01", "0099-12-31"} {
		input.Date, input.RequestKey = day, "date-bound-"+day
		_, err := f.svc.Garage.SaveServiceVisit(sc, item.ID, uuid.Nil, input, false, usageTestNow)
		require.ErrorIs(t, err, garage.ErrServiceInput, "%s", day)
	}
	input.Date, input.RequestKey = "0100-01-01", "date-bound-first"
	visit, err := f.svc.Garage.SaveServiceVisit(sc, item.ID, uuid.Nil, input, false, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, input.Date, visit.Date)
	entries, err := f.repos.MaintEntry.GetMaintenanceByItemID(sc, sc.GID, item.ID, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, repo.MaintenanceFilterStatusCompleted, entries[0].EffectiveStatus)
}

func checkLegacyReminderCompletion(t *testing.T, f garageFixture, sc Context) {
	t.Helper()
	g, err := f.repos.Groups.GroupCreate(sc, "Legacy reminder calendar", uuid.Nil)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(sc, g.ID, repo.EntityCreate{Name: "Reminder date fixture", Quantity: 1})
	require.NoError(t, err)
	today := types.DateFromString("2025-01-01")
	tomorrow := types.DateFromString("2025-01-02")
	pending, err := f.repos.MaintEntry.Create(sc, g.ID, item.ID, repo.MaintenanceEntryCreate{
		Name: "Pending", ScheduledDate: today,
	})
	require.NoError(t, err)
	completed, err := f.repos.MaintEntry.Create(sc, g.ID, item.ID, repo.MaintenanceEntryCreate{
		Name: "Completed east of UTC", ScheduledDate: today, CompletedDate: tomorrow,
	})
	require.NoError(t, err)
	due, err := f.repos.MaintEntry.GetScheduled(sc, g.ID, today)
	require.NoError(t, err)
	require.Equal(t, []repo.MaintenanceEntry{pending}, due)

	_, err = f.repos.Groups.GroupUpdate(sc, g.ID, repo.GroupUpdate{
		Name: g.Name, Currency: g.Currency, Garage: &repo.GarageSettingsUpdate{Enabled: new(true)},
	})
	require.NoError(t, err)
	due, err = f.repos.MaintEntry.GetScheduled(sc, g.ID, today)
	require.NoError(t, err)
	require.ElementsMatch(t, []repo.MaintenanceEntry{pending, completed}, due)
}

func serviceLine(key string, cost *int64) repo.ServiceLineInput {
	return repo.ServiceLineInput{OperationKey: key, OperationRevision: 1,
		ServiceBreakdown: garage.ServiceBreakdown{AmountMinor: cost}}
}

func checkStructuredService(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, meter uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	shop, err := g.SaveProvider(sc, uuid.Nil, repo.ProviderUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "shop"}, Name: "Original name",
	}, usageTestNow)
	require.NoError(t, err)
	file, err := f.repos.Attachments.Create(sc, item.ID, repo.ItemCreateAttachment{
		Title: "Receipt", Content: strings.NewReader("service receipt"),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	role, err := g.SaveEquipmentRole(sc, item.ID, uuid.Nil, repo.EquipmentRoleUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "front-brake"},
		Component:      testGarageBrakePad, Position: testGarageFront, Name: "Front brake pads",
	}, usageTestNow)
	require.NoError(t, err)
	brakes := serviceLine("brake_pad.replace", new(int64(7000)))
	brakes.RoleID = &role.ID
	input := repo.ServiceVisitInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "service-295"}, Title: "Regular service", Date: "2025-02-01",
		ProviderID: &shop.ID, InvoiceNumber: "295-A",
		ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "USD", TotalMinor: new(int64(29500))},
		Reading: &repo.VisitReading{MeterID: &meter, Observation: &garage.UsageObservation{
			At: garage.UsagePoint{Date: "2025-02-01", Order: 1}, RawValue: "1100", Unit: "mi",
		}},
		Evidence: []repo.EvidenceLink{{AttachmentID: file.ID, Kind: "receipt"}},
		Lines: []repo.ServiceLineInput{
			serviceLine("engine_oil.replace", new(int64(5000))), serviceLine("engine_oil_filter.replace", new(int64(1500))),
			brakes, serviceLine("brake_pad.inspect", nil), serviceLine("shop_labor.record", new(int64(16000))),
		},
	}
	preview, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, input, true, usageTestNow)
	require.NoError(t, err)
	require.Len(t, preview.Lines, 5)
	require.Zero(t, *preview.UnallocatedMinor)
	require.Equal(t, "inspection_recorded", preview.Lines[3].Definition.Effect)
	require.Equal(t, "component_replaced", preview.Lines[2].Definition.Effect)
	ids := make(chan uuid.UUID, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			v, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, input, false, usageTestNow)
			ids <- v.ID
			errs <- err
		}()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	id := <-ids
	require.Equal(t, id, <-ids)
	visit, err := g.ServiceVisit(sc, item.ID, id)
	require.NoError(t, err)
	require.Len(t, visit.Evidence, 1)
	require.NotNil(t, visit.Reading)

	bad := input
	bad.RequestKey = "last-line-rolls-back"
	bad.Lines = append([]repo.ServiceLineInput{}, input.Lines...)
	bad.Lines[4].OperationRevision = 17
	bad.Date = "2025-02-02"
	bad.Reading = &repo.VisitReading{MeterID: &meter, Observation: &garage.UsageObservation{
		At: garage.UsagePoint{Date: bad.Date, Order: 1}, RawValue: "1200", Unit: "mi",
	}}
	_, err = g.SaveServiceVisit(sc, item.ID, uuid.Nil, bad, false, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	h, err := g.MeterHistory(sc, item.ID, meter, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, h.Readings, 2)
	entries, err := f.repos.MaintEntry.GetAllMaintenance(sc, sc.GID, repo.MaintenanceFilters{
		Operation: "brake_pad.replace", MileageMin: "1100", MileageMax: "1100",
	})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.InDelta(t, 295, entries[0].Cost, 0.000001)
	require.True(t, entries[0].CountsAsSpend)
	require.ErrorIs(t, f.repos.MaintEntry.Delete(sc, sc.GID, visit.EntryID), repo.ErrStructuredMaintenance)
	_, patchErr := f.repos.MaintEntry.Patch(sc, sc.GID, visit.EntryID, repo.MaintenanceEntryPatch{Cost: new(0.0)})
	require.ErrorIs(t, patchErr, repo.ErrStructuredMaintenance)
	_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{Name: "Locked", Currency: "CAD"})
	require.ErrorIs(t, err, repo.ErrGarageCurrencyLocked)
	_, err = g.SaveProvider(sc, shop.ID, repo.ProviderUpdate{
		ServiceCommand: repo.ServiceCommand{RequestKey: "rename-shop", ExpectedRevision: shop.Revision}, Name: "Renamed shop",
	}, usageTestNow)
	require.NoError(t, err)
	visit, err = g.ServiceVisit(sc, item.ID, id)
	require.NoError(t, err)
	require.Equal(t, "Original name", visit.ProviderName)

	history, err := g.SaveHistoricalService(sc, item.ID, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "old-receipt"}, Title: "Previous owner receipt",
		HistoricalDate: garage.HistoricalDate{Precision: "year", DateFrom: "2023-01-01", DateTo: "2023-12-31"},
		Confidence:     "reported", Provenance: testInvoiceSource,
		ServiceCost: garage.ServiceCost{Payer: "previous_owner", CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(9000))},
		Lines:       []repo.ServiceLineInput{serviceLine("engine_oil.replace", nil)},
	}, usageTestNow)
	require.NoError(t, err)
	reconciled, err := g.ReconcileHistoricalService(sc, item.ID, history.ID, repo.ReconcileServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "reconcile-receipt", ExpectedRevision: history.Revision},
		Date:           "2023-08-03",
	}, usageTestNow)
	require.NoError(t, err)
	require.Nil(t, reconciled.Reading)
	require.Equal(t, history.Lines[0].ID, reconciled.Lines[0].ID)
	require.Equal(t, "previous_owner", reconciled.Payer)
	require.ErrorIs(t, g.DeleteServiceVisit(sc, item.ID, reconciled.ID, repo.ServiceCommand{
		RequestKey: "delete-reconciled", ExpectedRevision: reconciled.Revision,
	}, usageTestNow), repo.ErrServiceReconciled)
	page, err := g.ServiceHistory(sc, item.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Empty(t, page.Historical)
	require.Len(t, page.Visits, 2)
	// The list shows known mileage and the link to retained evidence without opening each visit.
	require.Equal(t, visit.Reading, page.Visits[0].Reading)
	require.Nil(t, page.Visits[0].SourceHistoryID)
	require.Nil(t, page.Visits[1].Reading)
	require.Equal(t, &history.ID, page.Visits[1].SourceHistoryID)
}

func checkServiceInvoice(t *testing.T, f garageFixture, sc Context, item repo.EntityOut) {
	t.Helper()
	other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second vehicle", Quantity: 1})
	require.NoError(t, err)
	visit := func(name string, amount int64) repo.ServiceVisitInput {
		return repo.ServiceVisitInput{Title: name, Date: "2025-03-01",
			ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: &amount}}
	}
	in := repo.ServiceInvoiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "multi-295"}, Currency: "usd", TotalMinor: 29500,
		Items: []repo.ServiceInvoiceItem{{ItemID: item.ID, Visit: visit("First allocation", 18000)},
			{ItemID: other.ID, Visit: visit("Second allocation", 11500)}},
	}
	g := f.svc.Garage
	invoice, err := g.SaveServiceInvoice(sc, uuid.Nil, in, usageTestNow)
	require.NoError(t, err)
	require.Len(t, invoice.Visits, 2)
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true), repo.ErrServiceInvoice)
	in.RequestKey = "correct-allocation"
	in.ExpectedRevision = invoice.Revision
	for i, a := range in.Items {
		for _, v := range invoice.Visits {
			if v.ItemID == a.ItemID {
				in.Items[i].VisitID, in.Items[i].Visit.ExpectedRevision = &v.ID, v.Revision
				break
			}
		}
	}
	in.Items[0].Visit.TotalMinor, in.Items[1].Visit.TotalMinor = new(int64(18500)), new(int64(11000))
	invoice, err = g.SaveServiceInvoice(sc, invoice.ID, in, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, 2, invoice.Revision)
	in.RequestKey = "failed-sum"
	in.ExpectedRevision = invoice.Revision
	in.Items[1].Visit.TotalMinor = new(int64(12000))
	_, err = g.SaveServiceInvoice(sc, invoice.ID, in, usageTestNow)
	require.ErrorIs(t, err, garage.ErrServiceInput)
}

func checkServiceArchive(t *testing.T, f garageFixture, sc Context, original repo.EntityOut) {
	t.Helper()
	const legacyOperation = "custom.legacy_inspect"
	const legacyDefinition = `{"key":"custom.legacy_inspect","revision":1,"label":"Legacy inspection","component":"legacy_component","category":"general","action":"inspect","effect":"inspection_recorded","fields":null}`
	err := f.client.ServiceOperationRevision.Create().SetGroupID(sc.GID).SetKey(legacyOperation).
		SetRevision(1).SetDefinition(legacyDefinition).Exec(sc)
	require.NoError(t, err)
	historical, err := f.svc.Garage.SaveHistoricalService(sc, original.ID, uuid.Nil, repo.HistoricalServiceInput{
		ServiceCommand: repo.ServiceCommand{RequestKey: "archive-historical"},
		Title:          "Historical with revised sale date", HistoricalDate: garage.HistoricalDate{Precision: "day", DateFrom: "2025-02-02", DateTo: "2025-02-02"},
		ServiceCost: garage.ServiceCost{Payer: "previous_owner", CostKind: testServiceUnknown}, Confidence: "reported", Provenance: "seller",
		Lines: []repo.ServiceLineInput{{OperationKey: legacyOperation, OperationRevision: 1}},
	}, usageTestNow)
	require.NoError(t, err)
	require.Len(t, historical.Lines, 1)
	require.NotNil(t, historical.Lines[0].Definition.Fields)
	require.NoError(t, f.client.Entity.UpdateOneID(original.ID).SetSoldDate(types.DateFromString("2025-01-15").Time()).Exec(repo.FixtureCtx(sc)))

	destination, err := f.repos.Groups.GroupCreate(sc, "Restore Garage M3", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
	require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), data, nil))
	importJob, err := f.repos.Exports.CreateImport(sc, destination.ID, key, int64(len(data)), "")
	require.NoError(t, err)
	f.svc.Exports.RunImport(sc, destination.ID, sc.UID, importJob.ID)
	result, err := f.repos.Exports.Get(sc, destination.ID, importJob.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status, result.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(original.Name),
		entity.HasGroupWith(group.ID(destination.ID))).Only(sc)
	require.NoError(t, err)
	require.NotEqual(t, original.ID, restored.ID)
	dest := sc
	dest.GID = destination.ID
	hist, err := f.svc.Garage.ServiceHistory(dest, restored.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, hist.Visits, 3)
	require.Len(t, hist.Historical, 1)
	restoredHistory, err := f.svc.Garage.HistoricalService(dest, restored.ID, hist.Historical[0].ID)
	require.NoError(t, err)
	require.Len(t, restoredHistory.Lines, 1)
	require.Equal(t, legacyOperation, restoredHistory.Lines[0].OperationKey)
	require.NotNil(t, restoredHistory.Lines[0].Definition.Fields)
}
