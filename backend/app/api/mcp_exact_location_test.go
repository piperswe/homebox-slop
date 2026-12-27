package main

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestMCPExactLocationUsesContainmentAncestor(t *testing.T) {
	o := newMCPOwner(t)
	garage := o.location("Exact fixture Garage", uuid.Nil)
	attic := o.location("Exact fixture Attic", uuid.Nil)
	box := o.item("Exact fixture Box", garage)
	inner := o.create("items_create", map[string]any{"name": "Exact fixture Inner", keyParentID: box, keyLocationID: attic})
	cable := o.item("Exact fixture Cable", inner)
	for _, tc := range []struct {
		loc  uuid.UUID
		want []uuid.UUID
	}{
		{garage, []uuid.UUID{box, cable}},
		{attic, []uuid.UUID{inner}},
		{inner, []uuid.UUID{cable}},
	} {
		var out struct {
			Items []struct {
				ID uuid.UUID `json:"id"`
			} `json:"items"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{
			"parentIds": []uuid.UUID{tc.loc}, "includeDescendantLocations": false, testMCPIsLocation: false,
		})), &out))
		got := make([]uuid.UUID, 0, len(out.Items))
		for _, item := range out.Items {
			got = append(got, item.ID)
		}
		require.ElementsMatch(t, tc.want, got)
	}
}
