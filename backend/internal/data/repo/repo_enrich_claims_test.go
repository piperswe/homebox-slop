package repo

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsettings"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func claimBatch(t *testing.T, e testEnv, n int) EnrichBatch {
	t.Helper()
	var ids []uuid.UUID
	for range n {
		ids = append(ids, e.item(t, "camera").ID)
	}
	return startEnrich(t, e, selected(ids...))
}

func mustClaim(t *testing.T, e testEnv) EnrichClaim {
	t.Helper()
	c, ok, err := e.repos.Enrich.ClaimRun(t.Context(), time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	return c
}

func noClaim(t *testing.T, e testEnv) {
	t.Helper()
	_, ok, err := e.repos.Enrich.ClaimRun(t.Context(), time.Now(), time.Minute)
	require.NoError(t, err)
	require.False(t, ok)
}

func settleStages(t *testing.T, e testEnv, c EnrichClaim, state string) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, e.client.EnrichStageRow.Update().Where(enrichstagerow.RunID(c.Run.ID)).SetState(string(spec.StateVerified)).Exec(ctx))
	if state == runWaiting {
		require.NoError(t, e.client.EnrichStageRow.Update().Where(enrichstagerow.RunID(c.Run.ID), enrichstagerow.Stage(stIdentify)).SetState(runWaiting).Exec(ctx))
	}
	require.NoError(t, e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, state))
}

func TestClaimRun_RespectsParallelism(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) { claimBatch(t, e, 5); mustClaim(t, e); mustClaim(t, e); noClaim(t, e) })
}

func TestClaimRun_OneActiveRunPerItem(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		in := selected(e.item(t, "camera").ID)
		startEnrich(t, e, in)
		startEnrich(t, e, in)
		c := mustClaim(t, e)
		noClaim(t, e)
		settleStages(t, e, c, "done")
		require.NotEqual(t, c.Run.ID, mustClaim(t, e).Run.ID)
	})
}

func TestClaimRun_SkipsPausedBatch(t *testing.T) {
	e := sqliteEnv()
	b := claimBatch(t, e, 1)
	require.NoError(t, e.repos.Enrich.SetBatchState(t.Context(), e.group.ID, b.ID, batchPaused, "manual"))
	noClaim(t, e)
}

func TestClaimRun_ConcurrentClaimsNeverShareARun(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		claimBatch(t, e, 20)
		_, err := e.client.EnrichSettings.Delete().Where(enrichsettings.GroupID(e.group.ID)).Exec(ctx)
		require.NoError(t, err)
		s := DefaultEnrichSettings()
		s.Parallelism = 8
		_, err = e.repos.Enrich.SaveSettings(ctx, e.group.ID, 0, s)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := e.client.EnrichSettings.Delete().Where(enrichsettings.GroupID(e.group.ID)).Exec(context.Background())
			require.NoError(t, err)
		})
		ids := make(chan uuid.UUID, 20)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for {
					c, ok, err := e.repos.Enrich.ClaimRun(ctx, time.Now(), time.Minute)
					if err != nil {
						t.Error(err)
						return
					}
					if !ok {
						return
					}
					ids <- c.Run.ID
					if err := e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, "failed"); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		wg.Wait()
		close(ids)
		seen := map[uuid.UUID]bool{}
		for id := range ids {
			require.False(t, seen[id])
			seen[id] = true
		}
		require.Len(t, seen, 20)
	})
}

func TestRenewRun_WrongTokenLosesLease(t *testing.T) {
	e := sqliteEnv()
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	require.ErrorIs(t, e.repos.Enrich.RenewRun(t.Context(), e.group.ID, c.Run.ID, uuid.New(), time.Now().Add(time.Hour)), ErrLeaseLost)
}

func TestReapRuns_RequeuesExpiredAndFixesSlots(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		require.NoError(t, e.client.EnrichStageRow.Update().Where(enrichstagerow.RunID(c.Run.ID), enrichstagerow.Stage(stIdentify)).SetState(batchRunning).Exec(ctx))
		n, err := e.repos.Enrich.ReapRuns(ctx, time.Now().Add(time.Hour))
		require.NoError(t, err)
		require.Equal(t, 1, n)
		next := mustClaim(t, e)
		require.Equal(t, c.Run.ID, next.Run.ID)
		require.NotEqual(t, c.Token, next.Token)
		require.Equal(t, runQueued, next.Run.Stages[0].State)
		require.ErrorIs(t, e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, "failed"), ErrLeaseLost)
	})
}

func TestReleaseRun_FinishesBatchWhenNothingLeft(t *testing.T) {
	e := sqliteEnv()
	b := claimBatch(t, e, 1)
	c := mustClaim(t, e)
	settleStages(t, e, c, "done")
	got, err := e.repos.Enrich.Batch(t.Context(), e.group.ID, b.ID)
	require.NoError(t, err)
	require.Equal(t, batchFinished, got.State)
	require.NotNil(t, got.FinishedAt)
}

func TestClaimRun_RequeuedRunReopensFinishedBatch(t *testing.T) {
	e := sqliteEnv()
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	settleStages(t, e, c, runWaiting)
	require.NoError(t, e.repos.Enrich.RequeueRun(t.Context(), e.group.ID, c.Run.ID))
	next := mustClaim(t, e)
	require.Equal(t, batchRunning, next.Batch.State)
	require.Equal(t, runQueued, next.Run.Stages[9].State)
	require.NotNil(t, next.Batch.NotifiedAt)
}

func TestReapRuns_Cancelled(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		b := claimBatch(t, e, 2)
		c := mustClaim(t, e)
		require.NoError(t, e.repos.Enrich.Cancel(ctx, e.group.ID, b.ID, "manual"))
		_, err := e.repos.Enrich.ReapRuns(ctx, time.Now().Add(time.Hour))
		require.NoError(t, err)
		runs, err := e.repos.Enrich.Runs(ctx, e.group.ID, b.ID, 1, 10)
		require.NoError(t, err)
		require.Len(t, runs.Items, 2)
		for _, r := range runs.Items {
			require.Equal(t, batchCancelled, r.State)
			require.NotEqual(t, "null", string(r.Outcome))
		}
		require.ErrorIs(t, e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, "failed"), ErrLeaseLost)
	})
}

func TestReapRuns_CancelledBatchWithExpiredWorker(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		b := claimBatch(t, e, 1)
		c := mustClaim(t, e)
		require.NoError(t, e.client.EnrichBatch.UpdateOneID(b.ID).SetState(batchCancelled).Exec(ctx))
		n, err := e.repos.Enrich.ReapRuns(ctx, time.Now().Add(time.Hour))
		require.NoError(t, err)
		require.Equal(t, 1, n)
		row := e.client.EnrichRun.GetX(ctx, c.Run.ID)
		require.Equal(t, batchCancelled, row.State)
		require.Nil(t, row.ClaimToken)
		require.NotEqual(t, "null", row.Outcome)
		got, err := e.repos.Enrich.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.NotNil(t, got.NotifiedAt)
		require.Equal(t, 1, got.Counts[batchCancelled])
	})
}

func TestReleaseRun_AnswerWhileRunning(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		r := e.repos.Enrich
		require.NoError(t, e.client.EnrichStageRow.Update().Where(enrichstagerow.RunID(c.Run.ID), enrichstagerow.Stage(string(spec.StageRecord))).SetState(batchRunning).Exec(ctx))
		require.NoError(t, r.RequeueRun(ctx, e.group.ID, c.Run.ID))
		noClaim(t, e)
		settleStages(t, e, c, "done")
		again := mustClaim(t, e)
		require.False(t, again.Run.RequeuePending)
		require.Equal(t, runQueued, again.Run.Stages[9].State)
		settleStages(t, e, again, "done")
		noClaim(t, e)
	})
}
