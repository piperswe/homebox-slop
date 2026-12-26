package garage

import (
	"fmt"
	"math/big"
	"slices"
	"sort"

	"github.com/google/uuid"
)

// The calculation uses logarithmic search, including when adopted late in an
// item's life. The cap also keeps external slot IDs in a practical range.
const maxServiceSlot = 1_000_000

type ServiceSlotRange struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

func (r ServiceIntervalRule) validateFixed() error {
	if r.FixedFirstSlot < 0 || r.FixedFirstSlot > maxServiceSlot || r.FixedEarlyDays < 0 || r.FixedEarlyDays > 36600 {
		return fmt.Errorf("%w: invalid fixed occurrence or early window", ErrServiceInterval)
	}
	if r.Initial != nil && r.Initial.Usage != nil && r.Subsequent.Usage != nil {
		if r.Initial.Usage.MeterID != r.Subsequent.Usage.MeterID || r.Initial.Usage.Dimension != r.Subsequent.Usage.Dimension {
			return fmt.Errorf("%w: fixed usage intervals must use the same lifetime meter", ErrServiceInterval)
		}
	}
	if r.FixedEarlyUse != "" {
		if r.Subsequent.Usage == nil {
			return fmt.Errorf("%w: an early usage window needs a fixed usage interval", ErrServiceInterval)
		}
		next := r.Subsequent.Usage
		early, err := serviceQuantity(r.FixedEarlyUse, next.Unit, next.Dimension)
		if err != nil {
			return err
		}
		amount, _, err := next.quantities()
		if err != nil {
			return err
		}
		if early.Cmp(amount) >= 0 {
			return fmt.Errorf("%w: the early usage window must be smaller than the interval", ErrServiceInterval)
		}
		if r.Initial != nil && r.Initial.Usage != nil {
			amount, _, err := r.Initial.Usage.quantities()
			if err != nil {
				return err
			}
			if early.Cmp(amount) >= 0 {
				return fmt.Errorf("%w: the early usage window must be smaller than the initial interval", ErrServiceInterval)
			}
		}
	}
	return nil
}

func (r ServiceIntervalRule) fixedLimits(slot int) (plannedInterval, error) {
	first := r.Subsequent
	if r.Initial != nil {
		first = *r.Initial
	}
	return plannedIntervalLimits(first, r.Subsequent, slot)
}

func (r ServiceIntervalRule) fixedUsageLimit() *ServiceUsageLimit {
	if r.Subsequent.Usage != nil {
		return r.Subsequent.Usage
	}
	if r.Initial != nil {
		return r.Initial.Usage
	}
	return nil
}

func (r ServiceIntervalRule) hasFixedCalendar() bool {
	return r.Subsequent.Calendar != nil || (r.Initial != nil && r.Initial.Calendar != nil)
}

type fixedIntervalEvidence struct {
	date     string
	lifetime *big.Rat
}

// FirstLiveServiceSlot selects the most recent proven milestone at adoption,
// or the first upcoming one. A zero slot asks the owner to resolve a missing
// anchor or an unconfirmed lifetime total before starting fixed tracking.
func FirstLiveServiceSlot(rule ServiceIntervalRule, input ServiceIntervalInputs) (int, error) {
	if rule.Mode != ServiceFixed {
		return 0, fmt.Errorf("%w: only fixed rules choose an adoption slot", ErrServiceInterval)
	}
	if err := rule.Validate(); err != nil {
		return 0, err
	}
	if _, err := parseScheduleDay(input.Today); err != nil {
		return 0, err
	}
	anchor := startingIntervalBaseline(rule.Start).point.Dates
	if err := anchor.validate(); err != nil {
		return 0, err
	}
	if rule.hasFixedCalendar() && (!anchor.exact() || anchor.Earliest > input.Today) {
		return 0, nil
	}
	evidence := fixedIntervalEvidence{date: input.Today}
	if limit := rule.fixedUsageLimit(); limit != nil {
		use, err := lifetimeMeterUse(input.Today, input.Meters[limit.MeterID])
		if err != nil || use.quantity == nil || use.bound {
			return 0, err
		}
		evidence.lifetime = use.quantity
	}
	slot, err := latestFixedSlot(rule, anchor, evidence, false)
	if err != nil {
		return 0, err
	}
	return max(1, slot), nil
}

func latestFixedSlot(rule ServiceIntervalRule, anchor ServiceDateRange, evidence fixedIntervalEvidence, early bool) (int, error) {
	// Validate quantities before searching. Each threshold is monotonic from
	// slot two onward even when slot one uses a different set of triggers.
	first, err := rule.fixedLimits(1)
	if err != nil {
		return 0, err
	}
	var earlyUsage *big.Rat
	if early && rule.FixedEarlyUse != "" {
		limit := rule.Subsequent.Usage
		earlyUsage, err = serviceQuantity(rule.FixedEarlyUse, limit.Unit, limit.Dimension)
		if err != nil {
			return 0, err
		}
	}
	earlyDays := 0
	if early {
		earlyDays = rule.FixedEarlyDays
	}
	var evalErr error
	count := sort.Search(maxServiceSlot-1, func(index int) bool {
		limit, err := rule.fixedLimits(index + 2)
		if err != nil {
			evalErr = err
			return true
		}
		return !fixedThresholdReached(limit, anchor, evidence, earlyDays, earlyUsage)
	})
	if evalErr != nil {
		return 0, evalErr
	}
	if count > 0 {
		return count + 1, nil
	}
	if fixedThresholdReached(first, anchor, evidence, earlyDays, earlyUsage) {
		return 1, nil
	}
	return 0, nil
}

func fixedThresholdReached(limit plannedInterval, anchor ServiceDateRange, evidence fixedIntervalEvidence, earlyDays int, earlyUsage *big.Rat) bool {
	if limit.threshold != nil && evidence.lifetime != nil {
		quantity := evidence.lifetime
		if earlyUsage != nil {
			quantity = new(big.Rat).Add(quantity, earlyUsage)
		}
		if quantity.Cmp(limit.threshold) >= 0 {
			return true
		}
	}
	if limit.calendar == (ServiceCalendarInterval{}) || anchor.Latest == "" || evidence.date == "" {
		return false
	}
	origin, err := parseScheduleDay(anchor.Latest)
	if err != nil {
		return false
	}
	due, err := limit.calendar.after(origin)
	return err == nil && calendarDays(evidence.date, due) <= int64(earlyDays)
}

func evaluateFixedInterval(rule ServiceIntervalRule, input ServiceIntervalInputs) (ServiceIntervalProgress, error) {
	anchor := startingIntervalBaseline(rule.Start)
	if err := anchor.point.validate(); err != nil {
		return ServiceIntervalProgress{}, err
	}
	if anchor.point.Dates.Latest > input.Today {
		result := newServiceIntervalProgress(rule, anchor, input.Suppression)
		result.review("baseline_after_today")
		return result, nil
	}
	baseline, err := latestIntervalBaseline(rule.Target, rule.Start, input.Completions, input.Today, rule.EligibleFrom)
	if err != nil {
		return ServiceIntervalProgress{}, err
	}
	result := newServiceIntervalProgress(rule, baseline, input.Suppression)
	result.Occurrence.AnchorID = anchor.id
	if rule.FixedFirstSlot == 0 {
		result.review("unknown_fixed_adoption_slot")
		return result, nil
	}
	if baseline.unresolved {
		result.review("uncertain_service_chronology")
		return result, nil
	}
	filled, err := completedFixedSlots(rule, input, anchor.point.Dates)
	if err != nil {
		return ServiceIntervalProgress{}, err
	}
	result.Occurrence.Slot, result.Missed = nextFixedServiceSlot(rule.FixedFirstSlot, filled)
	advanceServiceSkips(&result, input.Decisions, true)
	limit, err := rule.fixedLimits(result.Occurrence.Slot)
	if err != nil {
		return ServiceIntervalProgress{}, err
	}
	if err := evaluateIntervalLimits(&result, input, baseline, anchor.point.Dates, limit, true); err != nil {
		return ServiceIntervalProgress{}, err
	}
	if baseline.completed && result.Usage != nil && urgency(result.Usage.State) >= urgency(ScheduleDue) {
		completion := ServiceCompletion{At: baseline.point, Usage: baseline.usage}
		quantity, err := fixedCompletionQuantity(completion, *limit.usage, input.Meters[limit.usage.MeterID], input.Today)
		if err != nil {
			return ServiceIntervalProgress{}, err
		}
		if quantity == nil {
			result.review("fixed_completion_without_lifetime_reading")
		}
	}
	result.applyDecision(input)
	return result, nil
}

func completedFixedSlots(rule ServiceIntervalRule, input ServiceIntervalInputs, anchor ServiceDateRange) ([]int, error) {
	filled := []int{}
	for _, completion := range input.Completions {
		if !completion.Verified || completion.Target != rule.Target || completion.At.Dates.Earliest < rule.EligibleFrom || completion.At.Dates.Latest > input.Today {
			continue
		}
		evidence := fixedIntervalEvidence{date: completion.At.Dates.Earliest}
		if limit := rule.fixedUsageLimit(); limit != nil {
			var err error
			evidence.lifetime, err = fixedCompletionQuantity(completion, *limit, input.Meters[limit.MeterID], input.Today)
			if err != nil {
				return nil, err
			}
		}
		slot, err := latestFixedSlot(rule, anchor, evidence, true)
		if err != nil {
			return nil, err
		}
		if slot >= rule.FixedFirstSlot {
			filled = append(filled, slot)
		}
	}
	slices.Sort(filled)
	return slices.Compact(filled), nil
}

func fixedCompletionQuantity(completion ServiceCompletion, limit ServiceUsageLimit, history ServiceMeterHistory, today string) (*big.Rat, error) {
	reading := completion.Usage[limit.MeterID]
	if reading.ReadingID != uuid.Nil {
		for _, sample := range history.asOf(today) {
			if sample.ID != reading.ReadingID || !sample.Lifetime {
				continue
			}
			bounds := completion.At.Dates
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

func nextFixedServiceSlot(next int, filled []int) (int, []ServiceSlotRange) {
	var missed []ServiceSlotRange
	for _, slot := range filled {
		if slot > next {
			missed = append(missed, ServiceSlotRange{First: next, Last: slot - 1})
		}
		next = slot + 1
	}
	return next, missed
}
