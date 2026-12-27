package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestMergeRepeatedCustomFields(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	target := []EntityFieldData{
		{ID: a, Name: "Disc", Type: "text", TextValue: "Target A"},
		{ID: b, Name: "Disc", Type: "text", TextValue: "Target B"},
		{Name: "Disc", Type: "number", NumberValue: 1},
	}
	source := []EntityFieldData{
		{ID: uuid.New(), Name: "disc", Type: "text", TextValue: "Source A"},
		{ID: uuid.New(), Name: "disc", Type: "text", TextValue: "Source B"},
		{ID: uuid.New(), Name: "disc", Type: "text", TextValue: "Source C"},
		{ID: uuid.New(), Name: "Other", Type: "text", TextValue: "Other A"},
		{ID: uuid.New(), Name: "Other", Type: "text", TextValue: "Other B"},
	}
	keep := mergeRepeatedFields(target, source, false)
	require.Len(t, keep, 5)
	require.Equal(t, target, keep[:3])
	require.Equal(t, "Other A", keep[3].TextValue)
	require.Equal(t, "Other B", keep[4].TextValue)
	require.Equal(t, uuid.Nil, keep[3].ID)
	prefer := mergeRepeatedFields(target, source, true)
	require.Len(t, prefer, 6)
	require.Equal(t, a, prefer[0].ID)
	require.Equal(t, b, prefer[1].ID)
	require.Equal(t, uuid.Nil, prefer[2].ID)
	require.Equal(t, "Source A", prefer[0].TextValue)
	require.Equal(t, "Source B", prefer[1].TextValue)
	require.Equal(t, "Source C", prefer[2].TextValue)
	require.Equal(t, target[2], prefer[3])
}
