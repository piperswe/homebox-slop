package repo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTypedCustomFieldSuggestionsAndFilters(t *testing.T) {
	ctx := context.Background()
	name := "Typed field fixture"
	stamp := &FieldTime{Time: time.Date(2024, 2, 3, 12, 14, 15, 0, time.UTC)}
	cases := []struct {
		field EntityFieldData
		want  string
	}{
		{EntityFieldData{Type: "text", Name: name, TextValue: "001"}, "001"},
		{EntityFieldData{Type: "number", Name: name, NumberValue: 0, TextValue: "stale"}, "0"},
		{EntityFieldData{Type: "number", Name: name, NumberValue: 1}, "1"},
		{EntityFieldData{Type: "boolean", Name: name, BooleanValue: true}, "true"},
		{EntityFieldData{Type: "boolean", Name: name, BooleanValue: false}, "false"},
		{EntityFieldData{Type: "time", Name: name, TimeValue: stamp}, "2024-02-03T12:14:15Z"},
	}
	items := useEntities(t, len(cases))
	want := make([]string, 0, len(cases))
	for i, tc := range cases {
		require.Equal(t, tc.want, tc.field.PrintableValue())
		update, err := items[i].AsUpdate()
		require.NoError(t, err)
		update.Fields = []EntityFieldData{tc.field}
		_, err = tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, update)
		require.NoError(t, err)
		want = append(want, tc.want)
	}
	suggestions, err := tRepos.Entities.GetAllCustomFieldValues(ctx, tGroup.ID, name)
	require.NoError(t, err)
	require.ElementsMatch(t, want, suggestions)
	for i, tc := range cases {
		result, err := tRepos.Entities.QueryByGroup(ctx, tGroup.ID, EntityQuery{
			Page: -1, PageSize: -1, Fields: []FieldQuery{{Name: name, Value: tc.want}},
		})
		require.NoError(t, err)
		require.Len(t, result.Items, 1, tc.want)
		require.Equal(t, items[i].ID, result.Items[0].ID, tc.want)
	}
}
