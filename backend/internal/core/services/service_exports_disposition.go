package services

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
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
	if bounds.From > time.Now().UTC().Add(14*time.Hour).Format(time.DateOnly) {
		return errors.New("disposition period begins in the future")
	}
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
	q = rebindPlaceholders(`SELECT g.currency, g.garage_time_zone, e.garage_disposition_kind,
		e.garage_disposition_precision, e.garage_disposition_date, e.sold_price, e.garage_sale_price_known
		FROM entities e JOIN groups g ON g.id = e.group_entities
		WHERE g.id = ? AND e.garage_disposition_kind <> ''`, dialect)
	rows, err := tx.QueryContext(ctx, q, gid)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	defaults, err := currencies.CollectDefaults()()
	if err != nil {
		return err
	}
	registry := currencies.NewCurrencyService(defaults)
	now := time.Now()
	for rows.Next() {
		var currency, zone string
		var disposition garage.DispositionFields
		var price float64
		var known bool
		if err := rows.Scan(&currency, &zone, &disposition.Kind, &disposition.Precision, &disposition.Date, &price, &known); err != nil {
			return err
		}
		bounds, err := disposition.Bounds()
		if err != nil {
			return err
		}
		local, err := time.LoadLocation(zone)
		if err != nil {
			return err
		}
		if bounds.From > now.In(local).Format(time.DateOnly) {
			return errors.New("disposition period begins in the future")
		}
		if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
			return errors.New("a restored disposition requires valid proceeds")
		}
		if known || price > 0 {
			exponent, ok := registry.Decimals(currency)
			if !ok || garage.ValidateCurrencyExponent(currency, exponent) != nil ||
				math.Round(price*math.Pow10(exponent)) > float64(garage.MaxMinorUnits) {
				return errors.New("a restored disposition requires valid proceeds")
			}
		}
	}
	return rows.Err()
}
