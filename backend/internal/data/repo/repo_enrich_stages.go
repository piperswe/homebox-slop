package repo

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichattempt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichmemory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichsecret"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichtranscriptevent"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// EnrichStageUpdate contains the result and writer decision to persist together.
type EnrichStageUpdate struct {
	State, Reason, Level, Fingerprint string
	Result, Decision                  json.RawMessage
	Applied                           bool
}

// EnrichAttemptFinish records the metrics and disposition of a single attempt.
type EnrichAttemptFinish struct {
	State, Reason, Error      string
	Turns                     int
	Input, Output, CostMicros int64
	CostKnown                 bool
}

// EnrichAttempt is a transcript-free summary of a stage attempt.
type EnrichAttempt struct {
	ID         uuid.UUID  `json:"ID"`
	RunID      uuid.UUID  `json:"RunID"`
	Stage      string     `json:"Stage"`
	Profile    string     `json:"Profile"`
	State      string     `json:"State"`
	Reason     string     `json:"Reason"`
	Error      string     `json:"Error"`
	Escalated  bool       `json:"Escalated"`
	CostKnown  bool       `json:"CostKnown"`
	Turns      int        `json:"Turns"`
	Input      int64      `json:"Input"`
	Output     int64      `json:"Output"`
	CostMicros int64      `json:"CostMicros"`
	StartedAt  time.Time  `json:"StartedAt"`
	FinishedAt *time.Time `json:"FinishedAt" extensions:"x-nullable"`
}

// EnrichTranscriptEvent stores one ordered payload and the restrictions on reading it.
type EnrichTranscriptEvent struct {
	Kind       string          `json:"Kind"`
	Payload    json.RawMessage `json:"Payload"    extensions:"x-nullable" swaggertype:"object"`
	Restricted bool            `json:"Restricted"`
	Size       int             `json:"Size"`
	Position   int             `json:"Position"`
	CreatedAt  time.Time       `json:"CreatedAt"`
}

// EnrichMemory restores an evaluated stage. Secrets are only for building the guard.
type EnrichMemory struct {
	Stage, State, Reason, Fingerprint string
	AttemptID                         *uuid.UUID
	Output                            json.RawMessage
	Secrets                           []byte `json:"-"`
}

// DeleteSecret removes a sealed source credential from one collection.
func (r *EnrichRepository) DeleteSecret(ctx context.Context, gid uuid.UUID, name string) error {
	_, err := r.db.EnrichSecret.Delete().Where(enrichsecret.GroupID(gid), enrichsecret.Name(name)).Exec(ctx)
	return err
}

// SaveStage records a stage result and its application marker.
func (w *EnrichWrite) SaveStage(stage string, u EnrichStageUpdate) error {
	state := spec.State(u.State)
	if !spec.Terminal(state) && state != spec.StateWaiting && state != spec.StateBlocked && state != spec.StateRunning && state != spec.StateQueued {
		return enrichInvalid("unknown stage state")
	}
	update := w.tx.EnrichStageRow.Update().
		Where(enrichstagerow.RunID(w.run.ID), enrichstagerow.Stage(stage)).
		SetState(u.State).
		SetReason(u.Reason).
		SetLevel(u.Level).
		SetFingerprint(u.Fingerprint).
		SetApplied(u.Applied)
	if u.Decision != nil {
		var decision spec.Decision
		if err := json.Unmarshal(u.Decision, &decision); err != nil {
			return err
		}
		update.SetDecision(string(u.Decision))
	}
	if u.Result != nil {
		if !json.Valid(u.Result) {
			return enrichInvalid("invalid stage result")
		}
		update.SetResult(string(u.Result))
	}
	n, err := update.Save(w.ctx)
	if err == nil && n != 1 {
		return &ent.NotFoundError{}
	}
	return err
}

// SaveStage records a stage result and its application marker.
func (r *EnrichRepository) SaveStage(ctx context.Context, gid, id, token uuid.UUID, stage string, u EnrichStageUpdate) error {
	return r.Apply(ctx, gid, id, token, func(w *EnrichWrite) error { return w.SaveStage(stage, u) })
}

// StartAttempt records the selected profile and increments the stage attempt number.
func (r *EnrichRepository) StartAttempt(ctx context.Context, gid, id, token uuid.UUID, stage, profile string, escalated bool, now time.Time) (uuid.UUID, error) {
	var aid uuid.UUID
	err := r.transact(ctx, func(tx *ent.Tx) error {
		row, err := checkLease(ctx, tx, gid, id, token)
		if err != nil {
			return err
		}
		n, err := tx.EnrichStageRow.Update().Where(enrichstagerow.RunID(id), enrichstagerow.Stage(stage)).SetState(batchRunning).AddAttempts(1).Save(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return &ent.NotFoundError{}
		}
		a, err := tx.EnrichAttempt.Create().
			SetGroupID(gid).
			SetRunID(id).
			SetEntityID(*row.EntityID).
			SetStage(stage).
			SetProfile(profile).
			SetEscalated(escalated).
			SetStartedAt(now).
			Save(ctx)
		if err != nil {
			return err
		}
		aid = a.ID
		return nil
	})
	return aid, err
}

// FinishAttempt closes a running attempt, retaining its transcript.
func (r *EnrichRepository) FinishAttempt(ctx context.Context, gid, id, token, aid uuid.UUID, f EnrichAttemptFinish, now time.Time) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		if _, err := checkLease(ctx, tx, gid, id, token); err != nil {
			return err
		}
		return tx.EnrichAttempt.UpdateOneID(aid).
			Where(enrichattempt.GroupID(gid), enrichattempt.RunID(id), enrichattempt.State(batchRunning)).
			SetState(f.State).
			SetReason(f.Reason).
			SetError(f.Error).
			SetTurns(f.Turns).
			SetInputTokens(f.Input).
			SetOutputTokens(f.Output).
			SetCostMicros(f.CostMicros).
			SetCostKnown(f.CostKnown).
			SetFinishedAt(now).
			Exec(ctx)
	})
}

// Attempts returns the attempts of a run in chronological order.
func (r *EnrichRepository) Attempts(ctx context.Context, gid, id uuid.UUID) ([]EnrichAttempt, error) {
	rows, err := r.db.EnrichAttempt.Query().
		Where(enrichattempt.GroupID(gid), enrichattempt.RunID(id)).
		Order(ent.Asc(enrichattempt.FieldCreatedAt, enrichattempt.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EnrichAttempt, 0, len(rows))
	for _, a := range rows {
		v := EnrichAttempt{
			ID:         a.ID,
			RunID:      a.RunID,
			Stage:      a.Stage,
			Profile:    a.Profile,
			Escalated:  a.Escalated,
			State:      a.State,
			Reason:     a.Reason,
			Error:      a.Error,
			Turns:      a.Turns,
			Input:      a.InputTokens,
			Output:     a.OutputTokens,
			CostMicros: a.CostMicros,
			CostKnown:  a.CostKnown,
			FinishedAt: a.FinishedAt,
		}
		if a.StartedAt != nil {
			v.StartedAt = *a.StartedAt
		}
		out = append(out, v)
	}
	return out, nil
}

// AppendTranscript appends one event immediately under the run lock.
func (r *EnrichRepository) AppendTranscript(ctx context.Context, gid, id, token, aid uuid.UUID, event EnrichTranscriptEvent) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		if _, err := checkLease(ctx, tx, gid, id, token); err != nil {
			return err
		}
		if _, err := tx.EnrichAttempt.Query().
			Where(enrichattempt.GroupID(gid), enrichattempt.RunID(id), enrichattempt.ID(aid), enrichattempt.State(batchRunning)).
			Only(ctx); err != nil {
			return err
		}
		pos, err := tx.EnrichTranscriptEvent.Query().Where(enrichtranscriptevent.AttemptID(aid)).Count(ctx)
		if err != nil {
			return err
		}
		if !json.Valid(event.Payload) {
			return enrichInvalid("invalid transcript event")
		}
		if event.Size == 0 {
			event.Size = len(event.Payload)
		}
		return tx.EnrichTranscriptEvent.Create().
			SetGroupID(gid).
			SetAttemptID(aid).
			SetPosition(pos).
			SetPayload(string(event.Payload)).
			SetSize(event.Size).
			SetKind(event.Kind).
			SetRestricted(event.Restricted).
			Exec(ctx)
	})
}

// Transcript returns ordered events for an attempt in this collection.
func (r *EnrichRepository) Transcript(ctx context.Context, gid, aid uuid.UUID) ([]EnrichTranscriptEvent, error) {
	return r.VisibleTranscript(ctx, gid, aid, true)
}

// VisibleTranscript excludes cable attempts for callers without cable access.
func (r *EnrichRepository) VisibleTranscript(ctx context.Context, gid, aid uuid.UUID, cables bool) ([]EnrichTranscriptEvent, error) {
	q := r.db.EnrichAttempt.Query().Where(enrichattempt.GroupID(gid), enrichattempt.ID(aid))
	if !cables {
		q.Where(enrichattempt.StageNEQ(string(spec.StageCable)))
	}
	if _, err := q.Only(ctx); err != nil {
		return nil, err
	}
	rows, err := r.db.EnrichTranscriptEvent.Query().
		Where(enrichtranscriptevent.GroupID(gid), enrichtranscriptevent.AttemptID(aid)).
		Order(ent.Asc(enrichtranscriptevent.FieldPosition)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EnrichTranscriptEvent, 0, len(rows))
	for _, a := range rows {
		out = append(out, EnrichTranscriptEvent{
			Kind:       a.Kind,
			Payload:    json.RawMessage(a.Payload),
			Restricted: a.Restricted,
			Size:       a.Size,
			Position:   a.Position,
			CreatedAt:  a.CreatedAt,
		})
	}
	return out, nil
}

// Memory reads the remembered results of one item.
func (r *EnrichRepository) Memory(ctx context.Context, gid, entityID uuid.UUID) (map[string]EnrichMemory, error) {
	rows, err := r.db.EnrichMemory.Query().Where(enrichmemory.GroupID(gid), enrichmemory.EntityID(entityID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]EnrichMemory{}
	for _, m := range rows {
		out[m.Stage] = EnrichMemory{
			Stage:       m.Stage,
			State:       m.State,
			Reason:      m.Reason,
			Fingerprint: m.Fingerprint,
			AttemptID:   m.AttemptID,
			Output:      json.RawMessage(m.Output),
			Secrets:     m.Secrets,
		}
	}
	return out, nil
}

// Remember replaces the remembered result of a stage for the run's item.
func (r *EnrichRepository) Remember(ctx context.Context, gid, id, token uuid.UUID, m EnrichMemory) error {
	return r.Apply(ctx, gid, id, token, func(w *EnrichWrite) error { return w.Remember(m) })
}

// Forget invalidates one stage's remembered result.
func (w *EnrichWrite) Forget(stage string) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	_, err := w.tx.EnrichMemory.Delete().Where(enrichmemory.GroupID(w.run.GroupID), enrichmemory.EntityID(*w.run.EntityID), enrichmemory.Stage(stage)).Exec(w.ctx)
	return err
}

// Remember replaces the remembered result of a stage for the run's item.
func (w *EnrichWrite) Remember(m EnrichMemory) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	if m.AttemptID == nil {
		return enrichInvalid("memory requires an attempt")
	}
	if _, err := w.tx.EnrichAttempt.Query().Where(enrichattempt.ID(*m.AttemptID), enrichattempt.RunID(w.run.ID), enrichattempt.Stage(m.Stage)).Only(w.ctx); err != nil {
		return err
	}
	if len(m.Secrets) > 0 && m.Stage != string(spec.StageIdentify) {
		return enrichInvalid("observations belong to Identify")
	}
	gid, id := w.run.GroupID, *w.run.EntityID
	row, err := w.tx.EnrichMemory.Query().Where(enrichmemory.GroupID(gid), enrichmemory.EntityID(id), enrichmemory.Stage(m.Stage)).Only(w.ctx)
	if ent.IsNotFound(err) {
		return w.tx.EnrichMemory.Create().
			SetGroupID(gid).
			SetEntityID(id).
			SetStage(m.Stage).
			SetAttemptID(*m.AttemptID).
			SetState(m.State).
			SetReason(m.Reason).
			SetFingerprint(m.Fingerprint).
			SetOutput(string(rawJSON(string(m.Output)))).
			SetSecrets(m.Secrets).
			Exec(w.ctx)
	}
	if err != nil {
		return err
	}
	u := w.tx.EnrichMemory.UpdateOne(row).
		SetAttemptID(*m.AttemptID).
		SetState(m.State).
		SetReason(m.Reason).
		SetFingerprint(m.Fingerprint).
		SetOutput(string(rawJSON(string(m.Output))))
	if m.Secrets != nil {
		u.SetSecrets(m.Secrets)
	}
	return u.Exec(w.ctx)
}
