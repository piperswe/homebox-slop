package repo

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type OwnershipFilter struct {
	From     string              `json:"from,omitempty"     schema:"from"`
	To       string              `json:"to,omitempty"       schema:"to"`
	Category garage.CostCategory `json:"category,omitempty" schema:"category"`
	Year     int                 `json:"year,omitempty"     schema:"year"`
	MeterID  *uuid.UUID          `json:"meterId,omitempty"  schema:"meterId"  extensions:"x-nullable,x-omitempty"`
	Offset   int                 `json:"offset,omitempty"   schema:"offset"`
}

func (f OwnershipFilter) period() (garage.CostPeriod, error) {
	if f.Category != "" && !f.Category.IsReportCategory() || f.Offset < 0 || f.Offset > ownershipSourceLimit*4 {
		return garage.CostPeriod{}, garage.ErrOwnershipCost
	}
	period := garage.CostPeriod{From: f.From, To: f.To}
	if f.Year != 0 {
		if f.From != "" || f.To != "" {
			return period, fmt.Errorf("%w: choose a year or a date range", garage.ErrOwnershipCost)
		}
		return garage.CostYear(f.Year)
	}
	return period, period.Validate()
}

type AnnualOwnershipCost struct {
	Year   int               `json:"year"`
	Totals garage.CostTotals `json:"totals"`
}

type OwnershipValuation struct {
	ID       *uuid.UUID        `json:"id,omitempty" extensions:"x-nullable,x-omitempty"`
	Date     string            `json:"date"`
	Price    garage.CostAmount `json:"price"`
	Source   string            `json:"source"`
	Revision int               `json:"revision"`
}

type OwnershipMeasurement struct {
	Unit     string                 `json:"unit"`
	Quantity string                 `json:"quantity"`
	Rate     []garage.CurrencyTotal `json:"rate"`
}

type DispositionProceeds struct {
	Amounts        []garage.CurrencyTotal `json:"amounts"`
	MissingAmounts int                    `json:"missingAmounts"`
	ExcludedByDate int                    `json:"excludedByDate"`
}

func (p *DispositionProceeds) record(d *garage.Disposition, period garage.CostPeriod, category garage.CostCategory) error {
	if d == nil {
		return nil
	}
	days, err := d.Bounds()
	if err != nil || category != "" {
		return err
	}
	if !period.Includes(days.From, days.To) {
		if period.Overlaps(days.From, days.To) {
			p.ExcludedByDate++
		}
		return nil
	}
	if d.Proceeds == nil {
		p.MissingAmounts++
	} else {
		p.Amounts = append(p.Amounts, garage.CurrencyTotal{Currency: d.Proceeds.Currency, Amount: d.Proceeds.Decimal()})
	}
	return nil
}

type OwnershipReport struct {
	Disposition           *garage.Disposition            `json:"disposition,omitempty"   extensions:"x-nullable,x-omitempty"`
	DispositionProceeds   DispositionProceeds            `json:"dispositionProceeds"`
	GroupID               uuid.UUID                      `json:"groupId"`
	ItemID                *uuid.UUID                     `json:"itemId,omitempty"        extensions:"x-nullable,x-omitempty"`
	Today                 string                         `json:"today"`
	Currency              string                         `json:"currency"`
	CurrencyExponent      int                            `json:"currencyExponent"`
	CanWrite              bool                           `json:"canWrite"`
	Exclusions            []string                       `json:"exclusions"`
	Period                garage.CostPeriod              `json:"period"`
	Totals                garage.CostTotals              `json:"totals"`
	MaintenanceYTD        garage.CostTotals              `json:"maintenanceYtd"`
	Annual                []AnnualOwnershipCost          `json:"annual"`
	Events                []garage.CostEvent             `json:"events"`
	NextOffset            *int                           `json:"nextOffset,omitempty"    extensions:"x-nullable,x-omitempty"`
	PurchaseDate          string                         `json:"purchaseDate,omitempty"`
	Purchase              *garage.CostAmount             `json:"purchase,omitempty"      extensions:"x-nullable,x-omitempty"`
	SaleDate              string                         `json:"saleDate,omitempty"`
	Sale                  *garage.CostAmount             `json:"sale,omitempty"          extensions:"x-nullable,x-omitempty"`
	Valuation             *OwnershipValuation            `json:"valuation,omitempty"     extensions:"x-nullable,x-omitempty"`
	Valuations            []OwnershipValuation           `json:"valuations"`
	ValuationStale        bool                           `json:"valuationStale"`
	Measurement           *OwnershipMeasurement          `json:"measurement,omitempty"   extensions:"x-nullable,x-omitempty"`
	Lifecycle             *garage.OwnershipLifecycleCost `json:"lifecycle,omitempty"     extensions:"x-nullable,x-omitempty"`
	ItemUpdatedAt         *time.Time                     `json:"itemUpdatedAt,omitempty" extensions:"x-nullable,x-omitempty"`
	Portfolio             *OwnershipPortfolio            `json:"portfolio,omitempty"     extensions:"x-nullable,x-omitempty"`
	Projects              []OwnershipProjectReport       `json:"projects"`
	Projected             []garage.CurrencyTotal         `json:"projected"`
	ProjectionGaps        int                            `json:"projectionGaps"`
	ProjectAllocationGaps int                            `json:"projectAllocationGaps"`
	Warnings              []string                       `json:"warnings"`
	// The stored sale price, also when no sale is recorded yet.
	RecordedSalePrice *garage.CostAmount `json:"recordedSalePrice,omitempty" extensions:"x-nullable,x-omitempty"`
	// The stored price cannot be part of a sale, so saving one needs another amount.
	RecordedSalePriceInvalid bool `json:"recordedSalePriceInvalid"`
	// False when Disposition only reflects the item's own sale date.
	DispositionRecorded bool `json:"dispositionRecorded"`
}

func (r *GarageRepository) OwnershipReport(ctx context.Context, gid, itemID uuid.UUID, f OwnershipFilter,
	decimals func(string) (int, error), now time.Time, paused bool) (OwnershipReport, error) {
	period, err := f.period()
	if err != nil {
		return OwnershipReport{}, err
	}
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return OwnershipReport{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	scope, exponent, err := readOwnershipScope(ctx, db, gid, itemID, decimals, now)
	if err != nil {
		return OwnershipReport{}, err
	}
	ledger, err := scope.collect(ctx, db, exponent)
	if err != nil {
		return OwnershipReport{}, err
	}
	out := newOwnershipReport(scope, ledger, period, f, exponent, paused)
	if err := scope.reportProjects(ctx, db, &out, &ledger, f.Category, decimals); err != nil {
		return OwnershipReport{}, err
	}
	if scope.item != nil {
		out.ItemID = &itemID
		if err := scope.itemCosts(ctx, db, &out, &ledger, f.MeterID, f.Category); err != nil {
			return OwnershipReport{}, err
		}
	} else if err := scope.portfolio(ctx, db, &out, &ledger, f.Category); err != nil {
		return OwnershipReport{}, err
	}
	return out, nil
}

func readOwnershipScope(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, decimals func(string) (int, error), now time.Time) (ownershipScope, int, error) {
	var scope ownershipScope
	var err error
	scope.group, err = db.Group.Get(ctx, gid)
	if err != nil {
		return scope, 0, err
	}
	scope.today, err = serviceDay(scope.group.GarageTimeZone, now)
	if err != nil {
		return scope, 0, err
	}
	if itemID != uuid.Nil {
		scope.item, err = serviceItem(ctx, db, gid, itemID)
		if err != nil {
			return scope, 0, err
		}
	}
	exponent, err := decimals(scope.group.Currency)
	return scope, exponent, err
}

func newOwnershipReport(scope ownershipScope, ledger garage.CostLedger, period garage.CostPeriod, f OwnershipFilter, exponent int, paused bool) OwnershipReport {
	year := types.DateFromString(scope.today).Time().Year()
	ytd, _ := garage.CostYear(year)
	ytd.To = scope.today
	events := ledger.Events(period, f.Category)
	annual, spansYears := annualOwnershipCosts(events, f.Category)
	out := OwnershipReport{GroupID: scope.group.ID, Currency: scope.group.Currency, CurrencyExponent: exponent, Today: scope.today,
		Exclusions: garage.OwnershipExclusions(), Period: period, CanWrite: scope.group.GarageEnabled && !paused,
		DispositionProceeds: DispositionProceeds{Amounts: []garage.CurrencyTotal{}},
		Totals:              ledger.Total(period, f.Category), MaintenanceYTD: ledger.Total(ytd, garage.CostMaintenance),
		Annual: annual, Events: []garage.CostEvent{}, Projects: []OwnershipProjectReport{}, Valuations: []OwnershipValuation{}, Warnings: []string{}}
	if f.Offset < len(events) {
		end := min(f.Offset+100, len(events))
		out.Events = events[f.Offset:end]
		if end < len(events) {
			out.NextOffset = &end
		}
	}
	if (period.From == "") != (period.To == "") || period.To > scope.today {
		out.Warnings = append(out.Warnings, "partial_period")
	}
	if spansYears {
		out.Warnings = append(out.Warnings, "annual_date_exclusions")
	}
	if exponent > garage.MaxCurrencyExponent {
		out.Warnings = append(out.Warnings, "unsupported_currency_precision")
	}
	return out
}

func annualOwnershipCosts(events []garage.CostEvent, category garage.CostCategory) ([]AnnualOwnershipCost, bool) {
	// Use only the years with included, dated events. A missing year is a gap.
	byYear := make(map[int]*garage.CostLedger)
	spansYears := false
	for _, event := range events {
		if event.Date == "" || event.DateTo == "" {
			continue
		}
		if event.Date[:4] != event.DateTo[:4] {
			spansYears = true
			continue
		}
		year := types.DateFromString(event.Date).Time().Year()
		if byYear[year] == nil {
			byYear[year] = new(garage.CostLedger)
		}
		byYear[year].Record(event)
	}
	out := make([]AnnualOwnershipCost, 0, len(byYear))
	for year, sources := range byYear {
		out = append(out, AnnualOwnershipCost{Year: year, Totals: sources.Total(garage.CostPeriod{}, category)})
	}
	slices.SortFunc(out, func(a, b AnnualOwnershipCost) int { return cmp.Compare(b.Year, a.Year) })
	return out, spansYears
}

func (s ownershipScope) itemCosts(ctx context.Context, db *ent.Client, out *OwnershipReport, ledger *garage.CostLedger, meterID *uuid.UUID, category garage.CostCategory) error {
	item := s.item
	out.ItemUpdatedAt = &item.UpdatedAt
	out.PurchaseDate, out.SaleDate = types.DateFromDBTime(item.PurchaseDate).String(), types.DateFromDBTime(item.SoldDate).String()
	out.Purchase = garage.InventoryAmount(item.PurchasePrice, out.Currency, out.CurrencyExponent, item.GaragePurchasePriceKnown)
	out.RecordedSalePrice = garage.InventoryAmount(item.SoldPrice, out.Currency, out.CurrencyExponent, item.GarageSalePriceKnown)
	out.RecordedSalePriceInvalid = garage.ValidateRecordedAmount(item.SoldPrice, out.Currency, out.CurrencyExponent, item.GarageSalePriceKnown) != nil
	out.Disposition, out.DispositionRecorded = itemDisposition(item, out.Currency, out.CurrencyExponent), item.GarageDispositionKind != ""
	if err := out.DispositionProceeds.record(out.Disposition, out.Period, category); err != nil {
		return err
	}
	sold := out.Disposition != nil
	if sold && out.SaleDate != "" {
		out.Sale = out.Disposition.Proceeds
	}
	valuation, err := latestOwnershipValuations(ctx, db, s.group.ID, item, out.Today, out.Currency, out.CurrencyExponent)
	if err != nil {
		return err
	}
	out.Valuations = valuation
	if len(valuation) != 0 {
		out.Valuation = &valuation[0]
		date := types.DateFromString(out.Today).Time()
		out.ValuationStale = !sold && out.Valuation.Date < date.AddDate(0, -12, 0).Format(time.DateOnly)
	}
	var recovery *garage.CostAmount
	if sold {
		recovery = out.Disposition.Proceeds
	} else if out.Valuation != nil {
		recovery = &out.Valuation.Price
	}
	result := ledger.LifecycleCost(garage.CostPeriod{From: out.PurchaseDate, To: out.Today}, out.Purchase, recovery, sold)
	out.Lifecycle = &result
	lastDay := dispositionLastDay(item)
	ownership := garage.CostPeriod{From: out.PurchaseDate, To: lastDay}
	if out.PurchaseDate == "" || !ownership.Overlaps(out.Period.From, out.Period.To) ||
		(out.Period.From != "" && out.Period.From < out.PurchaseDate) ||
		(sold && (out.Disposition.Precision == garage.DispositionUndated || (lastDay != "" && out.Period.To > lastDay))) {
		out.Warnings = append(out.Warnings, "ownership_period_gap")
	}
	if meterID != nil || out.Period.From != "" && out.Period.To != "" {
		out.Measurement, err = ownershipMeasurement(ctx, db, s, out, meterID)
		if out.Measurement == nil && err == nil {
			out.Warnings = append(out.Warnings, "usage_gap")
		}
	}
	return err
}

func ownershipMeasurement(ctx context.Context, db *ent.Client, scope ownershipScope, report *OwnershipReport, meterID *uuid.UUID) (*OwnershipMeasurement, error) {
	travel, err := measuredOwnershipTravel(ctx, db, scope, report.Period, meterID)
	if err != nil || travel == nil {
		return nil, err
	}
	normalized := travel.normalized.RatString()
	quantity, err := garage.DisplayQuantity(normalized, travel.unit, travel.dimension)
	if err != nil {
		return nil, err
	}
	rate, err := garage.OperatingCostPerUnit(report.Totals, normalized, travel.unit, travel.dimension)
	return &OwnershipMeasurement{Unit: travel.unit, Quantity: quantity, Rate: rate}, err
}

type ownershipTravel struct {
	unit       string
	dimension  garage.Dimension
	normalized *big.Rat
}

func measuredOwnershipTravel(ctx context.Context, db *ent.Client, scope ownershipScope, period garage.CostPeriod, meterID *uuid.UUID) (*ownershipTravel, error) {
	query := usageMetersForItem(db, scope.group.ID, scope.item.ID).Where(usagemeter.ModeEQ(usagemeter.ModeCounter))
	if meterID == nil {
		query.Where(usagemeter.IsPrimary(true))
	} else {
		query.Where(usagemeter.ID(*meterID))
	}
	state, err := loadMeterHistory(ctx, query)
	if ent.IsNotFound(err) && meterID == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if period.From == "" || period.To == "" || period.From > period.To {
		return nil, nil
	}
	dimension := garage.Dimension(state.meter.Dimension)
	history, err := state.replay()
	if err != nil {
		return nil, err
	}
	first, last := confirmedCostBoundaries(history.Samples, period)
	if first == nil || last == nil || first == last || first.Continuity != last.Continuity {
		return nil, nil
	}
	start, _ := new(big.Rat).SetString(first.Known)
	end, _ := new(big.Rat).SetString(last.Known)
	normalized := end.Sub(end, start)
	if normalized.Sign() <= 0 {
		return nil, nil
	}
	return &ownershipTravel{normalized: normalized, unit: state.meter.DisplayUnit, dimension: dimension}, nil
}

func confirmedCostBoundaries(samples []garage.UsageSample, period garage.CostPeriod) (first, last *garage.UsageSample) {
	for i := range samples {
		if samples[i].Date == period.From && first == nil {
			first = &samples[i]
		}
		if samples[i].Date == period.To {
			last = &samples[i]
		}
	}
	return first, last
}

func latestOwnershipValuations(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, today, currency string, exponent int) ([]OwnershipValuation, error) {
	rows, err := db.GarageValuationPoint.Query().Where(garagevaluationpoint.GroupID(gid), garagevaluationpoint.EntityID(item.ID), garagevaluationpoint.DateLTE(today)).
		Order(ent.Desc(garagevaluationpoint.FieldDate), ent.Desc(garagevaluationpoint.FieldUpdatedAt), ent.Asc(garagevaluationpoint.FieldID)).Limit(100).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]OwnershipValuation, 0, len(rows)+1)
	for _, row := range rows {
		out = append(out, OwnershipValuation{ID: &row.ID, Date: row.Date, Price: garage.CostAmount{Currency: row.Currency, Exponent: row.CurrencyExponent, Minor: row.AmountMinor},
			Source: row.Source, Revision: row.Revision})
	}
	var recent *OwnershipValuation
	if len(out) != 0 {
		recent = &out[0]
	}
	if latest := valuationWithInventory(item, recent, today, currency, exponent); latest != nil && latest != recent {
		out = append([]OwnershipValuation{*latest}, out...)
	}
	return out, nil
}

func (r *GarageRepository) OwnershipCostEvents(ctx context.Context, gid, itemID uuid.UUID, f OwnershipFilter,
	decimals func(string) (int, error), now time.Time) ([]garage.CostEvent, []garage.DispositionExportRow, garage.CostPeriod, error) {
	period, err := f.period()
	if err != nil {
		return nil, nil, period, err
	}
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, nil, period, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	scope, exponent, err := readOwnershipScope(ctx, db, gid, itemID, decimals, now)
	if err != nil {
		return nil, nil, period, err
	}
	ledger, err := scope.collect(ctx, db, exponent)
	if err != nil {
		return nil, nil, period, err
	}
	var dispositions []garage.DispositionExportRow
	items, err := db.Entity.Query().Where(scope.items(), vehicleDispositionPredicate()).
		Order(ent.Asc(entity.FieldID)).Limit(ownershipSourceLimit + 1).All(ctx)
	if err != nil {
		return nil, nil, period, err
	}
	if len(items) > ownershipSourceLimit {
		return nil, nil, period, errOwnershipSourceLimit
	}
	for _, item := range items {
		d := itemDisposition(item, scope.group.Currency, exponent)
		if d == nil {
			continue
		}
		days, err := d.Bounds()
		if err != nil {
			return nil, nil, period, err
		}
		if f.Category == "" && period.Includes(days.From, days.To) {
			dispositions = append(dispositions, garage.DispositionExportRow{ItemID: item.ID, Disposition: *d})
		}
	}
	return ledger.Events(period, f.Category), dispositions, period, nil
}
