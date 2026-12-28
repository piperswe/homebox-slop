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

func TestOwnershipUnknownMixedVisitCategoryTotals(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			g := f.svc.Garage
			repair := serviceLine("brake_caliper.repair", nil)
			maintenance := serviceLine("engine_oil.replace", nil)
			save := func(key string, cost garage.ServiceCost, lines []repo.ServiceLineInput) uuid.UUID {
				t.Helper()
				visit, err := g.SaveServiceVisit(ctx, item.ID, uuid.Nil, repo.ServiceVisitInput{ServiceCommand: repo.ServiceCommand{RequestKey: key}, Title: key, Date: ownershipTestDay, ServiceCost: cost, Lines: lines}, false, usageTestNow)
				require.NoError(t, err)
				return visit.ID
			}
			unknown := save("Unpriced mixed visit", garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceUnknown}, []repo.ServiceLineInput{repair, maintenance})
			// Known mixed invoice must still allocate the unassigned remainder to
			// maintenance despite a repair as the first operation. Existing separate
			// expenses must appear once, not once per visit category.
			repair.AmountMinor = new(int64(3000))
			known := save("Priced mixed visit", garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: "actual", Currency: "usd", TotalMinor: new(int64(8000))}, []repo.ServiceLineInput{repair, maintenance})
			expense, err := g.SaveGarageExpense(ctx, item.ID, uuid.Nil, repo.GarageExpenseInput{Date: ownershipTestDay, Title: "Separate fixture expense", Category: garage.CostRepair, Kind: garage.ExpenseCharge, AmountMinor: new(int64(2000)), RequestKey: "mixed-visit-expense"}, usageTestNow)
			require.NoError(t, err)
			tests := []struct {
				category garage.CostCategory
				amount   string
				ids      []uuid.UUID
				missing  int
			}{
				{"", "100.00", []uuid.UUID{unknown, known, expense.ID}, 1},
				{garage.CostRepair, "50.00", []uuid.UUID{unknown, known, expense.ID}, 1},
				{garage.CostMaintenance, "50.00", []uuid.UUID{unknown, known}, 1},
				{garage.CostModification, "", nil, 0},
			}
			for _, tc := range tests {
				for _, itemID := range []uuid.UUID{item.ID, uuid.Nil} {
					report, err := g.OwnershipCosts(ctx, itemID, repo.OwnershipFilter{Year: 2025, Category: tc.category}, usageTestNow)
					require.NoError(t, err)
					ids := make([]uuid.UUID, 0, len(report.Events))
					for _, event := range report.Events {
						ids = append(ids, event.ID)
					}
					require.ElementsMatch(t, tc.ids, ids, "category %s scope %s", tc.category, itemID)
					require.Equal(t, tc.missing, report.Totals.MissingAmounts)
					if tc.amount == "" {
						require.Empty(t, report.Totals.Amounts)
						require.Empty(t, report.Annual)
					} else {
						expected := []garage.CurrencyTotal{{Currency: "usd", Amount: tc.amount}}
						require.Equal(t, expected, report.Totals.Amounts)
						require.Len(t, report.Annual, 1)
						require.Equal(t, report.Totals, report.Annual[0].Totals)
					}
				}
			}
		})
	}
}
