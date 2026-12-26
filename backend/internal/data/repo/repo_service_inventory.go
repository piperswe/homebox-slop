package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
)

type serviceInventoryCount struct {
	ServiceVisits      int `json:"serviceVisits"`
	HistoricalServices int `json:"historicalServices"`
	EquipmentRoles     int `json:"equipmentRoles"`
}

func countServiceInventory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (serviceInventoryCount, error) {
	var c serviceInventoryCount
	var err error
	c.ServiceVisits, err = db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityIDIn(ids...)).Count(ctx)
	if err != nil {
		return c, err
	}
	c.HistoricalServices, err = db.HistoricalEvent.Query().Where(historicalevent.GroupID(gid), historicalevent.EntityIDIn(ids...)).Count(ctx)
	if err != nil {
		return c, err
	}
	c.EquipmentRoles, err = db.EquipmentRole.Query().Where(equipmentrole.EntityIDIn(ids...),
		equipmentrole.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Count(ctx)
	return c, err
}

func removeItemServiceHistory(ctx context.Context, tx *ent.Tx, gid uuid.UUID, filters []predicate.Entity) error {
	selectedVisits := servicevisit.And(servicevisit.GroupID(gid), servicevisit.HasEntityWith(filters...))
	allocations, err := tx.InvoiceAllocation.Query().Where(invoiceallocation.HasVisitWith(selectedVisits)).
		Select(invoiceallocation.FieldInvoiceID).All(ctx)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(allocations))
	for _, a := range allocations {
		ids = append(ids, a.InvoiceID)
	}
	if len(ids) > 0 {
		other, err := tx.InvoiceAllocation.Query().Where(invoiceallocation.InvoiceIDIn(ids...),
			invoiceallocation.Not(invoiceallocation.HasVisitWith(selectedVisits))).Exist(ctx)
		if err != nil {
			return err
		}
		if other {
			return ErrServiceInvoice
		}
		if _, err := tx.ServiceInvoice.Delete().Where(serviceinvoice.GroupID(gid), serviceinvoice.IDIn(ids...)).Exec(ctx); err != nil {
			return err
		}
	}
	if _, err := tx.HistoricalEvent.Delete().Where(historicalevent.GroupID(gid), historicalevent.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	_, err = tx.ServiceVisit.Delete().Where(selectedVisits).Exec(ctx)
	return err
}
