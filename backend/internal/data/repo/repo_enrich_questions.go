package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichattempt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// EnrichQuestion is a proposal and the current value it was evaluated against.
type EnrichQuestion struct {
	ID         uuid.UUID         `json:"ID"`
	RunID      uuid.UUID         `json:"RunID"`
	AttemptID  uuid.UUID         `json:"AttemptID"`
	EntityID   uuid.UUID         `json:"EntityID"`
	EntityName string            `json:"EntityName"`
	Stage      string            `json:"Stage"`
	Key        string            `json:"Key"`
	Prompt     string            `json:"Prompt"`
	Subject    string            `json:"Subject"`
	Kind       spec.QuestionKind `json:"Kind"`
	Current    json.RawMessage   `json:"Current"    extensions:"x-nullable" swaggertype:"object"`
	Proposed   json.RawMessage   `json:"Proposed"   extensions:"x-nullable" swaggertype:"object"`
	Change     json.RawMessage   `json:"Change"     extensions:"x-nullable" swaggertype:"object"`
	Evidence   json.RawMessage   `json:"Evidence"   extensions:"x-nullable" swaggertype:"array,object"`
	Choices    json.RawMessage   `json:"Choices"    extensions:"x-nullable" swaggertype:"array,object"`
	State      string            `json:"State"`
	Answer     string            `json:"Answer"`
	Note       string            `json:"Note"`
	CreatedAt  time.Time         `json:"CreatedAt"`
	AnsweredAt *time.Time        `json:"AnsweredAt" extensions:"x-nullable"`
	AnsweredBy *uuid.UUID        `json:"AnsweredBy" extensions:"x-nullable"`
}

// EnrichQuestionFilter narrows a collection's question list.
type EnrichQuestionFilter struct {
	State             string
	BatchID, EntityID *uuid.UUID
	Key               string
}

// AnswerInput records the chosen action and optional member justification.
type AnswerInput struct{ Choice, Note string }

func questionView(q *ent.EnrichQuestion) EnrichQuestion {
	out := EnrichQuestion{
		ID:         q.ID,
		RunID:      q.RunID,
		AttemptID:  q.AttemptID,
		EntityID:   q.EntityID,
		Stage:      q.Stage,
		Key:        q.Key,
		Prompt:     q.Prompt,
		Subject:    q.Subject,
		Kind:       spec.QuestionKind(q.Kind),
		Current:    rawJSON(q.CurrentValue),
		Proposed:   rawJSON(q.ProposedValue),
		Change:     rawJSON(q.Change),
		Evidence:   rawJSON(q.Evidence),
		Choices:    rawJSON(q.Choices),
		State:      q.State,
		Answer:     q.Answer,
		Note:       q.Note,
		CreatedAt:  q.CreatedAt,
		AnsweredAt: q.AnsweredAt,
		AnsweredBy: q.AnsweredBy,
	}
	if q.Edges.Run != nil {
		out.EntityName = q.Edges.Run.EntityName
	}
	return out
}

// Questions lists matching questions in creation order.
func (r *EnrichRepository) Questions(ctx context.Context, gid uuid.UUID, f EnrichQuestionFilter) ([]EnrichQuestion, error) {
	q := r.db.EnrichQuestion.Query().Where(enrichquestion.GroupID(gid)).WithRun()
	if f.State != "" {
		q.Where(enrichquestion.State(f.State))
	}
	if f.Key != "" {
		q.Where(enrichquestion.Key(f.Key))
	}
	if f.EntityID != nil {
		q.Where(enrichquestion.EntityID(*f.EntityID))
	}
	if f.BatchID != nil {
		q.Where(enrichquestion.HasRunWith(enrichrun.BatchID(*f.BatchID)))
	}
	rows, err := q.Order(ent.Asc(enrichquestion.FieldCreatedAt, enrichquestion.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EnrichQuestion, 0, len(rows))
	for _, row := range rows {
		out = append(out, questionView(row))
	}
	return out, nil
}

// AskQuestion stores a server-classified proposal once per run and subject.
func (r *EnrichRepository) AskQuestion(ctx context.Context, gid, id, token uuid.UUID, q EnrichQuestion) (EnrichQuestion, error) {
	var result EnrichQuestion
	err := r.Apply(ctx, gid, id, token, func(w *EnrichWrite) error { var err error; result, err = w.AskQuestion(q); return err })
	return result, err
}

// AskQuestion stores a server-classified proposal once per run and subject.
func (w *EnrichWrite) AskQuestion(q EnrichQuestion) (EnrichQuestion, error) {
	if !q.Kind.Valid() || strings.TrimSpace(q.Subject) == "" {
		return EnrichQuestion{}, enrichInvalid("invalid question")
	}
	if err := w.checkWrite(); err != nil {
		return EnrichQuestion{}, err
	}
	if _, err := w.tx.EnrichAttempt.Query().Where(enrichattempt.ID(q.AttemptID), enrichattempt.RunID(w.run.ID), enrichattempt.Stage(q.Stage)).Only(w.ctx); err != nil {
		return EnrichQuestion{}, err
	}
	key := questionKey(q.Kind, q.Subject)
	if q.Kind == spec.QuestionProfile {
		key = questionKey(q.Kind, q.Subject+":"+string(q.Change))
		if _, err := w.tx.EnrichQuestion.Update().Where(enrichquestion.RunID(w.run.ID), enrichquestion.Subject(q.Subject), enrichquestion.State("open"), enrichquestion.KeyNEQ(key)).SetState("superseded").Save(w.ctx); err != nil {
			return EnrichQuestion{}, err
		}
	}
	existing, err := w.tx.EnrichQuestion.Query().Where(enrichquestion.RunID(w.run.ID), enrichquestion.Key(key)).Only(w.ctx)
	if err == nil {
		return questionView(existing), nil
	}
	if !ent.IsNotFound(err) {
		return EnrichQuestion{}, err
	}
	row, err := w.tx.EnrichQuestion.Create().
		SetGroupID(w.run.GroupID).
		SetRunID(w.run.ID).
		SetEntityID(*w.run.EntityID).
		SetAttemptID(q.AttemptID).
		SetStage(q.Stage).
		SetKind(string(q.Kind)).
		SetSubject(q.Subject).
		SetKey(key).
		SetPrompt(q.Prompt).
		SetCurrentValue(string(rawJSON(string(q.Current)))).
		SetProposedValue(string(rawJSON(string(q.Proposed)))).
		SetChange(string(rawJSON(string(q.Change)))).
		SetEvidence(string(rawJSON(string(q.Evidence)))).
		SetChoices(string(rawJSON(string(q.Choices)))).
		Save(w.ctx)
	if err != nil {
		return EnrichQuestion{}, err
	}
	row.Edges.Run = w.run
	return questionView(row), nil
}

// Question locks a proposal before an answer reads the current item.
func (w *EnrichWrite) Question(id uuid.UUID) (EnrichQuestion, error) {
	if w.tx.Client().Dialect() == dialect.Postgres {
		if err := w.tx.Exec(w.ctx, "SELECT id FROM enrich_questions WHERE id=$1 AND run_id=$2 FOR UPDATE", id, w.run.ID); err != nil {
			return EnrichQuestion{}, err
		}
	}
	q, err := w.tx.EnrichQuestion.Query().Where(enrichquestion.ID(id), enrichquestion.RunID(w.run.ID)).Only(w.ctx)
	if err != nil {
		return EnrichQuestion{}, err
	}
	q.Edges.Run = w.run
	return questionView(q), nil
}

// Supersede retires an open proposal that can no longer be answered.
func (w *EnrichWrite) Supersede(id uuid.UUID) error {
	return w.tx.EnrichQuestion.UpdateOneID(id).Where(enrichquestion.RunID(w.run.ID), enrichquestion.State("open")).SetState("superseded").Exec(w.ctx)
}

// Answer records the first answer and returns it on subsequent calls.
func (w *EnrichWrite) Answer(id, uid uuid.UUID, in AnswerInput, now time.Time) (EnrichQuestion, error) {
	if !w.user {
		return EnrichQuestion{}, enrichInvalid("answer requires a member")
	}
	q, err := w.Question(id)
	if err != nil || q.State == "answered" {
		return q, err
	}
	if q.State != "open" || in.Choice == "" || utf8.RuneCountInString(in.Note) > 500 || q.Kind == spec.QuestionValueNote && strings.TrimSpace(in.Note) == "" {
		return EnrichQuestion{}, enrichInvalid("invalid answer")
	}
	row, err := w.tx.EnrichQuestion.UpdateOneID(id).SetState("answered").SetAnswer(in.Choice).SetNote(in.Note).SetAnsweredBy(uid).SetAnsweredAt(now).Save(w.ctx)
	if err != nil {
		return EnrichQuestion{}, err
	}
	row.Edges.Run = w.run
	return questionView(row), nil
}

// CloseQuestion closes a question that needs no accompanying item edit.
func (r *EnrichRepository) CloseQuestion(ctx context.Context, gid, id, uid uuid.UUID, answer string, now time.Time) (EnrichQuestion, error) {
	q, err := r.db.EnrichQuestion.Query().Where(enrichquestion.GroupID(gid), enrichquestion.ID(id)).Only(ctx)
	if err != nil {
		return EnrichQuestion{}, err
	}
	var out EnrichQuestion
	err = r.ApplyUser(ctx, gid, q.RunID, func(w *EnrichWrite) error {
		var err error
		out, err = w.Answer(id, uid, AnswerInput{Choice: answer}, now)
		return err
	})
	return out, err
}

// maxQuestionKey is the key column's size in bytes.
const maxQuestionKey = 160

// questionKey names a question within its run. A subject too long for the
// column, such as a custom field with a long name, is replaced by its digest;
// the subject itself is stored whole beside it.
func questionKey(kind spec.QuestionKind, subject string) string {
	key := string(kind) + ":" + subject
	if len(key) <= maxQuestionKey {
		return key
	}
	sum := sha256.Sum256([]byte(subject))
	return string(kind) + ":sha256:" + hex.EncodeToString(sum[:])
}
