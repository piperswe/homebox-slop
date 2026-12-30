package gtin

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type vectors struct {
	Parse []struct {
		Input string  `json:"input"`
		Code  *string `json:"code"`
	} `json:"parse"`
	Variants []struct {
		Code     string   `json:"code"`
		Variants []string `json:"variants"`
	} `json:"variants"`
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	require.NoError(t, err)
	var v vectors
	require.NoError(t, json.Unmarshal(raw, &v))
	require.NotEmpty(t, v.Parse)
	return v
}

func TestParse_SharedVectors(t *testing.T) {
	for _, tc := range loadVectors(t).Parse {
		code, ok := Parse(tc.Input)
		if tc.Code == nil {
			assert.False(t, ok, "input %q", tc.Input)
			assert.Empty(t, code, "input %q", tc.Input)
			assert.False(t, Valid(tc.Input))
			continue
		}
		assert.True(t, ok, "input %q", tc.Input)
		assert.Equal(t, *tc.Code, code, "input %q", tc.Input)
	}
}

func TestVariants_SharedVectors(t *testing.T) {
	for _, tc := range loadVectors(t).Variants {
		assert.Equal(t, tc.Variants, Variants(tc.Code))
	}
}
