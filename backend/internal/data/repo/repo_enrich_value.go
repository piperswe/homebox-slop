package repo

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichrun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichstagerow"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

var errValueSetChanged = errors.New("valuation relatives changed")

// ApplyValue fences the worker after acquiring storage and currency locks.
func (r *EnrichRepository) ApplyValue(ctx context.Context, gid, id, token uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.valueTransaction(ctx, gid, id, token, false, fn)
}

// ApplyUserValue serializes a member decision with a valuation.
func (r *EnrichRepository) ApplyUserValue(ctx context.Context, gid, id uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.valueTransaction(ctx, gid, id, uuid.Nil, true, fn)
}

func (r *EnrichRepository) valueTransaction(ctx context.Context, gid, id, token uuid.UUID, user bool, fn func(*EnrichWrite) error) error {
	for range 2 {
		err := r.apply(ctx, gid, id, token, user, false, true, fn)
		if !errors.Is(err, errValueSetChanged) {
			return err
		}
	}
	return enrichInvalid("The item changed since this value was researched")
}

func lockValueGroup(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	if tx.Client().Dialect() != dialect.Postgres {
		return nil
	}
	if err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared("+pgStorageLockKey+")"); err != nil {
		return err
	}
	return tx.Exec(ctx, "SELECT id FROM groups WHERE id=$1 FOR SHARE", gid)
}

func (w *EnrichWrite) valueSet() ([]uuid.UUID, error) {
	gid, id := w.run.GroupID, *w.run.EntityID
	return w.tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.Or(entity.ID(id), entity.And(entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Or(entity.HasParentWith(entity.ID(id)), entity.HasChildrenWith(entity.ID(id)))))).Order(ent.Asc(entity.FieldID)).IDs(w.ctx)
}

// LockValueSet takes row locks in a common order, then confirms membership.
func (w *EnrichWrite) LockValueSet() error {
	if w.tx.Client().Dialect() != dialect.Postgres {
		return nil
	}
	if w.user {
		if err := w.tx.Exec(w.ctx, "SELECT id FROM enrich_questions WHERE group_id=$1 AND run_id=$2 ORDER BY id FOR UPDATE", w.run.GroupID, w.run.ID); err != nil {
			return err
		}
	}
	ids, err := w.valueSet()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = w.tx.Exec(w.ctx, "SELECT id FROM entities WHERE group_entities=$1 AND id=$2 FOR UPDATE", w.run.GroupID, id); err != nil {
			return err
		}
	}
	after, err := w.valueSet()
	if err != nil {
		return err
	}
	if !slices.Equal(ids, after) {
		return errValueSetChanged
	}
	return nil
}

// ValueRelative is private comparison data. Only separately guarded names can be projected.
type ValueRelative struct {
	ID    uuid.UUID
	Name  string
	Worth *float64
	Scope string
}

// ValueRelatives contains direct item relationships, excluding locations.
type ValueRelatives struct {
	Parent   *ValueRelative
	Children []ValueRelative
	Currency string
	Latest   ItemChange
}

func newestValue(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (ItemChange, error) {
	h, err := db.ItemHistory.Query().Where(itemhistory.GroupID(gid), itemhistory.EntityID(id), itemhistory.Field(HistoryFieldMarketValue), itemhistory.Kind(HistoryFieldKind)).Order(ent.Desc(itemhistory.FieldCreatedAt, itemhistory.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return ItemChange{}, nil
	}
	if err != nil {
		return ItemChange{}, err
	}
	return mapItemChange(h), nil
}

// NewestValue includes undo entries, which invalidate links but restore scope.
func (r *EnrichRepository) NewestValue(ctx context.Context, gid, id uuid.UUID) (ItemChange, error) {
	return newestValue(ctx, r.db, gid, id)
}

func parentScope(ctx context.Context, db *ent.Client, gid uuid.UUID, e *ent.Entity) (string, error) {
	h, err := newestValue(ctx, db, gid, e.ID)
	if err != nil || h.Imported || e.EstimatedMarketValue == nil {
		return "", err
	}
	var triple struct{ Value, Date, Justification string }
	var record struct{ Scope, PreviousScope string }
	if json.Unmarshal(h.New, &triple) != nil || json.Unmarshal(h.Source, &record) != nil || triple.Value != HistoryValue(e.EstimatedMarketValue) || triple.Date != HistoryValue(e.EstimatedMarketValueDate) || triple.Justification != e.EstimatedMarketValueJustification {
		return "", nil
	}
	switch h.Basis {
	case "enrich_undo":
		return record.PreviousScope, nil
	case "enrich_answer", "inferred":
		return record.Scope, nil
	}
	return "", nil
}

// ValueContext reads item and relative worth from the same transaction when called by the writer.
func (r *EnrichRepository) ValueContext(ctx context.Context, gid, batch uuid.UUID, item *EntityOut, dry bool) (ValueRelatives, error) {
	var out ValueRelatives
	g, err := r.db.Group.Get(ctx, gid)
	if err != nil {
		return out, err
	}
	out.Currency = strings.ToUpper(g.Currency)
	out.Latest, err = newestValue(ctx, r.db, gid, item.ID)
	if err != nil {
		return out, err
	}
	q := func() *ent.EntityQuery {
		return r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)))
	}
	parent, err := q().Where(entity.HasChildrenWith(entity.ID(item.ID))).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return out, err
	}
	children, err := q().Where(entity.HasParentWith(entity.ID(item.ID))).Order(ent.Asc(entity.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	if parent != nil {
		scope, err := parentScope(ctx, r.db, gid, parent)
		if err != nil {
			return out, err
		}
		worth, _ := entityValue(parent)
		out.Parent = &ValueRelative{parent.ID, parent.Name, worth, scope}
	}
	for _, child := range children {
		worth, _ := entityValue(child)
		out.Children = append(out.Children, ValueRelative{ID: child.ID, Name: child.Name, Worth: worth})
	}
	if dry {
		err = r.overlayValues(ctx, gid, batch, item, &out)
	}
	return out, err
}

func (r *EnrichRepository) overlayValues(ctx context.Context, gid, batch uuid.UUID, item *EntityOut, out *ValueRelatives) error {
	relatives := map[uuid.UUID]*ValueRelative{}
	ids := []uuid.UUID{item.ID}
	if out.Parent != nil {
		relatives[out.Parent.ID] = out.Parent
		ids = append(ids, out.Parent.ID)
	}
	for i, c := range out.Children {
		relatives[c.ID] = &out.Children[i]
		ids = append(ids, c.ID)
	}
	rows, err := r.db.EnrichStageRow.Query().Where(enrichstagerow.GroupID(gid), enrichstagerow.Applied(true), enrichstagerow.StageIn(string(spec.StagePurchase), string(spec.StageValue)), enrichstagerow.HasRunWith(enrichrun.BatchID(batch), enrichrun.EntityIDIn(ids...))).WithRun().Order(ent.Asc(enrichstagerow.FieldStage)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var d spec.Decision
		if row.Decision == "" {
			continue
		}
		if err = json.Unmarshal([]byte(row.Decision), &d); err != nil {
			return err
		}
		if !d.Simulated {
			continue
		}
		id := *row.Edges.Run.EntityID
		for _, c := range d.Applied {
			switch c.Field {
			case HistoryFieldPurchasePrice:
				var price float64
				if err = json.Unmarshal(c.Value, &price); err != nil {
					return err
				}
				if id == item.ID {
					item.PurchasePrice = price
					item.PurchasePriceKnown = true
				} else if rel := relatives[id]; rel != nil && rel.Worth == nil {
					rel.Worth = &price
				}
			case HistoryFieldMarketValue:
				var v struct {
					Amount float64
					Scope  string
				}
				if err = json.Unmarshal(c.Value, &v); err != nil {
					return err
				}
				if id == item.ID {
					item.EstimatedMarketValue = &v.Amount
				} else if rel := relatives[id]; rel != nil {
					rel.Worth = &v.Amount
					rel.Scope = v.Scope
				}
			}
		}
	}
	return nil
}

// ValueContext includes earlier simulated writes only for a dry run.
func (w *EnrichWrite) ValueContext(item *EntityOut, dry bool) (ValueRelatives, error) {
	return NewEnrichRepository(w.tx.Client()).ValueContext(w.ctx, w.run.GroupID, w.run.BatchID, item, dry)
}

// SetMarketValue writes one grouped history change.
func (w *EnrichWrite) SetMarketValue(amount float64, day types.Date, justification string) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	w.dirty = true
	return w.tx.Entity.UpdateOneID(*w.run.EntityID).SetEstimatedMarketValue(amount).SetEstimatedMarketValueDate(day.Time()).SetEstimatedMarketValueJustification(justification).Exec(w.ctx)
}
