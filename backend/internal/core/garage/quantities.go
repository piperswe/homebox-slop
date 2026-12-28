package garage

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

type Dimension string

const (
	Distance Dimension = "distance"
	Duration Dimension = "duration"
	Cycles   Dimension = "cycles"
	Volume   Dimension = "volume"
)

type MeterUnit struct {
	Key       string    `json:"key"`
	Dimension Dimension `json:"dimension"`
	factor    string
}

var meterUnits = []MeterUnit{
	{"mi", Distance, "1.609344"}, {"km", Distance, "1"},
	{"h", Duration, "1"}, {"min", Duration, "1/60"},
	{"cycles", Cycles, "1"},
	{"L", Volume, "1"}, {"gal_us", Volume, "3.785411784"},
}

// Converted display decimals use the same fractional precision as entries.
// This is a presentation bound, not a limit on stored rational quantities.
const quantityFractionDigits = 6

var (
	ErrUsageInput = errors.New("invalid usage history")
	entryDecimal  = regexp.MustCompile(fmt.Sprintf(`^[0-9]{1,12}(\.[0-9]{1,%d})?$`, quantityFractionDigits))
)

func MeterUnits() []MeterUnit {
	// The factor is internal. Clients submit the observed decimal and unit.
	return append([]MeterUnit(nil), meterUnits...)
}

func NormalizedMeterUnit(dimension Dimension) string {
	for _, definition := range meterUnits {
		if definition.Dimension == dimension && definition.factor == "1" {
			return definition.Key
		}
	}
	return ""
}

func unitFactor(dimension Dimension, unit string) (*big.Rat, error) {
	for _, definition := range meterUnits {
		if definition.Key == unit && definition.Dimension == dimension {
			value, _ := new(big.Rat).SetString(definition.factor)
			return value, nil
		}
	}
	return nil, fmt.Errorf("%w: unit %q does not measure %s", ErrUsageInput, unit, dimension)
}

func ValidateMeterUnit(dimension Dimension, unit string) error {
	_, err := unitFactor(dimension, unit)
	return err
}

// NormalizeQuantity preserves decimal input exactly, even when a unit results
// in a repeating fraction (such as minutes normalized to hours).
func NormalizeQuantity(value, unit string, dimension Dimension) (string, error) {
	if !entryDecimal.MatchString(value) {
		return "", fmt.Errorf("%w: use a nonnegative decimal with up to 12 whole and 6 fractional digits", ErrUsageInput)
	}
	quantity, _ := new(big.Rat).SetString(value)
	if dimension == Cycles && !quantity.IsInt() {
		return "", fmt.Errorf("%w: cycles must be a whole number", ErrUsageInput)
	}
	factor, err := unitFactor(dimension, unit)
	if err != nil {
		return "", err
	}
	return quantity.Mul(quantity, factor).RatString(), nil
}

// DisplayQuantity rounds only the presentation. The raw and normalized
// measurements remain unchanged when the display unit changes.
func DisplayQuantity(normalized, unit string, dimension Dimension) (string, error) {
	factor, err := unitFactor(dimension, unit)
	if err != nil {
		return "", err
	}
	value, ok := new(big.Rat).SetString(normalized)
	if !ok {
		return "", fmt.Errorf("%w: invalid normalized quantity", ErrUsageInput)
	}
	display := value.Quo(value, factor).FloatString(quantityFractionDigits)
	return strings.TrimRight(strings.TrimRight(display, "0"), "."), nil
}
