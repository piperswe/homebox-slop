package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type CableMeasurement struct {
	Restock          bool       `json:"restock"`
	RequestKey       string     `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64      `json:"expectedRevision"`
	RemainingMM      *int64     `json:"remainingMm"      extensions:"x-nullable"`
	CorrectsID       *uuid.UUID `json:"correctsId"       extensions:"x-nullable"`
	Source           string     `json:"source"           validate:"required,max=255"`
}

type CableStockEntry struct {
	LeadID      *uuid.UUID `json:"leadId"      extensions:"x-nullable"`
	WasteMM     int64      `json:"wasteMm"`
	AmountMinor int64      `json:"amountMinor"`
	Currency    string     `json:"currency"`
	ID          uuid.UUID  `json:"id"`
	Operation   string     `json:"operation"`
	OccurredAt  time.Time  `json:"occurredAt"`
	RemainingMM *int64     `json:"remainingMm" extensions:"x-nullable"`
	DeltaMM     *int64     `json:"deltaMm"     extensions:"x-nullable"`
	CorrectsID  *uuid.UUID `json:"correctsId"  extensions:"x-nullable"`
	Snapshot    string     `json:"snapshot"`
}

type CableStock struct {
	Revision  int64             `json:"revision"`
	Movements []CableStockEntry `json:"movements"`
}

func readStock(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (CableStock, error) {
	p, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id), cableprofile.Kind(cables.Spool)).Only(ctx)
	if err != nil {
		return CableStock{}, err
	}
	rows, err := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolID(id)).Order(ent.Desc(cablestockmovement.FieldSequenceNo)).All(ctx)
	if err != nil {
		return CableStock{}, err
	}
	out := CableStock{Revision: p.Revision, Movements: []CableStockEntry{}}
	for _, m := range rows {
		out.Movements = append(out.Movements, CableStockEntry{LeadID: m.LeadID, WasteMM: m.WasteMm, AmountMinor: m.AmountMinor, Currency: m.Currency, ID: m.ID, Operation: m.Operation, OccurredAt: m.OccurredAt, RemainingMM: m.RemainingMm, DeltaMM: m.DeltaMm, CorrectsID: m.CorrectsID, Snapshot: m.Snapshot})
	}
	return out, nil
}

func (r *EntityRepository) CableStock(ctx context.Context, gid, id uuid.UUID) (CableStock, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return CableStock{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, false); err != nil {
		return CableStock{}, err
	}
	return readStock(ctx, db, gid, id)
}

func (r *EntityRepository) MeasureCable(ctx context.Context, gid, id uuid.UUID, in CableMeasurement) (CableStock, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return CableStock{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, true); err != nil {
		return CableStock{}, err
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "measure", in.RequestKey, in)
	if err != nil {
		return CableStock{}, err
	}
	if !replay {
		if err := appendMeasurement(ctx, db, gid, id, in); err != nil {
			return CableStock{}, err
		}
	}
	out, err := readStock(ctx, db, gid, id)
	if err != nil {
		return CableStock{}, err
	}
	return out, finishCableWrite(ctx, tx)
}

func appendMeasurement(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in CableMeasurement) error {
	if in.Source == "" || len(in.Source) > 255 || in.RemainingMM != nil && (*in.RemainingMM < 0 || *in.RemainingMM > 1_000_000_000) {
		return cables.ErrInvalid
	}
	n, err := db.CableProfile.Update().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id), cableprofile.Kind(cables.Spool), cableprofile.Revision(in.ExpectedRevision)).AddRevision(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrCableConflict
	}
	spool, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).Only(ctx)
	if err != nil {
		return err
	}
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
	source := spool.Name + " · " + in.Source + " · " + user.Name
	q := db.CableStockMovement.Create().SetGroupID(gid).SetSpoolID(id).SetSnapshot(source).SetOperation("measurement").SetNillableRemainingMm(in.RemainingMM).SetWasteMm(0).SetCurrency(g.Currency).SetAmountMinor(0)
	prior, err := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolID(id)).Order(ent.Desc(cablestockmovement.FieldSequenceNo)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if in.Restock {
		if prior == nil || prior.RemainingMm == nil || in.RemainingMM == nil || *in.RemainingMM <= *prior.RemainingMm || in.CorrectsID != nil {
			return cables.ErrInvalid
		}
		q.SetOperation("restock")
	}
	if in.CorrectsID != nil {
		if prior == nil || (prior.Operation == "cut" || prior.Operation == "reversal") || prior.ID != *in.CorrectsID {
			return ErrCableConflict
		}
		q.SetCorrectsID(prior.ID).SetOperation("correction")
	}
	q.SetSequenceNo(1)
	if prior != nil {
		q.SetSequenceNo(prior.SequenceNo + 1)
		if prior.RemainingMm != nil && in.RemainingMM != nil {
			q.SetDeltaMm(*in.RemainingMM - *prior.RemainingMm)
		}
		if !now.After(prior.OccurredAt.Add(time.Microsecond)) {
			now = prior.OccurredAt.Add(2 * time.Microsecond)
		}
	}
	return q.SetOccurredAt(now).Exec(ctx)
}
