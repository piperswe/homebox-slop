package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagevaluationpoint"
)

func ValidateRestoredOwnershipCosts(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dialect, "3"), entsql.Conn{ExecQuerier: tx})))
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return err
	}
	rows, err := db.GarageExpense.Query().Where(garageexpense.GroupID(gid)).WithEntity(func(q *ent.EntityQuery) { q.WithEntityType().WithGroup() }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		entity := row.Edges.Entity
		if entity.Edges.Group == nil || entity.Edges.Group.ID != gid || !meterEligible(entity) {
			return fmt.Errorf("%w: invalid expense owner", garage.ErrOwnershipCost)
		}
		in := GarageExpenseInput{Date: row.Date, Category: garage.CostCategory(row.Category), Kind: row.Kind, Title: row.Title,
			Notes: row.Notes, AmountMinor: row.AmountMinor, Currency: row.Currency, ConvertedMinor: row.ConvertedMinor,
			ConversionSource: row.ConversionSource, CurrencyExponent: row.CurrencyExponent, CollectionExponent: row.ConvertedExponent,
			AttachmentID: row.AttachmentID, CreditVisitID: row.CreditVisitID, RenewalTermID: row.RenewalTermID, CoverageTermID: row.CoverageTermID, ProjectID: row.ProjectID, PurchaseItemID: row.PurchaseItemID}
		if err := validateStoredExpenseConversion(row, g.Currency); err != nil {
			return err
		}
		if err := validateGarageExpense(in, g.Currency, serviceRestoredLastDay); err != nil {
			return err
		}
		if err := validateGarageExpenseReferences(ctx, db, gid, row.EntityID, row.ID, in); err != nil {
			return err
		}
	}
	valuations, err := db.GarageValuationPoint.Query().Where(garagevaluationpoint.GroupID(gid)).
		WithEntity(func(q *ent.EntityQuery) { q.WithEntityType().WithGroup() }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range valuations {
		entity := row.Edges.Entity
		if entity.Edges.Group == nil || entity.Edges.Group.ID != gid || !meterEligible(entity) || row.Currency != g.Currency ||
			!garage.ValidServiceDay(row.Date) || !garage.ServiceText(row.Source, 255, true) {
			return fmt.Errorf("%w: invalid valuation", garage.ErrOwnershipCost)
		}
		if err := (garage.CostAmount{Currency: row.Currency, Minor: row.AmountMinor, Exponent: row.CurrencyExponent}).Validate(); err != nil {
			return err
		}
	}
	return nil
}

func countOwnershipHistory(ctx context.Context, db *ent.Client, gid uuid.UUID, itemIDs []uuid.UUID) (int, error) {
	expenses, err := db.GarageExpense.Query().Where(garageexpense.GroupID(gid), garageexpense.EntityIDIn(itemIDs...)).Count(ctx)
	if err != nil {
		return 0, err
	}
	valuations, err := db.GarageValuationPoint.Query().Where(garagevaluationpoint.GroupID(gid), garagevaluationpoint.EntityIDIn(itemIDs...)).Count(ctx)
	return expenses + valuations, err
}
