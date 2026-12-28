package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

func ownershipSaleDay(item *ent.Entity) string {
	if disposition := dispositionFields(item); disposition != nil && disposition.Kind == garage.DispositionSale &&
		disposition.Precision == garage.DispositionDay {
		return disposition.Date
	}
	if garage.HasInventoryDate(item.SoldDate) {
		return item.SoldDate.String()
	}
	return ""
}

func retainedOwnershipParts(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, saleDay string) ([]*ent.GarageComponent, error) {
	parts, err := db.GarageComponent.Query().Where(
		garagecomponent.Or(garagecomponent.OriginalHostID(itemID), garagecomponent.DesignatedHostID(itemID)),
		garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)),
			entity.Not(vehicleDispositionPredicate())),
	).WithPart().Order(ent.Asc(garagecomponent.FieldID)).All(ctx)
	if err != nil || len(parts) == 0 {
		return parts, err
	}
	active := []predicate.GarageInstallationRevision{garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false)}
	if saleDay == "" {
		active = append(active, garageinstallationrevision.EndDate(""))
	} else {
		active = append(active, garageinstallationrevision.StartDateLTE(saleDay),
			garageinstallationrevision.Or(garageinstallationrevision.EndDate(""), garageinstallationrevision.EndDateGT(saleDay)))
	}
	current, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid), garageinstallation.HostID(itemID),
		garageinstallation.HasRevisionsWith(active...),
	).Select(garageinstallation.FieldPartID).All(ctx)
	if err != nil {
		return nil, err
	}
	roots := make([]uuid.UUID, 0, len(current))
	for _, i := range current {
		roots = append(roots, i.PartID)
	}
	included, err := includedAssemblyParts(ctx, db, gid, saleDay, roots)
	if err != nil {
		return nil, err
	}
	mounted := make(map[uuid.UUID]bool, len(included))
	for _, id := range included {
		mounted[id] = true
	}
	out := make([]*ent.GarageComponent, 0, len(parts))
	for _, part := range parts {
		if !mounted[part.PartID] {
			out = append(out, part)
		}
	}
	return out, nil
}

func buyerPartsEntries(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, fields garage.BuyerHistorySelection, today, saleDay string) ([]garage.BuyerHistoryEntry, error) {
	var entries []garage.BuyerHistoryEntry
	if fields.Build {
		start := []predicate.GarageInstallationRevision{garageinstallationrevision.StartDateNEQ(""), garageinstallationrevision.StartDateLTE(today)}
		end := []predicate.GarageInstallationRevision{garageinstallationrevision.EndDateNEQ(""), garageinstallationrevision.EndDateLTE(today)}
		if fields.From != "" {
			start = append(start, garageinstallationrevision.StartDateGTE(fields.From))
			end = append(end, garageinstallationrevision.EndDateGTE(fields.From))
		}
		if fields.To != "" {
			start = append(start, garageinstallationrevision.StartDateLTE(fields.To))
			end = append(end, garageinstallationrevision.EndDateLTE(fields.To))
		}
		rows, err := db.GarageInstallationRevision.Query().Where(garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false),
			garageinstallationrevision.HasInstallationWith(garageinstallation.GroupID(gid), garageinstallation.HostID(itemID)),
			garageinstallationrevision.Or(garageinstallationrevision.And(start...), garageinstallationrevision.And(end...)),
		).WithInstallation(func(q *ent.GarageInstallationQuery) { q.WithPart() }).
			Order(ent.Asc(garageinstallationrevision.FieldStartDate, garageinstallationrevision.FieldStartOrder, garageinstallationrevision.FieldID)).
			Limit(buyerHistoryMaxRows + 1).All(ctx)
		if err != nil {
			return nil, err
		}
		if len(rows) > buyerHistoryMaxRows {
			return nil, errBuyerHistoryRowLimit
		}
		for _, row := range rows {
			if row.StartDate <= today && fields.Includes(row.StartDate, row.StartDate) {
				label := "Component fitted"
				if row.Observed {
					label = "Existing fitment observed"
				}
				entries = append(entries, garage.BuyerHistoryEntry{Date: row.StartDate, DateTo: row.StartDate, Kind: "build",
					Operations: []string{label}, Title: row.Edges.Installation.Edges.Part.Name})
			}
			if row.EndDate != "" && row.EndDate <= today && fields.Includes(row.EndDate, row.EndDate) {
				entries = append(entries, garage.BuyerHistoryEntry{Date: row.EndDate, DateTo: row.EndDate, Kind: "build",
					Operations: []string{"Component removed"}, Title: row.Edges.Installation.Edges.Part.Name})
			}
		}
	}
	if fields.RetainedParts {
		rows, err := retainedOwnershipParts(ctx, db, gid, itemID, saleDay)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.OriginalHostID != nil && *row.OriginalHostID == itemID && row.Origin == garagecomponent.OriginFactory {
				entries = append(entries, garage.BuyerHistoryEntry{Kind: "retained_part", Title: row.Edges.Part.Name,
					Operations: []string{"Original component retained"}, Provenance: string(row.Confidence)})
			}
		}
	}
	return entries, nil
}
