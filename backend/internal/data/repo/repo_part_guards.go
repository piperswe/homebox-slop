package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecompatibilityevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageservicecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelmeasurement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var (
	ErrPartsHistory = errors.New("this item has component or supply history; archive the item to preserve its references")
	ErrPartsSale    = errors.New("review fitted and retained components before recording the sale")
)

type RetainedInstallation struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

type RetainedComponent struct {
	PartID   uuid.UUID `json:"partId"`
	Revision int       `json:"revision"`
}

func checkPartsSale(ctx context.Context, db *ent.Client, gid, id uuid.UUID, sold time.Time, confirmed []RetainedInstallation, kept []RetainedComponent) error {
	if !garage.HasInventoryDate(sold) {
		return nil
	}
	current, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).Only(ctx)
	if err != nil {
		return err
	}
	day := types.DateFromDBTime(sold).String()
	if d := dispositionFields(current); d != nil && d.Precision == garage.DispositionDay && d.Date == day {
		return nil
	}
	active, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid),
		garageinstallation.Or(garageinstallation.PartID(id), garageinstallation.HostID(id))).
		WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
			q.Where(garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false))
		}).All(ctx)
	if err != nil {
		return err
	}
	expected := make(map[uuid.UUID]int, len(confirmed))
	included := make([]uuid.UUID, 0, len(confirmed))
	for _, choice := range confirmed {
		if choice.ID == uuid.Nil || choice.Revision < 1 || expected[choice.ID] != 0 {
			return ErrPartsSale
		}
		expected[choice.ID] = choice.Revision
	}
	for _, mounted := range active {
		if len(mounted.Edges.Revisions) != 1 {
			continue
		}
		value := mounted.Edges.Revisions[0]
		if value.StartDate > day {
			return garage.ErrInstallationConflict
		}
		if value.EndDate != "" && value.EndDate <= day {
			continue
		}
		if mounted.PartID == id || expected[mounted.ID] != value.Revision {
			return ErrPartsSale
		}
		delete(expected, mounted.ID)
		included = append(included, mounted.PartID)
	}
	if len(expected) != 0 {
		return ErrPartsSale
	}
	if len(included) != 0 {
		included, err = includedAssemblyParts(ctx, db, gid, day, included)
		if err != nil {
			return err
		}
	}
	return checkKeptComponents(ctx, db, gid, id, included, kept)
}

func includedAssemblyParts(ctx context.Context, db *ent.Client, gid uuid.UUID, day string, roots []uuid.UUID) ([]uuid.UUID, error) {
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return nil, err
	}
	children := make(map[uuid.UUID][]uuid.UUID)
	for _, state := range states {
		if !state.Voided && (day == "" && state.End == nil || day != "" &&
			state.Start.Date <= day && (state.End == nil || state.End.Date > day)) {
			children[state.HostID] = append(children[state.HostID], state.PartID)
		}
	}
	seen := make(map[uuid.UUID]bool)
	var included []uuid.UUID
	for len(roots) != 0 {
		part := roots[0]
		roots = roots[1:]
		if !seen[part] {
			seen[part] = true
			included = append(included, part)
			roots = append(roots, children[part]...)
		}
	}
	return included, nil
}

func checkKeptComponents(ctx context.Context, db *ent.Client, gid, host uuid.UUID, included []uuid.UUID, kept []RetainedComponent) error {
	components, err := db.GarageComponent.Query().Where(
		garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid))),
		garagecomponent.Or(garagecomponent.OriginalHostID(host), garagecomponent.DesignatedHostID(host)),
		garagecomponent.PartIDNotIn(included...),
	).All(ctx)
	if err != nil {
		return err
	}
	if len(components) != len(kept) {
		return ErrPartsSale
	}
	confirmed := make(map[uuid.UUID]int, len(kept))
	for _, choice := range kept {
		confirmed[choice.PartID] = choice.Revision
	}
	for _, component := range components {
		if confirmed[component.PartID] != component.Revision {
			return ErrPartsSale
		}
	}
	return nil
}

func countPartHistory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (int, error) {
	components, err := db.GarageComponent.Query().Where(
		garagecomponent.Or(garagecomponent.PartIDIn(ids...), garagecomponent.OriginalHostIDIn(ids...), garagecomponent.DesignatedHostIDIn(ids...)),
		garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)))).Count(ctx)
	if err != nil {
		return 0, err
	}
	installations, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid),
		garageinstallation.Or(garageinstallation.PartIDIn(ids...), garageinstallation.HostIDIn(ids...),
			garageinstallation.HasRevisionsWith(garageinstallationrevision.AdapterIDIn(ids...)))).Count(ctx)
	if err != nil {
		return 0, err
	}
	evidence, err := db.GarageCompatibilityEvidence.Query().Where(garagecompatibilityevidence.GroupID(gid),
		garagecompatibilityevidence.Or(garagecompatibilityevidence.PartIDIn(ids...), garagecompatibilityevidence.AdapterIDIn(ids...),
			garagecompatibilityevidence.HasRoleWith(equipmentrole.EntityIDIn(ids...)))).Count(ctx)
	if err != nil {
		return 0, err
	}
	targets, err := db.GarageServiceComponent.Query().Where(garageservicecomponent.GroupID(gid), garageservicecomponent.PartIDIn(ids...)).Count(ctx)
	if err != nil {
		return 0, err
	}
	wheels, err := countWheelHistory(ctx, db, gid, ids)
	return components + installations + evidence + targets + wheels, err
}

func countWheelHistory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) (int, error) {
	items, err := wheelItems(db, gid).Where(garagewheelitem.ItemIDIn(ids...)).Count(ctx)
	if err != nil {
		return 0, err
	}
	readings, err := db.GarageWheelMeasurement.Query().Where(garagewheelmeasurement.GroupID(gid),
		garagewheelmeasurement.Or(garagewheelmeasurement.ItemIDIn(ids...), garagewheelmeasurement.TireIDIn(ids...))).Count(ctx)
	return items + readings, err
}

func hasSupplyHistory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (bool, error) {
	return db.GarageStockMovement.Query().Where(garagestockmovement.GroupID(gid),
		garagestockmovement.Or(garagestockmovement.ItemIDIn(ids...), garagestockmovement.PurchaseItemIDIn(ids...))).Exist(ctx)
}

func requirePhysicalItem(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) error {
	tracked, err := hasSupplyHistory(ctx, db, gid, ids...)
	if tracked {
		return fmt.Errorf("%w: an item with supply movements cannot acquire single-item Garage history", garage.ErrStockConflict)
	}
	return err
}

func guardPartsItemDeletion(ctx context.Context, tx *ent.Tx, gid uuid.UUID, filters []predicate.Entity) error {
	ids, err := tx.Entity.Query().Where(filters...).IDs(ctx)
	if err != nil {
		return err
	}
	parts, err := countPartHistory(ctx, tx.Client(), gid, ids...)
	if err != nil {
		return err
	}
	stock, err := tx.GarageStockMovement.Query().Where(garagestockmovement.GroupID(gid),
		garagestockmovement.Or(garagestockmovement.ItemIDIn(ids...), garagestockmovement.PurchaseItemIDIn(ids...),
			garagestockmovement.HasLineWith(serviceline.HasVisitWith(servicevisit.EntityIDIn(ids...))),
			garagestockmovement.HasLineWith(serviceline.HasHistoricalEventWith(historicalevent.EntityIDIn(ids...))))).Exist(ctx)
	if parts > 0 || stock {
		return ErrPartsHistory
	}
	return err
}

func removeCollectionParts(ctx context.Context, tx *ent.Tx, gid uuid.UUID) error {
	if _, err := tx.GarageWheelMeasurement.Delete().Where(garagewheelmeasurement.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageWheelItem.Delete().Where(garagewheelitem.HasItemWith(entity.HasGroupWith(group.ID(gid)))).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageStockMovement.Delete().Where(garagestockmovement.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageServiceComponent.Delete().Where(garageservicecomponent.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageInstallation.Delete().Where(garageinstallation.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageInstallationAction.Delete().Where(garageinstallationaction.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageCompatibilityEvidence.Delete().Where(garagecompatibilityevidence.GroupID(gid)).Exec(ctx); err != nil {
		return err
	}
	_, err := tx.GarageComponent.Delete().Where(garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)))).Exec(ctx)
	return err
}

func validateSupplyShape(ctx context.Context, db *ent.Client, gid, id uuid.UUID, becomingLocation bool, quantity *float64) error {
	if !becomingLocation && quantity == nil {
		return nil
	}
	tracked, err := hasSupplyHistory(ctx, db, gid, id)
	if err != nil || !tracked {
		return err
	}
	if becomingLocation {
		return ErrPartsHistory
	}
	_, err = garage.StockQuantityFromInventory(*quantity)
	return err
}
