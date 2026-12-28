// Package garage defines the vehicle kinds and capabilities available to Garage.
package garage

import (
	"fmt"
	"slices"
	"time"
)

type VehicleCapabilities struct {
	IdentifierFormat string `json:"identifierFormat"`
	WheelLayout      string `json:"wheelLayout"`
	Propulsion       string `json:"propulsion"`
	FinalDrive       string `json:"finalDrive"`
	Suspension       string `json:"suspension"`
	Battery          string `json:"battery"`
	DistanceUnit     string `json:"distanceUnit"`
	Registration     bool   `json:"registration"`
	RidingHours      bool   `json:"ridingHours"`
}

type VehicleKind struct {
	Key      string              `json:"key"`
	Name     string              `json:"name"`
	Version  int                 `json:"version"`
	Defaults VehicleCapabilities `json:"defaults"`
}

type WheelLayout struct {
	Key       string   `json:"key"`
	Positions []string `json:"positions"`
}

type VehicleOptions struct {
	IdentifierFormats []string      `json:"identifierFormats"`
	WheelLayouts      []WheelLayout `json:"wheelLayouts"`
	Propulsions       []string      `json:"propulsions"`
	FinalDrives       []string      `json:"finalDrives"`
	Suspensions       []string      `json:"suspensions"`
	Batteries         []string      `json:"batteries"`
	DistanceUnits     []string      `json:"distanceUnits"`
}

type VehicleDefinitions struct {
	Kinds   []VehicleKind  `json:"kinds"`
	Options VehicleOptions `json:"options"`
}

const other = "other"

func Definitions() VehicleDefinitions {
	return VehicleDefinitions{
		Kinds: []VehicleKind{
			{Key: "automobile", Name: "Automobile", Version: 1, Defaults: VehicleCapabilities{
				IdentifierFormat: "vin", WheelLayout: "four", Propulsion: "combustion", FinalDrive: other,
				Suspension: "front_rear", Battery: "starter", DistanceUnit: "mi", Registration: true,
			}},
			{Key: "motorcycle", Name: "Motorcycle", Version: 1, Defaults: VehicleCapabilities{
				IdentifierFormat: "vin", WheelLayout: "inline", Propulsion: "combustion", FinalDrive: "chain",
				Suspension: "front_rear", Battery: "starter", DistanceUnit: "mi", Registration: true,
			}},
			{Key: "bicycle", Name: "Bicycle", Version: 1, Defaults: VehicleCapabilities{
				IdentifierFormat: "frame", WheelLayout: "inline", Propulsion: "human", FinalDrive: "chain",
				Suspension: "none", Battery: "none", DistanceUnit: "none", RidingHours: true,
			}},
		},
		Options: VehicleOptions{
			IdentifierFormats: []string{"vin", "frame", "none"},
			WheelLayouts: []WheelLayout{
				{Key: "none", Positions: []string{}},
				{Key: "inline", Positions: []string{"front", "rear"}},
				{Key: "four", Positions: []string{"front_left", "front_right", "rear_left", "rear_right"}},
				{Key: "two_front", Positions: []string{"front_left", "front_right", "rear"}},
				{Key: "two_rear", Positions: []string{"front", "rear_left", "rear_right"}},
			},
			Propulsions:   []string{"combustion", "electric", "hybrid", "human", "electric_assist", other},
			FinalDrives:   []string{"chain", "belt", "shaft", "direct", other, "none"},
			Suspensions:   []string{"front", "rear", "front_rear", "none", other},
			Batteries:     []string{"starter", "traction", "starter_and_traction", "none", other},
			DistanceUnits: []string{"mi", "km", "none"},
		},
	}
}

func (d VehicleDefinitions) Kind(key string) (VehicleKind, bool) {
	for _, kind := range d.Kinds {
		if kind.Key == key {
			return kind, true
		}
	}
	return VehicleKind{}, false
}

func (o VehicleOptions) Validate(c VehicleCapabilities) error {
	fields := []struct {
		name, value string
		options     []string
	}{
		{"identifier format", c.IdentifierFormat, o.IdentifierFormats},
		{"propulsion", c.Propulsion, o.Propulsions},
		{"final drive", c.FinalDrive, o.FinalDrives},
		{"suspension", c.Suspension, o.Suspensions},
		{"battery", c.Battery, o.Batteries},
		{"distance unit", c.DistanceUnit, o.DistanceUnits},
	}
	for _, field := range fields {
		if !slices.Contains(field.options, field.value) {
			return fmt.Errorf("invalid vehicle %s", field.name)
		}
	}
	if !slices.ContainsFunc(o.WheelLayouts, func(layout WheelLayout) bool { return layout.Key == c.WheelLayout }) {
		return fmt.Errorf("invalid vehicle wheel layout")
	}
	return nil
}

type Lifecycle string

const (
	Active   Lifecycle = "active"
	Former   Lifecycle = "former"
	Archived Lifecycle = "archived"
)

func (l Lifecycle) Valid() bool { return l == Active || l == Former || l == Archived }

// Some older inventory rows store year 1 instead of NULL for an unset date.
func HasInventoryDate(date time.Time) bool { return date.UTC().Year() >= 100 }

func ItemLifecycle(archived bool, sold time.Time) Lifecycle {
	if HasInventoryDate(sold) {
		return Former
	}
	if archived {
		return Archived
	}
	return Active
}
