package services

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func checkArchiveDispositionRow(row map[string]any) error {
	kind, _ := row["garage_disposition_kind"].(string)
	if kind == "" {
		return nil
	}
	precision, _ := row["garage_disposition_precision"].(string)
	date, _ := row["garage_disposition_date"].(string)
	notes, _ := row["garage_disposition_notes"].(string)
	d := garage.DispositionFields{Kind: garage.DispositionKind(kind), Precision: garage.DispositionPrecision(precision), Date: date, Notes: notes}
	if err := d.Validate(); err != nil {
		return err
	}
	bounds, _ := d.Bounds()
	if raw, ok := row["purchase_date"].(string); ok && bounds.To != "" {
		purchase, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil || types.DateFromDBTime(purchase).String() > bounds.To {
			return errors.New("disposition period precedes the acquisition date")
		}
	}
	if d.Kind == garage.DispositionSale && d.Precision == garage.DispositionDay {
		raw, _ := row["sold_date"].(string)
		sold, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil || types.DateFromDBTime(sold).String() != date {
			return errors.New("disposition date does not match the inventory sale date")
		}
	} else if row["sold_date"] != nil {
		return errors.New("only exact-date sales may have an inventory sale date")
	}
	return nil
}

func validateRestoredDispositions(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	q := rebindPlaceholders(`SELECT count(*) FROM entities e
		LEFT JOIN vehicle_profiles vp ON vp.entity_id = e.id
		LEFT JOIN entity_types et ON e.entity_type_entities = et.id
		WHERE e.group_entities = ? AND e.garage_disposition_kind <> ''
		  AND (vp.id IS NULL OR et.id IS NULL OR et.is_location OR e.quantity <> 1
		       OR e.sold_price < 0)`, dialect)
	var bad int
	if err := tx.QueryRowContext(ctx, q, gid).Scan(&bad); err != nil {
		return err
	}
	if bad != 0 {
		return errors.New("a restored disposition requires an eligible vehicle and valid proceeds")
	}
	return nil
}
