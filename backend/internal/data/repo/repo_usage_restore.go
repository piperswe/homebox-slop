package repo

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

// ValidateRestoredUsage uses the restore transaction and the same domain
// replay as manual writes. SQL foreign keys verify existence, while replay
// verifies ownership within a meter, chronology and normalized values.
func ValidateRestoredUsage(ctx context.Context, tx *sql.Tx, dbDialect string, gid uuid.UUID) error {
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dbDialect, "3"), entsql.Conn{ExecQuerier: tx})))
	var cursor uuid.UUID
	for {
		query := db.UsageMeter.Query().Where(usagemeter.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
		if cursor != uuid.Nil {
			query.Where(usagemeter.IDGT(cursor))
		}
		meters, err := query.WithEntity(func(item *ent.EntityQuery) { item.WithEntityType() }).
			WithReadings(func(readings *ent.UsageReadingQuery) {
				readings.WithCorrectionLinks(func(links *ent.UsageCorrectionLinkQuery) { links.WithCorrection() })
			}).WithSegments().Order(ent.Asc(usagemeter.FieldID)).Limit(50).All(ctx)
		if err != nil {
			return err
		}
		for _, meter := range meters {
			if err := validateRestoredMeter(meter); err != nil {
				return fmt.Errorf("restored meter %s: %w", meter.ID, err)
			}
			cursor = meter.ID
		}
		if len(meters) < 50 {
			return nil
		}
	}
}

func validateRestoredMeter(meter *ent.UsageMeter) error {
	if meter.Edges.Entity == nil || !meterEligible(meter.Edges.Entity) {
		return ErrGarageIdentity
	}
	settings := MeterSettings{
		Name: meter.Name, Dimension: garage.Dimension(meter.Dimension), Mode: garage.MeterMode(meter.Mode),
		DisplayUnit: meter.DisplayUnit, Primary: meter.IsPrimary, PriorKnown: meter.PriorKnown,
	}
	if err := ValidateMeterSettings(MeterUpdate{MeterSettings: settings}); err != nil {
		return err
	}
	if normalized := meter.AnnualOverride; normalized != nil {
		if len(*normalized) > 80 {
			return errUsageStoredHistory
		}
		value, ok := new(big.Rat).SetString(*normalized)
		if !ok || value.Sign() < 0 || value.RatString() != *normalized {
			return errUsageStoredHistory
		}
	}
	state, err := unpackMeterHistory(meter)
	if err != nil {
		return err
	}
	history, err := state.replay()
	if err != nil {
		return err
	}
	if err := state.validateStored(history); err != nil {
		return err
	}
	for _, reading := range meter.Edges.Readings {
		for _, link := range reading.Edges.CorrectionLinks {
			if link.Edges.Correction == nil || link.Edges.Correction.EntityID != meter.EntityID {
				return errUsageStoredHistory
			}
			correction, err := readUsageCorrection(link)
			if err != nil {
				return err
			}
			if err := validateUsageAuditObservation(correction.Before, settings.Dimension, settings.Mode); err != nil {
				return err
			}
			if err := validateUsageAuditObservation(correction.After, settings.Dimension, settings.Mode); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateUsageAuditObservation(observation garage.UsageObservation, dimension garage.Dimension, mode garage.MeterMode) error {
	if err := observation.At.Validate(lastUsageCalendarDay); err != nil {
		return err
	}
	if _, err := garage.NormalizeQuantity(observation.RawValue, observation.Unit, dimension); err != nil {
		return err
	}
	if mode == garage.Trips {
		if observation.TripStart == nil || observation.Transition != nil ||
			garage.CompareUsagePoints(*observation.TripStart, observation.At) >= 0 {
			return errUsageStoredHistory
		}
		return observation.TripStart.Validate(lastUsageCalendarDay)
	}
	if observation.TripStart != nil {
		return errUsageStoredHistory
	}
	transition := observation.Transition
	if transition == nil {
		return nil
	}
	if err := garage.ValidateMeterUnit(dimension, transition.Unit); err != nil {
		return err
	}
	switch transition.Kind {
	case garage.Rollover:
		if transition.PriorFinal != "" || transition.NewStart != "" {
			return errUsageStoredHistory
		}
		_, err := garage.NormalizeQuantity(transition.Capacity, transition.Unit, dimension)
		return err
	case garage.Replacement:
		if transition.Capacity != "" {
			return errUsageStoredHistory
		}
		for _, raw := range []string{transition.PriorFinal, transition.NewStart} {
			if raw == "" {
				continue
			}
			if _, err := garage.NormalizeQuantity(raw, transition.Unit, dimension); err != nil {
				return err
			}
		}
		return nil
	default:
		return errUsageStoredHistory
	}
}
