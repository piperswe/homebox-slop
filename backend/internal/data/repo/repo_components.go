package repo

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponentpriorusage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type ComponentPriorUsage struct {
	Measure   string           `json:"measure"`
	Dimension garage.Dimension `json:"dimension"`
	Value     string           `json:"value"`
	Unit      string           `json:"unit"`
	Complete  bool             `json:"complete"`
}

type ComponentInput struct {
	ServiceCommand
	Kind             string                 `json:"kind"`
	Origin           garage.ComponentOrigin `json:"origin"`
	Confidence       string                 `json:"confidence"`
	Source           string                 `json:"source"`
	OriginalHostID   *uuid.UUID             `json:"originalHostId,omitempty"   extensions:"x-nullable,x-omitempty"`
	DesignatedHostID *uuid.UUID             `json:"designatedHostId,omitempty" extensions:"x-nullable,x-omitempty"`
	PriorUsage       []ComponentPriorUsage  `json:"priorUsage"`
}

type ComponentView struct {
	PartID           uuid.UUID              `json:"partId"`
	Name             string                 `json:"name"`
	Revision         int                    `json:"revision"`
	Kind             string                 `json:"kind"`
	Origin           garage.ComponentOrigin `json:"origin"`
	Confidence       string                 `json:"confidence"`
	Source           string                 `json:"source"`
	OriginalHostID   *uuid.UUID             `json:"originalHostId,omitempty"   extensions:"x-nullable,x-omitempty"`
	DesignatedHostID *uuid.UUID             `json:"designatedHostId,omitempty" extensions:"x-nullable,x-omitempty"`
	CurrentHostID    *uuid.UUID             `json:"currentHostId,omitempty"    extensions:"x-nullable,x-omitempty"`
	Location         *VehicleLocation       `json:"location,omitempty"         extensions:"x-nullable,x-omitempty"`
	PriorUsage       []ComponentPriorUsage  `json:"priorUsage"`
}

type ComponentPage struct {
	Components []ComponentView `json:"components"`
	NextCursor *uuid.UUID      `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

func validateComponentInput(part uuid.UUID, in ComponentInput) error {
	provenance := garage.ComponentProvenance{Origin: in.Origin, OriginalHostID: optionalID(in.OriginalHostID), Confidence: in.Confidence, Source: in.Source}
	if err := provenance.Validate(part); err != nil {
		return err
	}
	if !slices.Contains([]string{"part", "accessory", "key"}, in.Kind) || optionalID(in.DesignatedHostID) == part || len(in.PriorUsage) > 25 {
		return garage.ErrInstallationInput
	}
	measures := make(map[string]bool)
	for _, prior := range in.PriorUsage {
		if !garage.ServiceText(prior.Measure, 80, true) || strings.TrimSpace(prior.Measure) != prior.Measure || measures[prior.Measure] {
			return fmt.Errorf("%w: prior usage needs a distinct name for each measure", garage.ErrInstallationInput)
		}
		if _, err := garage.NormalizeQuantity(prior.Value, prior.Unit, prior.Dimension); err != nil {
			return err
		}
		measures[prior.Measure] = true
	}
	return nil
}

func (r *GarageRepository) SaveComponent(ctx context.Context, tx *ent.Tx, gid, part uuid.UUID, in ComponentInput, now time.Time) (uuid.UUID, error) {
	if err := validateComponentInput(part, in); err != nil {
		return uuid.Nil, err
	}
	ids := []uuid.UUID{part}
	for _, id := range []*uuid.UUID{in.OriginalHostID, in.DesignatedHostID} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	for _, id := range ids {
		if _, err := serviceItem(ctx, tx.Client(), gid, id); err != nil {
			return uuid.Nil, err
		}
	}
	old, err := tx.GarageComponent.Query().Where(garagecomponent.PartID(part)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(componentRevision(old), in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	id, err := writeComponent(ctx, tx, old, part, in, now)
	if err != nil {
		return uuid.Nil, err
	}
	for _, prior := range in.PriorUsage {
		if err := tx.GarageComponentPriorUsage.Create().SetComponentID(id).SetMeasure(prior.Measure).
			SetDimension(garagecomponentpriorusage.Dimension(prior.Dimension)).SetRawValue(prior.Value).SetRawUnit(prior.Unit).
			SetComplete(prior.Complete).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	// Wheel specifications expose component prior distance. Invalidate an
	// older wheel draft whenever this shared component record changes.
	if err := tx.GarageWheelItem.Update().Where(garagewheelitem.ItemID(part)).AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	return part, nil
}

func componentRevision(row *ent.GarageComponent) int {
	if row == nil {
		return 0
	}
	return row.Revision
}

func writeComponent(ctx context.Context, tx *ent.Tx, old *ent.GarageComponent, part uuid.UUID, in ComponentInput, now time.Time) (uuid.UUID, error) {
	if old == nil {
		row, err := tx.GarageComponent.Create().SetPartID(part).SetKind(garagecomponent.Kind(in.Kind)).
			SetOrigin(garagecomponent.Origin(in.Origin)).SetConfidence(garagecomponent.Confidence(in.Confidence)).SetSource(in.Source).
			SetNillableOriginalHostID(in.OriginalHostID).SetNillableDesignatedHostID(in.DesignatedHostID).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	q := tx.GarageComponent.UpdateOneID(old.ID).SetKind(garagecomponent.Kind(in.Kind)).SetOrigin(garagecomponent.Origin(in.Origin)).
		SetConfidence(garagecomponent.Confidence(in.Confidence)).SetSource(in.Source).AddRevision(1).SetUpdatedAt(now)
	if in.OriginalHostID == nil {
		q.ClearOriginalHostID()
	} else {
		q.SetOriginalHostID(*in.OriginalHostID)
	}
	if in.DesignatedHostID == nil {
		q.ClearDesignatedHostID()
	} else {
		q.SetDesignatedHostID(*in.DesignatedHostID)
	}
	if err := q.Exec(ctx); err != nil {
		return uuid.Nil, err
	}
	_, err := tx.GarageComponentPriorUsage.Delete().Where(garagecomponentpriorusage.ComponentID(old.ID)).Exec(ctx)
	return old.ID, err
}

func componentQuery(db *ent.Client, gid uuid.UUID) *ent.GarageComponentQuery {
	return db.GarageComponent.Query().Where(garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)))).
		WithPart(func(q *ent.EntityQuery) {
			q.WithLocation(validLocationOverride(gid)).WithParent(func(q *ent.EntityQuery) { q.WithEntityType() })
		}).WithPriorUsage()
}

func (r *GarageRepository) Component(ctx context.Context, gid, part uuid.UUID) (ComponentView, error) {
	row, err := componentQuery(r.db, gid).Where(garagecomponent.PartID(part)).Only(ctx)
	if err != nil {
		return ComponentView{}, err
	}
	views, err := mapComponentViews(ctx, r.db, gid, []*ent.GarageComponent{row})
	if err != nil {
		return ComponentView{}, err
	}
	return views[0], nil
}

func (r *GarageRepository) Components(ctx context.Context, gid, item, cursor uuid.UUID, limit int) (ComponentPage, error) {
	page := ComponentPage{Components: []ComponentView{}}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, item); err != nil {
		return page, err
	}
	q := componentQuery(r.db, gid).Where(garagecomponent.Or(garagecomponent.PartID(item), garagecomponent.OriginalHostID(item),
		garagecomponent.DesignatedHostID(item))).Order(ent.Asc(garagecomponent.FieldID)).Limit(limit + 1)
	if cursor != uuid.Nil {
		q.Where(garagecomponent.IDGT(cursor))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return page, err
	}
	if len(rows) > limit {
		page.NextCursor = &rows[limit-1].ID
		rows = rows[:limit]
	}
	page.Components, err = mapComponentViews(ctx, r.db, gid, rows)
	return page, err
}

func mapComponentViews(ctx context.Context, db *ent.Client, gid uuid.UUID, rows []*ent.GarageComponent) ([]ComponentView, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PartID)
	}
	active, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid), garageinstallation.PartIDIn(ids...),
		garageinstallation.HasRevisionsWith(garageinstallationrevision.Current(true), garageinstallationrevision.EndDate(""), garageinstallationrevision.Voided(false))).All(ctx)
	if err != nil {
		return nil, err
	}
	hosts := make(map[uuid.UUID]uuid.UUID, len(active))
	for _, row := range active {
		hosts[row.PartID] = row.HostID
	}
	out := make([]ComponentView, 0, len(rows))
	for _, row := range rows {
		view := ComponentView{PartID: row.PartID, Name: row.Edges.Part.Name, Revision: row.Revision, Kind: string(row.Kind), Origin: garage.ComponentOrigin(row.Origin),
			Confidence: string(row.Confidence), Source: row.Source, OriginalHostID: row.OriginalHostID, DesignatedHostID: row.DesignatedHostID,
			PriorUsage: []ComponentPriorUsage{}}
		if id := hosts[row.PartID]; id != uuid.Nil {
			view.CurrentHostID = &id
		}
		location, err := resolveEntityLocation(ctx, db.Entity, row.Edges.Part)
		if err != nil {
			return nil, err
		}
		if location != nil {
			view.Location = &VehicleLocation{ID: location.ID, Name: location.Name}
		}
		for _, prior := range row.Edges.PriorUsage {
			view.PriorUsage = append(view.PriorUsage, ComponentPriorUsage{Measure: prior.Measure, Dimension: garage.Dimension(prior.Dimension),
				Value: prior.RawValue, Unit: prior.RawUnit, Complete: prior.Complete})
		}
		sort.Slice(view.PriorUsage, func(i, j int) bool { return view.PriorUsage[i].Measure < view.PriorUsage[j].Measure })
		out = append(out, view)
	}
	return out, nil
}
