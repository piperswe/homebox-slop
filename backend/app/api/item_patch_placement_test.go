package main

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestItemPatchPlacementMatchesUpdate(t *testing.T) {
	for _, transport := range []string{"MCP", "REST"} {
		t.Run(transport, func(t *testing.T) {
			o := newMCPOwner(t)
			garage := o.location("Garage", uuid.Nil)
			shed := o.location("Shed", uuid.Nil)
			box := o.item("Box", garage)
			bag := o.item("Bag", garage)
			pinned := o.create("items_create", map[string]any{"name": "Pinned", keyParentID: box, keyLocationID: shed})
			patch := func(id uuid.UUID, args map[string]any, ok bool) {
				t.Helper()
				if transport == "MCP" {
					args["id"] = id
					result, failed := o.callAs(o.token, "items_patch", args)
					assert.Equal(t, !ok, failed, "%s", result)
				} else {
					rec := o.rest(http.MethodPatch, "/entities/"+id.String(), o.token, args)
					if ok {
						assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
					} else {
						assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
					}
				}
			}
			check := func(id, parent, loc uuid.UUID, override bool) {
				t.Helper()
				item := o.entity(id)
				assert.Equal(t, parent, parentOf(item))
				assert.Equal(t, loc, locationOf(item))
				if override {
					require.NotNil(t, item.LocationID)
					assert.Equal(t, loc, *item.LocationID)
				} else {
					assert.Nil(t, item.LocationID)
				}
			}

			// Reapplying an existing parent does not clear the explicit override.
			patch(pinned, map[string]any{keyParentID: box}, true)
			check(pinned, box, shed, true)
			patch(pinned, map[string]any{keyParentID: bag}, true)
			check(pinned, bag, garage, false)

			patch(bag, map[string]any{keyLocationID: shed}, true)
			check(bag, shed, shed, false)
			check(pinned, bag, shed, false)

			patch(pinned, map[string]any{keyLocationID: garage}, true)
			check(pinned, bag, garage, true)
			// Both fields supplied explicitly remain authoritative.
			patch(pinned, map[string]any{keyParentID: box, keyLocationID: shed}, true)
			check(pinned, box, shed, true)
			patch(pinned, map[string]any{keyParentID: garage, keyLocationID: shed}, false)
			check(pinned, box, shed, true)
			patch(box, map[string]any{keyParentID: pinned}, false)
			check(box, garage, garage, false)
			patch(pinned, map[string]any{testEnergyQuantity: 2}, true)
			check(pinned, box, shed, true)
			assert.InDelta(t, 2, o.entity(pinned).Quantity, 0)
		})
	}
}
