package services

import (
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestConcurrentImportedItemCreatesPostgres(t *testing.T) {
	f := newGarageFixture(t, config.DriverPostgres, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	require.NotEqual(t, 1, f.client.Sql().Stats().MaxOpenConnections)
	group, err := f.repos.Groups.GroupCreate(t.Context(), "Concurrent import", uuid.Nil)
	require.NoError(t, err)
	other, err := f.repos.Groups.GroupCreate(t.Context(), "Other import", uuid.Nil)
	require.NoError(t, err)
	type result struct {
		item     repo.EntityOut
		replayed bool
		err      error
	}
	inputs := []struct {
		group uuid.UUID
		ref   string
	}{
		{group.ID, "same-ref"},
		{group.ID, "same-ref"},
		{group.ID, "distinct-ref"},
		{other.ID, "same-ref"},
	}
	results := make([]result, len(inputs))
	var workers sync.WaitGroup
	start := make(chan struct{})
	for i, input := range inputs {
		workers.Go(func() {
			<-start
			item, replayed, err := f.svc.Entities.CreateImportedItem(Context{Context: t.Context(), GID: input.group},
				repo.EntityCreate{ImportRef: input.ref, Name: fmt.Sprintf("Import %d", i), Quantity: 1},
				func(_ repo.EntityOut, update *repo.EntityUpdate) error {
					update.SerialNumber = input.ref
					return nil
				})
			results[i] = result{item: item, replayed: replayed, err: err}
		})
	}
	close(start)
	workers.Wait()
	for i, result := range results {
		require.NoError(t, result.err)
		require.Equal(t, inputs[i].ref, result.item.SerialNumber)
		require.Positive(t, result.item.AssetID)
	}
	require.Equal(t, results[0].item.ID, results[1].item.ID)
	require.NotEqual(t, results[0].replayed, results[1].replayed)
	require.NotEqual(t, results[0].item.AssetID, results[2].item.AssetID)
	require.NotEqual(t, results[0].item.ID, results[3].item.ID)
}
