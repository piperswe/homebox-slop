package garage

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

var ErrOwnershipInput = errors.New("invalid Garage ownership record")

const WarrantyReminderLeadDays = 30

const (
	CoverageActive    = "active"
	CoverageExpired   = "expired"
	CoverageLifetime  = "lifetime"
	CoverageFuture    = "future"
	CoverageUncertain = "uncertain"

	UsageAbsolute = "absolute"
	UsageRelative = "relative"
	UsageMeter    = "meter"
	UsageMounted  = "mounted"
)

type WarrantyTerms struct {
	StartsOn       string `json:"startsOn"`
	ExpiresOn      string `json:"expiresOn"`
	DurationMonths int    `json:"durationMonths"`
	DurationDays   int    `json:"durationDays"`
	Lifetime       bool   `json:"lifetime"`
	UsageLimit     string `json:"usageLimit"`
	UsageUnit      string `json:"usageUnit"`
	UsageMode      string `json:"usageMode"`
	UsageSource    string `json:"usageSource"`
	UsageInclusive bool   `json:"usageInclusive"`
}

func (t WarrantyTerms) Validate() error {
	if err := ValidateOwnershipDates(t.StartsOn, t.ExpiresOn); err != nil {
		return err
	}
	if t.DurationMonths != 0 || t.DurationDays != 0 {
		interval := ServiceCalendarInterval{Months: t.DurationMonths, Days: t.DurationDays}
		if err := interval.validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrOwnershipInput, err)
		}
	}
	if t.Lifetime && (t.ExpiresOn != "" || t.DurationMonths != 0 || t.DurationDays != 0 || t.UsageLimit != "") {
		return fmt.Errorf("%w: a lifetime warranty cannot also have a date or usage limit", ErrOwnershipInput)
	}
	if t.UsageLimit == "" {
		if t.UsageUnit != "" || t.UsageMode != "" || t.UsageSource != "" {
			return fmt.Errorf("%w: enter the contracted usage limit", ErrOwnershipInput)
		}
	} else if !slices.Contains([]string{UsageAbsolute, UsageRelative}, t.UsageMode) ||
		!slices.Contains([]string{UsageMeter, UsageMounted}, t.UsageSource) ||
		(t.UsageSource == UsageMounted && t.UsageMode != UsageRelative) {
		return fmt.Errorf("%w: choose a compatible usage source and limit type", ErrOwnershipInput)
	}
	_, err := t.Expiry()
	return err
}

func (t WarrantyTerms) Expiry() (string, error) {
	if t.ExpiresOn != "" || t.StartsOn == "" || (t.DurationMonths == 0 && t.DurationDays == 0) {
		return t.ExpiresOn, nil
	}
	start, err := parseScheduleDay(t.StartsOn)
	if err != nil {
		return "", err
	}
	interval := ServiceCalendarInterval{Months: t.DurationMonths, Days: t.DurationDays}
	return interval.after(start)
}

func ValidateOwnershipDates(from, through string) error {
	if (from != "" && !ownershipDay(from)) || (through != "" && !ownershipDay(through)) ||
		(from != "" && through != "" && through < from) {
		return fmt.Errorf("%w: enter valid calendar dates with the end on or after the start", ErrOwnershipInput)
	}
	return nil
}

func ownershipDay(day string) bool {
	_, err := parseScheduleDay(day)
	return err == nil
}

// WarrantyUsage carries a confirmed quantity or a confirmed lower bound. A gap
// or stale reading still proves expiry if the known usage crossed the limit.
type WarrantyUsage struct {
	Known           string
	MeasuredThrough string
	Complete        bool
	Stale           bool
}

type WarrantyStatus struct {
	State           string   `json:"state"`
	Reasons         []string `json:"reasons"`
	ExpiresOn       string   `json:"expiresOn"`
	MeasuredThrough string   `json:"measuredThrough"`
	KnownUsage      string   `json:"knownUsage"`
	UsageComplete   bool     `json:"usageComplete"`
}

func (t WarrantyTerms) Status(today, normalizedLimit string, dimension Dimension, usage WarrantyUsage) (WarrantyStatus, error) {
	expiry, err := t.Expiry()
	if err != nil {
		return WarrantyStatus{}, err
	}
	out := WarrantyStatus{ExpiresOn: expiry, State: CoverageActive, Reasons: []string{},
		MeasuredThrough: usage.MeasuredThrough, UsageComplete: usage.Complete}
	switch {
	case t.StartsOn != "" && t.StartsOn > today:
		out.State = CoverageFuture
		return out, nil
	case t.Lifetime:
		out.State = CoverageLifetime
		return out, nil
	case expiry != "" && expiry < today:
		out.State = CoverageExpired
		out.Reasons = append(out.Reasons, "date_limit")
	case expiry == "" && (t.DurationMonths != 0 || t.DurationDays != 0):
		out.State = CoverageUncertain
		out.Reasons = append(out.Reasons, "missing_start")
	}
	if normalizedLimit == "" {
		if expiry == "" && out.State == CoverageActive {
			out.State = CoverageUncertain
			out.Reasons = append(out.Reasons, "missing_limits")
		}
		return out, nil
	}
	reason := "missing_usage"
	if usage.Known != "" {
		known, knownOK := new(big.Rat).SetString(usage.Known)
		limit, limitOK := new(big.Rat).SetString(normalizedLimit)
		if !knownOK || !limitOK || known.Sign() < 0 || limit.Sign() < 0 {
			return WarrantyStatus{}, ErrOwnershipInput
		}
		out.KnownUsage, err = DisplayQuantity(usage.Known, t.UsageUnit, dimension)
		if err != nil {
			return WarrantyStatus{}, err
		}
		switch compare := known.Cmp(limit); {
		case compare > 0 || (compare == 0 && !t.UsageInclusive):
			out.State = CoverageExpired
			out.Reasons = append(out.Reasons, "usage_limit")
			return out, nil
		case !usage.Complete:
			reason = "usage_gap"
		case usage.Stale:
			reason = "stale_usage"
		default:
			return out, nil
		}
	}
	if out.State != CoverageExpired {
		out.State = CoverageUncertain
	}
	out.Reasons = append(out.Reasons, reason)
	return out, nil
}

func WarrantyMeterEvidence(history UsageHistory, baselineIndex int, mode, startsOn, today string) WarrantyUsage {
	if len(history.Samples) == 0 {
		return WarrantyUsage{}
	}
	latest := history.Samples[len(history.Samples)-1]
	if startsOn != "" && latest.Date < startsOn {
		return WarrantyUsage{}
	}
	evidence := WarrantyUsage{MeasuredThrough: latest.Date, Stale: history.Stale(today)}
	if mode == UsageAbsolute {
		if latest.Lifetime {
			evidence.Known, evidence.Complete = latest.Known, true
		}
		return evidence
	}
	if baselineIndex < 0 || baselineIndex >= len(history.Samples) {
		return WarrantyUsage{}
	}
	baseline := history.Samples[baselineIndex]
	if startsOn != "" && startsOn != baseline.Date {
		return WarrantyUsage{}
	}
	total, _ := new(big.Rat).SetString(latest.Known)
	start, _ := new(big.Rat).SetString(baseline.Known)
	evidence.Known = total.Sub(total, start).RatString()
	evidence.Complete = baseline.Continuity == latest.Continuity
	return evidence
}

func WarrantyReadingStale(measuredThrough, today string) bool {
	return measuredThrough != "" && calendarDays(measuredThrough, today) >= usageStaleAfter
}

func ValidateOwnershipLabel(value string, maxLength int, required bool) bool {
	return len(value) <= maxLength && !strings.ContainsRune(value, 0) && (!required || strings.TrimSpace(value) != "")
}

func WarrantyReminderEligible(today, expiry string, leadDays int) bool {
	if today > expiry {
		return false
	}
	day, err := time.Parse(time.DateOnly, today)
	return err == nil && expiry <= day.AddDate(0, 0, leadDays).Format(time.DateOnly)
}
