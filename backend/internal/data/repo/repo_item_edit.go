package repo

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemeditreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

// ErrInvalidDetailEdit indicates that the requested changes cannot be applied together.
var ErrInvalidDetailEdit = errors.New("invalid item edit")

// DetailDraft provides editable values and their concurrency token.
type DetailDraft struct {
	Item           DetailInventory     `json:"item"`
	FieldToken     string              `json:"fieldToken"`
	Vehicle        *VehicleProfileData `json:"vehicle,omitempty" extensions:"x-nullable,x-omitempty"`
	CanEditVehicle bool                `json:"canEditVehicle"`
	CanEditCable   bool                `json:"canEditCable"`
	Cable          *CableDetail        `json:"cable,omitempty"   extensions:"x-nullable,x-omitempty"`
}

// DetailEdit describes one atomic inventory and optional profile update.
// Item is a complete inventory replacement when present. Redacted fields
// always require a separate explicit intent, even on a full replacement.
type DetailEdit struct {
	FieldToken   string         `json:"fieldToken"        validate:"required,len=64"`
	RequestKey   string         `json:"requestKey"        validate:"required,max_bytes=128"`
	Item         *EntityUpdate  `json:"item,omitempty"    extensions:"x-nullable,x-omitempty"`
	ChangeSerial bool           `json:"changeSerial"`
	Vehicle      *VehicleUpdate `json:"vehicle,omitempty" extensions:"x-nullable,x-omitempty"`
	ChangeVIN    bool           `json:"changeVin"`
	ChangeFrame  bool           `json:"changeFrame"`
	Cable        *CableSave     `json:"cable,omitempty"   extensions:"x-nullable,x-omitempty"`
}

// DetailResult identifies the outcome of a committed edit.
type DetailResult struct {
	ID              uuid.UUID `json:"id"`
	UpdatedAt       time.Time `json:"updatedAt"`
	VehicleRevision int       `json:"vehicleRevision,omitempty" extensions:"x-nullable,x-omitempty"`
	CableRevision   int64     `json:"cableRevision,omitempty"   extensions:"x-nullable,x-omitempty"`
}

// EditPrincipal scopes an edit and its replay receipt to the authenticated caller.
type EditPrincipal struct {
	GroupID, UserID   uuid.UUID
	Caller            string
	Key               []byte
	Paused, AutoAsset bool
}

func (p EditPrincipal) digest(purpose string, value any) (string, error) {
	if len(p.Key) == 0 {
		return "", ErrInvalidDetailEdit
	}
	derive := hmac.New(sha256.New, p.Key)
	derive.Write([]byte("homebox/item-detail/v1/" + purpose))
	mac := hmac.New(sha256.New, derive.Sum(nil))
	err := json.NewEncoder(mac).Encode(value)
	return hex.EncodeToString(mac.Sum(nil)), err
}

type detailState struct {
	item  EntityOut
	row   *ent.Entity
	token string
}

func (r *EntityRepository) editState(ctx context.Context, tx *ent.Tx, p EditPrincipal, id uuid.UUID) (detailState, error) {
	row, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(p.GroupID))).WithVehicleProfile().WithCableProfile().Only(ctx)
	if err != nil {
		return detailState{}, err
	}
	if row.Edges.VehicleProfile != nil && row.Edges.CableProfile != nil {
		return detailState{}, ErrOptimisticConflict
	}
	item, err := r.getOneTx(ctx, tx, entity.ID(id), entity.HasGroupWith(group.ID(p.GroupID)))
	if err != nil {
		return detailState{}, err
	}
	fields, err := item.AsUpdate()
	if err != nil {
		return detailState{}, err
	}
	slices.SortFunc(fields.TagIDs, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	slices.SortFunc(fields.Fields, func(a, b EntityFieldData) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	state := struct {
		GroupID            uuid.UUID
		Fields             EntityUpdate
		Disposition        *garage.DispositionFields
		VehicleID, CableID uuid.UUID
		VehicleRevision    int
		CableRevision      int64
		PurchasePriceKnown bool
		SoldPriceKnown     bool
	}{GroupID: p.GroupID, Fields: fields, Disposition: dispositionFields(row),
		PurchasePriceKnown: row.GaragePurchasePriceKnown, SoldPriceKnown: row.GarageSalePriceKnown}
	if v := row.Edges.VehicleProfile; v != nil {
		state.VehicleID, state.VehicleRevision = v.ID, v.Revision
	}
	if c := row.Edges.CableProfile; c != nil {
		state.CableID, state.CableRevision = c.ID, c.Revision
	}
	token, err := p.digest("draft", state)
	return detailState{item, row, token}, err
}

// EditDraft reads the item and its editable profile together.
func (r *EntityRepository) EditDraft(ctx context.Context, p EditPrincipal, id uuid.UUID) (DetailDraft, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return DetailDraft{}, err
	}
	defer func() { _ = tx.Rollback() }()
	state, err := r.editState(ctx, tx, p, id)
	if err != nil {
		return DetailDraft{}, err
	}
	g, err := tx.Group.Get(ctx, p.GroupID)
	if err != nil {
		return DetailDraft{}, err
	}
	out := DetailDraft{FieldToken: state.token}
	if v := state.row.Edges.VehicleProfile; v != nil {
		state.item.SerialNumber = ""
		out.Vehicle = profileData(v, garage.Definitions())
		out.CanEditVehicle = g.GarageEnabled && !p.Paused && out.Vehicle.Editable
	} else {
		out.Item.SerialNumber = &state.item.SerialNumber
	}
	out.Item.EntityOut = state.item
	if g.CablesEnabled && state.row.Edges.CableProfile != nil {
		err = cableAccess(ctx, tx.Client(), p.GroupID, true)
		if errors.Is(err, ErrCableAccess) {
			return out, nil
		}
		if err != nil {
			return DetailDraft{}, err
		}
		cable, err := readCable(ctx, tx.Client(), p.GroupID, id)
		if err != nil {
			return DetailDraft{}, err
		}
		out.CanEditCable = true
		out.Cable = &cable
	}
	return out, nil
}

func authorizeDetailEdit(ctx context.Context, tx *ent.Tx, p EditPrincipal, in DetailEdit) (*ent.Group, error) {
	// Storage mutations already serialize writers. Membership and collection
	// settings can also change through their own write paths.
	if tx.Client().Dialect() == dialect.Postgres {
		if err := tx.Exec(ctx, "SELECT id FROM groups WHERE id = $1 FOR UPDATE", p.GroupID); err != nil {
			return nil, err
		}
		if err := tx.Exec(ctx, "SELECT user_id FROM user_groups WHERE group_id = $1 AND user_id = $2 FOR UPDATE", p.GroupID, p.UserID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.UserGroup.Query().Where(usergroup.UserID(p.UserID), usergroup.GroupID(p.GroupID)).Only(ctx); err != nil {
		return nil, err
	}
	g, err := tx.Group.Get(ctx, p.GroupID)
	if err != nil {
		return nil, err
	}
	if in.Vehicle != nil {
		if p.Paused {
			return nil, ErrGarageEmergencyStop
		}
		if !g.GarageEnabled {
			return nil, ErrGarageDisabled
		}
	}
	if in.Cable != nil {
		if err := cableEnabled(ctx, tx.Client(), p.GroupID, true); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (r *EntityRepository) applyEdit(ctx context.Context, tx *ent.Tx, p EditPrincipal, id uuid.UUID, in DetailEdit, now time.Time) (DetailResult, error) {
	row, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(p.GroupID))).Select(entity.FieldUpdatedAt).Only(ctx)
	if err != nil {
		return DetailResult{}, err
	}
	if err = r.lockEntityVersion(ctx, tx, p.GroupID, id, row.UpdatedAt); err != nil {
		return DetailResult{}, err
	}
	state, err := r.editState(ctx, tx, p, id)
	if err != nil {
		return DetailResult{}, err
	}
	if !hmac.Equal([]byte(in.FieldToken), []byte(state.token)) {
		return DetailResult{}, ErrOptimisticConflict
	}
	if in.Item != nil {
		fields := *in.Item
		fields.ID = id
		if !in.ChangeSerial {
			fields.SerialNumber = state.item.SerialNumber
		}
		if err := updateEntityByGroup(ctx, tx, p.GroupID, fields, nil); err != nil {
			return DetailResult{}, err
		}
	}
	if in.Vehicle != nil {
		update := *in.Vehicle
		if old := state.row.Edges.VehicleProfile; old != nil {
			if !in.ChangeVIN {
				update.VIN = old.Vin
			}
			if !in.ChangeFrame {
				update.FrameNumber = old.FrameNumber
			}
		}
		garageRepo := GarageRepository{db: r.db}
		if _, err := garageRepo.SaveVehicle(ctx, tx, p.GroupID, id, update, garage.Definitions(), now); err != nil {
			return DetailResult{}, err
		}
	}
	if in.Cable != nil {
		if err := r.writeCable(ctx, tx, p.GroupID, id, *in.Cable, p.AutoAsset); err != nil {
			if ent.IsConstraintError(err) {
				return DetailResult{}, ErrCableConflict
			}
			return DetailResult{}, err
		}
	}
	if err := advanceEntityVersion(ctx, tx, p.GroupID, id, row.UpdatedAt); err != nil {
		return DetailResult{}, err
	}
	after, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(p.GroupID))).WithVehicleProfile().WithCableProfile().Only(ctx)
	if err != nil {
		return DetailResult{}, err
	}
	result := DetailResult{ID: id, UpdatedAt: after.UpdatedAt}
	if v := after.Edges.VehicleProfile; v != nil && in.Vehicle != nil {
		result.VehicleRevision = v.Revision
	}
	if c := after.Edges.CableProfile; c != nil && in.Cable != nil {
		result.CableRevision = c.Revision
	}
	return result, nil
}

// SaveDetail locks the inventory mutation boundary before looking up a retry.
// The receipt and reminder invalidation commit together with both records.
func (r *EntityRepository) SaveDetail(ctx context.Context, p EditPrincipal, id uuid.UUID, in DetailEdit, now time.Time) (DetailResult, error) {
	if in.FieldToken == "" || in.RequestKey == "" || p.Caller == "" || (in.Vehicle != nil && in.Cable != nil) || (in.Item == nil && in.Vehicle == nil && in.Cable == nil) {
		return DetailResult{}, ErrInvalidDetailEdit
	}
	digest, err := p.digest("receipt", in)
	if err != nil {
		return DetailResult{}, err
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return DetailResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	g, err := authorizeDetailEdit(ctx, tx, p, in)
	if err != nil {
		return DetailResult{}, err
	}
	previous, err := tx.ItemEditReceipt.Query().Where(itemeditreceipt.GroupID(p.GroupID), itemeditreceipt.EntityID(id), itemeditreceipt.Caller(p.Caller), itemeditreceipt.RequestKey(in.RequestKey)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return DetailResult{}, err
	}
	if previous != nil {
		if previous.ExpiresAt.After(now) {
			if !hmac.Equal([]byte(previous.PayloadDigest), []byte(digest)) {
				return DetailResult{}, ErrOptimisticConflict
			}
			var result DetailResult
			err = json.Unmarshal([]byte(previous.ResultRef), &result)
			return result, err
		}
		if previous.Pending {
			return DetailResult{}, ErrOptimisticConflict
		}
		if err := tx.ItemEditReceipt.DeleteOne(previous).Exec(ctx); err != nil {
			return DetailResult{}, err
		}
	}
	result, err := r.applyEdit(ctx, tx, p, id, in, now)
	if err != nil {
		return DetailResult{}, err
	}
	if in.Vehicle != nil && !g.GarageEffectsPaused {
		if err := markGarageRemindersDirty(ctx, tx, p.GroupID); err != nil {
			return DetailResult{}, err
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return DetailResult{}, err
	}
	receipt, err := tx.ItemEditReceipt.Create().SetGroupID(p.GroupID).SetEntityID(id).SetCaller(p.Caller).SetRequestKey(in.RequestKey).SetPayloadDigest(digest).SetResultRef(string(encoded)).SetExpiresAt(now.Add(30 * 24 * time.Hour)).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return DetailResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return DetailResult{}, err
	}
	// Collection invalidations are idempotent. A cancelled request can leave
	// the pending bit set for the next recovery pass.
	_ = r.publishDetailEdit(ctx, receipt)
	return result, nil
}

func (r *EntityRepository) publishDetailEdit(ctx context.Context, row *ent.ItemEditReceipt) error {
	r.publishMutationEvent(row.GroupID)
	return r.db.ItemEditReceipt.UpdateOneID(row.ID).SetPending(false).Exec(ctx)
}

// RecoverDetailEdits removes expired replay receipts.
func (r *EntityRepository) RecoverDetailEdits(ctx context.Context, now time.Time) error {
	pending, err := r.db.ItemEditReceipt.Query().Where(itemeditreceipt.Pending(true)).Order(ent.Asc(itemeditreceipt.FieldExpiresAt)).Limit(100).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range pending {
		if err := r.publishDetailEdit(ctx, row); err != nil && !ent.IsNotFound(err) {
			return err
		}
	}
	ids, err := r.db.ItemEditReceipt.Query().Where(itemeditreceipt.Pending(false), itemeditreceipt.ExpiresAtLTE(now.UTC())).Order(ent.Asc(itemeditreceipt.FieldExpiresAt)).Limit(100).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = r.db.ItemEditReceipt.Delete().Where(itemeditreceipt.IDIn(ids...)).Exec(ctx)
	return err
}
