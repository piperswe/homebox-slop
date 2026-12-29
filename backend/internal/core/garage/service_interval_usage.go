package garage

import (
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/google/uuid"
)

type ServiceUsageLimit struct {
	MeterID   uuid.UUID `json:"meterId"`
	Dimension Dimension `json:"dimension"`
	Unit      string    `json:"unit"`
	Amount    string    `json:"amount"`
	Lead      string    `json:"lead,omitempty"`
}

func (l ServiceUsageLimit) quantities() (amount, lead *big.Rat, err error) {
	if l.MeterID == uuid.Nil {
		return nil, nil, fmt.Errorf("%w: choose a meter for the usage limit", ErrServiceInterval)
	}
	amount, err = serviceQuantity(l.Amount, l.Unit, l.Dimension)
	if err != nil || amount.Sign() == 0 {
		return nil, nil, fmt.Errorf("%w: enter a positive usage limit in the meter's units", ErrServiceInterval)
	}
	lead = new(big.Rat)
	if l.Lead != "" {
		lead, err = serviceQuantity(l.Lead, l.Unit, l.Dimension)
		if err != nil || lead.Cmp(amount) > 0 {
			return nil, nil, fmt.Errorf("%w: usage lead must be between zero and the usage limit", ErrServiceInterval)
		}
	}
	return amount, lead, nil
}

func serviceQuantity(amount, unit string, dimension Dimension) (*big.Rat, error) {
	normalized, err := NormalizeQuantity(amount, unit, dimension)
	if err != nil {
		return nil, err
	}
	return exactIntervalQuantity(normalized)
}

func exactIntervalQuantity(value string) (*big.Rat, error) {
	if len(value) <= 128 {
		quantity, ok := new(big.Rat).SetString(value)
		if ok && quantity.Sign() >= 0 {
			return quantity, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid normalized quantity", ErrServiceInterval)
}

type ServiceMeterHistory struct {
	Usage        UsageHistory
	Observations map[uuid.UUID]UsageObservation
	// AnnualRate is an optional exact normalized rate used only for projections.
	AnnualRate string
}

type ServiceUsageProgress struct {
	State            ScheduleState `json:"state"`
	Reason           string        `json:"reason,omitempty"`
	Unit             string        `json:"unit"`
	Threshold        string        `json:"threshold"`
	Measured         string        `json:"measured,omitempty"`
	MeasuredAt       string        `json:"measuredAt,omitempty"`
	MeasurementAge   *int64        `json:"measurementAgeDays,omitempty"`
	Elapsed          string        `json:"elapsed,omitempty"`
	Remaining        string        `json:"remaining,omitempty"`
	Consumption      string        `json:"consumptionPercent,omitempty"`
	LowerBound       bool          `json:"lowerBound"`
	ProjectedDueDate string        `json:"projectedDueDate,omitempty"`
}

type intervalMeterUse struct {
	quantity *big.Rat
	latest   *UsageSample
	bound    bool
	reason   string
}

func (h ServiceMeterHistory) asOf(today string) []UsageSample {
	samples := h.Usage.Samples
	for len(samples) > 0 && samples[len(samples)-1].Date > today {
		samples = samples[:len(samples)-1]
	}
	return samples
}

// HistoricalCounterLifetime converts a normalized display reading using the
// lifetime offset of the single counter segment covering the service dates.
// A transition on any possible service day leaves the segment ambiguous.
func (h UsageHistory) HistoricalCounterLifetime(dates ServiceDateRange, reading string) string {
	samples := h.Samples
	if h.Mode != Counter || len(samples) == 0 || dates.Earliest == "" || dates.validate() != nil {
		return ""
	}
	first := sort.Search(len(samples), func(i int) bool { return samples[i].Date >= dates.Earliest })
	after := sort.Search(len(samples), func(i int) bool { return samples[i].Date > dates.Latest })
	reference := samples[max(0, first-1)]
	if !reference.Lifetime || reference.Segment != samples[max(0, after-1)].Segment {
		return ""
	}
	raw, err := exactIntervalQuantity(reading)
	if err != nil {
		return ""
	}
	if first > 0 {
		prior, err := exactIntervalQuantity(reference.Normalized)
		if err != nil || raw.Cmp(prior) < 0 {
			return ""
		}
	}
	if after < len(samples) && samples[after].Segment == reference.Segment {
		following, err := exactIntervalQuantity(samples[after].Normalized)
		if err != nil || raw.Cmp(following) > 0 {
			return ""
		}
	}
	base, ok := new(big.Rat).SetString(reference.SegmentBase)
	if !ok || raw.Add(raw, base).Sign() < 0 {
		return ""
	}
	return raw.RatString()
}

func serviceLifetimeAt(point ServicePoint, reading ServiceUsageAnchor, history ServiceMeterHistory, today string) (*big.Rat, error) {
	if reading.ReadingID != uuid.Nil {
		for _, sample := range history.asOf(today) {
			if sample.ID != reading.ReadingID || !sample.Lifetime {
				continue
			}
			bounds := point.Dates
			if bounds.Earliest == "" || (sample.Date >= bounds.Earliest && sample.Date <= bounds.Latest) {
				return exactIntervalQuantity(sample.Known)
			}
		}
		return nil, nil
	}
	if reading.Lifetime != "" {
		return exactIntervalQuantity(reading.Lifetime)
	}
	return nil, nil
}

func intervalCounterUse(baseline intervalBaseline, meterID uuid.UUID, samples []UsageSample) (intervalMeterUse, error) {
	latest := &samples[len(samples)-1]
	out := intervalMeterUse{latest: latest, reason: "missing_service_reading"}
	anchor := baseline.usage[meterID]
	if anchor.ReadingID != uuid.Nil {
		for _, sample := range samples {
			if sample.ID != anchor.ReadingID {
				continue
			}
			if bounds := baseline.point.Dates; bounds.Earliest != "" && (sample.Date < bounds.Earliest || sample.Date > bounds.Latest) {
				return out, nil
			}
			return counterDifference(sample.Known, latest, sample.Continuity != latest.Continuity)
		}
		return out, nil
	}
	if anchor.Lifetime == "" || (baseline.point.Dates.Latest != "" && latest.Date < baseline.point.Dates.Latest) {
		return out, nil
	}
	if !samples[0].Lifetime {
		out.reason = "unknown_lifetime_usage"
		return out, nil
	}
	return counterDifference(anchor.Lifetime, latest, !latest.Lifetime)
}

func counterDifference(from string, latest *UsageSample, bound bool) (intervalMeterUse, error) {
	start, err := exactIntervalQuantity(from)
	if err != nil {
		return intervalMeterUse{}, err
	}
	current, err := exactIntervalQuantity(latest.Known)
	if err != nil {
		return intervalMeterUse{}, err
	}
	if current.Cmp(start) < 0 {
		return intervalMeterUse{latest: latest, reason: "incompatible_service_reading"}, nil
	}
	return intervalMeterUse{quantity: current.Sub(current, start), latest: latest, bound: bound, reason: "usage_history_gap"}, nil
}

func intervalTripUse(point ServicePoint, meterID uuid.UUID, samples []UsageSample, records map[uuid.UUID]UsageObservation) (intervalMeterUse, error) {
	out := intervalMeterUse{latest: &samples[len(samples)-1], reason: "missing_service_date"}
	if point.Dates.Earliest == "" {
		return out, nil
	}
	out.quantity = new(big.Rat)
	out.reason = "trip_crosses_service"
	for _, sample := range samples {
		observation, ok := records[sample.ID]
		if !ok || observation.TripStart == nil {
			return intervalMeterUse{}, fmt.Errorf("%w: missing trip boundaries", ErrServiceInterval)
		}
		end, known := compareServicePoints(usageSchedulePoint(observation.At, meterID), point)
		if known && end <= 0 {
			continue
		}
		start, known := compareServicePoints(usageSchedulePoint(*observation.TripStart, meterID), point)
		if !known || start < 0 {
			out.bound = true
			continue
		}
		quantity, err := exactIntervalQuantity(sample.Normalized)
		if err != nil {
			return intervalMeterUse{}, err
		}
		out.quantity.Add(out.quantity, quantity)
	}
	return out, nil
}

func usageSinceService(today string, baseline intervalBaseline, meterID uuid.UUID, history ServiceMeterHistory) (intervalMeterUse, error) {
	samples := history.asOf(today)
	if len(samples) == 0 {
		return intervalMeterUse{reason: "missing_meter_reading"}, nil
	}
	if history.Usage.Mode == Trips {
		return intervalTripUse(baseline.point, meterID, samples, history.Observations)
	}
	return intervalCounterUse(baseline, meterID, samples)
}

func lifetimeMeterUse(today string, history ServiceMeterHistory) (intervalMeterUse, error) {
	samples := history.asOf(today)
	if len(samples) == 0 {
		return intervalMeterUse{reason: "missing_meter_reading"}, nil
	}
	latest := &samples[len(samples)-1]
	if history.Usage.Mode != Counter || !samples[0].Lifetime {
		return intervalMeterUse{latest: latest, reason: "unknown_lifetime_usage"}, nil
	}
	return counterDifference("0", latest, !latest.Lifetime)
}

func evaluateUsage(today string, limit ServiceUsageLimit, threshold, lead *big.Rat, actual, elapsed intervalMeterUse, annualRate string) (ServiceUsageProgress, error) {
	result := ServiceUsageProgress{State: ScheduleReview, Reason: actual.reason, Unit: limit.Unit, LowerBound: actual.bound || elapsed.bound}
	var err error
	result.Threshold, err = DisplayQuantity(threshold.RatString(), limit.Unit, limit.Dimension)
	if err != nil {
		return ServiceUsageProgress{}, err
	}
	if actual.latest != nil {
		age := calendarDays(actual.latest.Date, today)
		result.MeasurementAge, result.MeasuredAt = &age, actual.latest.Date
		result.Measured, err = DisplayQuantity(actual.latest.Normalized, limit.Unit, limit.Dimension)
		if err != nil {
			return ServiceUsageProgress{}, err
		}
	}
	if elapsed.quantity != nil {
		result.Elapsed, err = DisplayQuantity(elapsed.quantity.RatString(), limit.Unit, limit.Dimension)
		if err != nil {
			return ServiceUsageProgress{}, err
		}
	}
	if actual.quantity == nil {
		return result, nil
	}
	used := new(big.Rat).Quo(actual.quantity, threshold)
	result.Consumption = used.Mul(used, big.NewRat(100, 1)).FloatString(2)
	remaining := new(big.Rat).Sub(threshold, actual.quantity)
	result.State, result.Reason = usageThresholdState(remaining, lead, actual)
	if !actual.bound {
		result.Remaining, err = DisplayQuantity(remaining.RatString(), limit.Unit, limit.Dimension)
		if err != nil {
			return ServiceUsageProgress{}, err
		}
	}
	if annualRate != "" && !actual.bound && remaining.Sign() > 0 && actual.latest != nil {
		result.ProjectedDueDate, err = projectIntervalUsage(actual.latest.Date, remaining, annualRate)
	}
	return result, err
}

func usageThresholdState(remaining, lead *big.Rat, actual intervalMeterUse) (ScheduleState, string) {
	switch {
	case remaining.Sign() < 0:
		return ScheduleOverdue, "usage_threshold_exceeded"
	case remaining.Sign() == 0:
		return ScheduleDue, "usage_threshold_reached"
	case actual.bound:
		return ScheduleReview, actual.reason
	case remaining.Cmp(lead) <= 0:
		return ScheduleDueSoon, "usage_lead_window"
	default:
		return ScheduleUpcoming, ""
	}
}

func projectIntervalUsage(date string, remaining *big.Rat, annual string) (string, error) {
	rate, err := exactIntervalQuantity(annual)
	if err != nil || rate.Sign() == 0 {
		return "", err
	}
	days := new(big.Rat).Mul(remaining, big.NewRat(365, 1))
	days.Quo(days, rate)
	count, remainder := new(big.Int), new(big.Int)
	count.QuoRem(days.Num(), days.Denom(), remainder)
	if remainder.Sign() != 0 {
		count.Add(count, big.NewInt(1))
	}
	if !count.IsInt64() || count.Int64() > 365*1000 {
		return "", nil
	}
	anchor, err := parseScheduleDay(date)
	if err != nil {
		return "", err
	}
	projected := anchor.AddDate(0, 0, int(count.Int64()))
	if projected.Year() > 9999 {
		return "", nil
	}
	return projected.Format(time.DateOnly), nil
}
