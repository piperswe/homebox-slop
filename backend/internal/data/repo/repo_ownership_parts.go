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

func retainedOwnershipParts(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, day string, factoryOnly bool) ([]*ent.GarageComponent, error) {
	active := []predicate.GarageInstallationRevision{
		garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false),
		garageinstallationrevision.StartDateLTE(day),
		garageinstallationrevision.Or(garageinstallationrevision.EndDate(""), garageinstallationrevision.EndDateGT(day)),
	}
	current, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid), garageinstallation.HostID(itemID),
		garageinstallation.HasRevisionsWith(active...),
	).Select(garageinstallation.FieldPartID).All(ctx)
	if err != nil {
		return nil, err
	}
	roots := make([]uuid.UUID, 0, len(current))
	for _, row := range current {
		roots = append(roots, row.PartID)
	}
	included, err := includedAssemblyParts(ctx, db, gid, day, roots)
	if err != nil {
		return nil, err
	}
	query := db.GarageComponent.Query().Where(
		garagecomponent.Or(garagecomponent.OriginalHostID(itemID), garagecomponent.DesignatedHostID(itemID)),
		garagecomponent.HasPartWith(entity.HasGroupWith(group.ID(gid)), entity.Not(vehicleDispositionPredicate())),
		garagecomponent.PartIDNotIn(included...),
	)
	if factoryOnly {
		query.Where(garagecomponent.OriginalHostID(itemID), garagecomponent.OriginEQ(garagecomponent.OriginFactory)).
			Limit(buyerHistoryMaxRows + 1)
	}
	return query.WithPart().Order(ent.Asc(garagecomponent.FieldID)).All(ctx)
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
		day := today
		if saleDay != "" {
			day = saleDay
		}
		rows, err := retainedOwnershipParts(ctx, db, gid, itemID, day, true)
		if err != nil {
			return nil, err
		}
		if len(rows) > buyerHistoryMaxRows || (len(rows) == buyerHistoryMaxRows && len(entries) != 0) {
			return nil, errBuyerHistoryRetainedLimit
		}
		for _, row := range rows {
			entries = append(entries, garage.BuyerHistoryEntry{Kind: "retained_part", Title: row.Edges.Part.Name,
				Operations: []string{"Original component retained"}, Provenance: string(row.Confidence)})
		}
	}
	return entries, nil
}
