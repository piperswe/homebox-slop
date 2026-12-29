package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
)

type GarageWheelWarrantySource struct {
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
	Distance string    `json:"distance"`
	Unit     string    `json:"unit"`
	Months   int       `json:"months"`
	Notes    string    `json:"notes"`
}

type GarageWheelWarrantyAdoption struct {
	ServiceCommand
	GarageCoverageFields
	SourceID uuid.UUID `json:"sourceId"`
}

func garageWheelWarrantySource(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, wheel *ent.GarageWheelItem) (*GarageWheelWarrantySource, error) {
	if wheel == nil || !wheelHasWarrantyFacts(wheel) {
		return nil, nil
	}
	already, err := coverageTermsForItem(db, gid, itemID).Where(garagecoverageterm.WheelSourceID(wheel.ID)).Exist(ctx)
	if err != nil || already {
		return nil, err
	}
	return &GarageWheelWarrantySource{ID: wheel.ID, Revision: wheel.Revision, Distance: wheel.WarrantyDistance,
		Unit: wheel.WarrantyUnit, Months: wheel.WarrantyMonths, Notes: wheel.WarrantyNotes}, nil
}

func wheelHasWarrantyFacts(wheel *ent.GarageWheelItem) bool {
	return wheel.WarrantyDistance != "" || wheel.WarrantyMonths != 0 || wheel.WarrantyNotes != ""
}

func (r *GarageRepository) AdoptGarageWheelWarranty(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, in GarageWheelWarrantyAdoption, now time.Time) (uuid.UUID, error) {
	if _, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	wheel, err := wheelItems(tx.Client(), gid).Where(garagewheelitem.ID(in.SourceID), garagewheelitem.ItemID(itemID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if wheel.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	if !wheelHasWarrantyFacts(wheel) || in.Kind != "tire" {
		return uuid.Nil, fmt.Errorf("%w: select a saved wheel warranty", garage.ErrOwnershipInput)
	}
	in.Name, in.Provider = strings.TrimSpace(in.Name), strings.TrimSpace(in.Provider)
	normalizeCoverageFlags(&in.GarageCoverageFields)
	dimension, err := validateGarageCoverage(in.GarageCoverageFields, false)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateGarageWarrantyUsage(ctx, tx.Client(), gid, itemID, in.GarageCoverageFields, dimension); err != nil {
		return uuid.Nil, err
	}
	return createGarageCoverage(ctx, tx, itemID, GarageCoverageUpdate{GarageCoverageFields: in.GarageCoverageFields}, false, &wheel.ID, now)
}

func garageMountedWarrantyEvidence(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, today string, in GarageCoverageFields) (garage.WarrantyUsage, error) {
	if in.StartsOn == "" || in.StartsOn > today || today < "1800-01-01" {
		return garage.WarrantyUsage{}, nil
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return garage.WarrantyUsage{}, err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return garage.WarrantyUsage{}, err
	}
	date, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return garage.WarrantyUsage{}, err
	}
	midday := time.Date(date.Year(), date.Month(), date.Day(), 12, 0, 0, 0, zone)
	cutoff := reminders.NextCalendarDay(midday, zone).Add(-time.Nanosecond)
	start := garage.UsagePoint{Date: max(in.StartsOn, "1800-01-01"), Time: "00:00", Order: 1}
	mounted, err := componentUsageInSnapshot(ctx, db, gid, itemID, garage.Distance, "", in.UsageUnit, cutoff,
		garage.MountedUsageOptions{From: &start})
	if err != nil {
		return garage.WarrantyUsage{}, err
	}
	stale := garage.WarrantyReadingStale(mounted.MeasuredThrough, today)
	for _, stored := range mounted.StoredPeriods {
		if stored.Start.Date <= mounted.MeasuredThrough && garage.CompareUsagePoints(stored.End, mounted.Through) == 0 {
			stale = false
			break
		}
	}
	return garage.WarrantyUsage{Known: mounted.KnownNormalized, MeasuredThrough: mounted.MeasuredThrough,
		Complete: len(mounted.Gaps) == 0 && len(mounted.GapPeriods) == 0, Stale: stale}, nil
}
