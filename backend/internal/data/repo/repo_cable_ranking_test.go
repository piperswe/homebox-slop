package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCableRankerCannotChangeEligibility(t *testing.T) {
	a, b, c, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	rows := []CableRow{{Item: EntitySummary{ID: a}}, {Item: EntitySummary{ID: b}}, {Item: EntitySummary{ID: c}}}
	ctx := context.Background()
	require.False(t, rankCableRows(ctx, rows, func(context.Context, []uuid.UUID) ([]uuid.UUID, error) {
		return []uuid.UUID{c}, context.DeadlineExceeded
	}))
	require.Equal(t, a, rows[0].Item.ID)
	require.False(t, rankCableRows(ctx, rows, func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return []uuid.UUID{foreign}, nil }))
	require.True(t, rankCableRows(ctx, rows, func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		require.Equal(t, []uuid.UUID{a, b, c}, ids)
		return []uuid.UUID{foreign, c, c}, nil
	}))
	require.Equal(t, []uuid.UUID{c, a, b}, []uuid.UUID{rows[0].Item.ID, rows[1].Item.ID, rows[2].Item.ID})
}
