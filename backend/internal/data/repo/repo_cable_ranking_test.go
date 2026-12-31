package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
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

func TestCableInventoryIncludesUnavailableConfiguration(t *testing.T) {
	tip := uuid.New()
	candidate := cableCandidate{
		configs: 1,
		blocked: []cables.Configuration{{ID: tip}},
		profile: cables.Profile{Paths: []cables.Path{{ID: uuid.New(), ConfigurationID: &tip}}},
	}
	require.True(t, candidate.matches(CableQuery{}, nil))
	require.Equal(t, &tip, candidate.row.Match.ConfigurationID)
	require.False(t, candidate.matches(CableQuery{Availability: "available"}, nil))
	candidate.configs++
	candidate.profile.Configurations = []cables.Configuration{{ID: uuid.New()}}
	require.True(t, candidate.matches(CableQuery{}, nil))
	require.False(t, candidate.matches(CableQuery{Availability: "available"}, nil))
	require.Len(t, candidate.profile.Configurations, 1)
}

func TestCableLocationSort(t *testing.T) {
	rows := []CableRow{
		{Item: EntitySummary{ID: uuid.UUID{1}, Parent: &EntitySummary{Name: "Workshop"}}},
		{Item: EntitySummary{ID: uuid.UUID{2}, Parent: &EntitySummary{Name: "Attic"}, Location: &EntitySummary{Name: "Desk"}}},
		{Item: EntitySummary{ID: uuid.UUID{3}, Parent: &EntitySummary{Name: "Cabinet"}}},
		{Item: EntitySummary{ID: uuid.UUID{4}}},
	}
	sortCableRows(rows, "location")
	require.Equal(t, []byte{4, 3, 2, 1}, []byte{rows[0].Item.ID[0], rows[1].Item.ID[0], rows[2].Item.ID[0], rows[3].Item.ID[0]})
}

func TestCableNaturalSort(t *testing.T) {
	names := func(rows []CableRow) (out []string) {
		for _, row := range rows {
			out = append(out, row.Item.Name)
		}
		return out
	}
	var rows []CableRow
	for i, name := range []string{"Cable 100", "cable 2", "Cable 10", "Adapter", "Cable 1"} {
		rows = append(rows, CableRow{Item: EntitySummary{ID: uuid.UUID{byte(i + 1)}, Name: name}})
	}
	want := []string{"Adapter", "Cable 1", "cable 2", "Cable 10", "Cable 100"}
	sortCableRows(rows, "")
	require.Equal(t, want, names(rows))

	// Equal places fall back to the name; the places themselves sort naturally too.
	for i, place := range []string{"Bin 10", "Bin 2", "Bin 2", "Bin 10", "Bin 1"} {
		rows[i].Item.Location = &EntitySummary{Name: place}
	}
	sortCableRows(rows, "location")
	require.Equal(t, []string{"Cable 100", "Cable 1", "cable 2", "Adapter", "Cable 10"}, names(rows))
}
