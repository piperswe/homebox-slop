package tools

import (
	"fmt"
	"time"
)

func parseFlexibleTime(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date/time format %q (expected RFC3339 or YYYY-MM-DD)", s)
}

// timeArg parses the date argument key, returning def when it is absent. A value
// that cannot be parsed is an error rather than being silently ignored.
func timeArg(args map[string]any, key string, def time.Time) (time.Time, error) {
	raw, exists := args[key]
	if !exists || raw == nil {
		return def, nil
	}
	s, ok := raw.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("%s must be a date/time string", key)
	}
	if s == "" {
		return def, nil
	}
	t, err := parseFlexibleTime(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", key, err)
	}
	return t, nil
}

// A date-only upper bound includes the whole UTC day; timestamps stay exact.
func inclusiveTimeArg(args map[string]any, key string) (time.Time, error) {
	at, err := timeArg(args, key, time.Time{})
	raw, _ := args[key].(string)
	if err == nil && len(raw) == len(time.DateOnly) {
		at = at.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	return at, err
}
