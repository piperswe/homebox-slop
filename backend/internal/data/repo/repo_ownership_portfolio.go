package repo

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type OwnershipPortfolio struct {
	Vehicles     int                      `json:"vehicles"`
	Valued       int                      `json:"valued"`
	StaleValues  int                      `json:"staleValues"`
	Incomplete   int                      `json:"incomplete"`
	MarketValue  []garage.CurrencyTotal   `json:"marketValue"`
	Depreciation []garage.CurrencyTotal   `json:"depreciation"`
	Estimated    []garage.CurrencyTotal   `json:"estimated"`
	Realized     []garage.CurrencyTotal   `json:"realized"`
	RateVehicles int                      `json:"rateVehicles"`
	Rates        []OwnershipPortfolioRate `json:"rates"`
}

type OwnershipPortfolioRate struct {
	Unit     string                 `json:"unit"`
	Vehicles int                    `json:"vehicles"`
	Rates    []garage.CurrencyTotal `json:"rates"`
}

type portfolioMoney struct {
	market, depreciation, estimated, realized []garage.CurrencyTotal
}

func (s ownershipScope) portfolio(ctx context.Context, db *ent.Client, report *OwnershipReport, ledger *garage.CostLedger, category garage.CostCategory) error {
	items, err := db.Entity.Query().Where(s.items()).Order(ent.Asc(entity.FieldID)).Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return err
	}
	if len(items) > ownershipSourceLimit {
		return errOwnershipSourceLimit
	}
	valuations, err := s.portfolioValuations(ctx, db)
	if err != nil {
		return err
	}
	itemLedgers := make(map[uuid.UUID]*garage.CostLedger)
	for _, event := range ledger.Events(garage.CostPeriod{}, "") {
		itemLedger := itemLedgers[event.ItemID]
		if itemLedger == nil {
			itemLedger = new(garage.CostLedger)
			itemLedgers[event.ItemID] = itemLedger
		}
		itemLedger.Record(event)
	}
	out := OwnershipPortfolio{Vehicles: len(items), Rates: []OwnershipPortfolioRate{}}
	var totals portfolioMoney
	asOf := types.DateFromString(report.Today).Time()
	usage := make(map[string]*portfolioUsage)
	for _, item := range items {
		itemLedger := itemLedgers[item.ID]
		if itemLedger == nil {
			itemLedger = new(garage.CostLedger)
		}
		exp := report.CurrencyExponent
		assetValuation := valuationWithInventory(item, valuations[item.ID], s.today, report.Currency, exp)
		disposition := itemDisposition(item, report.Currency, exp)
		if err := report.DispositionProceeds.record(disposition, report.Period, category); err != nil {
			return err
		}
		recordPortfolioLifecycle(&out, &totals, item, itemLedger, assetValuation, disposition, report.Currency, exp, asOf)

		if report.Period.From != "" && report.Period.To != "" && report.Period.From <= report.Period.To {
			itemScope := s
			itemScope.item = item
			if err := itemScope.addPortfolioUsage(ctx, db, usage, report.Period, itemLedger.Total(report.Period, category)); err != nil {
				return err
			}
		}
	}
	report.DispositionProceeds.Amounts = garage.SumCurrencyTotals(report.DispositionProceeds.Amounts)
	out.MarketValue = garage.SumCurrencyTotals(totals.market)
	out.Depreciation = garage.SumCurrencyTotals(totals.depreciation)
	out.Estimated = garage.SumCurrencyTotals(totals.estimated)
	out.Realized = garage.SumCurrencyTotals(totals.realized)
	if err := finishPortfolioUsage(&out, usage); err != nil {
		return err
	}
	report.Portfolio = &out
	return nil
}

func (s ownershipScope) portfolioValuations(ctx context.Context, db *ent.Client) (map[uuid.UUID]*OwnershipValuation, error) {
	rows, err := db.GarageValuationPoint.Query().Where(garagevaluationpoint.GroupID(s.group.ID),
		garagevaluationpoint.HasEntityWith(s.items()), garagevaluationpoint.DateLTE(s.today)).
		Order(ent.Desc(garagevaluationpoint.FieldDate), ent.Desc(garagevaluationpoint.FieldUpdatedAt), ent.Asc(garagevaluationpoint.FieldID)).
		Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > ownershipSourceLimit {
		return nil, errOwnershipSourceLimit
	}
	out := make(map[uuid.UUID]*OwnershipValuation)
	for _, row := range rows {
		if out[row.EntityID] == nil {
			out[row.EntityID] = &OwnershipValuation{ID: &row.ID, Date: row.Date, Price: garage.CostAmount{
				Currency: row.Currency, Exponent: row.CurrencyExponent, Minor: row.AmountMinor}, Source: row.Source, Revision: row.Revision}
		}
	}
	return out, nil
}

func valuationWithInventory(item *ent.Entity, recent *OwnershipValuation, today, currency string, exponent int) *OwnershipValuation {
	if item.EstimatedMarketValue == nil || !garage.HasInventoryDate(item.EstimatedMarketValueDate) {
		return recent
	}
	day := types.DateFromDBTime(item.EstimatedMarketValueDate).String()
	if day > today || recent != nil && (day < recent.Date ||
		inventoryValuationMatches(item, day, recent.Date, recent.Source, recent.Price.Minor, recent.Price.Exponent)) {
		return recent
	}
	legacy := garage.InventoryAmount(*item.EstimatedMarketValue, currency, exponent, true)
	if legacy == nil {
		return recent
	}
	return &OwnershipValuation{Date: day, Price: *legacy, Source: item.EstimatedMarketValueJustification}
}

func recordPortfolioLifecycle(out *OwnershipPortfolio, totals *portfolioMoney, item *ent.Entity, ledger *garage.CostLedger,
	value *OwnershipValuation, disposition *garage.Disposition, currency string, exponent int, asOf time.Time) {
	sold := disposition != nil
	purchase := garage.InventoryAmount(item.PurchasePrice, currency, exponent, item.GaragePurchasePriceKnown)
	var recovery *garage.CostAmount
	if sold {
		recovery = disposition.Proceeds
	} else if value != nil {
		recovery = &value.Price
		out.Valued++
		totals.market = append(totals.market, garage.CurrencyTotal{Currency: recovery.Currency, Amount: recovery.Decimal()})
		if value.Date < asOf.AddDate(0, -12, 0).Format(time.DateOnly) {
			out.StaleValues++
		}
	}
	result := ledger.LifecycleCost(garage.CostPeriod{From: types.DateFromDBTime(item.PurchaseDate).String(), To: asOf.Format(time.DateOnly)},
		purchase, recovery, sold)
	if result.Partial {
		out.Incomplete++
	}
	if result.Depreciation != nil {
		totals.depreciation = append(totals.depreciation, *result.Depreciation)
	}
	if sold {
		totals.realized = append(totals.realized, result.Ownership...)
	} else {
		totals.estimated = append(totals.estimated, result.Ownership...)
	}
}

type portfolioUsage struct {
	distance  big.Rat
	dimension garage.Dimension
	vehicles  int
	amounts   []garage.CurrencyTotal
}

func (s ownershipScope) addPortfolioUsage(ctx context.Context, db *ent.Client, groups map[string]*portfolioUsage, period garage.CostPeriod, totals garage.CostTotals) error {
	if len(totals.Amounts) == 0 || totals.MissingAmounts != 0 || totals.DateGaps != 0 {
		return nil
	}
	travel, err := measuredOwnershipTravel(ctx, db, s, period, nil)
	if err != nil || travel == nil {
		return err
	}
	usage := groups[travel.unit]
	if usage == nil {
		usage = &portfolioUsage{dimension: travel.dimension}
		groups[travel.unit] = usage
	}
	usage.distance.Add(&usage.distance, travel.normalized)
	usage.vehicles++
	usage.amounts = append(usage.amounts, totals.Amounts...)
	return nil
}

func finishPortfolioUsage(out *OwnershipPortfolio, groups map[string]*portfolioUsage) error {
	for unit, usage := range groups {
		totals := garage.CostTotals{Amounts: garage.SumCurrencyTotals(usage.amounts)}
		rates, err := garage.OperatingCostPerUnit(totals, usage.distance.RatString(), unit, usage.dimension)
		if err != nil {
			return err
		}
		out.RateVehicles += usage.vehicles
		out.Rates = append(out.Rates, OwnershipPortfolioRate{Unit: unit, Vehicles: usage.vehicles, Rates: rates})
	}
	slices.SortFunc(out.Rates, func(a, b OwnershipPortfolioRate) int { return cmp.Compare(a.Unit, b.Unit) })
	return nil
}
