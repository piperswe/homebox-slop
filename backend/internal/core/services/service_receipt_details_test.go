package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestGarageReceiptDetailsDatabaseParity(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000019)
			sc, item := usageFixture(t, f)
			svc := f.svc.Garage
			cmd := func(key string, rev int) repo.ServiceCommand {
				return repo.ServiceCommand{RequestKey: key, ExpectedRevision: rev}
			}
			charge := serviceLine("receipt.core_charge", new(int64(2000)))
			refund := serviceLine("receipt.core_return", new(int64(-2000)))
			refund.RelatedLine = &repo.ServiceLineRelation{Index: new(int(0))}
			note := serviceLine("receipt.recommendation", nil)
			note.Answers = map[string]garage.ServiceAnswer{"source_text": {Value: "Rear rotors recommended"}}
			stated := serviceLine("receipt.subtotal_or_printed_tax", nil)
			stated.Answers = map[string]garage.ServiceAnswer{"stated_amount": {Value: "200"}}
			in := repo.ServiceVisitInput{
				ServiceCommand: cmd("receipt-lines", 0),
				Title:          "Core exchange", Date: "2025-01-01",
				ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: "actual", Currency: "usd", TotalMinor: new(int64(28500))},
				Lines:       []repo.ServiceLineInput{charge, refund, note, stated, serviceLine("battery_12v.replace", new(int64(28500)))},
			}
			visit, err := svc.SaveServiceVisit(sc, item.ID, uuid.Nil, in, false, usageTestNow)
			require.NoError(t, err)
			require.Len(t, visit.Lines, 5)
			require.Equal(t, visit.Lines[0].ID, *visit.Lines[1].RelatedLineID)
			require.Equal(t, "receipt", visit.Lines[2].LineKind)
			require.Zero(t, *visit.UnallocatedMinor)

			bad := in
			bad.ServiceCommand = cmd("receipt-invalid", 0)
			bad.Lines = []repo.ServiceLineInput{serviceLine("receipt.recommendation", new(int64(1)))}
			_, err = svc.SaveServiceVisit(sc, item.ID, uuid.Nil, bad, true, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInput)
			bad.Lines = []repo.ServiceLineInput{serviceLine("receipt.invoice_discount", new(int64(-2000)))}
			require.NoError(t, func() error {
				_, err := svc.SaveServiceVisit(sc, item.ID, uuid.Nil, bad, true, usageTestNow)
				return err
			}())

			part, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Uninstalled part", Quantity: 1})
			require.NoError(t, err)
			_, err = svc.ChangeInstallations(sc, repo.InstallationCommandInput{
				RequestKey: "fit-with-receipt",
				Changes: []repo.InstallationChangeInput{{
					Kind: garage.FitPart, PartID: part.ID, HostID: &item.ID, FitLineID: &visit.Lines[2].ID,
					At: garage.UsagePoint{Date: in.Date, Order: 1},
				}},
			}, false, usageTestNow)
			require.ErrorIs(t, err, garage.ErrInstallationConflict)

			echo := in
			echo.ServiceCommand = cmd("receipt-echo-without-ids", visit.Revision)
			_, err = svc.SaveServiceVisit(sc, item.ID, visit.ID, echo, false, usageTestNow)
			require.ErrorContains(t, err, "replaceReceiptLines")

			nested := in
			nested.ServiceCommand = cmd("receipt-double-package", 0)
			nested.Lines = []repo.ServiceLineInput{
				serviceLine("vehicle.service", new(int64(4000))),
				serviceLine("receipt.job_heading", nil),
				serviceLine("receipt.part", new(int64(1200))),
			}
			nested.Lines[1].RelatedLine = &repo.ServiceLineRelation{Index: new(int(0))}
			nested.Lines[2].RelatedLine = &repo.ServiceLineRelation{Index: new(int(1))}
			_, err = svc.SaveServiceVisit(sc, item.ID, uuid.Nil, nested, true, usageTestNow)
			require.ErrorContains(t, err, "itemize a package")

			// A legacy replacement omits receipt rows and retains their references.
			legacy := in
			legacy.ServiceCommand = cmd("receipt-legacy", visit.Revision)
			legacy.Lines = []repo.ServiceLineInput{visit.Lines[4].ServiceLineInput}
			legacy.Lines[0].LineID = &visit.Lines[4].ID
			visit, err = svc.SaveServiceVisit(sc, item.ID, visit.ID, legacy, false, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, "battery_12v.replace", visit.Lines[0].OperationKey)
			require.Equal(t, visit.Lines[1].ID, *visit.Lines[2].RelatedLineID)

			pkg, err := svc.SaveServicePackage(sc, uuid.Nil, repo.ServicePackageInput{
				ServiceCommand: cmd("package-create", 0), Name: "Electrical work",
				ServicePackageDefinition: repo.ServicePackageDefinition{Kinds: []string{catalogAutomobile}, Steps: []repo.ServicePackageStep{
					{Operation: "battery_12v.replace", Quantity: 1},
					{Operation: "battery_12v.register", Quantity: 1},
				}},
			}, usageTestNow)
			require.NoError(t, err)
			require.True(t, pkg.Custom)
			require.Len(t, pkg.Steps, 2)

			second, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second allocation vehicle", Quantity: 1})
			require.NoError(t, err)
			paidAllocation := func(title string, amount int64) repo.ServiceVisitInput {
				return repo.ServiceVisitInput{Title: title, Date: "2025-01-02",
					ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: &amount},
				}
			}
			invoiceInput := repo.ServiceInvoiceInput{
				ServiceCommand: cmd("receipt-invoice", 0), Currency: "usd", TotalMinor: 2000,
				Items: []repo.ServiceInvoiceItem{
					{ItemID: item.ID, Visit: paidAllocation("First receipt share", 1200)},
					{ItemID: second.ID, Visit: paidAllocation("Second receipt share", 800)},
				},
				Details: &[]repo.InvoiceReceiptInput{{Key: "receipt.deposit_or_prepayment", Answers: map[string]garage.ServiceAnswer{
					"stated_amount": {Value: "500"},
				}}},
			}
			invoice, err := svc.SaveServiceInvoice(sc, uuid.Nil, invoiceInput, usageTestNow)
			require.NoError(t, err)
			require.Len(t, invoice.Details, 1)
			for index, allocation := range invoiceInput.Items {
				for _, saved := range invoice.Visits {
					if saved.ItemID == allocation.ItemID {
						invoiceInput.Items[index].VisitID = &saved.ID
						invoiceInput.Items[index].Visit.ExpectedRevision = saved.Revision
					}
				}
			}
			invoiceInput.Details = nil
			invoiceInput.ServiceCommand = cmd("legacy-receipt-invoice", invoice.Revision)
			invoice, err = svc.SaveServiceInvoice(sc, invoice.ID, invoiceInput, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, "500", invoice.Details[0].Answers["stated_amount"].Value)

			exp, err := f.repos.Exports.Create(sc, sc.GID)
			require.NoError(t, err)
			artifact, _, err := f.svc.Exports.buildArtifact(sc, exp.ID, sc.GID)
			require.NoError(t, err)
			bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = bucket.Close() }()
			raw, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
			require.NoError(t, err)
			destination, err := f.repos.Groups.GroupCreate(sc, "Receipt destination", sc.UID)
			require.NoError(t, err)
			restore := func(payload []byte) repo.ExportOut {
				key := destination.ID.String() + "/imports/" + uuid.NewString() + ".zip"
				require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), payload, nil))
				record, err := f.repos.Exports.CreateImport(sc, destination.ID, key, int64(len(payload)), "")
				require.NoError(t, err)
				f.svc.Exports.RunImport(sc, destination.ID, sc.UID, record.ID)
				result, err := f.repos.Exports.Get(sc, destination.ID, record.ID)
				require.NoError(t, err)
				return result
			}
			forged := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
				if name != "service_lines.json" {
					return data
				}
				var rows []map[string]any
				require.NoError(t, json.Unmarshal(data, &rows))
				for _, row := range rows {
					if row["operation_key"] == "receipt.recommendation" {
						row["effect"] = "component_replaced"
					}
				}
				data, err = json.Marshal(rows)
				require.NoError(t, err)
				return data
			})
			require.NotEqual(t, "completed", restore(forged).Status)
			result := restore(raw)
			require.Equal(t, "completed", result.Status, result.Error)
			dest := sc
			dest.GID = destination.ID
			restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(destination.ID))).Only(dest)
			require.NoError(t, err)
			history, err := svc.ServiceHistory(dest, restored.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
			require.NoError(t, err)
			require.Len(t, history.Visits, 2)
			lines := history.Visits[1].Lines
			require.Len(t, lines, 5)
			require.Equal(t, lines[1].ID, *lines[2].RelatedLineID)
			require.NotEqual(t, visit.Lines[1].ID, lines[1].ID)
			allocation, err := svc.ServiceVisit(dest, restored.ID, history.Visits[0].ID)
			require.NoError(t, err)
			require.NotNil(t, allocation.InvoiceID)
			invoice, err = svc.ServiceInvoice(dest, *allocation.InvoiceID)
			require.NoError(t, err)
			require.Equal(t, "500", invoice.Details[0].Answers["stated_amount"].Value)
			packages, err := svc.ServicePackages(dest)
			require.NoError(t, err)
			require.Equal(t, pkg.Name, packages[len(packages)-1].Name)
		})
	}
}

func TestGarageReceiptCostCategoryInheritance(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			work := serviceLine("electrical_harness.repair", new(int64(8000)))
			heading := serviceLine("receipt.job_heading", nil)
			heading.RelatedLine = &repo.ServiceLineRelation{Index: new(int(0))}
			charge := serviceLine("receipt.core_charge", new(int64(2000)))
			charge.RelatedLine = &repo.ServiceLineRelation{Index: new(int(1))}
			credit := serviceLine("receipt.core_return", new(int64(-1000)))
			credit.RelatedLine = &repo.ServiceLineRelation{Index: new(int(2))}
			_, err := f.svc.Garage.SaveServiceVisit(sc, item.ID, uuid.Nil, repo.ServiceVisitInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "receipt-category-chain"},
				Title:          "Core return and oil service", Date: ownershipTestDay,
				ServiceCost: garage.ServiceCost{
					Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(11000)),
				},
				Lines: []repo.ServiceLineInput{work, heading, charge, credit, serviceLine("engine_oil.replace", new(int64(2000)))},
			}, false, usageTestNow)
			require.NoError(t, err)
			for key, amount := range map[garage.CostCategory]string{garage.CostRepair: "90.00", garage.CostMaintenance: "20.00"} {
				report, err := f.svc.Garage.OwnershipCosts(sc, item.ID, repo.OwnershipFilter{Category: key}, usageTestNow)
				require.NoError(t, err)
				require.Equal(t, []garage.CurrencyTotal{{Currency: "usd", Amount: amount}}, report.Totals.Amounts)
			}
		})
	}
}
