package repo

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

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
	if normalized := meter.AnnualOverride; normalized != nil && !validRestoredAnnualUsage(*normalized, settings.Dimension) {
		return errUsageStoredHistory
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
		if !garage.ServiceText(reading.Source, 100, true) ||
			(reading.SourceKey != nil && !garage.ServiceText(*reading.SourceKey, 255, false)) {
			return errUsageStoredHistory
		}
		for _, link := range reading.Edges.CorrectionLinks {
			row := link.Edges.Correction
			if row == nil || row.EntityID != meter.EntityID || !garage.ServiceText(row.ActorLabel, 255, true) ||
				!garage.ServiceText(row.Reason, 2000, true) || !validRestoredUsageAuditJSON(row.OldValue) || !validRestoredUsageAuditJSON(row.NewValue) {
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

func validRestoredAnnualUsage(raw string, dimension garage.Dimension) bool {
	if len(raw) > 80 || !validRestoredScheduleQuantity(raw) {
		return false
	}
	// The saved unit may have changed since the override was entered.
	for _, unit := range garage.MeterUnits() {
		if unit.Dimension != dimension {
			continue
		}
		display, err := garage.DisplayQuantity(raw, unit.Key, dimension)
		if err != nil {
			continue
		}
		normalized, err := garage.NormalizeQuantity(display, unit.Key, dimension)
		if err == nil && normalized == raw {
			return true
		}
	}
	return false
}

func validRestoredUsageAuditJSON(raw string) bool {
	const maxCorrectionValueBytes = 16384
	return len(raw) <= maxCorrectionValueBytes && utf8.ValidString(raw)
}

func validateUsageAuditObservation(observation garage.UsageObservation, dimension garage.Dimension, mode garage.MeterMode) error {
	if err := observation.At.Validate(lastUsageCalendarDay); err != nil {
		return err
	}
	quantity, err := garage.NormalizeQuantity(observation.RawValue, observation.Unit, dimension)
	if err != nil {
		return err
	}
	if mode == garage.Trips {
		if observation.TripStart == nil || observation.Transition != nil ||
			garage.CompareUsagePoints(*observation.TripStart, observation.At) >= 0 {
			return errUsageStoredHistory
		}
		start := observation.TripStart
		if start.Date == observation.At.Date && start.Time != "" && observation.At.Time != "" && observation.At.Time < start.Time {
			return errUsageStoredHistory
		}
		return start.Validate(lastUsageCalendarDay)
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
	observed, _ := new(big.Rat).SetString(quantity)
	switch transition.Kind {
	case garage.Rollover:
		if transition.PriorFinal != "" || transition.NewStart != "" {
			return errUsageStoredHistory
		}
		capacity, err := garage.NormalizeQuantity(transition.Capacity, transition.Unit, dimension)
		if err != nil {
			return err
		}
		limit, _ := new(big.Rat).SetString(capacity)
		if limit.Cmp(observed) <= 0 {
			return errUsageStoredHistory
		}
		return nil
	case garage.Replacement:
		if transition.Capacity != "" {
			return errUsageStoredHistory
		}
		for _, raw := range []string{transition.PriorFinal, transition.NewStart} {
			if raw == "" {
				continue
			}
			normalized, err := garage.NormalizeQuantity(raw, transition.Unit, dimension)
			if err != nil {
				return err
			}
			if raw == transition.NewStart {
				start, _ := new(big.Rat).SetString(normalized)
				if start.Cmp(observed) > 0 {
					return errUsageStoredHistory
				}
			}
		}
		return nil
	default:
		return errUsageStoredHistory
	}
}
