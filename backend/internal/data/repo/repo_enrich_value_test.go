package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func TestStaleValueIDs_OldestFirstActiveOnly(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := FixtureCtx(t.Context())
		cutoff := types.DateFromString("1990-01-01")
		a, b, c := e.item(t, "older"), e.item(t, "old"), e.item(t, "cutoff")
		for i, item := range []EntityOut{a, b, c} {
			require.NoError(t, e.client.Entity.UpdateOneID(item.ID).SetEstimatedMarketValue(0).SetEstimatedMarketValueDate(cutoff.Time().AddDate(0, 0, i-2)).Exec(ctx))
		}
		old := cutoff.Time().AddDate(-1, 0, 0)
		inactive := func(item EntityOut) *ent.EntityUpdateOne {
			return e.client.Entity.UpdateOneID(item.ID).SetEstimatedMarketValue(30).SetEstimatedMarketValueDate(old)
		}
		require.NoError(t, inactive(e.item(t, "archived")).SetArchived(true).Exec(ctx))
		require.NoError(t, inactive(e.item(t, "sold")).SetSoldDate(cutoff.Time()).Exec(ctx))
		require.NoError(t, inactive(e.location(t, "shelf")).Exec(ctx))
		require.NoError(t, e.client.Entity.UpdateOneID(e.item(t, "undated").ID).SetEstimatedMarketValue(4).Exec(ctx))
		foreign, err := e.repos.Entities.StaleValueIDs(ctx, uuid.New(), cutoff, 20)
		require.NoError(t, err)
		require.Empty(t, foreign)
		for n, want := range map[int][]uuid.UUID{1: {a.ID}, 10: {a.ID, b.ID}} {
			ids, err := e.repos.Entities.StaleValueIDs(ctx, e.group.ID, cutoff, n)
			require.NoError(t, err)
			require.Equal(t, want, ids)
		}
	})
}
