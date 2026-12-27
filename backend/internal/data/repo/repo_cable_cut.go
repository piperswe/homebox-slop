package repo

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type CableCut struct {
	RequestKey       string          `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64           `json:"expectedRevision"`
	LeadID           uuid.UUID       `json:"leadId"`
	Name             string          `json:"name"`
	LengthMM         int64           `json:"lengthMm"`
	WasteMM          int64           `json:"wasteMm"`
	Source           string          `json:"source"`
	Confirm          *cables.CutPlan `json:"confirm"          extensions:"x-nullable"`
}

func itemAllocation(e *ent.Entity) (cables.Allocation, error) {
	var a cables.Allocation
	var err error
	if a.Purchase, err = cables.MinorUnits(e.PurchasePrice); err != nil {
		return a, err
	}
	if a.Sold, err = cables.MinorUnits(e.SoldPrice); err != nil {
		return a, err
	}
	if e.EstimatedMarketValue != nil {
		v, err := cables.MinorUnits(*e.EstimatedMarketValue)
		if err != nil {
			return a, err
		}
		a.Market = &v
	}
	return a, nil
}

func applyAllocation(ctx context.Context, db *ent.Client, gid, id uuid.UUID, a cables.Allocation) error {
	q := db.Entity.Update().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).SetPurchasePrice(float64(a.Purchase) / 100).SetSoldPrice(float64(a.Sold) / 100)
	if a.Market != nil {
		q.SetEstimatedMarketValue(float64(*a.Market) / 100)
	} else {
		q.ClearEstimatedMarketValue()
	}
	n, err := q.Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrCableConflict
	}
	return nil
}

// CutCable executes previews in the same transaction as real cuts and rolls
// them back. Confirmation binds both the stock revision and monetary shares.
func (r *EntityRepository) CutCable(ctx context.Context, gid, id uuid.UUID, in CableCut, autoAsset bool) (cables.CutPlan, error) {
	var plan cables.CutPlan
	if in.LeadID == uuid.Nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 255 || strings.TrimSpace(in.Source) == "" || len(in.Source) > 255 {
		return plan, cables.ErrInvalid
	}
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return plan, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err = cableEnabled(ctx, db, gid, true); err != nil {
		return plan, err
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "cut", in.RequestKey, in)
	if err != nil {
		return plan, err
	}
	if replay && in.Confirm != nil {
		return *in.Confirm, nil
	}
	n, err := db.CableProfile.Update().Where(cableprofile.EntityID(id), cableprofile.GroupID(gid), cableprofile.Kind(cables.Spool), cableprofile.Revision(in.ExpectedRevision), cableprofile.Reserved(false)).AddRevision(1).Save(ctx)
	if err != nil {
		return plan, err
	}
	if n != 1 {
		return plan, ErrCableConflict
	}
	// Lock ordinary inventory values against concurrent edits before allocating.
	n, err = db.Entity.Update().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.Archived(false), entity.SoldDateIsNil(), entity.GarageDispositionKind("")).SetUpdatedAt(time.Now()).Save(ctx)
	if err != nil {
		return plan, err
	}
	if n != 1 {
		return plan, ErrCableConflict
	}
	spool, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).WithLocation().WithParent().WithEntityType().Only(ctx)
	if err != nil {
		return plan, err
	}
	prior, err := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolID(id)).Order(ent.Desc(cablestockmovement.FieldSequenceNo)).First(ctx)
	if ent.IsNotFound(err) {
		return plan, cables.ErrInvalid
	}
	if err != nil {
		return plan, err
	}
	amount, err := itemAllocation(spool)
	if err != nil {
		return plan, err
	}
	plan, err = amount.PlanCut(prior.RemainingMm, in.LengthMM, in.WasteMM)
	if err != nil {
		return plan, err
	}
	if in.Confirm != nil && !reflect.DeepEqual(*in.Confirm, plan) {
		return plan, ErrCableConflict
	}
	if err = r.createLead(ctx, tx, gid, spool, in, autoAsset); err != nil {
		return plan, err
	}
	if err = applyAllocation(ctx, db, gid, id, plan.Spool); err != nil {
		return plan, err
	}
	if err = applyAllocation(ctx, db, gid, in.LeadID, plan.Output); err != nil {
		return plan, err
	}
	if err = recordCut(ctx, db, gid, spool, prior, in, plan); err != nil {
		return plan, err
	}
	if in.Confirm == nil {
		return plan, nil
	}
	return plan, tx.Commit()
}

func (r *EntityRepository) createLead(ctx context.Context, tx *ent.Tx, gid uuid.UUID, spool *ent.Entity, in CableCut, autoAsset bool) error {
	if spool.Edges.EntityType == nil {
		return cables.ErrInvalid
	}
	q := tx.Entity.Create().SetID(in.LeadID).SetGroupID(gid).SetEntityType(spool.Edges.EntityType).SetQuantity(1).SetName(in.Name).SetManufacturer(spool.Manufacturer).SetPurchaseFrom(spool.PurchaseFrom)
	if !spool.PurchaseDate.IsZero() {
		q.SetPurchaseDate(spool.PurchaseDate)
	}
	if spool.Edges.Location != nil {
		q.SetLocation(spool.Edges.Location)
	}
	if spool.Edges.Parent != nil {
		q.SetParent(spool.Edges.Parent)
	}
	if err := q.Exec(ctx); err != nil {
		return err
	}
	a, b := uuid.New(), uuid.New()
	end := func(id uuid.UUID, label string) cables.Endpoint {
		return cables.Endpoint{ID: id, Label: label, Connector: "wire.bare", Termination: "wire", Role: "neutral"}
	}
	profile := cables.Profile{Kind: "cable", LengthMM: &in.LengthMM, LengthEvidence: "measured", Endpoints: []cables.Endpoint{end(a, "A"), end(b, "B")}}
	return r.writeCable(ctx, tx, gid, in.LeadID, CableSave{Profile: profile}, autoAsset)
}

func recordCut(ctx context.Context, db *ent.Client, gid uuid.UUID, spool *ent.Entity, prior *ent.CableStockMovement, in CableCut, plan cables.CutPlan) error {
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return err
	}
	actor, _ := ctx.Value(cableActorKey{}).(cableActor)
	user, err := db.User.Get(ctx, actor.user)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if !now.After(prior.OccurredAt.Add(time.Microsecond)) {
		now = prior.OccurredAt.Add(2 * time.Microsecond)
	}
	snapshot := fmt.Sprintf("%s → %s · %d mm + %d mm waste charged to lead · %s · %s", spool.Name, in.Name, in.LengthMM, in.WasteMM, in.Source, user.Name)
	return db.CableStockMovement.Create().SetGroupID(gid).SetSpoolID(spool.ID).SetLeadID(in.LeadID).SetSnapshot(snapshot).SetOperation("cut").SetOccurredAt(now).SetSequenceNo(prior.SequenceNo + 1).SetDeltaMm(-in.LengthMM - in.WasteMM).SetRemainingMm(plan.RemainingMM).SetWasteMm(in.WasteMM).SetAmountMinor(plan.Output.Purchase).SetCurrency(g.Currency).Exec(ctx)
}
