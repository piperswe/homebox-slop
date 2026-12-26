package garage

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
)

const (
	WheelSetKind    = "tire_set"
	WheelKind       = "wheel"
	TireKind        = "tire"
	InnerTubeKind   = "inner_tube"
	WheelSetSlot    = "assembly"
	WheelNestedSlot = "mounted"
)

// WheelSpec describes one physical inventory item. Position assignments and
// distance traveled belong to the installation and usage histories.
type WheelSpec struct {
	Kind             string   `json:"kind"`
	Layout           string   `json:"layout"`
	Positions        []string `json:"positions"`
	Size             string   `json:"size"`
	RearSize         string   `json:"rearSize"`
	Construction     string   `json:"construction"`
	LoadRating       string   `json:"loadRating"`
	SpeedRating      string   `json:"speedRating"`
	ManufactureCode  string   `json:"manufactureCode"`
	ManufacturedOn   string   `json:"manufacturedOn"`
	Direction        string   `json:"direction"`
	BreakInDistance  string   `json:"breakInDistance"`
	BreakInUnit      string   `json:"breakInUnit"`
	WarrantyDistance string   `json:"warrantyDistance"`
	WarrantyUnit     string   `json:"warrantyUnit"`
	WarrantyMonths   int      `json:"warrantyMonths"`
	WarrantyNotes    string   `json:"warrantyNotes"`
}

func FindWheelLayout(key string) WheelLayout {
	for _, layout := range Definitions().Options.WheelLayouts {
		if layout.Key == key {
			return layout
		}
	}
	return WheelLayout{Key: key, Positions: []string{}}
}

// NormalizeWheelSpec fixes the order of a set's coverage and validates entered
// specifications without inferring fit from a matching size or marking.
func NormalizeWheelSpec(spec WheelSpec, today string) (WheelSpec, error) {
	if err := validateWheelSpecFields(spec, today); err != nil {
		return spec, err
	}
	if spec.Kind == WheelSetKind {
		positions, err := wheelSetPositions(spec.Layout, spec.Positions)
		spec.Positions = positions
		return spec, err
	}
	if spec.Layout != "" || len(spec.Positions) != 0 || spec.RearSize != "" {
		return spec, fmt.Errorf("%w: only a set has a layout, coverage and rear size", ErrInstallationInput)
	}
	spec.Positions = []string{}
	return spec, nil
}

func wheelSetPositions(key string, requested []string) ([]string, error) {
	positions := FindWheelLayout(key).Positions
	if len(positions) == 0 {
		return nil, fmt.Errorf("%w: choose a wheel layout for the set", ErrInstallationInput)
	}
	if len(requested) == 0 {
		return positions, nil
	}
	covered := make([]string, 0, len(positions))
	for _, position := range positions {
		if slices.Contains(requested, position) {
			covered = append(covered, position)
		}
	}
	if len(covered) != len(requested) {
		return nil, fmt.Errorf("%w: choose distinct corners in the set layout", ErrInstallationInput)
	}
	return covered, nil
}

func validateWheelSpecFields(spec WheelSpec, today string) error {
	if !slices.Contains([]string{WheelSetKind, WheelKind, TireKind, InnerTubeKind}, spec.Kind) {
		return fmt.Errorf("%w: choose a wheel set, wheel, tire or tube", ErrInstallationInput)
	}
	for _, value := range []string{spec.Size, spec.RearSize, spec.LoadRating, spec.SpeedRating, spec.ManufactureCode} {
		if !ServiceText(value, 80, false) {
			return fmt.Errorf("%w: keep wheel markings within 80 bytes", ErrInstallationInput)
		}
	}
	if !slices.Contains([]string{"", "radial", "bias", "bias_belted", other}, spec.Construction) ||
		!slices.Contains([]string{"", "directional", "non_directional"}, spec.Direction) {
		return fmt.Errorf("%w: choose a known construction and direction or leave them unknown", ErrInstallationInput)
	}
	if spec.ManufacturedOn != "" {
		if err := (UsagePoint{Date: spec.ManufacturedOn, Order: 1}).Validate(today); err != nil {
			return err
		}
	}
	for _, limit := range [][2]string{{spec.BreakInDistance, spec.BreakInUnit}, {spec.WarrantyDistance, spec.WarrantyUnit}} {
		if limit == [2]string{} {
			continue
		}
		if _, err := NormalizeQuantity(limit[0], limit[1], Distance); err != nil {
			return err
		}
	}
	if spec.WarrantyMonths < 0 || spec.WarrantyMonths > 1200 || !ServiceText(spec.WarrantyNotes, 1000, false) {
		return fmt.Errorf("%w: enter valid warranty terms", ErrInstallationInput)
	}
	return nil
}

const (
	WheelPressure        = "pressure"
	WheelTread           = "tread_depth"
	unknownPressureBasis = "unknown"
)

type WheelObservation struct {
	At       UsagePoint `json:"at"`
	Kind     string     `json:"kind"`
	Value    string     `json:"value"`
	Unit     string     `json:"unit"`
	Basis    string     `json:"basis"`
	Location string     `json:"location"`
}

func (o WheelObservation) Validate(today string) error {
	if err := o.At.Validate(today); err != nil {
		return err
	}
	if o.Kind == WheelPressure && (!slices.Contains([]string{"cold", "hot", unknownPressureBasis}, o.Basis) || o.Location != "") {
		return fmt.Errorf("%w: choose the pressure measurement basis", ErrInstallationInput)
	}
	if o.Kind == WheelTread && (o.Basis != "" || !slices.Contains([]string{"", "inner", "center", "outer", "minimum", other}, o.Location)) {
		return fmt.Errorf("%w: choose an applicable tread measurement location", ErrInstallationInput)
	}
	_, _, err := NormalizeWheelQuantity(o.Kind, o.Value, o.Unit)
	return err
}

// NormalizeWheelQuantity returns an exact rational in kPa or mm. Pressure and
// tread depth are observations, independent of the vehicle's usage meters.
func NormalizeWheelQuantity(kind, value, unit string) (quantity, canonicalUnit string, err error) {
	var factor string
	switch kind {
	case WheelPressure:
		canonicalUnit = "kPa"
		factor = map[string]string{"kpa": "1", "bar": "100", "psi": "8896443230521/1290320000000"}[strings.ToLower(unit)]
	case WheelTread:
		canonicalUnit = "mm"
		factor = map[string]string{"mm": "1", "in": "25.4", "in_32": "0.79375"}[unit]
	}
	if factor == "" || !entryDecimal.MatchString(value) {
		return "", "", fmt.Errorf("%w: use a nonnegative decimal and a unit for the measurement", ErrInstallationInput)
	}
	amount, _ := new(big.Rat).SetString(value)
	scale, _ := new(big.Rat).SetString(factor)
	return amount.Mul(amount, scale).RatString(), canonicalUnit, nil
}
