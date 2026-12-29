package garage

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const MaxCurrencyExponent = 8

var ErrOwnershipCost = errors.New("invalid ownership cost")

type CostCategory string

const (
	CostMaintenance  CostCategory = "maintenance"
	CostRepair       CostCategory = "repair"
	CostModification CostCategory = "modification"
	CostConsumables  CostCategory = "consumables"
	CostRegistration CostCategory = "registration"
	CostFuel         CostCategory = "fuel"
	CostCharging     CostCategory = "charging"
	CostOther        CostCategory = "other"
	CostLegacy       CostCategory = "legacy_maintenance"
)

func (c CostCategory) IsExpense() bool {
	switch c {
	case CostMaintenance, CostRepair, CostModification, CostConsumables, CostRegistration, CostFuel, CostCharging, CostOther:
		return true
	case CostLegacy:
		return false
	}
	return false
}

func (c CostCategory) IsReportCategory() bool { return c.IsExpense() || c == CostLegacy }

const (
	ExpenseCharge = "expense"
	ExpenseCredit = "credit"
)

// CostAmount holds a transaction price at its saved precision. A nil price
// represents a missing amount. An amount of zero represents a confirmed zero.
type CostAmount struct {
	Currency string `json:"currency"`
	Exponent int    `json:"currencyExponent"`
	Minor    int64  `json:"amountMinor"`
}

func ValidateCurrencyExponent(currency string, exponent int) error {
	if exponent < 0 || exponent > MaxCurrencyExponent {
		return fmt.Errorf("%w: currency %q has unsupported precision (%d; supported range is 0–%d)", ErrServiceInput, currency, exponent, MaxCurrencyExponent)
	}
	return nil
}

func (a CostAmount) Validate() error {
	if a.Currency == "" || len(a.Currency) > 10 || a.Minor < 0 || a.Minor > MaxMinorUnits {
		return ErrOwnershipCost
	}
	return ValidateCurrencyExponent(a.Currency, a.Exponent)
}

func (a CostAmount) ratio() *big.Rat {
	return big.NewRat(a.Minor, int64(math.Pow10(a.Exponent)))
}

// ValidateRecordedAmount checks a stored price without rounding it. Backup
// restoration accepts a disposition under the same rule.
func ValidateRecordedAmount(value float64, currency string, exponent int, known bool) error {
	invalid := math.IsNaN(value) || math.IsInf(value, 0) || value < 0
	if !invalid && (known || value > 0) {
		invalid = ValidateCurrencyExponent(currency, exponent) != nil ||
			math.Round(value*math.Pow10(exponent)) > float64(MaxMinorUnits)
	}
	if invalid {
		return fmt.Errorf("%w: enter a valid amount", ErrOwnershipCost)
	}
	return nil
}

// InventoryAmount adapts an existing inventory amount to a cost report using
// the collection's display precision. Legacy zero prices have no presence bit.
func InventoryAmount(value float64, currency string, exponent int, zeroKnown bool) *CostAmount {
	if ValidateCurrencyExponent(currency, exponent) != nil || value < 0 || (value == 0 && !zeroKnown) {
		return nil
	}
	minor := math.Round(value * math.Pow10(exponent))
	if math.IsNaN(minor) || minor > float64(MaxMinorUnits) {
		return nil
	}
	return &CostAmount{Currency: currency, Exponent: exponent, Minor: int64(minor)}
}

type CostPeriod struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

func (p CostPeriod) Validate() error {
	if (p.From != "" && !ValidServiceDay(p.From)) || (p.To != "" && !ValidServiceDay(p.To)) ||
		(p.From != "" && p.To != "" && p.From > p.To) {
		return fmt.Errorf("%w: choose a valid date range", ErrOwnershipCost)
	}
	return nil
}

// Includes accepts a bounded or day-precision event only when its entire
// date range is inside the filter. Undated events appear in all-time reports.
func (p CostPeriod) Includes(from, to string) bool {
	return (p.From == "" || (from != "" && from >= p.From)) && (p.To == "" || (to != "" && to <= p.To))
}

func (p CostPeriod) Overlaps(from, to string) bool {
	return (p.From == "" || to == "" || to >= p.From) && (p.To == "" || from == "" || from <= p.To)
}

type CostSource string

const (
	CostExpenseSource    CostSource = "expense"
	CostVisitSource      CostSource = "visit"
	CostAllocationSource CostSource = "allocation"
	CostLegacySource     CostSource = "legacy"
	CostHistorySource    CostSource = "historical"
)

type CostEventKey struct {
	Source CostSource `json:"source"`
	ID     uuid.UUID  `json:"sourceId"`
}

type CostPortion struct {
	Category CostCategory `json:"category"`
	Amount   *CostAmount  `json:"amount,omitempty" extensions:"x-nullable,x-omitempty"`
}

type CostEvent struct {
	CostEventKey
	ItemID        uuid.UUID     `json:"itemId"`
	VisitID       *uuid.UUID    `json:"visitId,omitempty"   extensions:"x-nullable,x-omitempty"`
	ProjectID     *uuid.UUID    `json:"projectId,omitempty" extensions:"x-nullable,x-omitempty"`
	Date          string        `json:"date,omitempty"`
	DateTo        string        `json:"dateTo,omitempty"`
	Title         string        `json:"title"`
	Credit        bool          `json:"credit"`
	LegacyOmitted bool          `json:"legacyOmitted"`
	Portions      []CostPortion `json:"portions"`
	Converted     []CostPortion `json:"converted,omitempty"`
}

// ServiceCostPortions partitions a single visit or allocation. Line amounts
// explain the event total. The unallocated remainder keeps its full amount.
func ServiceCostPortions(total *CostAmount, lines []CostPortion) []CostPortion {
	return ServiceCostPortionsWithFallback(total, lines, ServiceCostFallback(lines))
}

// ServiceCostFallback is the category for an unallocated known amount, or
// an event without any categorized lines. Mixed work retains maintenance as
// the fallback, regardless of its operation order.
func ServiceCostFallback(lines []CostPortion) CostCategory {
	if len(lines) == 0 {
		return CostMaintenance
	}
	fallback := lines[0].Category
	for _, line := range lines[1:] {
		if line.Category != fallback {
			return CostMaintenance
		}
	}
	return fallback
}

func ServiceCostPortionsWithFallback(total *CostAmount, lines []CostPortion, fallback CostCategory) []CostPortion {
	if total == nil {
		// Preserve each distinct work category without claiming any cost or
		// attributing the same unknown economic event multiple times. The ledger
		// counts missing amounts once per event in either filtered or all reports.
		out := make([]CostPortion, 0, len(lines))
		seen := make(map[CostCategory]bool, len(lines))
		for _, line := range lines {
			if !seen[line.Category] {
				out = append(out, CostPortion{Category: line.Category})
				seen[line.Category] = true
			}
		}
		if len(out) == 0 {
			return []CostPortion{{Category: fallback}}
		}
		return out
	}
	var out []CostPortion
	remaining := total.Minor
	for _, line := range lines {
		if line.Amount == nil {
			continue
		}
		out = append(out, line)
		remaining -= line.Amount.Minor
	}
	if remaining != 0 || len(out) == 0 {
		amount := *total
		amount.Minor = remaining
		out = append(out, CostPortion{Category: fallback, Amount: &amount})
	}
	return out
}

// ConvertCostPortions apportions a documented converted event total by the
// original line amounts. Carrying the rounding between adjacent portions
// guarantees the converted categories add up to the documented total.
func ConvertCostPortions(original []CostPortion, total, converted CostAmount) []CostPortion {
	out := make([]CostPortion, 0, len(original))
	var covered, previous int64
	for _, portion := range original {
		amount := converted
		if total.Minor != 0 {
			covered += portion.Amount.Minor
			ratio := big.NewRat(covered, total.Minor)
			ratio.Mul(ratio, big.NewRat(converted.Minor, 1))
			current, _ := new(big.Int).SetString(ratio.FloatString(0), 10)
			amount.Minor = current.Int64() - previous
			previous = current.Int64()
		}
		out = append(out, CostPortion{Category: portion.Category, Amount: &amount})
	}
	return out
}

type CurrencyTotal struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

type currencyAmount struct {
	value     *big.Rat
	precision int
}

type costSum map[string]currencyAmount

func (s costSum) add(a CostAmount, credit bool) {
	entry := s[a.Currency]
	if entry.value == nil {
		entry.value = new(big.Rat)
	}
	entry.precision = max(entry.precision, a.Exponent)
	if credit {
		entry.value.Sub(entry.value, a.ratio())
	} else {
		entry.value.Add(entry.value, a.ratio())
	}
	s[a.Currency] = entry
}

func (s costSum) totals() []CurrencyTotal {
	out := make([]CurrencyTotal, 0, len(s))
	for key, entry := range s {
		out = append(out, CurrencyTotal{Currency: key, Amount: entry.value.FloatString(entry.precision)})
	}
	slices.SortFunc(out, func(a, b CurrencyTotal) int { return cmp.Compare(a.Currency, b.Currency) })
	return out
}

func SumCurrencyTotals(amounts []CurrencyTotal) []CurrencyTotal {
	sums := make(costSum)
	for _, amount := range amounts {
		sums.addDecimal(amount)
	}
	return sums.totals()
}

func (s costSum) addDecimal(entry CurrencyTotal) {
	value, ok := new(big.Rat).SetString(entry.Amount)
	if !ok {
		return
	}
	amount := s[entry.Currency]
	if amount.value == nil {
		amount.value = new(big.Rat)
	}
	amount.value.Add(amount.value, value)
	_, fraction, _ := strings.Cut(entry.Amount, ".")
	amount.precision = max(amount.precision, len(fraction))
	s[entry.Currency] = amount
}

type CostTotals struct {
	Amounts         []CurrencyTotal `json:"amounts"`
	MissingAmounts  int             `json:"missingAmounts"`
	DateGaps        int             `json:"dateGaps"`
	LegacyOmissions int             `json:"legacyOmissions"`
}

// CostLedger records each economic event once even if multiple consumers, such
// as project tasks and related issues, reference the same source identity.
type CostLedger struct {
	seen    map[CostEventKey]struct{}
	entries []CostEvent
}

func (l *CostLedger) Record(event CostEvent) {
	if l.seen == nil {
		l.seen = make(map[CostEventKey]struct{})
	}
	if _, ok := l.seen[event.CostEventKey]; ok {
		return
	}
	l.seen[event.CostEventKey] = struct{}{}
	l.entries = append(l.entries, event)
}

func (l *CostLedger) Events(period CostPeriod, category CostCategory) []CostEvent {
	out := make([]CostEvent, 0, len(l.entries))
	for _, event := range l.entries {
		if !period.Includes(event.Date, event.DateTo) || !matchesCostCategory(event, category) {
			continue
		}
		out = append(out, event)
	}
	slices.SortFunc(out, func(a, b CostEvent) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(a.Source, b.Source), strings.Compare(a.ID.String(), b.ID.String()))
	})
	return out
}

func matchesCostCategory(event CostEvent, category CostCategory) bool {
	return category == "" || slices.ContainsFunc(event.Portions, func(p CostPortion) bool { return p.Category == category })
}

func (l *CostLedger) Total(period CostPeriod, category CostCategory) CostTotals {
	result, sums := CostTotals{}, make(costSum)
	for _, event := range l.entries {
		if !matchesCostCategory(event, category) {
			continue
		}
		if event.Date == "" || event.Date != event.DateTo {
			if period.Overlaps(event.Date, event.DateTo) {
				result.DateGaps++
			}
		}
		if !period.Includes(event.Date, event.DateTo) {
			continue
		}
		if event.LegacyOmitted {
			result.LegacyOmissions++
		}
		portions := event.Portions
		if len(event.Converted) > 0 {
			portions = event.Converted
		}
		missing := false
		for _, portion := range portions {
			if category != "" && category != portion.Category {
				continue
			}
			if portion.Amount == nil {
				missing = true
			} else {
				sums.add(*portion.Amount, event.Credit)
			}
		}
		if missing {
			result.MissingAmounts++
		}
	}
	result.Amounts = sums.totals()
	return result
}

type OwnershipLifecycleCost struct {
	Basis        string          `json:"basis"`
	Ownership    []CurrencyTotal `json:"ownership"`
	Depreciation *CurrencyTotal  `json:"depreciation,omitempty" extensions:"x-nullable,x-omitempty"`
	Partial      bool            `json:"partial"`
}

// LifecycleCost computes purchase plus operating expenses less proceeds (or
// value for an active item). Depreciation is a separate view of the same facts.
func (l *CostLedger) LifecycleCost(period CostPeriod, purchase, recovery *CostAmount, sold bool) OwnershipLifecycleCost {
	out := OwnershipLifecycleCost{Basis: "estimated", Ownership: []CurrencyTotal{}}
	if sold {
		out.Basis = "realized"
	}
	if purchase == nil || recovery == nil {
		out.Partial = true
		return out
	}
	depreciation := make(costSum)
	depreciation.add(*purchase, false)
	depreciation.add(*recovery, true)
	if purchase.Currency == recovery.Currency {
		out.Depreciation = &depreciation.totals()[0]
	}
	net := l.Total(period, "")
	for _, entry := range net.Amounts {
		depreciation.addDecimal(entry)
	}
	out.Ownership = depreciation.totals()
	out.Partial = net.MissingAmounts > 0 || net.DateGaps > 0 || len(out.Ownership) > 1 || period.From == ""
	return out
}

func OperatingCostPerUnit(totals CostTotals, normalized, unit string, dimension Dimension) ([]CurrencyTotal, error) {
	if totals.MissingAmounts != 0 || totals.DateGaps != 0 {
		return []CurrencyTotal{}, nil
	}
	factor, err := unitFactor(dimension, unit)
	if err != nil {
		return nil, err
	}
	travel, ok := new(big.Rat).SetString(normalized)
	if !ok || travel.Sign() <= 0 {
		return []CurrencyTotal{}, nil
	}
	travel.Quo(travel, factor)
	out := make([]CurrencyTotal, 0, len(totals.Amounts))
	for _, amount := range totals.Amounts {
		value, _ := new(big.Rat).SetString(amount.Amount)
		out = append(out, CurrencyTotal{Currency: amount.Currency, Amount: value.Quo(value, travel).FloatString(6)})
	}
	return out, nil
}

func CostYear(year int) (CostPeriod, error) {
	if year < 100 || year > 9999 {
		return CostPeriod{}, fmt.Errorf("%w: invalid report year", ErrOwnershipCost)
	}
	return CostPeriod{From: time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly),
		To: time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)}, nil
}
