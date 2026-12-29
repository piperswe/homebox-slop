package garage

import (
	"encoding/json"
	"fmt"
)

// Warning codes shown for a computed wheel fitment.
const (
	WheelWarningIncompatible   = "recorded_incompatibility"
	WheelWarningConditional    = "recorded_fit_conditions"
	WheelWarningUnverified     = "fitment_unverified"
	WheelWarningCustomRotation = "custom_rotation"
)

// ParseWheelWarnings decodes a persisted wheel fitment warning list.
func ParseWheelWarnings(encoded string) ([]string, error) {
	var warnings []string
	if len(encoded) > 256 || json.Unmarshal([]byte(encoded), &warnings) != nil || warnings == nil || len(warnings) > 4 {
		return nil, fmt.Errorf("%w: invalid wheel warning metadata", ErrInstallationInput)
	}
	seen := make(map[string]bool, len(warnings))
	for _, warning := range warnings {
		switch warning {
		case WheelWarningIncompatible, WheelWarningConditional, WheelWarningUnverified, WheelWarningCustomRotation:
		default:
			return nil, fmt.Errorf("%w: unknown wheel warning %q", ErrInstallationInput, warning)
		}
		if seen[warning] {
			return nil, fmt.Errorf("%w: repeated wheel warning %q", ErrInstallationInput, warning)
		}
		seen[warning] = true
	}
	return warnings, nil
}
