package repo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/inboxdismissal"
)

// InboxRepository stores a collection's dismissed source IDs.
type InboxRepository struct{ db *ent.Client }

// Dismissed returns the source IDs hidden for every member of this collection.
func (r *InboxRepository) Dismissed(ctx context.Context, gid uuid.UUID, now time.Time) (map[string]bool, error) {
	ids, err := r.db.InboxDismissal.Query().Where(inboxdismissal.GroupID(gid), inboxdismissal.Or(inboxdismissal.UntilIsNil(), inboxdismissal.UntilGT(now.UTC()))).Select(inboxdismissal.FieldEntryID).Strings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ErrInboxStale indicates that a conditional Inbox write lost its precondition.
var ErrInboxStale = errors.New("inbox entry no longer available")

// Hide rechecks the source under the storage lock. Both dialects accept numbered
// parameters and the same conditional conflict clause. A concurrent hide wins.
func (r *InboxRepository) Hide(ctx context.Context, gid, uid uuid.UUID, id string, until *time.Time, now time.Time, check func(*InboxRepository) error) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if check != nil {
		if err := check(&InboxRepository{db: tx.Client()}); err != nil {
			return err
		}
	}
	var expiry any
	if until != nil {
		expiry = until.UTC()
	}
	result, err := tx.ExecResult(ctx, `INSERT INTO inbox_dismissals (id,created_at,updated_at,group_id,dismissed_by,entry_id,until)
 VALUES ($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(group_id,entry_id) DO UPDATE SET dismissed_by=excluded.dismissed_by,until=excluded.until,updated_at=excluded.updated_at
 WHERE inbox_dismissals.until <= excluded.updated_at`, uuid.New(), now.UTC(), now.UTC(), gid, uid, id, expiry)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrInboxStale
	}
	return tx.Commit()
}

// FailedRuns reads only the fields needed for failure notices. Decisions,
// transcripts and observed identifiers never enter the Inbox.
func (r *InboxRepository) FailedRuns(ctx context.Context, gid uuid.UUID) ([]EnrichRun, error) {
	runs, err := r.db.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.State("failed"), enrichrun.EntityIDNotNil()).
		Select(enrichrun.FieldID, enrichrun.FieldEntityID, enrichrun.FieldEntityName, enrichrun.FieldCreatedAt, enrichrun.FieldFinishedAt).All(ctx)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	rows, err := r.db.EnrichStageRow.Query().Where(enrichstagerow.GroupID(gid), enrichstagerow.HasRunWith(enrichrun.GroupID(gid), enrichrun.State("failed"), enrichrun.EntityIDNotNil()), enrichstagerow.StateIn("running", "retry", "failed")).
		Select(enrichstagerow.FieldRunID, enrichstagerow.FieldStage, enrichstagerow.FieldReason, enrichstagerow.FieldState).Order(ent.Asc(enrichstagerow.FieldStage)).All(ctx)
	if err != nil {
		return nil, err
	}
	stages := make(map[uuid.UUID][]EnrichStageRow)
	for _, row := range rows {
		stages[row.RunID] = append(stages[row.RunID], EnrichStageRow{Stage: row.Stage, Reason: row.Reason, State: row.State})
	}
	out := make([]EnrichRun, 0, len(runs))
	for _, run := range runs {
		out = append(out, EnrichRun{ID: run.ID, EntityID: run.EntityID, EntityName: run.EntityName, CreatedAt: run.CreatedAt, FinishedAt: run.FinishedAt, Stages: stages[run.ID]})
	}
	return out, nil
}
