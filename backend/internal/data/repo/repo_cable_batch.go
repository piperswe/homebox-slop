package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type CableUnit struct {
	Name     string      `json:"name"`
	Serial   string      `json:"serial"`
	Colors   string      `json:"colors"`
	LengthMM *int64      `json:"lengthMm" extensions:"x-nullable"`
	Photos   []uuid.UUID `json:"photos"`
}
type CableBatch struct {
	RequestKey    string               `json:"requestKey"    validate:"required,max=128"`
	Split         bool                 `json:"split"`
	PhysicalCount int                  `json:"physicalCount"`
	Keep          int                  `json:"keep"`
	Profile       cables.Profile       `json:"profile"`
	Units         []CableUnit          `json:"units"`
	Claims        []cables.Observation `json:"claims"`
	Citation      string               `json:"citation"`
	Confirm       *CableBatchPlan      `json:"confirm"       extensions:"x-nullable"`
}
type CableBatchRow struct {
	ID     uuid.UUID         `json:"id"`
	Asset  int64             `json:"asset"`
	Amount cables.Allocation `json:"amount"`
}
type CableBatchPlan struct {
	Decimals      int             `json:"decimals"`
	Digest        string          `json:"digest"`
	Rows          []CableBatchRow `json:"rows"`
	SourceVersion string          `json:"sourceVersion"`
	Currency      string          `json:"currency"`
}

func cableBatchLimit() int {
	n, err := strconv.Atoi(os.Getenv("HBOX_CABLE_BATCH_LIMIT"))
	if err != nil || n < 1 {
		return 100
	}
	return min(n, 500)
}

func (in CableBatch) valid() bool {
	if len(in.Units) < 1 || len(in.Units) > cableBatchLimit() || in.PhysicalCount != len(in.Units) || in.Profile.Kind == cables.Spool || len(in.Profile.Configurations) > 0 {
		return false
	}
	if in.Split && (in.Keep < 0 || in.Keep >= len(in.Units) || len(in.Units) < 2) {
		return false
	}
	if len(in.Claims) > 0 && strings.TrimSpace(in.Citation) == "" {
		return false
	}
	for _, o := range in.Claims {
		if !slices.Contains([]string{"manufacturer", "marking", "user"}, o.Source) || o.Outcome != "not_attempted" || o.Replaces != nil || o.Scope != (cables.Scope{}) {
			return false
		}
	}
	photos := map[uuid.UUID]bool{}
	for _, u := range in.Units {
		for _, id := range u.Photos {
			if photos[id] {
				return false
			}
			photos[id] = true
		}
		if strings.TrimSpace(u.Name) == "" || len(u.Name) > 255 || len(u.Serial) > 255 || !in.Split && len(u.Photos) > 0 {
			return false
		}
	}
	return true
}

// Each physical unit gets fresh topology identities. No per-unit evidence,
// device bindings, reservations or endpoint photos come from the template.
func batchProfile(base cables.Profile, u CableUnit) cables.Profile {
	p := base
	p.Reserved = false
	if u.Colors != "" {
		p.Colors = u.Colors
	}
	if u.LengthMM != nil {
		p.LengthMM = u.LengthMM
		p.LengthEvidence = "measured"
	}
	p.Endpoints = slices.Clone(base.Endpoints)
	ids := map[uuid.UUID]uuid.UUID{}
	for i, e := range p.Endpoints {
		id := uuid.New()
		ids[e.ID] = id
		p.Endpoints[i].ID = id
		p.Endpoints[i].HostID = nil
		p.Endpoints[i].PhotoID = nil
	}
	p.Paths = slices.Clone(base.Paths)
	for i, path := range p.Paths {
		path.ID = uuid.New()
		path.From = ids[path.From]
		path.To = ids[path.To]
		path.Channels = slices.Clone(path.Channels)
		for j := range path.Channels {
			path.Channels[j].ID = new(uuid.New())
		}
		p.Paths[i] = path
	}
	return p
}

func (r *EntityRepository) BatchCables(ctx context.Context, gid, id uuid.UUID, in CableBatch, auto bool, registry *currencies.CurrencyRegistry) (CableBatchPlan, error) {
	var plan CableBatchPlan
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
	replay, err := claimCableRequest(ctx, db, gid, id, "batch", in.RequestKey, in)
	if err != nil {
		return plan, err
	}
	if replay && in.Confirm != nil {
		return *in.Confirm, nil
	}
	src, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Not(entity.HasVehicleProfile()), entity.Archived(false)).WithEntityType().WithParent().WithLocation().WithTag().WithCableProfile().Only(ctx)
	if err != nil {
		return plan, err
	}
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return plan, err
	}
	plan.SourceVersion = src.UpdatedAt.UTC().Format(time.RFC3339Nano)
	plan.Currency = g.Currency
	decimals, ok := registry.Decimals(g.Currency)
	if !ok {
		return plan, cables.ErrInvalid
	}
	plan.Decimals = decimals
	request := in
	request.Confirm = nil
	raw, err := json.Marshal(request)
	if err != nil {
		return plan, err
	}
	plan.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	amounts, err := prepareCableUnits(ctx, db, gid, src, in, decimals)
	if err != nil {
		return plan, err
	}
	actor, _ := ctx.Value(cableActorKey{}).(cableActor)
	for i, u := range in.Units {
		target := uuid.NewSHA1(gid, []byte(fmt.Sprintf("batch/%s/%s/%s/%d", actor.user, id, in.RequestKey, i)))
		if in.Split && i == in.Keep {
			target = id
		}
		err = writeCableUnit(ctx, db, gid, src, target, u, in.Split, amounts[i], decimals)
		if err != nil {
			return plan, err
		}
		if err = r.writeCable(ctx, tx, gid, target, CableSave{Profile: batchProfile(in.Profile, u)}, auto); err != nil {
			return plan, err
		}
		if len(in.Claims) > 0 {
			err = appendCableTest(ctx, db, gid, target, CableTestInput{ExpectedRevision: 1, ObservedAt: time.Now().UTC(), Measurements: in.Claims, TestContext: TestContext{Method: "Documented claim", Citation: in.Citation}})
			if err != nil {
				return plan, err
			}
		}
		saved, err := db.Entity.Get(ctx, target)
		if err != nil {
			return plan, err
		}
		plan.Rows = append(plan.Rows, CableBatchRow{ID: target, Asset: saved.AssetID, Amount: amounts[i]})
	}
	if in.Split {
		if err := normalizeCablePhotos(ctx, db, gid, plan.Rows); err != nil {
			return plan, err
		}
	}
	if in.Confirm == nil {
		return plan, nil
	}
	if !reflect.DeepEqual(*in.Confirm, plan) {
		return plan, ErrCableConflict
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

func prepareCableUnits(ctx context.Context, db *ent.Client, gid uuid.UUID, src *ent.Entity, in CableBatch, decimals int) ([]cables.Allocation, error) {
	if src.Edges.CableProfile != nil && src.Edges.CableProfile.Kind == cables.Spool {
		return nil, cables.ErrInvalid
	}
	if !in.Split {
		return make([]cables.Allocation, len(in.Units)), nil
	}
	if src.Edges.CableProfile != nil || src.Quantity != 1 && src.Quantity != float64(len(in.Units)) {
		return nil, cables.ErrInvalid
	}
	if err := requirePhysicalItem(ctx, db, gid, src.ID); err != nil {
		return nil, err
	}
	amount, err := itemAllocation(src, decimals)
	if err != nil {
		return nil, err
	}
	weights := make([]int64, len(in.Units))
	for i := range weights {
		weights[i] = 1
	}
	n, err := db.Entity.Update().Where(entity.ID(src.ID), entity.HasGroupWith(group.ID(gid)), entity.UpdatedAt(src.UpdatedAt), entity.Quantity(src.Quantity), entity.Not(entity.HasCableProfile())).SetQuantity(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, ErrCableConflict
	}
	return amount.Allocate(weights)
}

// splitNote tells the owner of a new cable where it came from. Notes are Markdown.
func splitNote(src *ent.Entity) string {
	name := markdownSpecial.ReplaceAllString(strings.Join(strings.Fields(src.Name), " "), `\$0`)
	note := "Split from " + name
	if asset := AssetID(src.AssetID); !asset.Nil() {
		note += " (asset ID " + asset.String() + ")"
	}
	note += "."
	if src.GaragePurchasePriceKnown || src.PurchasePrice != 0 {
		note += " The price was shared equally."
	}
	return note
}

var markdownSpecial = regexp.MustCompile("[\\\\`*_\\[\\]<>#|~&!]")

func writeCableUnit(ctx context.Context, db *ent.Client, gid uuid.UUID, src *ent.Entity, target uuid.UUID, u CableUnit, split bool, amount cables.Allocation, decimals int) error {
	if target == src.ID {
		q := db.Entity.UpdateOneID(target).SetName(u.Name)
		if u.Serial != "" {
			q.SetSerialNumber(u.Serial)
		}
		if err := q.Exec(ctx); err != nil {
			return err
		}
	} else {
		q := db.Entity.Create().SetGroupID(gid).SetID(target).SetName(u.Name).SetQuantity(1).SetSerialNumber(u.Serial).SetManufacturer(src.Manufacturer).SetModelNumber(src.ModelNumber).SetEntityType(src.Edges.EntityType).AddTag(src.Edges.Tag...)
		if src.Edges.Parent != nil {
			q.SetParent(src.Edges.Parent)
		}
		if src.Edges.Location != nil {
			q.SetLocation(src.Edges.Location)
		}
		if split {
			q.SetPurchaseFrom(src.PurchaseFrom).SetSoldTo(src.SoldTo).SetNotes(splitNote(src))
			if !src.PurchaseDate.IsZero() {
				q.SetPurchaseDate(src.PurchaseDate)
			}
			if !src.SoldDate.IsZero() {
				q.SetSoldDate(src.SoldDate)
			}
		}
		if err := q.Exec(ctx); err != nil {
			return err
		}
	}
	if !split {
		return nil
	}
	known := knownPrices{
		purchase: src.GaragePurchasePriceKnown || src.PurchasePrice != 0,
		sold:     src.GarageSalePriceKnown || src.SoldPrice != 0,
	}
	if err := applyAllocation(ctx, db, gid, target, amount, known, decimals); err != nil {
		return err
	}
	for _, photo := range u.Photos {
		a, err := db.Attachment.Query().Where(attachment.ID(photo), attachment.TypeEQ(attachment.TypePhoto), attachment.HasEntityWith(entity.ID(src.ID), entity.HasGroupWith(group.ID(gid)))).WithThumbnail().Only(ctx)
		if err != nil {
			return err
		}
		if target == src.ID {
			continue
		}
		if err = db.Attachment.UpdateOne(a).SetEntityID(target).Exec(ctx); err != nil {
			return err
		}
		if thumb := a.Edges.Thumbnail; thumb != nil {
			if _, err = db.Attachment.Update().Where(attachment.ID(thumb.ID), attachment.HasEntityWith(entity.ID(src.ID))).SetEntityID(target).Save(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// Wait until all moves are complete, since the retained unit can appear
// anywhere in the batch. Keep an existing primary or choose the oldest photo.
func normalizeCablePhotos(ctx context.Context, db *ent.Client, gid uuid.UUID, rows []CableBatchRow) error {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	items, err := db.Entity.Query().Where(entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid))).WithAttachments(func(q *ent.AttachmentQuery) {
		q.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc(attachment.FieldPrimary), ent.Asc(attachment.FieldCreatedAt, attachment.FieldID))
	}).All(ctx)
	if err != nil {
		return err
	}
	var promote, demote []uuid.UUID
	for _, item := range items {
		for i, photo := range item.Edges.Attachments {
			if i == 0 && !photo.Primary {
				promote = append(promote, photo.ID)
			}
			if i > 0 && photo.Primary {
				demote = append(demote, photo.ID)
			}
		}
	}
	if len(demote) > 0 {
		if err := db.Attachment.Update().Where(attachment.IDIn(demote...)).SetPrimary(false).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
	}
	if len(promote) > 0 {
		return db.Attachment.Update().Where(attachment.IDIn(promote...)).SetPrimary(true).AddRevision(1).Exec(ctx)
	}
	return nil
}
