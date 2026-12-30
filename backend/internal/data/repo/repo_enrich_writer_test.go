package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestEnrichWrite_WriterReads(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		q := askRename(t, e, c, "Camera")
		r := e.repos.Enrich
		id, err := r.QuestionRun(t.Context(), e.group.ID, q.ID)
		require.NoError(t, err)
		require.Equal(t, c.Run.ID, id)
		_, err = r.QuestionRun(t.Context(), uuid.New(), q.ID)
		require.Error(t, err)
		require.NoError(t, r.Apply(t.Context(), e.group.ID, id, c.Token, func(w *EnrichWrite) error {
			run, err := w.Run()
			require.NoError(t, err)
			require.Equal(t, id, run.ID)
			_, err = w.Settings()
			require.NoError(t, err)
			ok, err := w.HasRun(id)
			require.NoError(t, err)
			require.True(t, ok)
			ok, err = w.HasTag(uuid.New())
			require.NoError(t, err)
			require.False(t, ok)
			ok, err = w.OpenQuestions(q.Stage)
			require.NoError(t, err)
			require.True(t, ok)
			require.NoError(t, w.SetColumn("manufacturer", "Luma"))
			rows, err := w.History()
			require.NoError(t, err)
			require.Len(t, rows, 1)
			return w.ForgetRun()
		}))
	})
}

func TestEnrichWrite_RestoreMarketValue(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		require.NoError(t, e.repos.Enrich.ApplyUser(WithActor(t.Context(), Actor{Kind: ActorUser, UserID: e.user.ID}), e.group.ID, c.Run.ID, func(w *EnrichWrite) error {
			w.HistoryBasis("enrich_undo", nil)
			require.NoError(t, w.RestoreMarketValue([]byte(`{"value":"27.5","date":"2026-03-01","justification":"Sample"}`)))
			item, err := w.Item()
			require.NoError(t, err)
			require.NotNil(t, item.EstimatedMarketValue)
			require.InDelta(t, 27.5, *item.EstimatedMarketValue, 0.001)
			require.Equal(t, "2026-03-01", item.EstimatedMarketValueDate.String())
			require.Equal(t, "Sample", item.EstimatedMarketValueJustification)
			return w.RestoreMarketValue([]byte("null"))
		}))
	})
}
