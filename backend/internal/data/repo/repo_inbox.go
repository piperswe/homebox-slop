package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/inboxdismissal"
)

// InboxRepository stores a member's dismissed source IDs.
type InboxRepository struct{ db *ent.Client }

// Dismissed returns the source IDs hidden by one member of this collection.
func (r *InboxRepository) Dismissed(ctx context.Context, gid, uid uuid.UUID) (map[string]bool, error) {
	ids, err := r.db.InboxDismissal.Query().Where(inboxdismissal.GroupID(gid), inboxdismissal.DismissedBy(uid)).Select(inboxdismissal.FieldEntryID).Strings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Dismiss records the member’s choice once, including across concurrent requests.
func (r *InboxRepository) Dismiss(ctx context.Context, gid, uid uuid.UUID, id string) error {
	err := r.db.InboxDismissal.Create().SetGroupID(gid).SetDismissedBy(uid).SetEntryID(id).Exec(ctx)
	if ent.IsConstraintError(err) {
		// A simultaneous dismissal by the same member is already effective.
		exists, checkErr := r.db.InboxDismissal.Query().Where(inboxdismissal.GroupID(gid), inboxdismissal.DismissedBy(uid), inboxdismissal.EntryID(id)).Exist(ctx)
		if checkErr == nil && exists {
			return nil
		}
	}
	return err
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
