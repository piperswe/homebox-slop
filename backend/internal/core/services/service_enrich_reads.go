package services

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// ItemStatus shows the latest run and all open questions for an item.
type ItemStatus struct {
	Value     *SavedValue           `json:"value,omitempty"`
	Run       *repo.EnrichRun       `json:"run"             extensions:"x-nullable"`
	Questions []repo.EnrichQuestion `json:"questions"`
	Attempts  []repo.EnrichAttempt  `json:"attempts"        extensions:"x-nullable"`
}

func projectBatch(b *repo.EnrichBatch, owner bool) {
	b.Initiator = repo.EnrichInitiator{}
	if !owner {
		b.Profiles = nil
		b.Agreed, b.Different, b.Rejected = 0, 0, 0
	}
}

// Batch returns the progress of one selection.
func (s *EnrichService) Batch(ctx context.Context, c EnrichCaller, id uuid.UUID) (repo.EnrichBatch, error) {
	if err := s.member(ctx, c); err != nil {
		return repo.EnrichBatch{}, err
	}
	b, err := s.repos.Enrich.Batch(ctx, c.GroupID, id)
	if err != nil {
		return repo.EnrichBatch{}, err
	}
	owner, err := s.repos.Groups.IsOwnerOf(ctx, c.Initiator.UserID, c.GroupID)
	projectBatch(&b, owner)
	return b, err
}

// Batches lists the collection's selections, newest first.
func (s *EnrichService) Batches(ctx context.Context, c EnrichCaller, page, size int) (repo.PaginationResult[repo.EnrichBatch], error) {
	var out repo.PaginationResult[repo.EnrichBatch]
	if err := s.member(ctx, c); err != nil {
		return out, err
	}
	owner, err := s.repos.Groups.IsOwnerOf(ctx, c.Initiator.UserID, c.GroupID)
	if err != nil {
		return out, err
	}
	out, err = s.repos.Enrich.Batches(ctx, c.GroupID, page, size)
	for i := range out.Items {
		projectBatch(&out.Items[i], owner)
	}
	return out, err
}

func (s *EnrichService) projectRun(ctx context.Context, c EnrichCaller, r *repo.EnrichRun) error {
	r.Observations = nil
	if r.EntityID == nil {
		return nil
	}
	mask, err := s.maskSerial(ctx, c, *r.EntityID)
	if err != nil {
		return err
	}
	owner, err := s.repos.Groups.IsOwnerOf(ctx, c.Initiator.UserID, c.GroupID)
	if err != nil {
		return err
	}
	if !c.cables() {
		r.Stages = slices.DeleteFunc(r.Stages, func(v repo.EnrichStageRow) bool { return v.Stage == string(spec.StageCable) })
	}
	for i := range r.Stages {
		row := &r.Stages[i]
		if len(row.Decision) == 0 {
			continue
		}
		var d spec.Decision
		if err := json.Unmarshal(row.Decision, &d); err != nil {
			return err
		}
		if mask {
			for _, changes := range [][]spec.DecisionChange{d.Applied, d.Agreed, d.Asked, d.Rejected} {
				for j := range changes {
					if changes[j].Field == repo.HistoryFieldSerialNumber {
						changes[j] = spec.DecisionChange{Change: spec.Change{Field: repo.HistoryFieldSerialNumber}}
					}
				}
			}
		}
		if !owner && d.Simulated {
			d.Agreed = nil
			d.Rejected = nil
		}
		row.Decision, err = json.Marshal(d)
		if err != nil {
			return err
		}
	}
	if len(r.Outcome) > 0 {
		var o spec.Outcome
		if err := json.Unmarshal(r.Outcome, &o); err != nil {
			return err
		}
		if !owner {
			o.Agreed, o.Different, o.Rejected = 0, 0, 0
		}
		if !c.cables() {
			o.Stages = slices.DeleteFunc(o.Stages, func(v spec.StageOutcome) bool { return v.Stage == spec.StageCable })
		}
		r.Outcome, err = json.Marshal(o)
	}
	return err
}

func (s *EnrichService) maskSerial(ctx context.Context, c EnrichCaller, id uuid.UUID) (bool, error) {
	if c.Initiator.CredentialKind == "workload" {
		return true, nil
	}
	if c.identifiers() {
		return false, nil
	}
	return s.repos.Enrich.HasVehicle(ctx, c.GroupID, id)
}

// Run returns a caller-projected run including the stage decisions.
func (s *EnrichService) Run(ctx context.Context, c EnrichCaller, id uuid.UUID) (repo.EnrichRun, error) {
	if err := s.member(ctx, c); err != nil {
		return repo.EnrichRun{}, err
	}
	run, err := s.repos.Enrich.Run(ctx, c.GroupID, id)
	if err != nil {
		return repo.EnrichRun{}, err
	}
	if err := s.projectRun(ctx, c, &run); err != nil {
		return repo.EnrichRun{}, err
	}
	return run, nil
}

// Runs pages through a frozen selection.
func (s *EnrichService) Runs(ctx context.Context, c EnrichCaller, id uuid.UUID, page, size int) (repo.PaginationResult[repo.EnrichRun], error) {
	if _, err := s.Batch(ctx, c, id); err != nil {
		return repo.PaginationResult[repo.EnrichRun]{}, err
	}
	out, err := s.repos.Enrich.Runs(ctx, c.GroupID, id, page, size)
	if err != nil {
		return repo.PaginationResult[repo.EnrichRun]{}, err
	}
	return s.projectPage(ctx, c, out)
}

// ItemRuns lists earlier runs on one item.
func (s *EnrichService) ItemRuns(ctx context.Context, c EnrichCaller, id uuid.UUID, page, size int) (repo.PaginationResult[repo.EnrichRun], error) {
	var empty repo.PaginationResult[repo.EnrichRun]
	if err := s.member(ctx, c); err != nil {
		return empty, err
	}
	if _, err := s.repos.Entities.GetOneByGroup(ctx, c.GroupID, id); err != nil {
		return empty, err
	}
	out, err := s.repos.Enrich.ItemRuns(ctx, c.GroupID, id, page, size)
	if err != nil {
		return empty, err
	}
	return s.projectPage(ctx, c, out)
}
func (s *EnrichService) projectPage(ctx context.Context, c EnrichCaller, out repo.PaginationResult[repo.EnrichRun]) (repo.PaginationResult[repo.EnrichRun], error) {
	for i := range out.Items {
		if err := s.projectRun(ctx, c, &out.Items[i]); err != nil {
			return repo.PaginationResult[repo.EnrichRun]{}, err
		}
	}
	return out, nil
}

func (s *EnrichService) attempts(ctx context.Context, c EnrichCaller, id uuid.UUID) ([]repo.EnrichAttempt, error) {
	rows, err := s.repos.Enrich.Attempts(ctx, c.GroupID, id)
	if err != nil {
		return nil, err
	}
	owner, err := s.repos.Groups.IsOwnerOf(ctx, c.Initiator.UserID, c.GroupID)
	if err != nil {
		return nil, err
	}
	if !c.cables() {
		rows = slices.DeleteFunc(rows, func(v repo.EnrichAttempt) bool { return v.Stage == string(spec.StageCable) })
	}
	if !owner {
		for i := range rows {
			rows[i].Profile = ""
		}
	}
	return rows, nil
}

// Attempts includes interrupted and no-change attempts in chronological order.
func (s *EnrichService) Attempts(ctx context.Context, c EnrichCaller, id uuid.UUID, page, size int) (repo.PaginationResult[repo.EnrichAttempt], error) {
	var out repo.PaginationResult[repo.EnrichAttempt]
	if _, err := s.Run(ctx, c, id); err != nil {
		return out, err
	}
	rows, err := s.attempts(ctx, c, id)
	if err != nil {
		return out, err
	}
	if page < 1 || size < 1 || size > 200 {
		return out, repo.ErrEnrichInvalid
	}
	out.Page, out.PageSize, out.Total = page, size, len(rows)
	if page-1 <= len(rows)/size {
		start := (page - 1) * size
		out.Items = rows[start:min(start+size, len(rows))]
	}
	return out, nil
}

// ItemStatus includes the latest run even if it made no changes.
func (s *EnrichService) ItemStatus(ctx context.Context, c EnrichCaller, id uuid.UUID) (ItemStatus, error) {
	var out ItemStatus
	runs, err := s.ItemRuns(ctx, c, id, 1, 1)
	if err != nil {
		return out, err
	}
	if len(runs.Items) > 0 {
		out.Run = &runs.Items[0]
		out.Attempts, err = s.attempts(ctx, c, out.Run.ID)
		if err != nil {
			return ItemStatus{}, err
		}
	}
	out.Value, err = s.savedValue(ctx, c, id)
	if err != nil {
		return ItemStatus{}, err
	}
	out.Questions, err = s.Questions(ctx, c, repo.EnrichQuestionFilter{EntityID: &id, State: "open"})
	return out, err
}

// Transcript preserves event metadata when the payload is restricted.
func (s *EnrichService) Transcript(ctx context.Context, c EnrichCaller, id uuid.UUID) ([]repo.EnrichTranscriptEvent, error) {
	if err := s.member(ctx, c); err != nil {
		return nil, err
	}
	rows, err := s.repos.Enrich.VisibleTranscript(ctx, c.GroupID, id, c.cables())
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].Restricted && !c.identifiers() {
			rows[i].Payload = nil
		}
	}
	return rows, nil
}

func (s *EnrichService) projectQuestion(ctx context.Context, c EnrichCaller, q *repo.EnrichQuestion) error {
	if q.Kind == spec.QuestionProfile || q.Stage == string(spec.StageValue) {
		q.Change = nil
	}
	if q.Kind == spec.QuestionReceiptChoice && q.State == "open" {
		return s.writer.RefreshReceiptChoices(ctx, s.repos, c.GroupID, q)
	}
	if q.Stage == string(spec.StageCable) && !c.cables() {
		return ErrEnrichForbidden
	}
	if strings.SplitN(q.Subject, ":", 2)[0] != repo.HistoryFieldSerialNumber {
		return nil
	}
	mask, err := s.maskSerial(ctx, c, q.EntityID)
	if err != nil {
		return err
	}
	if mask {
		q.Current, q.Proposed, q.Change, q.Evidence, q.Note = nil, nil, nil, nil, ""
	}
	return nil
}

// Questions filters by batch, item, state and key before applying the caller view.
func (s *EnrichService) Questions(ctx context.Context, c EnrichCaller, f repo.EnrichQuestionFilter) ([]repo.EnrichQuestion, error) {
	if err := s.member(ctx, c); err != nil {
		return nil, err
	}
	qs, err := s.repos.Enrich.Questions(ctx, c.GroupID, f)
	if err != nil {
		return nil, err
	}
	if !c.cables() {
		qs = slices.DeleteFunc(qs, func(q repo.EnrichQuestion) bool { return q.Stage == string(spec.StageCable) })
	}
	for i := range qs {
		if err := s.projectQuestion(ctx, c, &qs[i]); err != nil {
			return nil, err
		}
	}
	return qs, nil
}

// Answer resolves one question under the answering member's identity.
func (s *EnrichService) Answer(ctx context.Context, c EnrichCaller, id uuid.UUID, in repo.AnswerInput) (repo.EnrichQuestion, error) {
	if err := s.member(ctx, c); err != nil {
		return repo.EnrichQuestion{}, err
	}
	q, err := s.repos.Enrich.Question(ctx, c.GroupID, id)
	if err != nil {
		return repo.EnrichQuestion{}, err
	}
	if err := s.projectQuestion(ctx, c, &q); err != nil {
		return repo.EnrichQuestion{}, err
	}
	if !canAnswerQuestion(c, q) || q.Stage == string(spec.StageGarage) && !privateGarage(ctx, c) {
		return repo.EnrichQuestion{}, ErrEnrichForbidden
	}
	if c.Initiator.CableAccess {
		ctx = repo.WithCableActor(ctx, c.Initiator.UserID, repo.CableWrite)
	}
	q, err = s.writer.Answer(enrich.WithGaragePermission(ctx, privateGarage(ctx, c)), c.GroupID, c.Initiator.UserID, id, in)
	if err != nil {
		return repo.EnrichQuestion{}, err
	}
	if err := s.projectQuestion(ctx, c, &q); err != nil {
		return repo.EnrichQuestion{}, err
	}
	return q, nil
}

// AnswerAll is limited to server-defined rename questions.
func (s *EnrichService) AnswerAll(ctx context.Context, c EnrichCaller, batchID uuid.UUID, key, choice string) (int, error) {
	// Older clients use the stage name. Persisted keys are kind:subject.
	if key == "record:name" {
		key = string(spec.QuestionRename) + ":name"
	}
	if key != string(spec.QuestionRename)+":name" || choice != "apply" && choice != "keep" {
		return 0, repo.ErrEnrichInvalid
	}
	if _, err := s.Batch(ctx, c, batchID); err != nil {
		return 0, err
	}
	qs, err := s.Questions(ctx, c, repo.EnrichQuestionFilter{BatchID: &batchID, State: "open", Key: key})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, q := range qs {
		if q.Kind != spec.QuestionRename {
			continue
		}
		if _, err := s.Answer(ctx, c, q.ID, repo.AnswerInput{Choice: choice}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Undo delegates ownership and stale-value checks to the transactional writer.
func (s *EnrichService) Undo(ctx context.Context, c EnrichCaller, id uuid.UUID) (enrich.UndoReport, error) {
	if err := s.member(ctx, c); err != nil {
		return enrich.UndoReport{}, err
	}
	if c.Initiator.CableAccess {
		ctx = repo.WithCableActor(ctx, c.Initiator.UserID, repo.CableWrite)
	}
	ctx = enrich.WithGaragePermission(ctx, privateGarage(ctx, c))
	report, err := s.writer.Undo(ctx, c.GroupID, c.Initiator.UserID, id)
	if errors.Is(err, repo.ErrCableAccess) || errors.Is(err, repo.ErrVehicleIneligible) {
		return enrich.UndoReport{}, ErrEnrichForbidden
	}
	return report, err
}

func canAnswerQuestion(c EnrichCaller, q repo.EnrichQuestion) bool {
	if q.Subject == repo.HistoryFieldSerialNumber && q.Change == nil {
		return false
	}
	switch q.Stage {
	case string(spec.StageGarage):
		return c.Initiator.CredentialKind != "workload"
	case string(spec.StageCable):
		return c.Initiator.CableAccess
	default:
		return true
	}
}

func (s *EnrichService) savedValue(ctx context.Context, c EnrichCaller, id uuid.UUID) (*SavedValue, error) {
	item, err := s.repos.Entities.GetOneByGroup(ctx, c.GroupID, id)
	if err != nil || item.EstimatedMarketValue == nil {
		return nil, err
	}
	g, err := s.repos.Groups.GroupByID(ctx, c.GroupID)
	if err != nil {
		return nil, err
	}
	out := &SavedValue{Amount: *item.EstimatedMarketValue, Currency: g.Currency, Date: item.EstimatedMarketValueDate.String(), Lines: strings.Split(item.EstimatedMarketValueJustification, "\n"), Links: []string{}}
	h, err := s.repos.Enrich.NewestValue(ctx, c.GroupID, id)
	if err != nil {
		return nil, err
	}
	var v enrich.Valuation
	if !h.Imported && (h.Basis == "inferred" && h.Actor.Kind == repo.ActorEnrichment || h.Basis == "enrich_answer" && h.Actor.Kind == repo.ActorUser) && enrich.MatchesHistory(item, h) && json.Unmarshal(h.Source, &v) == nil {
		out.Basis = v.Label()
		for _, l := range v.Records {
			if l.SafeForModel(enrich.Guard{}) {
				out.Links = append(out.Links, l.URL)
			}
		}
	}
	return out, nil
}
