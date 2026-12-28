package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

// ValidateRestoredEnergy checks the remapped references within the restore
// transaction. A reading can have been corrected since the original capture,
// so it need only resolve to a distance counter on this item.
func ValidateRestoredEnergy(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	var cursor uuid.UUID
	const batchSize = 100
	for {
		query := db.GarageEnergyEvent.Query().Where(garageenergyevent.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
		if cursor != uuid.Nil {
			query.Where(garageenergyevent.IDGT(cursor))
		}
		rows, err := query.WithEntity(func(q *ent.EntityQuery) {
			q.WithVehicleProfile().WithEntityType()
		}).WithExpense().WithReading(func(q *ent.UsageReadingQuery) {
			q.WithMeter()
		}).Order(ent.Asc(garageenergyevent.FieldID)).Limit(batchSize).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := validateRestoredEnergy(row, gid); err != nil {
				return fmt.Errorf("restored energy record %s: %w", row.ID, err)
			}
			cursor = row.ID
		}
		if len(rows) < batchSize {
			return nil
		}
	}
}

func validateRestoredEnergy(row *ent.GarageEnergyEvent, gid uuid.UUID) error {
	if row.Edges.Entity == nil || row.Edges.Entity.Edges.VehicleProfile == nil || !meterEligible(row.Edges.Entity) {
		return ErrGarageIdentity
	}
	local, err := time.Parse(time.DateOnly+" 15:04", row.LocalDate+" "+row.LocalTime)
	civilOffset := local.Sub(row.OccurredAt.UTC().Truncate(time.Minute))
	if err != nil || local.Format(time.DateOnly+" 15:04") != row.LocalDate+" "+row.LocalTime ||
		!garage.ValidServiceDay(row.LocalDate) || row.OccurredAt.Year() < 1800 ||
		row.OccurredAt.Nanosecond() != 0 || (civilOffset < -12*time.Hour || civilOffset > 14*time.Hour) ||
		!garage.EnergyStream(row.Stream).Valid() || row.Revision < 1 {
		return garage.ErrEnergyInput
	}
	if row.Removed {
		if row.ExpenseID != nil || row.ReadingID != nil || row.Quantity != "" || row.Station != "" {
			return garage.ErrEnergyInput
		}
		return nil
	}
	if !garage.ServiceText(strings.TrimSpace(row.Station), 160, false) {
		return garage.ErrEnergyInput
	}
	if _, err := energyMeasurementView(row).Normalize(); err != nil {
		return err
	}
	if row.Edges.Expense == nil {
		return garage.ErrEnergyInput
	}
	if err := ValidateGarageEnergyExpense(row.Edges.Expense, gid, row.EntityID, energyCategory(garage.EnergyStream(row.Stream)), row.LocalDate); err != nil {
		return err
	}
	if row.ReadingID != nil {
		reading := row.Edges.Reading
		if reading == nil || reading.Edges.Meter == nil {
			return garage.ErrEnergyInput
		}
		meter := reading.Edges.Meter
		if meter.EntityID != row.EntityID || meter.Dimension != usagemeter.DimensionDistance || meter.Mode != usagemeter.ModeCounter {
			return garage.ErrEnergyInput
		}
	}
	return nil
}
