package services

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageArchiveRejectsIncompleteMoneyAndForgedOperations(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			second, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second vehicle", Quantity: 1})
			require.NoError(t, err)
			const day = "2025-01-02"
			allocation := func(id uuid.UUID, title string) repo.ServiceInvoiceItem {
				amount := int64(1000)
				return repo.ServiceInvoiceItem{ItemID: id, Visit: repo.ServiceVisitInput{Title: title, Date: day,
					ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: &amount},
					Lines:       []repo.ServiceLineInput{serviceLine("battery_12v.replace", &amount)}}}
			}
			_, err = g.SaveServiceInvoice(sc, uuid.Nil, repo.ServiceInvoiceInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: uuid.NewString()}, Currency: "usd", TotalMinor: 2000,
				Items: []repo.ServiceInvoiceItem{allocation(item.ID, "First"), allocation(second.ID, "Second")},
			}, usageTestNow)
			require.NoError(t, err)
			_, err = g.SaveGarageExpense(sc, item.ID, uuid.Nil, repo.GarageExpenseInput{
				Date: day, Title: "Foreign expense", Currency: "cad", AmountMinor: new(int64(1000)), ConvertedMinor: new(int64(900)),
				ConversionSource: "Receipt", Kind: garage.ExpenseCharge, Category: garage.CostConsumables, RequestKey: uuid.NewString(),
			}, usageTestNow)
			require.NoError(t, err)
			archive := exportReminderFixture(t, f, sc)
			for _, tc := range []struct {
				name, table string
				mutate      func(map[string]any)
			}{
				{"invoice missing total", "service_invoices.json", func(row map[string]any) { row["total_minor"] = nil }},
				{"invoice missing currency", "service_invoices.json", func(row map[string]any) { row["price_currency"] = nil }},
				{"expense missing conversion currency", "garage_expenses.json", func(row map[string]any) { row["collection_currency"] = nil }},
				{"line mismatched semantics", "service_lines.json", func(row map[string]any) { row["effect"] = "inspection_recorded" }},
				{"forged catalog definition", "service_lines.json", func(row map[string]any) {
					var def garage.OperationDefinition
					require.NoError(t, json.Unmarshal([]byte(row["definition"].(string)), &def))
					def.Effect = "inspection_recorded"
					encoded, err := json.Marshal(def)
					require.NoError(t, err)
					row["definition"], row["effect"] = string(encoded), def.Effect
				}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					destination, err := f.repos.Groups.GroupCreate(sc, "Rejected archive", sc.UID)
					require.NoError(t, err)
					dest := sc
					dest.GID = destination.ID
					forged := rewriteGarageArchive(t, archive, func(name string, payload []byte) []byte {
						if name != tc.table {
							return payload
						}
						var rows []map[string]any
						require.NoError(t, json.Unmarshal(payload, &rows))
						require.NotEmpty(t, rows)
						tc.mutate(rows[0])
						encoded, err := json.Marshal(rows)
						require.NoError(t, err)
						return encoded
					})
					rejected := importReminderFixture(t, f, dest, forged)
					require.Equal(t, "failed", rejected.Status, rejected.Error)
					ready, err := f.svc.Exports.IsGroupReadyForImport(sc, destination.ID)
					require.NoError(t, err)
					require.True(t, ready)
				})
			}
			// Control: a valid archive with both native and converted amounts and
			// canonical operations remains restorable.
			destination, err := f.repos.Groups.GroupCreate(sc, "Valid archive", sc.UID)
			require.NoError(t, err)
			dest := sc
			dest.GID = destination.ID
			result := importReminderFixture(t, f, dest, archive)
			require.Equal(t, "completed", result.Status, result.Error)
		})
	}
}
