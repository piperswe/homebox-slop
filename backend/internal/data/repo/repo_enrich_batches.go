package repo

import (
	"context"
	"encoding/json"
	"time"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichbatch"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichreservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// EnrichBatchMaxItems limits a distinct selection. Batch and run states are stored as strings.
const (
	EnrichBatchMaxItems = 5000
	enrichWorkload      = "workload"
	batchRunning        = "running"
	batchCancelled      = "cancelled"
	batchFinished       = "finished"
	batchPaused         = "paused"
	runQueued           = "queued"
	runWaiting          = "waiting"
	runRemoved          = "removed"
)

// EnrichInitiator captures the principal and upper bounds on access, never a credential secret.
type EnrichInitiator struct {
	UserID                        uuid.UUID
	CredentialKind                string
	CredentialID                  *uuid.UUID
	Scopes                        []string
	CableAccess, IdentifierAccess bool
}

// EnrichBatchCreate describes a picked or all-matching selection at submission time.
type EnrichBatchCreate struct {
	ItemIDs                         []uuid.UUID
	Explicit, DryRun, Silent, Force bool
	Stages                          []string
	Profiles                        map[string]string
}

// EnrichBatch reports the frozen selection and current progress.
type EnrichBatch struct {
	ID           uuid.UUID         `json:"ID"`
	GroupID      uuid.UUID         `json:"GroupID"`
	CreatedBy    uuid.UUID         `json:"CreatedBy"`
	Initiator    EnrichInitiator   `json:"-"`
	State        string            `json:"State"`
	PauseReason  string            `json:"PauseReason"`
	Explicit     bool              `json:"Explicit"`
	DryRun       bool              `json:"DryRun"`
	Silent       bool              `json:"Silent"`
	Force        bool              `json:"Force"`
	Stages       []string          `json:"Stages"       extensions:"x-nullable"`
	Profiles     map[string]string `json:"Profiles"     extensions:"x-nullable"`
	Total        int               `json:"Total"`
	Counts       map[string]int    `json:"Counts"`
	Agreed       int               `json:"Agreed"`
	Different    int               `json:"Different"`
	Rejected     int               `json:"Rejected"`
	CostMicros   int64             `json:"CostMicros"`
	UnknownCosts int               `json:"UnknownCosts"`
	CreatedAt    time.Time         `json:"CreatedAt"`
	FinishedAt   *time.Time        `json:"FinishedAt"   extensions:"x-nullable"`
	NotifiedAt   *time.Time        `json:"NotifiedAt"   extensions:"x-nullable"`
}

// EnrichStageRow holds a stage result and its separate writer decision.
type EnrichStageRow struct {
	Stage       string          `json:"Stage"`
	State       string          `json:"State"`
	Reason      string          `json:"Reason"`
	Level       string          `json:"Level"`
	Fingerprint string          `json:"Fingerprint"`
	Attempts    int             `json:"Attempts"`
	Applied     bool            `json:"Applied"`
	Decision    json.RawMessage `json:"Decision"    extensions:"x-nullable" swaggertype:"object"`
	Result      json.RawMessage `json:"Result"      extensions:"x-nullable" swaggertype:"object"`
}

// EnrichRun is the durable record for one selected item.
type EnrichRun struct {
	ID             uuid.UUID        `json:"ID"`
	BatchID        uuid.UUID        `json:"BatchID"`
	GroupID        uuid.UUID        `json:"GroupID"`
	EntityID       *uuid.UUID       `json:"EntityID"       extensions:"x-nullable"`
	EntityName     string           `json:"EntityName"`
	State          string           `json:"State"`
	SkipReason     string           `json:"SkipReason"`
	Identity       json.RawMessage  `json:"Identity"       extensions:"x-nullable" swaggertype:"object"`
	Outcome        json.RawMessage  `json:"Outcome"        extensions:"x-nullable" swaggertype:"object"`
	Observations   []byte           `json:"-"`
	RequeuePending bool             `json:"RequeuePending"`
	Position       int              `json:"Position"`
	CostMicros     int64            `json:"CostMicros"`
	UnknownCosts   int              `json:"UnknownCosts"`
	Stages         []EnrichStageRow `json:"Stages"`
	CreatedAt      time.Time        `json:"CreatedAt"`
	StartedAt      *time.Time       `json:"StartedAt"      extensions:"x-nullable"`
	FinishedAt     *time.Time       `json:"FinishedAt"     extensions:"x-nullable"`
}

// Only string slices and string maps are serialized here.
func enrichJSON[T []string | map[string]string](value T) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func selectionIDs(in EnrichBatchCreate) ([]uuid.UUID, error) {
	if !in.DryRun && len(in.Profiles) > 0 {
		return nil, enrichInvalid("profiles require a dry run")
	}
	for _, s := range in.Stages {
		if !enrichStageKnown(s) {
			return nil, enrichInvalid("unknown stage %q", s)
		}
	}
	for s := range in.Profiles {
		if !enrichStageKnown(s) {
			return nil, enrichInvalid("unknown profile stage %q", s)
		}
	}
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, id := range in.ItemIDs {
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) == 0 || len(ids) > EnrichBatchMaxItems {
		return nil, enrichInvalid("select between 1 and %d items", EnrichBatchMaxItems)
	}
	return ids, nil
}

// CreateBatch freezes item names and order under the storage mutation lock.
func (r *EnrichRepository) CreateBatch(ctx context.Context, gid uuid.UUID, who EnrichInitiator, in EnrichBatchCreate) (EnrichBatch, error) {
	ids, err := selectionIDs(in)
	if err != nil {
		return EnrichBatch{}, err
	}
	switch who.CredentialKind {
	case "", "session", "oauth":
		if who.CredentialKind == "" {
			who.CredentialKind = "session"
		}
		who.CredentialID = nil
	case "api_key", enrichWorkload:
		if who.CredentialID == nil || *who.CredentialID == uuid.Nil {
			return EnrichBatch{}, enrichInvalid("credential ID required")
		}
		if who.CredentialKind == enrichWorkload {
			who.IdentifierAccess = false
		}
	default:
		return EnrichBatch{}, enrichInvalid("unknown credential kind")
	}
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return EnrichBatch{}, err
	}
	defer func() { _ = tx.Rollback() }()
	items, err := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.IDIn(ids...)).WithEntityType().All(ctx)
	if err != nil {
		return EnrichBatch{}, err
	}
	if len(items) != len(ids) {
		return EnrichBatch{}, ErrEnrichItemUnavailable
	}
	byID := map[uuid.UUID]*ent.Entity{}
	for _, item := range items {
		byID[item.ID] = item
	}
	b, err := tx.EnrichBatch.Create().SetGroupID(gid).SetInitiatorUserID(who.UserID).
		SetCredentialKind(who.CredentialKind).SetNillableCredentialID(who.CredentialID).SetScopes(enrichJSON(who.Scopes)).
		SetCableAccess(who.CableAccess).SetIdentifierAccess(who.IdentifierAccess).
		SetExplicit(in.Explicit).SetDryRun(in.DryRun).SetSilent(in.Silent).SetForce(in.Force).
		SetStages(enrichJSON(in.Stages)).SetProfiles(enrichJSON(in.Profiles)).SetTotal(len(ids)).Save(ctx)
	if err != nil {
		return EnrichBatch{}, err
	}
	for pos, id := range ids {
		if err := r.createRun(ctx, tx, b, byID[id], pos); err != nil {
			return EnrichBatch{}, err
		}
	}
	if err := finishBatchTx(ctx, tx, gid, b.ID); err != nil {
		return EnrichBatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return EnrichBatch{}, err
	}
	return r.Batch(ctx, gid, b.ID)
}

func skipReason(explicit bool, item *ent.Entity) string {
	reason := ""
	switch {
	case item.Edges.EntityType.IsLocation:
		reason = "Locations are not enriched"
	case !explicit && !item.SoldDate.IsZero():
		reason = "Sold"
	case !explicit && item.Archived:
		reason = "Archived"
	}
	return reason
}

func (r *EnrichRepository) createRun(ctx context.Context, tx *ent.Tx, b *ent.EnrichBatch, item *ent.Entity, pos int) error {
	reason := skipReason(b.Explicit, item)
	q := tx.EnrichRun.Create().SetGroupID(b.GroupID).SetBatchID(b.ID).SetEntityID(item.ID).SetEntityName(item.Name).SetPosition(pos)
	if reason != "" {
		q.SetState("done").SetSkipReason(reason).SetFinishedAt(time.Now())
	}
	run, err := q.Save(ctx)
	if err != nil {
		return err
	}
	var rows []*ent.EnrichStageRowCreate
	for _, stage := range spec.Stages() {
		row := tx.EnrichStageRow.Create().SetGroupID(b.GroupID).SetRunID(run.ID).SetStage(string(stage))
		if reason != "" {
			row.SetState(string(spec.StateNotApplicable)).SetReason(reason)
		}
		rows = append(rows, row)
	}
	if err := tx.EnrichStageRow.CreateBulk(rows...).Exec(ctx); err != nil {
		return err
	}
	if reason != "" {
		return r.finalizeTx(ctx, tx, b.GroupID, run.ID)
	}
	return nil
}

// Batch reports counts derived from the frozen rows, including removed items.
func (r *EnrichRepository) Batch(ctx context.Context, gid, id uuid.UUID) (EnrichBatch, error) {
	b, err := r.db.EnrichBatch.Query().Where(enrichbatch.GroupID(gid), enrichbatch.ID(id)).Only(ctx)
	if err != nil {
		return EnrichBatch{}, err
	}
	return r.batchView(ctx, b)
}

func (r *EnrichRepository) batchView(ctx context.Context, b *ent.EnrichBatch) (EnrichBatch, error) {
	out := EnrichBatch{
		ID:          b.ID,
		GroupID:     b.GroupID,
		CreatedBy:   b.InitiatorUserID,
		Initiator:   EnrichInitiator{UserID: b.InitiatorUserID, CredentialKind: b.CredentialKind, CredentialID: b.CredentialID, CableAccess: b.CableAccess, IdentifierAccess: b.IdentifierAccess},
		State:       b.State,
		PauseReason: b.PauseReason,
		Explicit:    b.Explicit,
		DryRun:      b.DryRun,
		Silent:      b.Silent,
		Force:       b.Force,
		Total:       b.Total,
		Counts:      map[string]int{},
		CreatedAt:   b.CreatedAt,
		FinishedAt:  b.FinishedAt,
		NotifiedAt:  b.NotifiedAt,
	}
	if err := json.Unmarshal([]byte(b.Stages), &out.Stages); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(b.Profiles), &out.Profiles); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(b.Scopes), &out.Initiator.Scopes); err != nil {
		return out, err
	}
	fields := []string{enrichrun.FieldState, enrichrun.FieldEntityID}
	if b.DryRun {
		fields = append(fields, enrichrun.FieldOutcome)
	}
	rows, err := r.db.EnrichRun.Query().Where(enrichrun.GroupID(b.GroupID), enrichrun.BatchID(b.ID)).Select(fields...).All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if row.EntityID == nil {
			row.State = runRemoved
		}
		out.Counts[row.State]++
		if b.DryRun && row.Outcome != "" {
			var o spec.Outcome
			if err := json.Unmarshal([]byte(row.Outcome), &o); err != nil {
				return out, err
			}
			out.Agreed += o.Agreed
			out.Different += o.Different
			out.Rejected += o.Rejected
		}
	}
	out.CostMicros, out.UnknownCosts, err = r.settledCost(ctx, out.GroupID, enrichreservation.BatchID(b.ID))
	return out, err
}

// Batches lists a collection's batches newest first.
func (r *EnrichRepository) Batches(ctx context.Context, gid uuid.UUID, page, size int) (PaginationResult[EnrichBatch], error) {
	out := PaginationResult[EnrichBatch]{Page: page, PageSize: size}
	q := r.db.EnrichBatch.Query().Where(enrichbatch.GroupID(gid))
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return out, err
	}
	out.Total = total
	rows, err := q.Order(ent.Desc(enrichbatch.FieldCreatedAt, enrichbatch.FieldID)).Limit(size).Offset(calculateOffset(page, size)).All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		b, err := r.batchView(ctx, row)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, b)
	}
	return out, nil
}

func (r *EnrichRepository) runView(ctx context.Context, row *ent.EnrichRun) (EnrichRun, error) {
	out := EnrichRun{
		ID:             row.ID,
		BatchID:        row.BatchID,
		GroupID:        row.GroupID,
		EntityID:       row.EntityID,
		EntityName:     row.EntityName,
		State:          row.State,
		SkipReason:     row.SkipReason,
		Identity:       json.RawMessage(row.Identity),
		Outcome:        json.RawMessage(row.Outcome),
		Observations:   row.Observations,
		RequeuePending: row.RequeuePending,
		Position:       row.Position,
		CreatedAt:      row.CreatedAt,
		StartedAt:      row.StartedAt,
		FinishedAt:     row.FinishedAt,
	}
	if row.EntityID == nil {
		out.State = runRemoved
	}
	stages, err := stageRows(ctx, r.db, row.GroupID, row.ID)
	if err != nil {
		return out, err
	}
	for _, s := range stages {
		out.Stages = append(out.Stages, EnrichStageRow{
			Stage:       s.Stage,
			State:       s.State,
			Reason:      s.Reason,
			Level:       s.Level,
			Fingerprint: s.Fingerprint,
			Attempts:    s.Attempts,
			Applied:     s.Applied,
			Decision:    json.RawMessage(s.Decision),
			Result:      json.RawMessage(s.Result),
		})
	}
	out.CostMicros, out.UnknownCosts, err = r.settledCost(ctx, out.GroupID, enrichreservation.RunID(row.ID))
	return out, err
}

func stageRows(ctx context.Context, db *ent.Client, gid, id uuid.UUID) ([]*ent.EnrichStageRow, error) {
	rows, err := db.EnrichStageRow.Query().Where(enrichstagerow.GroupID(gid), enrichstagerow.RunID(id)).All(ctx)
	if err != nil {
		return nil, err
	}
	ordered := make([]*ent.EnrichStageRow, 0, len(rows))
	for _, s := range spec.Stages() {
		for _, row := range rows {
			if row.Stage == string(s) {
				ordered = append(ordered, row)
			}
		}
	}
	return ordered, nil
}

// Run reads a single run and its stages in graph order.
func (r *EnrichRepository) Run(ctx context.Context, gid, id uuid.UUID) (EnrichRun, error) {
	row, err := r.db.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.ID(id)).Only(ctx)
	if err != nil {
		return EnrichRun{}, err
	}
	return r.runView(ctx, row)
}

// Runs lists a batch in the original selection order.
func (r *EnrichRepository) Runs(ctx context.Context, gid, batchID uuid.UUID, page, size int) (PaginationResult[EnrichRun], error) {
	return r.runPage(ctx, r.db.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.BatchID(batchID)).Order(ent.Asc(enrichrun.FieldPosition)), page, size)
}

// ItemRuns lists an item's runs newest first.
func (r *EnrichRepository) ItemRuns(ctx context.Context, gid, id uuid.UUID, page, size int) (PaginationResult[EnrichRun], error) {
	return r.runPage(ctx, r.db.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.EntityID(id)).Order(ent.Desc(enrichrun.FieldCreatedAt, enrichrun.FieldID)), page, size)
}

func (r *EnrichRepository) runPage(ctx context.Context, q *ent.EnrichRunQuery, page, size int) (PaginationResult[EnrichRun], error) {
	out := PaginationResult[EnrichRun]{Page: page, PageSize: size}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return out, err
	}
	out.Total = total
	rows, err := q.Limit(size).Offset(calculateOffset(page, size)).All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		run, err := r.runView(ctx, row)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, run)
	}
	return out, nil
}

// LatestRunForItem returns false when no item run exists in this collection.
func (r *EnrichRepository) LatestRunForItem(ctx context.Context, gid, id uuid.UUID) (EnrichRun, bool, error) {
	p, err := r.ItemRuns(ctx, gid, id, 1, 1)
	if err != nil || len(p.Items) == 0 {
		return EnrichRun{}, false, err
	}
	return p.Items[0], true, nil
}

// Lock the batch after the run. PostgreSQL needs this serialization so two
// workers finishing together cannot both miss the last completion.
func finishBatchTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) error {
	if tx.Client().Dialect() == dialect.Postgres {
		if err := tx.Exec(ctx, "SELECT id FROM enrich_batches WHERE group_id=$1 AND id=$2 FOR UPDATE", gid, id); err != nil {
			return err
		}
	}
	b, err := tx.EnrichBatch.Query().Where(enrichbatch.GroupID(gid), enrichbatch.ID(id)).Only(ctx)
	if err != nil || b.FinishedAt != nil {
		return err
	}
	active, err := tx.EnrichRun.Query().Where(enrichrun.BatchID(id), enrichrun.StateIn(runQueued, batchRunning)).Exist(ctx)
	if err != nil || active {
		return err
	}
	now := time.Now()
	u := tx.EnrichBatch.UpdateOne(b).SetFinishedAt(now)
	if b.State != batchCancelled {
		u.SetState(batchFinished).SetPauseReason("")
	}
	if b.NotifiedAt == nil {
		u.SetNotifiedAt(now)
		if !b.Silent {
			ids, err := tx.Notifier.Query().Where(notifier.GroupID(gid), notifier.IsActive(true), notifierOwnerIsMember).IDs(ctx)
			if err != nil {
				return err
			}
			for _, dest := range ids {
				if err := tx.EnrichNotification.Create().SetGroupID(gid).SetBatchID(id).SetNotifierID(dest).Exec(ctx); err != nil {
					return err
				}
			}
		}
	}
	return u.Exec(ctx)
}

// SetBatchState pauses or resumes an active batch.
func (r *EnrichRepository) SetBatchState(ctx context.Context, gid, id uuid.UUID, to, reason string) error {
	if to == batchPaused {
		return r.pause(ctx, gid, id, nil, reason)
	}
	if to != batchRunning {
		return enrichInvalid("invalid batch transition")
	}
	n, err := r.db.EnrichBatch.Update().
		Where(enrichbatch.GroupID(gid), enrichbatch.ID(id), enrichbatch.StateIn(batchPaused, batchRunning)).
		SetState(to).
		SetPauseReason(reason).
		Save(ctx)
	if err == nil && n == 0 {
		return enrichInvalid("batch is not active")
	}
	return err
}

func (r *EnrichRepository) finalizeTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) error {
	rows, err := stageRows(ctx, tx.Client(), gid, id)
	if err != nil {
		return err
	}
	results := make([]spec.StageResult, 0, len(rows))
	for _, row := range rows {
		s := spec.StageResult{Stage: spec.Stage(row.Stage), State: spec.State(row.State), Reason: row.Reason, Level: row.Level}
		if err := json.Unmarshal([]byte(row.Decision), &s.Decision); err != nil {
			return err
		}
		results = append(results, s)
	}
	data, err := json.Marshal(spec.BuildOutcome(results))
	if err != nil {
		return err
	}
	return tx.EnrichRun.UpdateOneID(id).Where(enrichrun.GroupID(gid)).SetOutcome(string(data)).Exec(ctx)
}
