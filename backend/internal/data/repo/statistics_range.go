package repo

import (
	"fmt"
	"time"
)

// PurchasePriceRange translates optional report dates into half-open instant
// bounds for StatsPurchasePrice. A date without a time denotes a UTC calendar
// day; in particular an explicit end date includes that entire day. Returned
// end is the actual exclusive query boundary. MCP also accepts exact timestamps,
// while the HTTP endpoint continues to accept only date-only query parameters.
func PurchasePriceRange(startText, endText string, now time.Time, allowTimestamps bool) (start, end time.Time, err error) {
	endAnchor := now
	endIsDay := false
	if endText != "" {
		endAnchor, endIsDay, err = parsePurchasePriceBound("end", endText, allowTimestamps)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	start = previousCalendarMonth(endAnchor)
	if startText != "" {
		start, _, err = parsePurchasePriceBound("start", startText, allowTimestamps)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	end = endAnchor
	if endIsDay {
		end = end.AddDate(0, 0, 1)
	}
	// The response timestamps must remain representable by JSON/RFC3339.
	if start.Year() < 1 || end.Year() < 1 || end.Year() > 9999 {
		return time.Time{}, time.Time{}, fmt.Errorf("start or end date is outside the supported range")
	}
	if start.After(end) || (endIsDay && start.Equal(end)) {
		return time.Time{}, time.Time{}, fmt.Errorf("start must be before the exclusive end boundary")
	}
	return start, end, nil
}

func parsePurchasePriceBound(field, value string, allowTimestamps bool) (time.Time, bool, error) {
	day, err := time.Parse(time.DateOnly, value)
	if err == nil {
		return day, true, nil
	}
	if allowTimestamps {
		// Preserve the existing MCP timestamp formats and instant semantics.
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05"} {
			if instant, parseErr := time.Parse(layout, value); parseErr == nil {
				return instant, false, nil
			}
		}
	}
	return time.Time{}, false, fmt.Errorf("%s: invalid date or time: %w", field, err)
}

func previousCalendarMonth(anchor time.Time) time.Time {
	year, month, day := anchor.Date()
	hour, minute, second := anchor.Clock()
	// Go normalizes an out-of-range day into the next month. Clamp against
	// the preceding month's actual last day instead.
	last := time.Date(year, month, 0, 0, 0, 0, 0, anchor.Location())
	return time.Date(last.Year(), last.Month(), min(day, last.Day()), hour, minute, second, anchor.Nanosecond(), anchor.Location())
}
