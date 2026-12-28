package repo

import (
	"fmt"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
)

func convertCatalogFixedEarlyUsage(value, from, to string, dimension garage.Dimension) (string, error) {
	if value == "" || from == to {
		return value, nil
	}
	normalized, err := garage.NormalizeQuantity(value, from, dimension)
	if err != nil {
		return "", err
	}
	return garage.DisplayQuantity(normalized, to, dimension)
}

// FixedEarlyUsage is a single decimal shared by normal and severe subsequent
// intervals. Preserve its physical meaning for each effective unit. If the
// changed source units require different decimals, no one shared value can
// preserve both windows; ask the owner to review rather than changing either.
func preserveCatalogFixedEarlyUsage(def *ScheduleRuleDefinition, previous *ScheduleRuleView) error {
	if previous == nil || def.Mode != string(garage.ServiceFixed) || def.FixedEarlyUsage == "" {
		return nil
	}
	converted := ""
	for _, limit := range def.Limits {
		if limit.Variant != scheduleSubsequent && limit.Variant != scheduleSevereRepeat {
			continue
		}
		index := slices.IndexFunc(previous.Limits, func(old ScheduleLimitSettings) bool { return old.Variant == limit.Variant })
		if index < 0 {
			return catalog.ErrInput
		}
		value, err := convertCatalogFixedEarlyUsage(previous.FixedEarlyUsage, previous.Limits[index].Unit, limit.Unit, limit.Dimension)
		if err != nil {
			return err
		}
		if converted == "" {
			converted = value
			continue
		}
		// Compare numeric values so equivalent decimal spellings (e.g. 0.0
		// and 0) do not turn a harmless unit change into a conflict.
		expected, err := garage.NormalizeQuantity(converted, limit.Unit, limit.Dimension)
		if err != nil {
			return err
		}
		actual, err := garage.NormalizeQuantity(value, limit.Unit, limit.Dimension)
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("%w: changed normal and severe units cannot preserve one early usage window; review them as separate rules", catalog.ErrInput)
		}
	}
	if converted != "" {
		def.FixedEarlyUsage = converted
	}
	return nil
}
