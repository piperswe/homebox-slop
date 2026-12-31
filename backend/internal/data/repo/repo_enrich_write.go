package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichbatch"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
)

// EnrichWrite is valid only inside Apply or ApplyUser. The caller cannot
// commit item edits separately from their decisions and history.
type EnrichWrite struct {
	ctx context.Context
	tx  *ent.Tx

	run                    *ent.EnrichRun
	user, dirty, tagsDirty bool
	files, filesDirty      bool
	thumbnails             []*ent.Attachment
}

// Apply runs a lease-fenced worker change set.
func (r *EnrichRepository) Apply(ctx context.Context, gid, id, token uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.apply(ctx, gid, id, token, false, false, false, fn)
}

// ApplyUser serializes a member's answer or undo with worker edits.
func (r *EnrichRepository) ApplyUser(ctx context.Context, gid, id uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.apply(ctx, gid, id, uuid.Nil, true, false, false, fn)
}

func (r *EnrichRepository) apply(ctx context.Context, gid, id, token uuid.UUID, user, files, value bool, fn func(*EnrichWrite) error) error {
	actor := ActorFrom(ctx)
	actor.RunID = id
	if !user {
		actor.Kind = ActorEnrichment
		actor.Origin = OriginEnrichment
	}
	ctx = withChangeSet(WithActor(ctx, actor))
	w := &EnrichWrite{ctx: ctx, user: user}
	err := r.transact(ctx, func(tx *ent.Tx) error {
		w.tx = tx
		if value {
			if err := lockValueGroup(ctx, tx, gid); err != nil {
				return err
			}
		}
		if files {
			if err := w.lockFiles(); err != nil {
				return err
			}
		}
		var err error
		if user {
			w.run, err = lockRun(ctx, tx, gid, id)
		} else {
			w.run, err = checkLease(ctx, tx, gid, id, token)
		}
		if err != nil {
			return err
		}
		if w.run.EntityID == nil {
			return ErrLeaseLost
		}
		if !user {
			if err := lockInitiator(ctx, tx, w.run); err != nil {
				return err
			}
		}
		if files {
			if err := w.lockFileItem(); err != nil {
				return err
			}
		}
		if value {
			if err := w.LockValueSet(); err != nil {
				return err
			}
		}
		if err := fn(w); err != nil {
			return err
		}
		if err := r.finalizeTx(ctx, tx, gid, id); err != nil {
			return err
		}
		if !user {
			if tx.Client().Dialect() == dialect.Postgres {
				if err := tx.Exec(ctx, "SELECT id FROM enrich_batches WHERE id=$1 FOR UPDATE", w.run.BatchID); err != nil {
					return err
				}
			}
			_, err = checkLease(ctx, tx, gid, id, token)
		}
		return err
	})
	if errors.Is(err, ErrEnrichAccessRevoked) {
		if cancelErr := r.Cancel(ctx, gid, w.run.BatchID, "access_revoked"); cancelErr != nil {
			return errors.Join(err, cancelErr)
		}
	}
	if err == nil {
		r.publishFiles(w)
	}
	if err == nil && w.dirty {
		(&EntityRepository{bus: r.bus}).publishMutationEvent(gid)
	}
	if err == nil && w.tagsDirty {
		(&TagRepository{bus: r.bus}).publishMutationEvent(gid)
	}
	return err
}

// Finalize rebuilds the run outcome from its durable stage decisions.
func (r *EnrichRepository) Finalize(ctx context.Context, gid, id uuid.UUID) error {
	return r.transact(ctx, func(tx *ent.Tx) error {
		if _, err := lockRun(ctx, tx, gid, id); err != nil {
			return err
		}
		return r.finalizeTx(ctx, tx, gid, id)
	})
}

func (r *EnrichRepository) scrubDeletedTx(ctx context.Context, tx *ent.Tx, gid uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	runs, err := tx.EnrichRun.Query().Where(enrichrun.GroupID(gid), enrichrun.EntityIDIn(ids...)).Order(ent.Asc(enrichrun.FieldID)).IDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range runs {
		if _, err := lockRun(ctx, tx, gid, id); err != nil {
			return err
		}
	}
	for _, id := range runs {
		if err := tx.EnrichStageRow.Update().
			Where(enrichstagerow.RunID(id)).
			SetDecision("null").
			SetResult("null").
			SetReason("").
			SetFingerprint("").
			SetLevel("").
			Exec(ctx); err != nil {
			return err
		}
		row, err := tx.EnrichRun.UpdateOneID(id).SetEntityName("").SetIdentity("null").ClearObservations().SetSkipReason("").Save(ctx)
		if err != nil {
			return err
		}
		if err := r.endRun(ctx, tx, row, runRemoved); err != nil {
			return err
		}
	}
	return nil
}

// Item locks and reads the item including its current revision.
func (w *EnrichWrite) Item() (EntityOut, error) {
	gid, id := w.run.GroupID, *w.run.EntityID
	if w.tx.Client().Dialect() == dialect.Postgres {
		if err := w.tx.Exec(w.ctx, "SELECT id FROM entities WHERE id=$1 AND group_entities=$2 FOR UPDATE", id, gid); err != nil {
			return EntityOut{}, err
		}
	}
	return (&EntityRepository{db: w.tx.Client()}).getOneTx(w.ctx, w.tx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
}

// NewestChange finds the last non-undo history entry for a field.
func (w *EnrichWrite) NewestChange(field string, ref uuid.UUID) (ItemChange, bool, error) {
	if field == HistoryFieldMarketValue {
		h, err := newestValue(w.ctx, w.tx.Client(), w.run.GroupID, *w.run.EntityID)
		return h, h.ID != uuid.Nil, err
	}
	kind, name := HistoryField(field)
	kinds := []string{kind}
	if kind == HistoryTagAdded {
		kinds = append(kinds, HistoryTagRemoved)
	}
	if kind == HistoryAttachmentAdded {
		kinds = append(kinds, HistoryAttachmentRemoved)
	}
	q := w.tx.ItemHistory.Query().Where(itemhistory.GroupID(w.run.GroupID), itemhistory.EntityID(*w.run.EntityID), itemhistory.Field(name), itemhistory.KindIn(kinds...), itemhistory.BasisNEQ("enrich_undo"))
	if ref != uuid.Nil {
		q.Where(itemhistory.RefID(ref))
	}
	row, err := q.Order(ent.Desc(itemhistory.FieldCreatedAt, itemhistory.FieldID)).First(w.ctx)
	if ent.IsNotFound(err) {
		return ItemChange{}, false, nil
	}
	if err != nil {
		return ItemChange{}, false, err
	}
	return mapItemChange(row), true, nil
}

// HistoryBasis attributes subsequent writes to evidence in this change set.
func (w *EnrichWrite) HistoryBasis(basis string, source json.RawMessage) {
	w.ctx = WithHistoryBasis(w.ctx, basis, string(source))
}

func (w *EnrichWrite) checkWrite() error {
	if w.user {
		return nil
	}
	dry, err := w.tx.EnrichBatch.Query().Where(enrichbatch.ID(w.run.BatchID), enrichbatch.DryRun(true)).Exist(w.ctx)
	if err != nil {
		return err
	}
	if dry {
		return errors.New("dry run cannot modify item or memory")
	}
	return nil
}

// SetAIDescription enforces the same length bound as an ordinary item write.
func (w *EnrichWrite) SetAIDescription(text string) error {
	if utf8.RuneCountInString(text) > MaxAIDescriptionRunes {
		return enrichInvalid("AI description too long")
	}
	if err := w.checkWrite(); err != nil {
		return err
	}
	w.dirty = true
	return SetAIDescriptionTx(w.ctx, w.tx, w.run.GroupID, *w.run.EntityID, text)
}

// SetColumn accepts typed Go values for the ordinary item columns the
// writer owns. AI description and custom fields have separate write paths.
func (w *EnrichWrite) SetColumn(key string, value any) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	column, ok := map[string]string{
		"name": entity.FieldName, "description": entity.FieldDescription, entity.FieldManufacturer: entity.FieldManufacturer,
		"modelNumber": entity.FieldModelNumber, HistoryFieldSerialNumber: entity.FieldSerialNumber,
		"productBarcode": entity.FieldProductBarcode, "purchaseDate": entity.FieldPurchaseDate,
		"purchaseFrom": entity.FieldPurchaseFrom, HistoryFieldPurchasePrice: entity.FieldPurchasePrice,
		"warrantyExpires": entity.FieldWarrantyExpires, "warrantyDetails": entity.FieldWarrantyDetails,
		"lifetimeWarranty": entity.FieldLifetimeWarranty,
	}[key]
	if !ok {
		return enrichInvalid("unsupported enrichment column")
	}
	u := w.tx.Entity.UpdateOneID(*w.run.EntityID)
	if column == entity.FieldProductBarcode {
		text, ok := value.(string)
		if !ok {
			return enrichInvalid("barcode must be text")
		}
		code, err := NormalizeProductBarcode(text)
		if err != nil {
			return err
		}
		value = code
	}
	if column == entity.FieldPurchaseDate {
		if d, ok := value.(time.Time); ok {
			if err := w.CheckPurchaseDate(d.Format(time.DateOnly)); err != nil {
				return err
			}
		}
	}
	if column == entity.FieldPurchaseDate || column == entity.FieldWarrantyExpires || column == entity.FieldWarrantyDetails || column == entity.FieldLifetimeWarranty {
		if err := markLinkedWarrantyRemindersDirty(w.ctx, w.tx, w.run.GroupID, *w.run.EntityID); err != nil {
			return err
		}
	}
	if column == entity.FieldPurchasePrice {
		u.SetGaragePurchasePriceKnown(value != nil)
		if value == nil {
			value = float64(0)
		}
	}
	var err error
	if value == nil {
		err = u.Mutation().ClearField(column)
	} else {
		err = u.Mutation().SetField(column, value)
	}
	if err != nil {
		return err
	}
	w.dirty = true
	return u.Exec(w.ctx)
}

// SetField creates a custom field or replaces the row with the given ID.
func (w *EnrichWrite) SetField(f EntityFieldData) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	item, err := w.Item()
	if err != nil {
		return err
	}
	data, err := item.AsUpdate()
	if err != nil {
		return err
	}
	if f.ID == uuid.Nil {
		data.Fields = append(data.Fields, f)
	} else {
		found := false
		for i, v := range data.Fields {
			if v.ID == f.ID {
				data.Fields[i] = f
				found = true
				break
			}
		}
		if !found {
			return &ent.NotFoundError{}
		}
	}
	w.dirty = true
	return updateEntityByGroup(w.ctx, w.tx, w.run.GroupID, data, nil)
}

// SetTag adds or removes a tag from this collection.
func (w *EnrichWrite) SetTag(id uuid.UUID, add bool) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	if _, err := w.tx.Tag.Query().Where(tag.ID(id), tag.HasGroupWith(group.ID(w.run.GroupID))).Only(w.ctx); err != nil {
		return err
	}
	u := w.tx.Entity.UpdateOneID(*w.run.EntityID)
	if add {
		u.AddTagIDs(id)
	} else {
		u.RemoveTagIDs(id)
	}
	w.dirty = true
	return u.Exec(w.ctx)
}

// CreateTag returns the collection's tag of this name, creating it once a
// member has approved that.
func (w *EnrichWrite) CreateTag(name string) (uuid.UUID, error) {
	if !w.user {
		return uuid.Nil, enrichInvalid("tag creation requires approval")
	}
	// The tag was missing when the question was asked. An earlier approval,
	// or a member, may have created it since: join that one.
	existing, err := w.tx.Tag.Query().Where(tag.HasGroupWith(group.ID(w.run.GroupID)), tag.NameEqualFold(name)).Order(tag.ByCreatedAt(), tag.ByID()).FirstID(w.ctx)
	if err == nil {
		return existing, nil
	}
	if !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	row, err := w.tx.Tag.Create().SetGroupID(w.run.GroupID).SetName(name).Save(w.ctx)
	if err != nil {
		return uuid.Nil, err
	}
	w.tagsDirty = true
	return row.ID, nil
}

// Requeue defers a restart when a worker still holds the run.
func (w *EnrichWrite) Requeue() error {
	if w.run.State == batchRunning {
		return w.tx.EnrichRun.UpdateOne(w.run).SetRequeuePending(true).Exec(w.ctx)
	}
	return requeueTx(w.ctx, w.tx, w.run)
}

// SaveIdentity stores the typed identity for downstream stages.
func (w *EnrichWrite) SaveIdentity(identity json.RawMessage) error {
	if !json.Valid(identity) {
		return enrichInvalid("invalid identity")
	}
	return w.tx.EnrichRun.UpdateOne(w.run).SetIdentity(string(identity)).Exec(w.ctx)
}

// SaveIdentity stores the typed identity for downstream stages.
func (r *EnrichRepository) SaveIdentity(ctx context.Context, gid, id, token uuid.UUID, identity json.RawMessage) error {
	return r.Apply(ctx, gid, id, token, func(w *EnrichWrite) error { return w.SaveIdentity(identity) })
}

// SaveObservations stores opaque guard inputs separately from stage inputs.
func (r *EnrichRepository) SaveObservations(ctx context.Context, gid, id, token uuid.UUID, data []byte) error {
	return r.Apply(ctx, gid, id, token, func(w *EnrichWrite) error { return w.tx.EnrichRun.UpdateOne(w.run).SetObservations(data).Exec(ctx) })
}

// ErrEnrichAccessRevoked reports a durable principal that can no longer write.
var ErrEnrichAccessRevoked = errors.New("enrichment initiator access revoked")

// Lock the durable identity, not an exchanged or session token. The locks
// last through commit, including history hooks and the stage marker.
func lockInitiator(ctx context.Context, tx *ent.Tx, run *ent.EnrichRun) error {
	b, err := tx.EnrichBatch.Get(ctx, run.BatchID)
	if err != nil {
		return err
	}
	pg := tx.Client().Dialect() == dialect.Postgres
	if pg {
		if err := tx.Exec(ctx, "SELECT user_id FROM user_groups WHERE group_id=$1 AND user_id=$2 FOR UPDATE", run.GroupID, b.InitiatorUserID); err != nil {
			return err
		}
	}
	m, err := tx.UserGroup.Query().Where(usergroup.GroupID(run.GroupID), usergroup.UserID(b.InitiatorUserID)).Only(ctx)
	if ent.IsNotFound(err) {
		return ErrEnrichAccessRevoked
	}
	if err != nil {
		return err
	}
	if b.CableAccess && m.CableReadOnly {
		return ErrEnrichAccessRevoked
	}
	switch b.CredentialKind {
	case "session", "oauth":
		return nil
	case "api_key", enrichWorkload:
		if b.CredentialID == nil {
			return ErrEnrichAccessRevoked
		}
		return lockCredential(ctx, tx, b)
	default:
		return ErrEnrichAccessRevoked
	}
}

func lockCredential(ctx context.Context, tx *ent.Tx, b *ent.EnrichBatch) error {
	id := *b.CredentialID
	if tx.Client().Dialect() == dialect.Postgres {
		query := "SELECT id FROM api_keys WHERE id=$1 FOR UPDATE"
		if b.CredentialKind == enrichWorkload {
			query = "SELECT id FROM federated_credentials WHERE id=$1 FOR UPDATE"
		}
		if err := tx.Exec(ctx, query, id); err != nil {
			return err
		}
	}
	if b.CredentialKind == enrichWorkload {
		c, err := tx.FederatedCredential.Get(ctx, id)
		if ent.IsNotFound(err) {
			return ErrEnrichAccessRevoked
		}
		if err != nil {
			return err
		}
		if c.UserID != b.InitiatorUserID || b.IdentifierAccess || b.CableAccess && c.CableScope != CableWrite {
			return ErrEnrichAccessRevoked
		}
		return nil
	}
	k, err := tx.APIKey.Get(ctx, id)
	if ent.IsNotFound(err) {
		return ErrEnrichAccessRevoked
	}
	if err != nil {
		return err
	}
	if k.UserID != b.InitiatorUserID || k.ExpiresAt != nil && !k.ExpiresAt.After(time.Now()) || b.CableAccess && k.CableScope != CableWrite {
		return ErrEnrichAccessRevoked
	}
	return nil
}
