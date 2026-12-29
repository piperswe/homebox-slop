package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestVersionedItemPreviewRollsBackRelatedRowsAndEvents(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := resetAtomicityFixture(t, driver)
			ctx := t.Context()
			user := resetAtomicityUser(t, f)
			gid := user.DefaultGroupID
			locationType, err := f.repos.EntityTypes.GetDefault(ctx, gid, true)
			require.NoError(t, err)

			create := func(data repo.EntityCreate) repo.EntityOut {
				t.Helper()
				out, err := f.repos.Entities.Create(ctx, gid, data)
				require.NoError(t, err)
				return out
			}
			room := create(repo.EntityCreate{Name: "Workshop", Quantity: 1, EntityTypeID: locationType.ID})
			other := create(repo.EntityCreate{Name: "Shed", Quantity: 1, EntityTypeID: locationType.ID})
			parent := create(repo.EntityCreate{Name: "Tool case", Quantity: 1, ParentID: room.ID})
			child := create(repo.EntityCreate{Name: "Hammer", Quantity: 1, ParentID: parent.ID, LocationID: other.ID})
			require.NotNil(t, child.LocationID)
			require.Equal(t, other.ID, *child.LocationID)

			bus := eventbus.New()
			events := make(chan uuid.UUID, 8)
			bus.Subscribe(eventbus.EventEntityMutation, func(data any) { events <- data.(eventbus.GroupMutationEvent).GID })
			busCtx, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = bus.Run(busCtx)
			}()
			defer func() {
				cancel()
				<-done
			}()
			receive := func(want uuid.UUID) {
				t.Helper()
				select {
				case got := <-events:
					require.Equal(t, want, got)
				case <-time.After(2 * time.Second):
					t.Fatal("timed out waiting for mutation event")
				}
			}
			entities := repo.New(f.client, bus, config.Storage{}, "", config.Thumbnail{}, nil).Entities
			current, err := entities.GetOneByGroup(ctx, gid, parent.ID)
			require.NoError(t, err)
			upd, err := current.AsUpdate()
			require.NoError(t, err)
			upd.Name = "New case"
			upd.SyncChildEntityLocations = true
			upd.Fields = []repo.EntityFieldData{{Name: "Details", Type: "text", TextValue: "Test value"}}

			require.NoError(t, entities.PreviewUpdateByGroupVersioned(ctx, gid, upd, current.UpdatedAt))
			afterPreview, err := entities.GetOneByGroup(ctx, gid, parent.ID)
			require.NoError(t, err)
			require.Equal(t, current, afterPreview)
			childPreview, err := entities.GetOneByGroup(ctx, gid, child.ID)
			require.NoError(t, err)
			require.Equal(t, child.LocationID, childPreview.LocationID)
			barrier := uuid.New()
			bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: barrier})
			receive(barrier)

			saved, err := entities.UpdateByGroupVersioned(ctx, gid, upd, current.UpdatedAt)
			require.NoError(t, err)
			require.True(t, saved.UpdatedAt.After(current.UpdatedAt))
			require.Equal(t, upd.Name, saved.Name)
			require.Len(t, saved.Fields, 1)
			childSaved, err := entities.GetOneByGroup(ctx, gid, child.ID)
			require.NoError(t, err)
			require.Nil(t, childSaved.LocationID)
			receive(gid)
		})
	}
}
