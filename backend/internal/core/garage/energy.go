package garage

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

type EnergyStream string

const (
	Fuel     EnergyStream = "fuel"
	Charging EnergyStream = "charging"
)

type EnergyBasis string

const (
	Dispensed EnergyBasis = "dispensed"
	Wall      EnergyBasis = "wall"
	Battery   EnergyBasis = "battery"
)

const (
	usGallonUnit            = "gal_us"
	litersPerUSGallon       = "3.785411784"
	litersPerImperialGallon = "4.54609"
	kilometersPerMile       = "1.609344"
)

var ErrEnergyInput = errors.New("invalid energy record")

type EnergyMeasurement struct {
	Stream     EnergyStream `json:"stream"`
	EnergyType string       `json:"energyType"`
	Quantity   string       `json:"quantity"`
	Unit       string       `json:"unit"`
	Basis      EnergyBasis  `json:"basis"`
	Full       bool         `json:"full"`
	EndCharge  *int         `json:"endCharge,omitempty" extensions:"x-nullable,x-omitempty"`
	GapBefore  bool         `json:"gapBefore"`
}

func (s EnergyStream) Valid() bool { return s == Fuel || s == Charging }

func (m EnergyMeasurement) chargeBoundary() int {
	if m.Full {
		return 100
	}
	if m.EndCharge != nil {
		return *m.EndCharge
	}
	return -1
}

// Normalize returns exact liters or kWh. The submitted quantity remains the
// source measurement and can be shown in its recorded units.
func (m EnergyMeasurement) Normalize() (*big.Rat, error) {
	var factor string
	switch m.Stream {
	case Fuel:
		if !slices.Contains([]string{"gasoline", "diesel", "ethanol", "lpg", "other"}, m.EnergyType) ||
			m.Basis != Dispensed || m.EndCharge != nil {
			return nil, fmt.Errorf("%w: select a liquid fuel and dispensed measurement", ErrEnergyInput)
		}
		switch m.Unit {
		case "L":
			factor = "1"
		case usGallonUnit:
			factor = litersPerUSGallon
		case "gal_imp":
			factor = litersPerImperialGallon
		}
	case Charging:
		if m.EnergyType != "electricity" || (m.Basis != Wall && m.Basis != Battery) {
			return nil, fmt.Errorf("%w: specify wall or battery energy", ErrEnergyInput)
		}
		if m.EndCharge != nil && (*m.EndCharge < 1 || *m.EndCharge > 100 || m.Full != (*m.EndCharge == 100)) {
			return nil, fmt.Errorf("%w: battery percentage must agree with the full charge flag", ErrEnergyInput)
		}
		if m.Unit == "kWh" {
			factor = "1"
		}
	}
	if factor == "" || !entryDecimal.MatchString(m.Quantity) {
		return nil, fmt.Errorf("%w: enter an energy quantity in supported units", ErrEnergyInput)
	}
	quantity, _ := new(big.Rat).SetString(m.Quantity)
	if quantity.Sign() <= 0 {
		return nil, fmt.Errorf("%w: energy quantity must be positive", ErrEnergyInput)
	}
	conversion, _ := new(big.Rat).SetString(factor)
	return quantity.Mul(quantity, conversion), nil
}

// EnergyPeriod uses inclusive collection-local calendar dates. Empty bounds
// select all available history. An interval is reportable only if both
// boundaries are inside the selected period.
type EnergyPeriod struct {
	From    string       `json:"from,omitempty"`
	Through string       `json:"through,omitempty"`
	Stream  EnergyStream `json:"stream,omitempty"`
}

func (p EnergyPeriod) Validate() error {
	for _, day := range []string{p.From, p.Through} {
		if day != "" {
			if d, err := time.Parse(time.DateOnly, day); err != nil || d.Year() < 1800 {
				return fmt.Errorf("%w: enter a valid local date", ErrEnergyInput)
			}
		}
	}
	if p.From != "" && p.Through != "" && p.From > p.Through {
		return fmt.Errorf("%w: end date precedes start date", ErrEnergyInput)
	}
	if p.Stream != "" && !p.Stream.Valid() {
		return fmt.Errorf("%w: unknown energy stream", ErrEnergyInput)
	}
	return nil
}

func (p EnergyPeriod) Includes(day string) bool {
	return (p.From == "" || day >= p.From) && (p.Through == "" || day <= p.Through)
}

func energyDecimal(value *big.Rat, digits int) string {
	if digits == 0 {
		return value.FloatString(0)
	}
	return strings.TrimRight(strings.TrimRight(value.FloatString(digits), "0"), ".")
}
