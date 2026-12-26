package repo

import (
	"context"
	"errors"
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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var (
	ErrPartsHistory = errors.New("this item has component or supply history; archive the item to preserve its references")
	ErrPartsSale    = errors.New("review fitted components and confirm which parts are included in the sale")
)

type RetainedInstallation struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

func checkPartsSale(ctx context.Context, db *ent.Client, gid, id uuid.UUID, sold time.Time, confirmed []RetainedInstallation) error {
	if !garage.HasInventoryDate(sold) {
		return nil
	}
	current, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).Only(ctx)
	if err != nil {
		return err
	}
	day := types.DateFromDBTime(sold).String()
	if garage.HasInventoryDate(current.SoldDate) && types.DateFromDBTime(current.SoldDate).String() == day {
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
	}
	if len(expected) != 0 {
		return ErrPartsSale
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
	return components + installations + evidence + targets, err
}

func hasSupplyHistory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (bool, error) {
	return db.GarageStockMovement.Query().Where(garagestockmovement.GroupID(gid),
		garagestockmovement.Or(garagestockmovement.ItemIDIn(ids...), garagestockmovement.PurchaseItemIDIn(ids...))).Exist(ctx)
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
