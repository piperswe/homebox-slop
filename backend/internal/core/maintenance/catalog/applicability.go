package catalog

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

const (
	propulsionSelector = "propulsion"
	Normal             = "normal"
	Severe             = "severe"
)

// Scope holds only facts that constrain eligibility. Identifiers used to cite
// internal OEM lookup records stay in FactSource.
type Scope struct {
	Kind        string            `json:"kind"`
	Make        string            `json:"make"`
	Model       string            `json:"model"`
	Market      string            `json:"market"`
	Years       []int             `json:"years,omitempty"`
	Profile     map[string]string `json:"profile,omitempty"`
	Confirm     map[string]string `json:"confirm,omitempty"`
	Duty        string            `json:"duty,omitempty"`
	Powertrains []Powertrain      `json:"powertrains,omitempty"`
	Component   *Component        `json:"component,omitempty"`
}

type Powertrain struct {
	Propulsion string `json:"propulsion"`
	Label      string `json:"label"`
}

type Component struct {
	Make      string   `json:"make"`
	Model     string   `json:"model"`
	Assembly  string   `json:"assembly"`
	Positions []string `json:"positions"`
}

type Vehicle struct {
	Kind    string            `json:"kind"`
	Make    string            `json:"make"`
	Model   string            `json:"model"`
	Market  string            `json:"market"`
	Year    int               `json:"year,omitempty"`
	Profile map[string]string `json:"profile"`
}

type Match struct {
	Rule    Rule     `json:"rule"`
	Missing []string `json:"missing"`
}

var profileKeys = []string{"generation", "trim", "powertrain", "drivetrain", propulsionSelector}
var confirmKeys = []string{"modelCode", "engine", "engineCode", "transmission", "transmissionCode", "finalDrive", "frameCode", "framePlatform", "buildCode", "ridingConditions", "configuration", "usageConditions", "originalEquipment", "fuel", "driveMode"}

func CheckAnswers(answers map[string]string) error {
	return validateSelectors(answers, confirmKeys)
}

func validateSelectors(values map[string]string, keys []string) error {
	for key, value := range values {
		if !slices.Contains(keys, key) || !garage.ServiceText(value, 160, true) || strings.TrimSpace(value) != value {
			return fmt.Errorf("%w: invalid selector %q", ErrInput, key)
		}
	}
	return nil
}

func validateProfileSelectors(values map[string]string) error {
	if err := validateSelectors(values, profileKeys); err != nil {
		return err
	}
	for key, value := range values {
		if key == propulsionSelector {
			if !garage.ServiceText(value, 32, true) || !slices.Contains(garage.Definitions().Options.Propulsions, value) {
				return fmt.Errorf("%w: invalid selector %q", ErrInput, key)
			}
		} else if !garage.ServiceText(value, 64, true) {
			return fmt.Errorf("%w: invalid selector %q", ErrInput, key)
		}
	}
	return nil
}

func normalized(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func marketKey(value string) string {
	switch normalized(value) {
	case "u.s.", "usa", "united states":
		return "us"
	default:
		return normalized(value)
	}
}

func modelKey(kind, make, model string) string {
	return strings.Join([]string{kind, normalized(make), normalized(model)}, "\x00")
}

func (s Scope) modelKey() string { return modelKey(s.Kind, s.Make, s.Model) }

func (i Identity) sortKey() string {
	return strings.Join([]string{modelKey(i.Kind, i.Make, i.Model), i.Market, strconv.Itoa(i.Year), i.Generation, i.Basis, i.SourceURL}, "\x00")
}

func (s Scope) validate() error {
	if !validIdentity(s.Kind, s.Make, s.Model, s.Market) || len(s.Years) > 100 || (len(s.Years) == 0 && s.Profile["generation"] == "") {
		return fmt.Errorf("%w: provide a sourced exact identity and years or generation", ErrInput)
	}
	for i, year := range s.Years {
		if year < 1800 || year > 2200 || (i > 0 && year <= s.Years[i-1]) {
			return fmt.Errorf("%w: catalog years must be unique and ascending", ErrInput)
		}
	}
	if s.Duty != "" && s.Duty != Normal && s.Duty != Severe {
		return fmt.Errorf("%w: invalid operating duty", ErrInput)
	}
	if err := validateProfileSelectors(s.Profile); err != nil {
		return err
	}
	if len(s.Powertrains) > 6 || (len(s.Powertrains) > 0 && (s.Profile["powertrain"] != "" || s.Profile[propulsionSelector] != "")) {
		return fmt.Errorf("%w: invalid powertrain applicability group", ErrInput)
	}
	for i, variant := range s.Powertrains {
		if !slices.Contains(garage.Definitions().Options.Propulsions, variant.Propulsion) || !garage.ServiceText(variant.Label, 64, true) ||
			strings.TrimSpace(variant.Label) != variant.Label ||
			slices.ContainsFunc(s.Powertrains[:i], func(previous Powertrain) bool {
				return previous.Propulsion == variant.Propulsion && EqualLabel(previous.Label, variant.Label)
			}) {
			return fmt.Errorf("%w: invalid powertrain applicability", ErrInput)
		}
	}
	return CheckAnswers(s.Confirm)
}

// Match reports missing fields only for still-compatible candidates. A wrong
// year, market or selector excludes the rule, even when other values are missing.
func (s Scope) Match(vehicle Vehicle, answers map[string]string, duty string) (missing []string, compatible bool) {
	missing = []string{}
	if s.modelKey() != modelKey(vehicle.Kind, vehicle.Make, vehicle.Model) {
		return missing, false
	}
	if vehicle.Market == "" {
		missing = append(missing, "market")
	} else if marketKey(s.Market) != marketKey(vehicle.Market) {
		return missing, false
	}
	if len(s.Years) != 0 {
		if vehicle.Year == 0 {
			missing = append(missing, "year")
		} else if !slices.Contains(s.Years, vehicle.Year) {
			return missing, false
		}
	}
	if s.Duty != "" {
		if duty == "" {
			missing = append(missing, "duty")
		} else if duty != s.Duty {
			return missing, false
		}
	}
	if len(s.Powertrains) > 0 {
		propulsion, powertrain := normalized(vehicle.Profile[propulsionSelector]), normalized(vehicle.Profile["powertrain"])
		if !matchesPowertrain(s.Powertrains, propulsion, powertrain) {
			return missing, false
		}
		if propulsion == "" || powertrain == "" {
			missing = append(missing, "powertrain")
		}
	}
	for _, pair := range []struct{ required, actual map[string]string }{{s.Profile, vehicle.Profile}, {s.Confirm, answers}} {
		for _, key := range slices.Sorted(maps.Keys(pair.required)) {
			got := normalized(pair.actual[key])
			if got == "" {
				missing = append(missing, key)
			} else if normalized(pair.required[key]) != got {
				return missing, false
			}
		}
	}
	return missing, true
}

func (c *Catalog) Match(vehicle Vehicle, answers map[string]string, duty string) []Match {
	out := []Match{}
	for _, rule := range c.byModel[modelKey(vehicle.Kind, vehicle.Make, vehicle.Model)] {
		missing, fits := rule.Applies.Match(vehicle, answers, duty)
		if fits {
			out = append(out, Match{Rule: cloneRule(rule), Missing: missing})
		}
	}
	slices.SortFunc(out, func(a, b Match) int { return strings.Compare(a.Rule.Key, b.Rule.Key) })
	return out
}

func overlap(a, b Scope) bool {
	if a.modelKey() != b.modelKey() || marketKey(a.Market) != marketKey(b.Market) || (a.Duty != "" && b.Duty != "" && a.Duty != b.Duty) {
		return false
	}
	if len(a.Years) > 0 && len(b.Years) > 0 && !slices.ContainsFunc(a.Years, func(year int) bool { return slices.Contains(b.Years, year) }) {
		return false
	}
	for _, p := range []struct{ a, b map[string]string }{{a.Profile, b.Profile}, {a.Confirm, b.Confirm}} {
		for key, value := range p.a {
			if other := p.b[key]; other != "" && normalized(other) != normalized(value) {
				return false
			}
		}
	}
	if !powertrainScopesOverlap(a, b) {
		return false
	}
	if a.Component != nil && b.Component != nil {
		return EqualLabel(a.Component.Model, b.Component.Model) && EqualLabel(a.Component.Make, b.Component.Make) &&
			a.Component.Assembly == b.Component.Assembly &&
			slices.ContainsFunc(a.Component.Positions, func(position string) bool {
				return slices.Contains(b.Component.Positions, position)
			})
	}
	return true
}

func matchesPowertrain(variants []Powertrain, propulsion, label string) bool {
	return slices.ContainsFunc(variants, func(variant Powertrain) bool {
		return (propulsion == "" || variant.Propulsion == propulsion) &&
			(label == "" || EqualLabel(variant.Label, label))
	})
}

func powertrainScopesOverlap(a, b Scope) bool {
	switch {
	case len(a.Powertrains) != 0 && len(b.Powertrains) != 0:
		return slices.ContainsFunc(a.Powertrains, func(variant Powertrain) bool {
			return matchesPowertrain(b.Powertrains, variant.Propulsion, variant.Label)
		})
	case len(a.Powertrains) != 0:
		return matchesPowertrain(a.Powertrains, normalized(b.Profile[propulsionSelector]), normalized(b.Profile["powertrain"]))
	case len(b.Powertrains) != 0:
		return matchesPowertrain(b.Powertrains, normalized(a.Profile[propulsionSelector]), normalized(a.Profile["powertrain"]))
	default:
		return true
	}
}
