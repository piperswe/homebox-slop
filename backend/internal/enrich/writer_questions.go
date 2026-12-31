package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const applyChoice = "apply"

func subject(c Change) string {
	if c.Ref != uuid.Nil {
		return c.Field + ":" + c.Ref.String()
	}
	return c.Field
}

func wording(kind QuestionKind) (string, []Choice) {
	replace := []Choice{{applyChoice, "Apply"}, {"keep", "Keep current value"}}
	switch kind {
	case spec.QuestionProfile:
		return "Apply these profile changes?", replace
	case spec.QuestionValueNote:
		return "Explain your decision.", []Choice{{applyChoice, "Apply"}, {"skip", "Skip"}}
	case spec.QuestionOverwrite:
		return "Replace the current value with the proposed value?", replace
	case spec.QuestionRename:
		return "Rename this item?", replace
	case spec.QuestionMoveAIResearched:
		return "Move this section into the AI description?", []Choice{{applyChoice, "Move section"}, {"keep", "Keep both fields"}}
	case spec.QuestionNewTag:
		return "Add this tag to the collection and item?", []Choice{{"create", "Add tag"}, {"skip", "Skip"}}
	case spec.QuestionDuplicate:
		// No stage asks this any more; duplicates are an Inbox notice. The
		// wording stays so a question saved before that can still be answered.
		return "Is this a duplicate item?", []Choice{{"yes", "Duplicate"}, {"no", "Distinct item"}}
	case spec.QuestionPackaging:
		return "Is this item packaging only?", []Choice{{"yes", "Packaging only"}, {"no", "Product"}}
	default:
		return "", nil
	}
}

func (s *stageWrite) ask(kind QuestionKind, key string, current json.RawMessage, p proposal, ev []Evidence) error {
	prompt, choices := wording(kind)
	if p.Move != nil && utf8.RuneCountInString(asText(p.Value)) > repo.MaxAIDescriptionRunes {
		prompt = "The combined AI description exceeds 20,000 characters. Keep both fields and shorten the text before trying again."
		choices = choices[1:]
	}
	s.decision.Asked = append(s.decision.Asked, classified(p.Change, string(kind)))
	if s.rc.DryRun {
		return nil
	}
	p.Revision = s.item.UpdatedAt
	if kind == spec.QuestionOverwrite || kind == spec.QuestionRename || kind == spec.QuestionMoveAIResearched {
		h, _, err := s.tx.NewestChange(p.Field, p.Ref)
		if err != nil {
			return err
		}
		p.Latest = h.ID
	}
	_, err := s.tx.AskQuestion(repo.EnrichQuestion{Stage: string(s.def.Stage), AttemptID: s.rc.AttemptID, Kind: kind, Subject: key, Prompt: prompt, Choices: writerJSON(choices), Current: current, Proposed: p.Value, Change: writerJSON(p), Evidence: writerJSON(ev)})
	return err
}

func (s *stageWrite) suggestion(a Ask) error {
	if a.Change != nil {
		if a.Kind != spec.QuestionOverwrite && a.Kind != spec.QuestionRename || a.Kind == spec.QuestionRename && a.Change.Field != "name" {
			s.reject(*a.Change, "invalid question kind")
			return nil
		}
		return s.classify(*a.Change, a.Evidence, true)
	}
	name := strings.TrimSpace(a.Subject)
	p := proposal{Change: Change{Field: string(a.Kind), Basis: "inferred"}}
	switch {
	case a.Kind == spec.QuestionNewTag:
		p.Field = tagField
		if fieldAllowed(s.def, s.retired, p.Change) != "" || name == "" || len(name) > 255 || s.rc.Guard.Check(name) != nil || len(a.Evidence) == 0 {
			s.reject(p.Change, "invalid tag suggestion")
			return nil
		}
		p.Value = writerJSON(name)
	case a.Kind == spec.QuestionPackaging && s.def.Stage == StageIdentify:
		name = "item"
		p.Value = writerJSON(true)
	default:
		s.reject(p.Change, "unsupported question")
		return nil
	}
	var ev []Evidence
	for _, source := range a.Evidence {
		e, ok := s.evidence(p.Change, source)
		if !ok {
			s.reject(p.Change, "source was not retrieved in this run")
			return nil
		}
		if e.Kind == heldItem && e.Field != "" {
			if p.Held == nil {
				p.Held = map[string]string{}
			}
			p.Held[e.Field] = inputDigest(s.in.Values[e.Field])
		}
		ev = append(ev, e)
	}
	if len(ev) > 0 {
		p.Source = ev[0]
	}
	return s.ask(a.Kind, name, nil, p, ev)
}

func memberContext(ctx context.Context, uid uuid.UUID) context.Context {
	a := repo.ActorFrom(ctx)
	a.Kind = repo.ActorUser
	a.UserID = uid
	a.AttemptID = uuid.Nil
	if a.Origin == repo.OriginSystem {
		a.Origin = repo.OriginWeb
	}
	return repo.WithActor(ctx, a)
}

// ErrQuestionAction indicates an answer outside the offered choices.
var ErrQuestionAction = errors.New("invalid question action")

// ErrProposalChanged indicates a stale proposal or item revision.
var ErrProposalChanged = errors.New("the item or proposal changed since this question was asked")

// Answer serializes an approval or decline with worker writes and undos.
func (w *Writer) Answer(ctx context.Context, gid, uid, questionID uuid.UUID, in repo.AnswerInput) (repo.EnrichQuestion, error) {
	question, err := w.store.Question(ctx, gid, questionID)
	id := question.RunID
	if err != nil {
		return repo.EnrichQuestion{}, err
	}
	var out repo.EnrichQuestion
	apply := w.store.ApplyUserFiles
	if question.Stage == string(StageValue) {
		apply = w.store.ApplyUserValue
	}
	err = apply(memberContext(ctx, uid), gid, id, func(tx *repo.EnrichWrite) error {
		q, err := tx.Question(questionID)
		if err != nil {
			return err
		}
		if q.State == "answered" {
			out = q
			return nil
		}
		_, actions := wording(q.Kind)
		var offered []Choice
		matches := func(c Choice) bool { return c.ID == in.Choice }
		if q.State != "open" || json.Unmarshal(q.Choices, &offered) != nil || q.Kind != spec.QuestionReceiptChoice && !slices.ContainsFunc(actions, matches) || !slices.ContainsFunc(offered, matches) {
			return ErrQuestionAction
		}
		item, err := tx.Item()
		if err != nil {
			return err
		}
		switch {
		case q.Kind == spec.QuestionProfile:
			if err := w.answerNative(ctx, tx, item, q, in.Choice); err != nil {
				return err
			}
		case q.Stage == string(StageValue):
			if in.Choice == applyChoice {
				if err = w.approveValue(tx, item, q, in.Note); err != nil {
					return err
				}
			}
		case q.Kind == spec.QuestionReceiptChoice:
			if err = w.answerPurchase(tx, item, q, in.Choice); err != nil {
				return err
			}
		case in.Choice == applyChoice || in.Choice == "create":
			if err := approve(tx, item, q); err != nil {
				return err
			}
		}
		out, err = tx.Answer(q.ID, uid, in, time.Now())
		if err != nil {
			return err
		}
		return settleAnswer(tx, q.Stage)
	})
	if err != nil {
		return repo.EnrichQuestion{}, err
	}
	return out, nil
}

func answerDefinition(stage Stage) Definition {
	if def, ok := Lookup(stage); ok {
		return def
	}
	// A persisted question may outlive the worker that registered its stage.
	switch stage {
	case StageGarage:
		return Definition{Stage: stage, Owns: []string{vehicleYear, "vehicle:market", "vehicle:generation", "vehicle:trim", "vehicle:powertrain", "vehicle:drivetrain", "vehicle:paintCode"}}
	case StageCable:
		return Definition{Stage: stage, Owns: []string{cableKind, cableLength, cableEnds, "cable:colors", "cable:construction", "cable:shielding", "cable:jacket", "cable:environmentRating"}}
	case StageValue:
		return Definition{Stage: stage, Owns: []string{marketKey}}
	case StageWarranty:
		return Definition{Stage: stage, Owns: []string{warrantyExpires, warrantyDetails, lifetimeWarranty}}
	case StagePurchase:
		return Definition{Stage: stage, Owns: []string{repo.HistoryFieldPurchasePrice}}
	case StageIdentify:
		return Definition{Stage: stage, Owns: []string{brandField, modelField, serial, barcode}}
	case StageRecord:
		return Definition{Stage: stage, Owns: []string{"name", aiText, tagField, "custom:*"}}
	default:
		return Definition{}
	}
}

// The stored evidence is the server-validated subset of the attempt ledger.
// A member supplies only an action and note, never new evidence or a change.
func (p proposal) validProof(item repo.EntityOut, ev []Evidence) bool {
	if len(ev) == 0 || !bytes.Equal(writerJSON(ev[0]), writerJSON(p.Source)) || p.staleEvidence(item) {
		return false
	}
	for _, e := range ev {
		switch {
		case e.Kind == heldItem && e.Field != "":
			if e.Field == descriptionField && p.Move != nil && p.Move.Original == item.Description {
				continue
			}
			if !heldFieldAllowed(p.Field) || !nonemptyInput(e.Field, snapshotValue(item, e.Field)) || p.Held[e.Field] == "" {
				return false
			}
		case e.Kind == heldItem:
			if e.AttachmentID == nil && e.ReceiptID == nil {
				return false
			}
		case e.Kind == "retrieved":
			if e.URL == "" {
				return false
			}
		case strings.HasPrefix(e.Kind, "lookup:"):
			if e.Field != p.Field {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func approve(tx *repo.EnrichWrite, item repo.EntityOut, q repo.EnrichQuestion) error {
	var p proposal
	var ev []Evidence
	if json.Unmarshal(q.Change, &p) != nil || json.Unmarshal(q.Evidence, &ev) != nil || !bytes.Equal(q.Proposed, p.Value) || !p.validProof(item, ev) {
		return ErrProposalChanged
	}
	settings, err := tx.Settings()
	if err != nil {
		return err
	}
	if q.Stage == string(StageWarranty) && q.Subject == warrantyKey {
		return approveWarranty(tx, item, q, p, settings.RetiredFields)
	}
	def := answerDefinition(Stage(q.Stage))
	if fieldAllowed(def, settings.RetiredFields, p.Change) != "" {
		return ErrProposalChanged
	}
	tx.HistoryBasis("enrich_answer", writerJSON(p.Source))
	if q.Kind == spec.QuestionNewTag {
		if p.Field != tagField || asText(p.Value) != q.Subject {
			return ErrProposalChanged
		}
		id, err := tx.CreateTag(q.Subject)
		if err != nil {
			return err
		}
		return tx.SetTag(id, true)
	}
	if subject(p.Change) != q.Subject || currentText(item, p.Change) != asText(q.Current) {
		return ErrProposalChanged
	}
	if !p.Revision.Equal(item.UpdatedAt) {
		latest, _, err := tx.NewestChange(p.Field, p.Ref)
		if err != nil {
			return err
		}
		if latest.ID != p.Latest {
			return ErrProposalChanged
		}
	}
	if p.Move != nil {
		if q.Kind != spec.QuestionMoveAIResearched || p.Field != aiText || item.Description != p.Move.Original || item.AIDescription != p.Move.Before {
			return ErrProposalChanged
		}
		return applyMove(tx, p, "enrich_answer")
	}
	reason, err := normalizeChange(tx, item, &p.Change, false)
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrProposalChanged
	}
	return setValue(tx, item, p.Change, false)
}

func settleAnswer(tx *repo.EnrichWrite, stage string) error {
	run, err := tx.Run()
	if err != nil {
		return err
	}
	if stage == string(StageIdentify) {
		item, err := tx.Item()
		if err != nil {
			return err
		}
		var id Identity
		if len(run.Identity) > 0 {
			if err := json.Unmarshal(run.Identity, &id); err != nil {
				return err
			}
		}
		id.Brand, id.Model, id.ProductCode = item.Manufacturer, item.ModelNumber, item.ProductBarcode
		id.Conflicts = nil
		if err := tx.SaveIdentity(writerJSON(id)); err != nil {
			return err
		}
	}
	open, err := tx.OpenQuestions(stage)
	if err != nil || open {
		return err
	}
	if run.State == "cancelled" {
		return nil
	}
	for _, row := range run.Stages {
		if row.Stage == stage {
			u := repo.EnrichStageUpdate{State: string(StateVerified), Level: row.Level, Fingerprint: row.Fingerprint, Applied: true}
			if stage == string(StageGarage) {
				if err := refreshRecalls(tx, row, &u); err != nil {
					return err
				}
			}
			if err := tx.SaveStage(stage, u); err != nil {
				return err
			}
			return tx.Requeue()
		}
	}
	return ErrProposalChanged
}
