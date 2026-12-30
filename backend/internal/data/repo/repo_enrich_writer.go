package repo

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichattempt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichmemory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
)

// QuestionRun resolves the lock target. ApplyUser locks and rechecks the
// question under that run before using any of its content.
func (r *EnrichRepository) QuestionRun(ctx context.Context, gid, id uuid.UUID) (uuid.UUID, error) {
	q, err := r.db.EnrichQuestion.Query().Where(enrichquestion.GroupID(gid), enrichquestion.ID(id)).Select(enrichquestion.FieldRunID).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return q.RunID, nil
}

// Run reads stage decisions in the current transaction.
func (w *EnrichWrite) Run() (EnrichRun, error) {
	return NewEnrichRepository(w.tx.Client()).Run(w.ctx, w.run.GroupID, w.run.ID)
}

// Settings reads the current collection policy before a proposed edit.
func (w *EnrichWrite) Settings() (EnrichSettings, error) {
	return NewEnrichRepository(w.tx.Client()).Settings(w.ctx, w.run.GroupID)
}

// HasRun checks local provenance before replacing a previous enrichment.
func (w *EnrichWrite) HasRun(id uuid.UUID) (bool, error) {
	return w.tx.EnrichRun.Query().Where(enrichrun.GroupID(w.run.GroupID), enrichrun.EntityID(*w.run.EntityID), enrichrun.ID(id)).Exist(w.ctx)
}

// HasTag validates a tag in this collection, including in simulations.
func (w *EnrichWrite) HasTag(id uuid.UUID) (bool, error) {
	return w.tx.Tag.Query().Where(tag.ID(id), tag.HasGroupWith(group.ID(w.run.GroupID))).Exist(w.ctx)
}

// OpenQuestions reports whether the stage must still wait for a member.
func (w *EnrichWrite) OpenQuestions(stage string) (bool, error) {
	return w.tx.EnrichQuestion.Query().Where(enrichquestion.RunID(w.run.ID), enrichquestion.Stage(stage), enrichquestion.State("open")).Exist(w.ctx)
}

// History includes all actors in the run, oldest first.
func (w *EnrichWrite) History() ([]ItemChange, error) {
	return (&ItemHistoryRepository{db: w.tx.Client()}).ByRun(w.ctx, w.run.GroupID, w.run.ID)
}

// ForgetRun invalidates only memory still pointing at this run's attempts.
func (w *EnrichWrite) ForgetRun() error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	ids, err := w.tx.EnrichAttempt.Query().Where(enrichattempt.RunID(w.run.ID)).IDs(w.ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = w.tx.EnrichMemory.Delete().Where(enrichmemory.GroupID(w.run.GroupID), enrichmemory.EntityID(*w.run.EntityID), enrichmemory.AttemptIDIn(ids...)).Exec(w.ctx)
	return err
}

// RestoreMarketValue restores all three parts of one history value together.
func (w *EnrichWrite) RestoreMarketValue(raw json.RawMessage) error {
	if !w.user {
		return enrichInvalid("undo requires a member")
	}
	var old struct{ Value, Date, Justification string }
	if err := json.Unmarshal(raw, &old); err != nil {
		return err
	}
	u := w.tx.Entity.UpdateOneID(*w.run.EntityID).SetEstimatedMarketValueJustification(old.Justification)
	if old.Value == "" {
		u.ClearEstimatedMarketValue()
	} else {
		value, err := strconv.ParseFloat(old.Value, 64)
		if err != nil {
			return err
		}
		u.SetEstimatedMarketValue(value)
	}
	if old.Date == "" {
		u.ClearEstimatedMarketValueDate()
	} else {
		day, err := time.Parse(time.DateOnly, old.Date)
		if err != nil {
			return err
		}
		u.SetEstimatedMarketValueDate(day)
	}
	w.dirty = true
	return u.Exec(w.ctx)
}

// OpenQuestionCount counts live questions under the same run lock as Verify.
func (w *EnrichWrite) OpenQuestionCount() (int, error) {
	return w.tx.EnrichQuestion.Query().Where(enrichquestion.RunID(w.run.ID), enrichquestion.State("open")).Count(w.ctx)
}
