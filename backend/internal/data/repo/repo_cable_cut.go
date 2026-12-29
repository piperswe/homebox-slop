package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type CableCut struct {
	ShareBPS         *int64          `json:"shareBps"         extensions:"x-nullable"`
	ReverseID        *uuid.UUID      `json:"reverseId"        extensions:"x-nullable"`
	RequestKey       string          `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64           `json:"expectedRevision"`
	LeadID           uuid.UUID       `json:"leadId"`
	Name             string          `json:"name"`
	LengthMM         int64           `json:"lengthMm"`
	WasteMM          int64           `json:"wasteMm"`
	Source           string          `json:"source"`
	Confirm          *cables.CutPlan `json:"confirm"          extensions:"x-nullable"`
}

func itemAllocation(e *ent.Entity, decimals int) (cables.Allocation, error) {
	var a cables.Allocation
	var err error
	if a.Purchase, err = cables.MinorUnits(e.PurchasePrice, decimals); err != nil {
		return a, err
	}
	if a.Sold, err = cables.MinorUnits(e.SoldPrice, decimals); err != nil {
		return a, err
	}
	if e.EstimatedMarketValue != nil {
		v, err := cables.MinorUnits(*e.EstimatedMarketValue, decimals)
		if err != nil {
			return a, err
		}
		a.Market = &v
	}
	return a, nil
}

// knownPrices says which prices were recorded for the item that is shared out.
// A share of a recorded price is recorded too, even when it comes to 0.
type knownPrices struct{ purchase, sold bool }

// cutPrices looks at both sides of the cut, since a reversal can put a price
// back on a spool that has none left.
func cutPrices(spool *ent.Entity, plan cables.CutPlan) knownPrices {
	return knownPrices{
		purchase: spool.GaragePurchasePriceKnown || plan.Spool.Purchase != 0 || plan.Output.Purchase != 0,
		sold:     spool.GarageSalePriceKnown || plan.Spool.Sold != 0 || plan.Output.Sold != 0,
	}
}

func applyAllocation(ctx context.Context, db *ent.Client, gid, id uuid.UUID, a cables.Allocation, known knownPrices, decimals int) error {
	scale := math.Pow10(decimals)
	q := db.Entity.Update().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).SetPurchasePrice(float64(a.Purchase) / scale).SetSoldPrice(float64(a.Sold) / scale)
	if known.purchase {
		q.SetGaragePurchasePriceKnown(true)
	}
	if known.sold {
		q.SetGarageSalePriceKnown(true)
	}
	if a.Market != nil {
		q.SetEstimatedMarketValue(float64(*a.Market) / scale)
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
func (r *EntityRepository) CutCable(ctx context.Context, gid, id uuid.UUID, in CableCut, autoAsset bool, registry *currencies.CurrencyRegistry) (cables.CutPlan, error) {
	var plan cables.CutPlan
	if !in.valid() {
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
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return plan, err
	}
	decimals, ok := registry.Decimals(g.Currency)
	if !ok {
		return plan, cables.ErrInvalid
	}
	amount, err := itemAllocation(spool, decimals)
	if err != nil {
		return plan, err
	}
	plan, err = planWireMovement(ctx, db, gid, prior, in, amount, decimals)
	if err != nil {
		return plan, err
	}
	request := in
	request.Confirm = nil
	raw, err := json.Marshal(struct {
		Spool   uuid.UUID
		Request CableCut
	}{id, request})
	if err != nil {
		return plan, err
	}
	plan.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	plan.Currency = g.Currency
	plan.Decimals = decimals
	if in.Confirm != nil && !reflect.DeepEqual(*in.Confirm, plan) {
		return plan, ErrCableConflict
	}
	if in.ReverseID == nil {
		err = r.createLead(ctx, tx, gid, spool, in, autoAsset)
	}
	if err != nil {
		return plan, err
	}
	known := cutPrices(spool, plan)
	if err = applyAllocation(ctx, db, gid, id, plan.Spool, known, decimals); err != nil {
		return plan, err
	}
	if err = applyAllocation(ctx, db, gid, in.LeadID, plan.Output, known, decimals); err != nil {
		return plan, err
	}
	if err = recordCut(ctx, db, gid, spool, prior, in, plan); err != nil {
		return plan, err
	}
	if in.Confirm == nil {
		return plan, nil
	}
	if cablePreview(ctx) {
		return plan, nil
	}
	if err := tx.Commit(); err != nil {
		return plan, err
	}
	r.publishMutationEvent(gid)
	return plan, nil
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
	q := db.CableStockMovement.Create().SetGroupID(gid).SetSpoolID(spool.ID).SetLeadID(in.LeadID).SetOccurredAt(now).SetSequenceNo(prior.SequenceNo + 1).SetNillableRemainingMm(plan.RemainingMM).SetCurrency(plan.Currency)
	if in.ReverseID != nil {
		if plan.Currency != prior.Currency {
			return ErrCableConflict
		}
		return q.SetOperation("reversal").SetCorrectsID(prior.ID).SetDeltaMm(-*prior.DeltaMm).SetWasteMm(0).SetAmountMinor(-prior.AmountMinor).SetSnapshot("Reversed recorded cut · " + in.Source + " · " + user.Name).Exec(ctx)
	}
	if in.ShareBPS != nil {
		snapshot += fmt.Sprintf(" · explicit share %d/10000", *in.ShareBPS)
	}
	return q.SetSnapshot(snapshot).SetOperation("cut").SetDeltaMm(-in.LengthMM - in.WasteMM).SetWasteMm(in.WasteMM).SetAmountMinor(plan.Output.Purchase).Exec(ctx)
}

// reverseCut corrects an erroneous record only. Physical offcuts cannot be
// joined back onto a spool. Keep the lead archived for provenance.
func reverseCut(ctx context.Context, db *ent.Client, gid uuid.UUID, prior *ent.CableStockMovement, in CableCut, amount cables.Allocation, decimals int) (cables.CutPlan, error) {
	var plan cables.CutPlan
	if prior.ID != *in.ReverseID || prior.Operation != "cut" || prior.LeadID == nil || *prior.LeadID != in.LeadID || prior.DeltaMm == nil || *prior.DeltaMm >= 0 || *prior.DeltaMm < -1_000_000_000 || prior.RemainingMm != nil && *prior.RemainingMm > 1_000_000_000+*prior.DeltaMm {
		return plan, ErrCableConflict
	}
	n, err := db.Entity.Update().Where(entity.ID(in.LeadID), entity.HasGroupWith(group.ID(gid)), entity.HasCableProfileWith(cableprofile.GroupID(gid), cableprofile.Revision(1), cableprofile.Reserved(false)), entity.Archived(false), entity.SoldDateIsNil(), entity.GarageDispositionKind("")).SetArchived(true).Save(ctx)
	if err != nil {
		return plan, err
	}
	if n != 1 {
		return plan, ErrCableConflict
	}
	links, err := activeCableLinks(ctx, db, gid, in.LeadID)
	if err != nil {
		return plan, err
	}
	if len(links) > 0 {
		return plan, ErrCableConflict
	}
	lead, err := db.Entity.Get(ctx, in.LeadID)
	if err != nil {
		return plan, err
	}
	cost, err := itemAllocation(lead, decimals)
	if err != nil {
		return plan, err
	}
	if cost.Purchase != prior.AmountMinor || (cost.Market == nil) != (amount.Market == nil) {
		return plan, ErrCableConflict
	}
	amount.Purchase += cost.Purchase
	amount.Sold += cost.Sold
	if amount.Market != nil {
		*amount.Market += *cost.Market
	}
	if prior.RemainingMm != nil {
		plan.RemainingMM = new(*prior.RemainingMm - *prior.DeltaMm)
	}
	plan.Spool = amount
	return plan, nil
}

func planWireMovement(ctx context.Context, db *ent.Client, gid uuid.UUID, prior *ent.CableStockMovement, in CableCut, amount cables.Allocation, decimals int) (cables.CutPlan, error) {
	switch {
	case in.ReverseID != nil:
		return reverseCut(ctx, db, gid, prior, in, amount, decimals)
	case in.ShareBPS != nil:
		return amount.PlanAllocatedCut(prior.RemainingMm, in.LengthMM, in.WasteMM, *in.ShareBPS)
	default:
		return amount.PlanCut(prior.RemainingMm, in.LengthMM, in.WasteMM)
	}
}

func (in CableCut) valid() bool {
	if in.LeadID == uuid.Nil || strings.TrimSpace(in.Source) == "" || len(in.Source) > 255 || len(in.Name) > 255 {
		return false
	}
	if in.ReverseID != nil {
		return in.ShareBPS == nil
	}
	return strings.TrimSpace(in.Name) != "" && in.LengthMM > 0 && in.WasteMM >= 0 && in.LengthMM <= 1_000_000_000-in.WasteMM
}
