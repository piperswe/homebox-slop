package catalog

import (
	"bytes"
	"crypto/sha256"
	"fmt"

	"testing"
)

func TestBundledCatalogExactApplicability(t *testing.T) {
	index := BuiltIn()
	vehicle := Vehicle{Kind: "automobile", Make: "BMW", Model: "M3", Market: "US", Year: 2026, Profile: map[string]string{"trim": "base", "powertrain": "gasoline", "drivetrain": "RWD", propulsionSelector: "combustion"}}
	matches := index.Match(vehicle, map[string]string{"transmission": "manual"}, Normal)
	if len(matches) != 3 {
		t.Fatalf("expected three distinct M3 running-in rules, got %d", len(matches))
	}
	for _, match := range matches {
		if len(match.Missing) != 0 || match.Rule.Mode != "once" || len(match.Rule.Limits) != 1 || match.Rule.Limits[0].Usage[0] != (Value{Amount: "1200", Unit: "mi"}) {
			t.Fatalf("incorrect running-in rule: %+v", match)
		}
	}
	for _, change := range []func(*Vehicle){
		func(v *Vehicle) { v.Year = 2025 }, func(v *Vehicle) { v.Market = "CA" }, func(v *Vehicle) { v.Profile = map[string]string{"powertrain": "diesel"} },
	} {
		other := vehicle
		change(&other)
		if got := index.Match(other, map[string]string{"transmission": "manual"}, Normal); len(got) != 0 {
			t.Fatalf("wrong configuration matched: %+v", got)
		}
	}
	if got := index.Match(vehicle, nil, Normal); len(got) != 3 || len(got[0].Missing) != 1 || got[0].Missing[0] != "transmission" {
		t.Fatalf("missing transmission must require confirmation: %+v", got)
	}
}

func TestBundledCatalogPairedUnitsAndVehicleKinds(t *testing.T) {
	index := BuiltIn()
	rebel := Vehicle{Kind: "motorcycle", Make: "Honda", Model: "Rebel 500", Market: "US", Year: 2021, Profile: map[string]string{propulsionSelector: "combustion"}}
	answers := map[string]string{"engine": "471 cc", "modelCode": "CMX500"}
	if got := index.Match(rebel, answers, Severe); len(got) != 0 {
		t.Fatalf("normal-only guidance leaked to severe use: %+v", got)
	}
	matches := index.Match(rebel, answers, Normal)
	if len(matches) != 2 {
		t.Fatalf("expected independent chain inspection and lubrication, got %d", len(matches))
	}
	for _, match := range matches {
		miles, _ := match.Rule.Limits[0].SelectUsage("mi")
		kilometers, _ := match.Rule.Limits[0].SelectUsage("km")
		if miles.Amount != "600" || kilometers.Amount != "1000" {
			t.Fatalf("published units changed: %+v %+v", miles, kilometers)
		}
	}
	velotric := Vehicle{Kind: "bicycle", Make: "Velotric", Model: "Fold 1", Market: "US", Year: 2024, Profile: map[string]string{propulsionSelector: "electric_assist"}}
	if got := index.Match(velotric, nil, Normal); len(got) != 1 || got[0].Rule.Operation != "drivetrain.inspect" || got[0].Rule.Limits[0].Calendar[0] != (Value{Amount: "6", Unit: "month"}) {
		t.Fatalf("incorrect exact-model bicycle inspection: %+v", got)
	}
}

func TestBundleValidationRejectsUnknownFieldsAndNamespaces(t *testing.T) {
	for _, raw := range []string{
		`{"schema":1,"version":"1","namespace":"local","rules":[],"identities":[],"unknown":true}`,
		`{"schema":1,"version":"1","namespace":"homebox","rules":[],"identities":[]}`,
		`{"schema":1,"version":"1","namespace":"local","rules":[],"identities":[]} {}`,
	} {
		if _, err := DecodeBundle(bytes.NewBufferString(raw), "local"); err == nil {
			t.Fatalf("accepted invalid catalog: %s", raw)
		}
	}
}

func TestVolvoApplicabilityUsesConfirmedPowertrainGroup(t *testing.T) {
	index := BuiltIn()
	vehicle := Vehicle{Kind: "automobile", Make: "Volvo", Model: "XC40", Market: "US", Year: 2023, Profile: map[string]string{propulsionSelector: "combustion"}}
	match := index.Match(vehicle, nil, Normal)
	if len(match) == 0 || !containsLabel(match[0].Missing, "powertrain") {
		t.Fatalf("ambiguous XC40 matched: %+v", match)
	}
	vehicle.Profile["powertrain"] = "internal combustion"
	match = index.Match(vehicle, nil, Normal)
	if len(match) == 0 || len(match[0].Missing) != 0 {
		t.Fatalf("confirmed combustion XC40 failed to match: %+v", match)
	}
	for _, profile := range []map[string]string{
		{propulsionSelector: "electric", "powertrain": "Recharge Pure Electric"}, {propulsionSelector: "combustion", "powertrain": "plug-in hybrid"},
	} {
		vehicle.Profile = profile
		if got := index.Match(vehicle, nil, Normal); len(got) > 0 {
			t.Fatalf("wrong or unverified XC40 matched: %+v", got)
		}
	}
}

func containsLabel(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func TestReleaseMatchesIndependentReview(t *testing.T) {
	const approved = "1669c085872d74442a3fbf5d1935882fff99861a96bba2876b772d39f84b715c"
	if got := fmt.Sprintf("%x", sha256.Sum256(release)); got != approved {
		t.Fatalf("catalog bytes differ from the independently approved release: %s", got)
	}
}

func TestHoldProjectionMatchesRuntimeLabelNormalization(t *testing.T) {
	// These synthetic pairs also exercise the frozen release projection's
	// Python normalization, including Go's Unicode Fields/simple lowercase.
	for _, tc := range []struct {
		left, right string
		equal       bool
	}{
		{"Fixture ABC", "fixture abc", true}, {"  FIXTURE\t abc  ", "Fixture ABC", true},
		{"ΟΣ", "οσ", true}, {"İ", "i", true}, {"X\u00a0Y", "x y", true}, {"X\x1cY", "x y", false},
		{"Straße", "STRASSE", false}, {"motor oil", "motoroil", false}, {"A", "B", false},
	} {
		if got := EqualLabel(tc.left, tc.right); got != tc.equal {
			t.Fatalf("runtime label equality %q / %q: got %t, want %t", tc.left, tc.right, got, tc.equal)
		}
	}
	scope := Scope{Kind: "motorcycle", Make: "Fixture Make", Model: "Synthetic Model", Market: "US", Years: []int{2025}, Confirm: map[string]string{"modelCode": "Fixture ABC"}}
	vehicle := Vehicle{Kind: scope.Kind, Make: "fixture make", Model: "SYNTHETIC   model", Market: "U.S.", Year: 2025}
	if missing, compatible := scope.Match(vehicle, map[string]string{"modelCode": "  FIXTURE\t abc  "}, Normal); !compatible || len(missing) != 0 {
		t.Fatalf("runtime did not match normalized fixture: %v %t", missing, compatible)
	}
}
