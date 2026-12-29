package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
)

func TestGeneratedFirstHelpersPreserveEntErrorContracts(t *testing.T) {
	ctx := t.Context()
	missing := tClient.Entity.Query().Where(entity.ID(uuid.New()))
	_, err := missing.Clone().First(ctx)
	require.True(t, ent.IsNotFound(err), "%v", err)
	_, err = missing.Clone().FirstID(ctx)
	require.True(t, ent.IsNotFound(err), "%v", err)

	for name, find := range map[string]func(){
		"node": func() { missing.Clone().FirstX(ctx) },
		"id":   func() { missing.Clone().FirstIDX(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				recovered, ok := recover().(error)
				require.True(t, ok && ent.IsNotFound(recovered), "expected a NotFound panic, got %v", recovered)
			}()
			find()
		})
	}

	_, item := contactFixture(t, "first-helper", AssetID(910080))
	existing := tClient.Entity.Query().Where(entity.ID(item.ID))
	require.Equal(t, item.ID, existing.Clone().FirstX(ctx).ID)
	require.Equal(t, item.ID, existing.Clone().FirstIDX(ctx))
}
