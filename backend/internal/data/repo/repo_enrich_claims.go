package repo

import (
	"context"
	"errors"
	"time"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichattempt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichbatch"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichproductcache"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsettings"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// EnrichClaim binds a worker to one run until its lease expires.
type EnrichClaim struct {
	Run   EnrichRun
	Batch EnrichBatch
	Token uuid.UUID
}

// ErrLeaseLost means the worker must stop without committing further changes.
var ErrLeaseLost = errors.New("enrichment lease lost")

// Take SQLite's write lock before the first read, avoiding lock upgrades.
func (r *EnrichRepository) transact(ctx context.Context, fn func(*ent.Tx) error) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if r.db.Dialect() == dialect.SQLite {
		if err := tx.Exec(ctx, "UPDATE enrich_runs SET state=state WHERE 0"); err != nil {
			return err
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func lockSettings(ctx context.Context, tx *ent.Tx, gid uuid.UUID) (*ent.EnrichSettings, error) {
	if err := tx.Exec(ctx, "INSERT INTO enrich_settings (id,group_id,created_at,updated_at) VALUES ($1,$2,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT(group_id) DO NOTHING", uuid.New(), gid); err != nil {
		return nil, err
	}
	if tx.Client().Dialect() == dialect.Postgres {
		if err := tx.Exec(ctx, "SELECT id FROM enrich_settings WHERE group_id=$1 FOR UPDATE", gid); err != nil {
			return nil, err
		}
	}
	return tx.EnrichSettings.Query().Where(enrichsettings.GroupID(gid)).Only(ctx)
}

func lockRun(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) (*ent.EnrichRun, error) {
	if tx.Client().Dialect() == dialect.Postgres {
		if err := tx.Exec(ctx, "SELECT id FROM enrich_runs WHERE group_id=$1 AND id=$2 FOR UPDATE", gid, id); err != nil {
			return nil, err
		}
	}
	return tx.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.ID(id)).Only(ctx)
}

func checkLease(ctx context.Context, tx *ent.Tx, gid, id, token uuid.UUID) (*ent.EnrichRun, error) {
	if token == uuid.Nil {
		return nil, ErrLeaseLost
	}
	row, err := lockRun(ctx, tx, gid, id)
	if ent.IsNotFound(err) {
		return nil, ErrLeaseLost
	}
	if err != nil {
		return nil, err
	}
	if row.State != batchRunning || row.ClaimToken == nil || *row.ClaimToken != token || row.LeaseUntil == nil || !row.LeaseUntil.After(time.Now()) || row.EntityID == nil {
		return nil, ErrLeaseLost
	}
	ok, err := tx.EnrichBatch.Query().Where(enrichbatch.ID(row.BatchID), enrichbatch.GroupID(gid), enrichbatch.State(batchRunning)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrLeaseLost
	}
	return row, nil
}

// ClaimRun takes the oldest eligible run, skipping collections at capacity.
func (r *EnrichRepository) ClaimRun(ctx context.Context, now time.Time, lease time.Duration) (EnrichClaim, bool, error) {
	candidates, err := r.db.EnrichRun.Query().
		Where(enrichrun.State(runQueued), enrichrun.EntityIDNotNil(), enrichrun.HasBatchWith(enrichbatch.State(batchRunning))).
		Order(ent.Asc(enrichrun.FieldCreatedAt, enrichrun.FieldPosition, enrichrun.FieldID)).
		Select(enrichrun.FieldID, enrichrun.FieldGroupID, enrichrun.FieldEntityID).
		All(ctx)
	if err != nil {
		return EnrichClaim{}, false, err
	}
	full := map[uuid.UUID]bool{}
	for _, candidate := range candidates {
		if full[candidate.GroupID] {
			continue
		}
		var claim EnrichClaim
		err := r.transact(ctx, func(tx *ent.Tx) error {
			gid := candidate.GroupID
			settings, err := lockSettings(ctx, tx, gid)
			if err != nil {
				return err
			}
			active, err := tx.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.State(batchRunning)).Count(ctx)
			if err != nil {
				return err
			}
			if active >= settings.Parallelism {
				full[gid] = true
				return nil
			}
			return r.tryClaim(ctx, tx, candidate, now, lease, &claim)
		})
		if err != nil {
			return EnrichClaim{}, false, err
		}
		if claim.Token != uuid.Nil {
			return claim, true, nil
		}
	}
	return EnrichClaim{}, false, nil
}

func (r *EnrichRepository) tryClaim(ctx context.Context, tx *ent.Tx, candidate *ent.EnrichRun, now time.Time, lease time.Duration, claim *EnrichClaim) error {
	gid, id := candidate.GroupID, candidate.ID
	// A claim may also supersede earlier runs. Take all these locks in the
	// same order as deletion before changing the candidate.
	if tx.Client().Dialect() == dialect.Postgres {
		if err := tx.Exec(ctx, "SELECT id FROM enrich_runs WHERE group_id=$1 AND entity_id=$2 ORDER BY id FOR UPDATE", gid, *candidate.EntityID); err != nil {
			return err
		}
	}
	held, err := tx.EnrichRun.Query().Where(enrichrun.EntityID(*candidate.EntityID), enrichrun.State(batchRunning)).Exist(ctx)
	if err != nil || held {
		return err
	}
	token := uuid.New()
	n, err := tx.EnrichRun.Update().
		Where(enrichrun.ID(id), enrichrun.GroupID(gid), enrichrun.EntityID(*candidate.EntityID), enrichrun.State(runQueued), enrichrun.HasBatchWith(enrichbatch.State(batchRunning))).
		SetClaimToken(token).
		SetLeaseUntil(now.Add(lease)).
		SetState(batchRunning).
		Save(ctx)
	if err != nil || n == 0 {
		return err
	}
	db := &EnrichRepository{db: tx.Client()}
	run, err := db.Run(ctx, gid, id)
	if err != nil {
		return err
	}
	if run.StartedAt == nil {
		if err := tx.EnrichRun.UpdateOneID(id).SetStartedAt(now).Exec(ctx); err != nil {
			return err
		}
		run.StartedAt = &now
	}
	b, err := db.Batch(ctx, gid, run.BatchID)
	if err != nil {
		return err
	}
	if !b.DryRun && run.SkipReason == "" {
		for _, stage := range run.Stages {
			if stage.State == runQueued {
				if err := r.supersedeEarlier(ctx, tx, run); err != nil {
					return err
				}
				break
			}
		}
	}
	*claim = EnrichClaim{Run: run, Batch: b, Token: token}
	return nil
}

func (r *EnrichRepository) supersedeEarlier(ctx context.Context, tx *ent.Tx, run EnrichRun) error {
	ids, err := tx.EnrichRun.Query().
		Where(enrichrun.GroupID(run.GroupID), enrichrun.EntityID(*run.EntityID), enrichrun.IDNEQ(run.ID), enrichrun.CreatedAtLTE(run.CreatedAt)).
		Order(ent.Asc(enrichrun.FieldID)).
		IDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		prev, err := lockRun(ctx, tx, run.GroupID, id)
		if err != nil {
			return err
		}
		n, err := tx.EnrichQuestion.Update().Where(enrichquestion.RunID(id), enrichquestion.State("open")).SetState("superseded").Save(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if prev.State == runWaiting {
			if err := tx.EnrichRun.UpdateOne(prev).SetState("done").Exec(ctx); err != nil {
				return err
			}
		}
		if err := tx.EnrichStageRow.Update().
			Where(enrichstagerow.RunID(id), enrichstagerow.State(runWaiting)).
			SetState(string(spec.StateUnresolved)).
			SetReason("superseded").
			Exec(ctx); err != nil {
			return err
		}
		if err := r.finalizeTx(ctx, tx, run.GroupID, id); err != nil {
			return err
		}
	}
	return nil
}

// RenewRun extends a live lease held by this worker.
func (r *EnrichRepository) RenewRun(ctx context.Context, gid, id, token uuid.UUID, until time.Time) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		row, err := checkLease(ctx, tx, gid, id, token)
		if err != nil {
			return err
		}
		return tx.EnrichRun.UpdateOne(row).SetLeaseUntil(until).Exec(ctx)
	})
}

// ReleaseRun derives completion from persisted stages and honors pending answers.
func (r *EnrichRepository) ReleaseRun(ctx context.Context, gid, id, token uuid.UUID, state string) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		row, err := checkLease(ctx, tx, gid, id, token)
		if err != nil {
			return err
		}
		if row.RequeuePending {
			return requeueTx(ctx, tx, row)
		}
		if state != "failed" {
			rows, err := stageRows(ctx, tx.Client(), gid, id)
			if err != nil {
				return err
			}
			states := map[spec.Stage]spec.State{}
			state = "done"
			for _, s := range rows {
				states[spec.Stage(s.Stage)] = spec.State(s.State)
				if s.State == runWaiting {
					state = runWaiting
				}
			}
			if !spec.Settled(states) {
				return enrichInvalid("run has unsettled stages")
			}
		}
		return r.endRun(ctx, tx, row, state)
	})
}

func (r *EnrichRepository) endRun(ctx context.Context, tx *ent.Tx, row *ent.EnrichRun, state string) error {
	if err := tx.EnrichRun.UpdateOne(row).SetState(state).ClearClaimToken().ClearLeaseUntil().SetRequeuePending(false).SetFinishedAt(time.Now()).Exec(ctx); err != nil {
		return err
	}
	if err := r.finalizeTx(ctx, tx, row.GroupID, row.ID); err != nil {
		return err
	}
	return finishBatchTx(ctx, tx, row.GroupID, row.BatchID)
}

func requeueTx(ctx context.Context, tx *ent.Tx, row *ent.EnrichRun) error {
	n, err := tx.EnrichBatch.Update().Where(enrichbatch.ID(row.BatchID), enrichbatch.StateNEQ(batchCancelled)).ClearFinishedAt().Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return enrichInvalid("batch cancelled")
	}
	if err := tx.EnrichBatch.Update().Where(enrichbatch.ID(row.BatchID), enrichbatch.State(batchFinished)).SetState(batchRunning).Exec(ctx); err != nil {
		return err
	}
	if err := tx.EnrichStageRow.Update().
		Where(enrichstagerow.RunID(row.ID), enrichstagerow.Or(enrichstagerow.Stage(string(spec.StageVerify)), enrichstagerow.And(enrichstagerow.State(string(spec.StateBlocked)), enrichstagerow.ReasonHasPrefix("waiting:")))).
		SetState(runQueued).
		SetReason("").
		SetApplied(false).
		Exec(ctx); err != nil {
		return err
	}
	return tx.EnrichRun.UpdateOne(row).SetState(runQueued).ClearFinishedAt().ClearLeaseUntil().ClearClaimToken().SetRequeuePending(false).Exec(ctx)
}

// RequeueRun reopens a waiting run or defers requeue until the worker releases it.
func (r *EnrichRepository) RequeueRun(ctx context.Context, gid, id uuid.UUID) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		row, err := lockRun(ctx, tx, gid, id)
		if err != nil {
			return err
		}
		if row.State == batchRunning {
			return tx.EnrichRun.UpdateOne(row).SetRequeuePending(true).Exec(ctx)
		}
		if row.State != runWaiting {
			return enrichInvalid("run is not waiting")
		}
		return requeueTx(ctx, tx, row)
	})
}

// Cancel locks all runs before the batch, in the same order as item deletion.
func (r *EnrichRepository) Cancel(ctx context.Context, gid, id uuid.UUID, reason string) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		if tx.Client().Dialect() == dialect.Postgres {
			if err := tx.Exec(ctx, "SELECT id FROM enrich_runs WHERE group_id=$1 AND batch_id=$2 ORDER BY id FOR UPDATE", gid, id); err != nil {
				return err
			}
		}
		if err := tx.EnrichBatch.UpdateOneID(id).Where(enrichbatch.GroupID(gid)).SetState(batchCancelled).SetPauseReason(reason).Exec(ctx); err != nil {
			return err
		}
		rows, err := tx.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.BatchID(id), enrichrun.StateIn(runQueued, runWaiting, batchRunning)).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := r.cancelRun(ctx, tx, row); err != nil {
				return err
			}
		}
		return finishBatchTx(ctx, tx, gid, id)
	})
}

func (r *EnrichRepository) cancelRun(ctx context.Context, tx *ent.Tx, row *ent.EnrichRun) error {
	if err := tx.EnrichQuestion.Update().Where(enrichquestion.RunID(row.ID), enrichquestion.State("open")).SetState("superseded").Exec(ctx); err != nil {
		return err
	}
	if err := tx.EnrichAttempt.Update().
		Where(enrichattempt.RunID(row.ID), enrichattempt.State(batchRunning)).
		SetState(batchCancelled).
		SetFinishedAt(time.Now()).
		Exec(ctx); err != nil {
		return err
	}
	if err := tx.EnrichStageRow.Update().
		Where(enrichstagerow.RunID(row.ID), enrichstagerow.StateIn(batchRunning, runWaiting, runQueued)).
		SetState(string(spec.StateBlocked)).
		SetReason(batchCancelled).
		Exec(ctx); err != nil {
		return err
	}
	return r.endRun(ctx, tx, row, batchCancelled)
}

// ReapRuns recovers expired workers and accounts for abandoned reservations.
func (r *EnrichRepository) ReapRuns(ctx context.Context, now time.Time) (int, error) {
	err := r.transact(ctx, func(tx *ent.Tx) error {
		if _, err := tx.EnrichProductCache.Delete().Where(enrichproductcache.UpdatedAtLT(now.Add(-productCacheLifetime))).Exec(ctx); err != nil {
			return err
		}
		return tx.Exec(ctx, "UPDATE enrich_reservations SET settled_micros=reserved_micros, cost_known=false, reaped=true, updated_at=$1 WHERE settled_micros IS NULL AND created_at<$2", now, now.Add(-15*time.Minute))
	})
	if err != nil {
		return 0, err
	}
	rows, err := r.db.EnrichRun.Query().Where(enrichrun.State(batchRunning), enrichrun.LeaseUntilLTE(now)).All(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, row := range rows {
		err := r.transact(ctx, func(tx *ent.Tx) error {
			current, err := lockRun(ctx, tx, row.GroupID, row.ID)
			if err != nil {
				return err
			}
			if current.State != batchRunning || current.LeaseUntil == nil || current.LeaseUntil.After(now) {
				return nil
			}
			if err := r.reapRun(ctx, tx, current, now); err != nil {
				return err
			}
			n++
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (r *EnrichRepository) reapRun(ctx context.Context, tx *ent.Tx, row *ent.EnrichRun, now time.Time) error {
	b, err := tx.EnrichBatch.Get(ctx, row.BatchID)
	if err != nil {
		return err
	}
	if b.State == batchCancelled {
		return r.cancelRun(ctx, tx, row)
	}
	if err := tx.EnrichAttempt.Update().Where(enrichattempt.RunID(row.ID), enrichattempt.State(batchRunning)).SetState("interrupted").SetFinishedAt(now).Exec(ctx); err != nil {
		return err
	}
	if err := tx.EnrichStageRow.Update().Where(enrichstagerow.RunID(row.ID), enrichstagerow.State(batchRunning)).SetState(runQueued).Exec(ctx); err != nil {
		return err
	}
	if row.RequeuePending {
		return requeueTx(ctx, tx, row)
	}
	return tx.EnrichRun.UpdateOne(row).SetState(runQueued).ClearLeaseUntil().ClearClaimToken().Exec(ctx)
}

// PauseClaim atomically fences a worker-initiated pause and interrupts all
// active claims. A resume can never revive one of the interrupted tokens.
func (r *EnrichRepository) PauseClaim(ctx context.Context, c EnrichClaim, reason string) error {
	return r.pause(ctx, c.Batch.GroupID, c.Batch.ID, &c, reason)
}

func (r *EnrichRepository) pause(ctx context.Context, gid, id uuid.UUID, c *EnrichClaim, reason string) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		if tx.Client().Dialect() == dialect.Postgres {
			if err := tx.Exec(ctx, "SELECT id FROM enrich_runs WHERE group_id=$1 AND batch_id=$2 ORDER BY id FOR UPDATE", gid, id); err != nil {
				return err
			}
		}
		if c != nil {
			row, err := checkLease(ctx, tx, gid, c.Run.ID, c.Token)
			if err != nil {
				return err
			}
			if row.BatchID != id {
				return ErrLeaseLost
			}
		}
		n, err := tx.EnrichBatch.Update().Where(enrichbatch.GroupID(gid), enrichbatch.ID(id), enrichbatch.StateIn(batchRunning, batchPaused)).SetState(batchPaused).SetPauseReason(reason).Save(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return enrichInvalid("batch is not active")
		}
		runs, err := tx.EnrichRun.Query().Where(enrichrun.BatchID(id), enrichrun.State(batchRunning)).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range runs {
			if err := r.reapRun(ctx, tx, row, time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
}
