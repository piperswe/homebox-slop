package tools

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestToolStringArraysRejectInvalidElementsWithoutPartialResults(t *testing.T) {
	valid := uuid.New()
	for _, value := range []any{"not an array", []any{valid.String(), 42}, []any{valid.String(), nil}} {
		args := map[string]any{"ids": value}
		strings, err := getStringSlice(args, "ids")
		require.ErrorContains(t, err, "ids")
		require.Nil(t, strings)
		ids, err := parseUUIDSlice(args, "ids")
		require.ErrorContains(t, err, "ids")
		require.Nil(t, ids)
	}
	ids, err := parseUUIDSlice(map[string]any{"ids": []string{valid.String(), uuid.Nil.String()}}, "ids")
	require.ErrorContains(t, err, "ids")
	require.Nil(t, ids)
	ids, err = parseUUIDSlice(map[string]any{"ids": []string{valid.String()}}, "ids")
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{valid}, ids)
}
