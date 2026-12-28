package services

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEntityPatchPlacementAcrossDatabases(t *testing.T) {
	for _, engine := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(engine, func(t *testing.T) {
			ctx := context.Background()
			f := newGarageFixture(t, engine, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			g, err := f.repos.Groups.GroupCreate(ctx, "Placement fixture", uuid.Nil)
			require.NoError(t, err)
			itemType, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, false)
			require.NoError(t, err)
			locType, err := f.repos.EntityTypes.GetDefault(ctx, g.ID, true)
			require.NoError(t, err)
			r := f.repos.Entities
			mk := func(name string, typ, parent, location uuid.UUID) uuid.UUID {
				t.Helper()
				out, err := r.Create(ctx, g.ID, repo.EntityCreate{Name: name, Quantity: 1, EntityTypeID: typ, ParentID: parent, LocationID: location})
				require.NoError(t, err)
				return out.ID
			}
			a := mk("Garage", locType.ID, uuid.Nil, uuid.Nil)
			b := mk("Shed", locType.ID, uuid.Nil, uuid.Nil)
			box := mk("Box", itemType.ID, a, uuid.Nil)
			bag := mk("Bag", itemType.ID, a, uuid.Nil)
			child := mk("Pinned", itemType.ID, box, b)
			patch := func(id uuid.UUID, p repo.EntityPatch, success bool) {
				t.Helper()
				err := r.Patch(ctx, g.ID, id, p)
				if success {
					assert.NoError(t, err)
				} else {
					assert.Error(t, err)
				}
			}
			check := func(id, parent, loc uuid.UUID, override bool) {
				t.Helper()
				out, err := r.GetOneByGroup(ctx, g.ID, id)
				require.NoError(t, err)
				require.NotNil(t, out.Parent)
				require.NotNil(t, out.Location)
				assert.Equal(t, parent, out.Parent.ID)
				assert.Equal(t, loc, out.Location.ID)
				if override {
					require.NotNil(t, out.LocationID)
					assert.Equal(t, loc, *out.LocationID)
				} else {
					assert.Nil(t, out.LocationID)
				}
			}
			patch(child, repo.EntityPatch{ParentID: box}, true)
			check(child, box, b, true)
			patch(child, repo.EntityPatch{ParentID: bag}, true)
			check(child, bag, a, false)
			patch(bag, repo.EntityPatch{LocationID: b}, true)
			check(bag, b, b, false)
			check(child, bag, b, false)
			patch(child, repo.EntityPatch{LocationID: a}, true)
			check(child, bag, a, true)
			patch(child, repo.EntityPatch{ParentID: box, LocationID: b}, true)
			check(child, box, b, true)
			patch(child, repo.EntityPatch{ParentID: a, LocationID: b}, false)
			check(child, box, b, true)
			patch(box, repo.EntityPatch{ParentID: child}, false)
			check(box, a, a, false)
			other, err := f.repos.Groups.GroupCreate(ctx, "Foreign placement fixture", uuid.Nil)
			require.NoError(t, err)
			foreignType, err := f.repos.EntityTypes.GetDefault(ctx, other.ID, true)
			require.NoError(t, err)
			foreign, err := r.Create(ctx, other.ID, repo.EntityCreate{Name: "Foreign location", EntityTypeID: foreignType.ID})
			require.NoError(t, err)
			patch(child, repo.EntityPatch{LocationID: foreign.ID}, false)
			check(child, box, b, true)
			patch(child, repo.EntityPatch{Quantity: new(float64(3))}, true)
			check(child, box, b, true)
		})
	}
}
