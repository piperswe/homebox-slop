package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/invoiceallocation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceinvoice"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
)

func linkGarageServiceEvidence(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, document *ent.GarageDocument, target GarageDocumentTarget, now time.Time) (uuid.UUID, error) {
	parent, bump, err := documentServiceParent(ctx, tx, gid, itemID, target, now)
	if err != nil {
		return uuid.Nil, err
	}
	links := tx.ServiceEvidence.Query().Where(parent.evidence())
	prior, err := links.Clone().Where(serviceevidence.AttachmentID(document.AttachmentID)).Only(ctx)
	if !ent.IsNotFound(err) {
		if err != nil {
			return uuid.Nil, err
		}
		return prior.ID, nil
	}
	count, err := links.Count(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if count >= 25 {
		return uuid.Nil, fmt.Errorf("%w: link at most 25 evidence files to a service record", garage.ErrOwnershipInput)
	}
	kind := "service_history"
	if document.Category == garageInvoiceKind {
		kind = "receipt"
	}
	newLink, err := addServiceEvidence(ctx, tx, gid, parent, EvidenceLink{AttachmentID: document.AttachmentID, Kind: kind})
	if err != nil {
		return uuid.Nil, err
	}
	return newLink.ID, bump()
}

func documentServiceParent(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, target GarageDocumentTarget, now time.Time) (serviceParent, func() error, error) {
	visitScope := servicevisit.And(servicevisit.GroupID(gid), servicevisit.EntityID(itemID))
	switch target.Kind {
	case garageVisitKind:
		row, err := tx.ServiceVisit.Query().Where(visitScope, servicevisit.ID(target.ID)).Only(ctx)
		if err != nil {
			return serviceParent{}, nil, err
		}
		if row.Revision != target.ExpectedRevision {
			return serviceParent{}, nil, ErrOwnershipRevision
		}
		return serviceParent{visit: &row.ID}, func() error {
			return tx.ServiceVisit.UpdateOne(row).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
		}, nil
	case "historical_event":
		row, err := tx.HistoricalEvent.Query().Where(historicalevent.GroupID(gid),
			historicalevent.EntityID(itemID), historicalevent.ID(target.ID)).Only(ctx)
		if err != nil {
			return serviceParent{}, nil, err
		}
		if row.Revision != target.ExpectedRevision {
			return serviceParent{}, nil, ErrOwnershipRevision
		}
		return serviceParent{history: &row.ID}, func() error {
			return tx.HistoricalEvent.UpdateOne(row).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
		}, nil
	case garageInvoiceKind:
		row, err := tx.InvoiceAllocation.Query().Where(invoiceallocation.HasVisitWith(visitScope),
			invoiceallocation.HasInvoiceWith(serviceinvoice.GroupID(gid), serviceinvoice.ID(target.ID))).QueryInvoice().Only(ctx)
		if err != nil {
			return serviceParent{}, nil, err
		}
		if row.Revision != target.ExpectedRevision {
			return serviceParent{}, nil, ErrOwnershipRevision
		}
		return serviceParent{invoice: &row.ID}, func() error {
			return tx.ServiceInvoice.UpdateOne(row).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
		}, nil
	default:
		return serviceParent{}, nil, garage.ErrOwnershipInput
	}
}
