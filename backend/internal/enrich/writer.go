package enrich

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// ErrStaleInput means the transaction queued a fresh evaluation. The worker
// should reload inputs, without recording this discarded attempt as a failure.
var ErrStaleInput = errors.New("stage inputs changed, stage queued again")

// WriterOptions carries the registry and operator policy shared by workers and member actions.
type WriterOptions struct {
	Currencies          *currencies.CurrencyRegistry
	GarageEmergencyStop bool
}

// Writer commits a classified result, questions and history atomically.
type Writer struct {
	stop     bool
	store    *repo.EnrichRepository
	registry *currencies.CurrencyRegistry
}

// NewWriter binds the writer to the collection repositories.
func NewWriter(repos *repo.AllRepos, options ...WriterOptions) *Writer {
	var cfg WriterOptions
	if len(options) > 0 {
		cfg = options[0]
	}
	registry := cfg.Currencies
	if registry == nil {
		defaults, _ := currencies.CollectDefaults()()
		registry = currencies.NewCurrencyService(defaults)
	}
	return &Writer{stop: cfg.GarageEmergencyStop, store: repos.Enrich, registry: registry}
}

type stageWrite struct {
	tx       *repo.EnrichWrite
	rc       *RunContext
	def      Definition
	in       Inputs
	item     repo.EntityOut
	decision Decision
	retired  []string
	stale    bool
	seen     map[string]bool
	move     *sectionMove
}

func classified(c Change, why string) spec.DecisionChange {
	return spec.DecisionChange{Change: c, Reason: why}
}

// Apply commits one attempt. The transaction rechecks authorization and lease
// after all writes and publishes inventory events only on a successful commit.
func (w *Writer) Apply(ctx context.Context, rc *RunContext, def Definition, in Inputs, res Result) (Decision, error) {
	actor := rc.Actor
	actor.AttemptID = rc.AttemptID
	s := stageWrite{rc: rc, def: def, in: in, decision: Decision{Simulated: rc.DryRun}, seen: map[string]bool{}}
	if fileStage(def) {
		return w.applyFiles(repo.WithActor(ctx, actor), &s, res)
	}
	queued := false
	apply := w.store.Apply
	if def.Stage == StageValue {
		apply = w.store.ApplyValue
	}
	if def.Stage == StagePurchase || def.Stage == StageCable {
		apply = w.store.ApplyFiles
	}
	err := apply(repo.WithActor(ctx, actor), rc.GroupID, rc.RunID, rc.Token, func(tx *repo.EnrichWrite) error {
		s.tx = tx
		run, err := tx.Run()
		if err != nil {
			return err
		}
		if run.EntityID == nil || *run.EntityID != rc.EntityID {
			return repo.ErrLeaseLost
		}
		settings, err := tx.Settings()
		if err != nil {
			return err
		}
		s.retired = slices.Concat(settings.RetiredFields, rc.Settings.RetiredFields)
		s.item, err = tx.Item()
		if err != nil {
			return err
		}
		if def.Stage == StageValue {
			return w.writeValue(&s, run, res, &queued)
		}
		if res.State == "" {
			res.State = StateVerified
		}
		if res.State == StateRetry || res.State == StateNotApplicable {
			return s.finish(run, res)
		}
		if s.inputChanged(res) {
			if !retried(run, def.Stage) {
				queued = true
				return s.queueInputRetry()
			}
			s.stale = true
		}
		if def.Stage == StagePurchase || def.Stage == StageCable {
			if def.Stage == StageCable {
				if err := s.writeCable(&res); err != nil {
					return err
				}
				return s.finish(run, res)
			}
			return w.purchase(&s, run, res)
		}
		if err := s.process(res); err != nil {
			return err
		}
		return s.finish(run, res)
	})
	if err != nil {
		return Decision{}, err
	}
	if queued {
		return Decision{}, ErrStaleInput
	}
	return s.decision, nil
}

func (s *stageWrite) queueInputRetry() error {
	return s.tx.SaveStage(string(s.def.Stage), repo.EnrichStageUpdate{
		State: string(StateQueued), Reason: "inputs_changed",
		Result: writerJSON(map[string]bool{"inputRetry": true}), Decision: writerJSON(s.decision),
	})
}

// identityBasis digests the fields a product identity is read from. A file
// stage compares it with the item it is about to write to.
func identityBasis(item repo.EntityOut) string {
	sum := sha256.Sum256(writerJSON([]json.RawMessage{snapshotValue(item, brandField), snapshotValue(item, modelField)}))
	return hex.EncodeToString(sum[:])
}

// identityMoved reports whether the item's manufacturer or model changed
// after the run's identity settled.
func identityMoved(id *Identity, item repo.EntityOut) bool {
	return id != nil && id.Basis != "" && id.Basis != identityBasis(item)
}

func retried(run repo.EnrichRun, stage Stage) bool {
	for _, row := range run.Stages {
		if row.Stage == string(stage) {
			var marker struct{ InputRetry bool }
			return json.Unmarshal(row.Result, &marker) == nil && marker.InputRetry
		}
	}
	return false
}

func (s *stageWrite) inputChanged(res Result) bool {
	written := map[string]bool{}
	for _, c := range res.Changes {
		written[fieldKey(c)] = true
	}
	for _, a := range res.Asks {
		if a.Change != nil {
			written[fieldKey(*a.Change)] = true
		}
	}
	return inputsChanged(s.item, s.in, written)
}

// inputsChanged compares the evaluated snapshot with the item as it is now,
// under the write lock. Fields the result itself writes are left out.
func inputsChanged(item repo.EntityOut, in Inputs, written map[string]bool) bool {
	if item.UpdatedAt.Equal(in.Revision) {
		return false
	}
	for k, v := range in.Values {
		if written[k] {
			continue
		}
		if now := snapshotValue(item, k); now != nil && !bytes.Equal(v, now) || now == nil && strings.HasPrefix(k, customPrefix) {
			return true
		}
	}
	return false
}

func (s *stageWrite) process(r Result) error {
	for range r.Files {
		s.decision.Files = append(s.decision.Files, spec.FileOutcome{Skipped: "Outside this stage's categories"})
	}
	if s.def.Stage == StageRecord && r.State == StateVerified && slices.Contains(s.def.Owns, aiText) && !slices.Contains(s.retired, aiText) {
		s.move = planMove(asText(s.in.Values[descriptionField]), s.item.AIDescription)
	}
	for _, c := range r.Changes {
		if c.Field == tagField && c.Ref == uuid.Nil {
			var ids []uuid.UUID
			if json.Unmarshal(c.Value, &ids) == nil && len(ids) > 0 {
				for _, id := range ids {
					v := c
					v.Value = writerJSON(id)
					v.Ref = id
					if err := s.classify(v, nil, false); err != nil {
						return err
					}
				}
				continue
			}
		}
		if err := s.classify(c, nil, false); err != nil {
			return err
		}
	}
	for _, a := range r.Asks {
		if err := s.suggestion(a); err != nil {
			return err
		}
	}
	if s.move != nil && !s.seen[aiText] {
		return s.moveSection(proposal{Change: Change{Field: aiText, Source: Evidence{Kind: heldItem, Field: descriptionField}}}, false)
	}
	return nil
}

func (s *stageWrite) classify(c Change, extra []Evidence, ask bool) error {
	p := proposal{Change: c}
	evidence, why, err := s.validate(&p, extra)
	if err != nil {
		return err
	}
	if why != "" {
		s.reject(c, why)
		return nil
	}
	c = p.Change
	key := subject(c)
	if s.seen[key] {
		s.reject(c, "duplicate proposal")
		return nil
	}
	s.seen[key] = true
	old := currentText(s.item, c)
	if c.Field == aiText && s.move != nil {
		return s.moveSection(p, ask)
	}
	if c.Field == tagField && old != "" || c.Field != tagField && strings.TrimSpace(old) == strings.TrimSpace(changeText(c)) {
		s.decision.Agreed = append(s.decision.Agreed, classified(c, "unchanged"))
		return nil
	}
	key = fieldKey(c)
	stale := s.stale || p.staleEvidence(s.item)
	if before, ok := s.in.Values[key]; ok {
		stale = stale || !bytes.Equal(before, snapshotValue(s.item, key))
	} else if !s.in.Revision.Equal(s.item.UpdatedAt) {
		stale = true
	}
	kind := spec.QuestionOverwrite
	switch {
	case c.Field == "name":
		kind = spec.QuestionRename
		ask = true
	case stale || c.Field == serial && !p.Image:
		ask = true
	case old != "" && !ask:
		own, err := ownsCurrent(s.tx, c, old)
		if err != nil {
			return err
		}
		ask = !own
	}
	if ask {
		return s.ask(kind, subject(c), writerJSON(old), p, evidence)
	}
	s.decision.Applied = append(s.decision.Applied, classified(c, ""))
	if s.rc.DryRun {
		return nil
	}
	s.tx.HistoryBasis(string(c.Basis), writerJSON(c.Source))
	return setValue(s.tx, s.item, c, false)
}

func (s *stageWrite) finish(run repo.EnrichRun, res Result) error {
	out := safeResult(s.rc.Guard, res)
	out.Recalls = s.decision.Recalls
	if len(s.decision.Asked) > 0 {
		out.State = StateWaiting
	}
	stage := string(s.def.Stage)
	in := s.in
	in.Values = maps.Clone(in.Values)
	if in.Values == nil {
		in.Values = map[string]json.RawMessage{}
	}
	if !s.rc.DryRun && len(s.decision.Applied) > 0 {
		item, err := s.tx.Item()
		if err != nil {
			return err
		}
		if s.def.Stage == StageWarranty {
			in.Values[warrantyKey] = writerJSON(inputDigest(writerJSON(warrantySnapshot(item))))
		}
		for _, v := range s.decision.Applied {
			key := fieldKey(v.Change)
			if _, ok := in.Values[key]; ok {
				in.Values[key] = snapshotValue(item, key)
			}
		}
		if in.Text == string(writerJSON(s.in.Values)) {
			in.Text = string(writerJSON(in.Values))
		}
	}
	if fileStage(s.def) && !s.rc.DryRun {
		items, err := s.tx.Attachments()
		if err != nil {
			return err
		}
		_, in.Values[fileInputKey(s.def)] = FileInputs(s.def, items, s.rc.Settings)
		if err := s.saveFindings(out.State); err != nil {
			return err
		}
	}
	id := s.rc.Identity
	if s.def.Stage == StageIdentify && out.Identity != nil {
		item, err := s.tx.Item()
		if err != nil {
			return err
		}
		out.Identity.Basis = identityBasis(item)
		id = out.Identity
		if err := s.tx.SaveIdentity(writerJSON(id)); err != nil {
			return err
		}
	}
	update := repo.EnrichStageUpdate{State: string(out.State), Reason: out.Reason, Applied: true, Decision: writerJSON(s.decision), Result: writerJSON(out), Fingerprint: Fingerprint(s.def.Stage, in, id, s.rc.Settings.Conventions)}
	if id != nil {
		update.Level = id.Level
	}
	if update.Result == nil || update.Decision == nil {
		return errors.New("invalid stage output")
	}
	if err := s.tx.SaveStage(stage, update); err != nil {
		return err
	}
	if s.rc.DryRun {
		return nil
	}
	if s.rc.native.forget || s.itemCap() || !SkipByMemory(repo.EnrichMemory{State: update.State, Fingerprint: update.Fingerprint}, update.Fingerprint, false) {
		if fileStage(s.def) {
			return s.tx.Forget(stage)
		}
		return nil
	}
	m := repo.EnrichMemory{Stage: stage, AttemptID: &s.rc.AttemptID, State: update.State, Reason: update.Reason, Output: update.Result, Fingerprint: update.Fingerprint}
	if s.def.Stage == StageIdentify {
		m.Secrets = run.Observations
	}
	return s.tx.Remember(m)
}
