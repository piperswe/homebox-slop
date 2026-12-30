package repo

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestInboxDismissalsScoped(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		id := "enrichment:" + uuid.NewString()
		r := e.repos.Inbox
		for range 2 {
			require.NoError(t, r.Dismiss(ctx, e.group.ID, e.user.ID, id))
		}
		// A second member's dismissal of the same entry is not an error.
		require.NoError(t, r.Dismiss(ctx, e.group.ID, uuid.New(), id))
		hidden, err := r.Dismissed(ctx, e.group.ID)
		require.NoError(t, err)
		require.Contains(t, hidden, id)
		hidden, err = r.Dismissed(ctx, uuid.New())
		require.NoError(t, err)
		require.NotContains(t, hidden, id)
	})
}

func TestInboxFailedRunsScoped(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		update := EnrichStageUpdate{State: "retry", Reason: "Source unavailable"}
		require.NoError(t, e.repos.Enrich.SaveStage(ctx, e.group.ID, c.Run.ID, c.Token, stIdentify, update))
		require.NoError(t, e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, "failed"))
		runs, err := e.repos.Inbox.FailedRuns(ctx, e.group.ID)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Equal(t, c.Run.ID, runs[0].ID)
		require.Len(t, runs[0].Stages, 1)
		require.Equal(t, update.Reason, runs[0].Stages[0].Reason)
		runs, err = e.repos.Inbox.FailedRuns(ctx, uuid.New())
		require.NoError(t, err)
		require.Empty(t, runs)
	})
}
