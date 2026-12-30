package textutils

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNaturalKey(t *testing.T) {
	for name, want := range map[string]string{
		"":                              "",
		"Plain name":                    "plain name",
		"ÄRMEL":                         "ärmel",
		"Box 2":                         "box 0012",
		"Box 010":                       "box 00210",
		"000":                           "000",
		"M8x20 (4)":                     "m0018x00220 (0014)",
		"Kabel 1.25 m":                  "kabel 0011.00225 m",
		"٣ is not a digit":              "٣ is not a digit",
		"n 001234567890123456789012345": "n 0251234567890123456789012345",
	} {
		assert.Equal(t, want, NaturalKey(name), name)
	}
}

func TestNaturalKeyOrder(t *testing.T) {
	names := []string{"box 100000000000000000000", "box 99999999999999999999", "box 10", "Box 2", "box", "Shelf 1", "box 1", "#3", "Box 2a", "12 V adapter", "9 V battery"}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(NaturalKey(a), NaturalKey(b)) })
	assert.Equal(t, []string{"#3", "9 V battery", "12 V adapter", "box", "box 1", "Box 2", "Box 2a", "box 10", "box 99999999999999999999", "box 100000000000000000000", "Shelf 1"}, names)
}
