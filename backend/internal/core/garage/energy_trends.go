package garage

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
)

type EnergyReading struct {
	MeterID    uuid.UUID
	Continuity int
	KnownKM    string
	At         UsagePoint
}

type EnergyPrice struct {
	Currency string
	Minor    *int64
	Exponent int
}

type EnergyObservation struct {
	EnergyMeasurement
	ID      uuid.UUID
	At      time.Time
	Day     string
	Reading *EnergyReading
	Price   EnergyPrice
	Removed bool
}

type EnergyCost struct {
	Currency string `json:"currency"`
	Total    string `json:"total"`
	PerKM    string `json:"perKm,omitempty"   extensions:"x-nullable,x-omitempty"`
	PerMile  string `json:"perMile,omitempty" extensions:"x-nullable,x-omitempty"`
}

type EnergyInterval struct {
	StartID           uuid.UUID    `json:"startId"`
	EndID             uuid.UUID    `json:"endId"`
	StartDay          string       `json:"startDay"`
	EndDay            string       `json:"endDay"`
	Gap               string       `json:"gap,omitempty"            extensions:"x-nullable,x-omitempty"`
	DistanceKM        string       `json:"distanceKm,omitempty"     extensions:"x-nullable,x-omitempty"`
	DistanceMi        string       `json:"distanceMi,omitempty"     extensions:"x-nullable,x-omitempty"`
	Liters            string       `json:"liters,omitempty"         extensions:"x-nullable,x-omitempty"`
	MPGUS             string       `json:"mpgUs,omitempty"          extensions:"x-nullable,x-omitempty"`
	MPGImperial       string       `json:"mpgImperial,omitempty"    extensions:"x-nullable,x-omitempty"`
	LitersPer100KM    string       `json:"litersPer100Km,omitempty" extensions:"x-nullable,x-omitempty"`
	Basis             EnergyBasis  `json:"basis,omitempty"          extensions:"x-nullable,x-omitempty"`
	KWh               string       `json:"kWh,omitempty"            extensions:"x-nullable,x-omitempty"`
	KWhPer100KM       string       `json:"kWhPer100Km,omitempty"    extensions:"x-nullable,x-omitempty"`
	KWhPer100Mi       string       `json:"kWhPer100Mi,omitempty"    extensions:"x-nullable,x-omitempty"`
	UsageEstimated    bool         `json:"usageEstimated"`
	MissingPriceCount int          `json:"missingPriceCount"`
	Costs             []EnergyCost `json:"costs"`
}

type EnergyTrend struct {
	Stream            EnergyStream     `json:"stream"`
	Intervals         []EnergyInterval `json:"intervals"`
	EarlierIntervals  int              `json:"earlierIntervals"`
	Costs             []EnergyCost     `json:"costs"`
	MissingPriceCount int              `json:"missingPriceCount"`
	ContextEstimated  bool             `json:"contextEstimated"`
}

// EnergyTrendContext describes observations omitted by a bounded history read.
type EnergyTrendContext struct {
	BeforeClipped bool
	AfterClipped  bool
	CostsOnly     bool
}

// EnergyTrends replays each stream independently from source observations and
// current readings. The first boundary's purchase preceded the measured
// depletion, so only subsequent purchases enter each interval.
func EnergyTrends(observations []EnergyObservation, period EnergyPeriod) ([]EnergyTrend, error) {
	return EnergyTrendsWithContext(observations, period, EnergyTrendContext{})
}

func EnergyTrendsWithContext(observations []EnergyObservation, period EnergyPeriod, context EnergyTrendContext) ([]EnergyTrend, error) {
	ordered := slices.Clone(observations)
	slices.SortFunc(ordered, func(a, b EnergyObservation) int {
		if order := a.At.Compare(b.At); order != 0 {
			return order
		}
		if a.Removed != b.Removed {
			if a.Removed {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.ID.String(), b.ID.String())
	})
	trends := make([]EnergyTrend, 0, 2)
	for _, stream := range []EnergyStream{Fuel, Charging} {
		if period.Stream != "" && period.Stream != stream {
			continue
		}
		trend, err := energyTrend(ordered, stream, period, context)
		if err != nil {
			return nil, err
		}
		trends = append(trends, trend)
	}
	return trends, nil
}

type energyCosts map[string]*big.Rat

func (c energyCosts) add(price EnergyPrice) (bool, error) {
	if price.Minor == nil {
		return false, nil
	}
	if price.Currency == "" || price.Exponent < 0 || price.Exponent > 8 || *price.Minor < 0 {
		return false, fmt.Errorf("%w: invalid recorded energy price", ErrEnergyInput)
	}
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(price.Exponent)), nil)
	amount := new(big.Rat).SetFrac(big.NewInt(*price.Minor), divisor)
	if c[price.Currency] == nil {
		c[price.Currency] = new(big.Rat)
	}
	c[price.Currency].Add(c[price.Currency], amount)
	return true, nil
}

func (c energyCosts) view(km, mi *big.Rat) []EnergyCost {
	costs := make([]EnergyCost, 0, len(c))
	for currency, value := range c {
		cost := EnergyCost{Currency: currency, Total: energyDecimal(value, 8)}
		if km != nil && mi != nil {
			cost.PerKM = energyDecimal(new(big.Rat).Quo(value, km), 8)
			cost.PerMile = energyDecimal(new(big.Rat).Quo(value, mi), 8)
		}
		costs = append(costs, cost)
	}
	slices.SortFunc(costs, func(a, b EnergyCost) int { return cmp.Compare(a.Currency, b.Currency) })
	return costs
}

type energyWindow struct {
	start       *EnergyObservation
	boundary    bool
	mixed       bool
	basis       EnergyBasis
	quantity    big.Rat
	costs       energyCosts
	missingCost int
}

func (w *energyWindow) reset(start *EnergyObservation, boundary bool) {
	*w = energyWindow{start: start, boundary: boundary, costs: make(energyCosts)}
}

func (w *energyWindow) add(row EnergyObservation, quantity *big.Rat) error {
	if w.basis != "" && w.basis != row.Basis {
		w.mixed = true
	}
	w.basis = row.Basis
	w.quantity.Add(&w.quantity, quantity)
	priced, err := w.costs.add(row.Price)
	if !priced {
		w.missingCost++
	}
	return err
}

func (t *EnergyTrend) sumCosts(ordered []EnergyObservation, period EnergyPeriod) error {
	totals := make(energyCosts)
	for _, row := range ordered {
		if row.Stream != t.Stream || row.Removed || !period.Includes(row.Day) {
			continue
		}
		priced, err := totals.add(row.Price)
		if err != nil {
			return err
		}
		if !priced {
			t.MissingPriceCount++
		}
	}
	t.Costs = totals.view(nil, nil)
	return nil
}

func energyTrend(ordered []EnergyObservation, stream EnergyStream, period EnergyPeriod, context EnergyTrendContext) (EnergyTrend, error) {
	trend := EnergyTrend{Stream: stream, Intervals: []EnergyInterval{}}
	if err := trend.sumCosts(ordered, period); err != nil {
		return EnergyTrend{}, err
	}
	if context.CostsOnly {
		return trend, nil
	}
	if context.BeforeClipped {
		ordered = trend.resumeEnergyWindow(ordered, period)
	}
	var window energyWindow
	// Only the latest unmatched boundary for each charge percentage is
	// eligible. Keep their positions and replay a suffix only when it closes.
	targets := make(map[int]int)
	var last *EnergyObservation
	for index, row := range ordered {
		if row.Stream != stream {
			continue
		}
		if row.Removed || row.GapBefore {
			if window.start == nil {
				window.reset(&row, false)
			}
			trend.appendWindow(&window, row, period, "missing_event")
			window.reset(nil, false)
			clear(targets)
			last = nil
			if row.Removed {
				continue
			}
		}
		quantity, err := row.Normalize()
		if err != nil {
			return EnergyTrend{}, err
		}
		last = &row
		boundary := row.Full || (stream == Charging && row.EndCharge != nil)
		if window.start == nil {
			window.reset(&row, boundary)
			continue
		}
		if err := window.add(row, quantity); err != nil {
			return EnergyTrend{}, err
		}
		target, matched := targets[row.chargeBoundary()]
		switch {
		case !boundary:
			continue
		case !window.boundary:
			trend.appendWindow(&window, row, period, "missing_start")
		case stream == Fuel || row.chargeBoundary() == window.start.chargeBoundary():
			trend.appendWindow(&window, row, period, "")
		case matched:
			interval, err := chargingWindow(ordered, target, index)
			if err != nil {
				return EnergyTrend{}, err
			}
			gap := energyWindow{start: window.start, missingCost: window.missingCost - interval.missingCost}
			trend.appendWindow(&gap, *interval.start, period, "unequal_charge")
			trend.appendWindow(&interval, row, period, "")
		case row.Full:
			trend.appendWindow(&window, row, period, "unequal_charge")
		default:
			targets[row.chargeBoundary()] = index
			continue
		}
		window.reset(&row, true)
		clear(targets)
	}
	if window.start != nil && last != nil && (!window.boundary || window.start.ID != last.ID) {
		gap := "missing_end"
		if context.AfterClipped {
			gap = "period_boundary"
		}
		trend.appendWindow(&window, *last, period, gap)
	}
	return trend, nil
}

// An omitted prefix can leave an unknown opening boundary or pending charge
// targets. Two successive observations at the same target guarantee that
// the second closed or restarted the window, regardless of its prior state.
func (t *EnergyTrend) resumeEnergyWindow(ordered []EnergyObservation, period EnergyPeriod) []EnergyObservation {
	var first, last *EnergyObservation
	previousTarget := 0
	firstTarget := -1
	insidePeriod := false
	for i := range ordered {
		row := &ordered[i]
		if row.Stream != t.Stream {
			continue
		}
		if first == nil {
			first = row
		}
		last = row
		reset := row.Removed || row.GapBefore || row.Full
		if row.Stream == Charging && row.EndCharge != nil {
			reset = reset || *row.EndCharge == previousTarget
			if firstTarget < 0 {
				firstTarget = i
			}
			previousTarget = *row.EndCharge
		}
		if reset {
			if !insidePeriod || firstTarget < 0 || firstTarget == i {
				t.appendWindow(&energyWindow{start: first}, *row, period, "period_boundary")
				return ordered[i:]
			}
			break
		}
		insidePeriod = insidePeriod || period.Includes(row.Day)
	}
	if firstTarget >= 0 {
		// Equivalent endpoints still enclose measured energy and travel.
		// Their grouping may differ from replaying the omitted history.
		t.ContextEstimated = true
		t.appendWindow(&energyWindow{start: first}, ordered[firstTarget], period, "period_boundary")
		return ordered[firstTarget:]
	}
	if first != nil {
		t.appendWindow(&energyWindow{start: first}, *last, period, "period_boundary")
	}
	return nil
}

func chargingWindow(ordered []EnergyObservation, start, end int) (energyWindow, error) {
	var window energyWindow
	window.reset(&ordered[start], true)
	for _, row := range ordered[start+1 : end+1] {
		if row.Stream != Charging {
			continue
		}
		quantity, err := row.Normalize()
		if err != nil {
			return energyWindow{}, err
		}
		if err := window.add(row, quantity); err != nil {
			return energyWindow{}, err
		}
	}
	return window, nil
}

func (t *EnergyTrend) appendWindow(w *energyWindow, end EnergyObservation, period EnergyPeriod, gap string) {
	earliest, latest := min(w.start.Day, end.Day), max(w.start.Day, end.Day)
	if (period.From != "" && latest < period.From) || (period.Through != "" && earliest > period.Through) {
		return
	}
	row := EnergyInterval{StartID: w.start.ID, EndID: end.ID, StartDay: w.start.Day, EndDay: end.Day, Gap: gap,
		MissingPriceCount: w.missingCost, Costs: []EnergyCost{}}
	if !period.Includes(w.start.Day) || !period.Includes(end.Day) {
		row.Gap = "period_boundary"
		row.MissingPriceCount = 0
	} else if gap == "" {
		row.complete(w, end)
	}
	t.Intervals = append(t.Intervals, row)
}

func energyDistance(start, end *EnergyReading) (*big.Rat, string) {
	if start == nil || end == nil {
		return nil, "missing_reading"
	}
	if start.MeterID != end.MeterID || start.Continuity != end.Continuity {
		return nil, "meter_gap"
	}
	before, okBefore := new(big.Rat).SetString(start.KnownKM)
	after, okAfter := new(big.Rat).SetString(end.KnownKM)
	if !okBefore || !okAfter || after.Cmp(before) <= 0 || CompareUsagePoints(start.At, end.At) >= 0 {
		return nil, "missing_distance"
	}
	return after.Sub(after, before), ""
}

func (r *EnergyInterval) complete(w *energyWindow, end EnergyObservation) {
	km, gap := energyDistance(w.start.Reading, end.Reading)
	r.Gap = gap
	r.Costs = w.costs.view(nil, nil)
	if km == nil {
		return
	}
	mileFactor, _ := new(big.Rat).SetString(kilometersPerMile)
	mi := new(big.Rat).Quo(km, mileFactor)
	r.DistanceKM, r.DistanceMi = energyDecimal(km, 9), energyDecimal(mi, 9)
	if w.missingCost == 0 {
		r.Costs = w.costs.view(km, mi)
	}
	if w.mixed {
		r.Gap = "mixed_measurement"
		return
	}
	perHundred := func(distance *big.Rat) string {
		return energyDecimal(new(big.Rat).Quo(new(big.Rat).Mul(&w.quantity, big.NewRat(100, 1)), distance), 8)
	}
	if end.Stream == Fuel {
		miPerGallon := func(factor string) string {
			liters, _ := new(big.Rat).SetString(factor)
			return energyDecimal(new(big.Rat).Quo(new(big.Rat).Mul(mi, liters), &w.quantity), 8)
		}
		r.Liters = energyDecimal(&w.quantity, 15)
		r.MPGUS = miPerGallon(litersPerUSGallon)
		r.MPGImperial = miPerGallon(litersPerImperialGallon)
		r.LitersPer100KM = perHundred(km)
		return
	}
	r.Basis = w.basis
	r.KWh = energyDecimal(&w.quantity, 6)
	r.KWhPer100KM, r.KWhPer100Mi = perHundred(km), perHundred(mi)
	r.UsageEstimated = true
}
