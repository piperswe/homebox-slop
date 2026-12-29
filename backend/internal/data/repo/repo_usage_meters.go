package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/metersegment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

var (
	ErrUsageRevision     = errors.New("the meter or reading changed; reload it before trying again")
	ErrUsagePrimary      = errors.New("this item already has a primary distance meter")
	ErrUsageSource       = errors.New("the meter already contains a reading from that source key")
	ErrUsageSegment      = errors.New("this change would move recorded readings between counter segments")
	ErrUsageMeterHistory = errors.New("meter dimension, mode and original coverage cannot change once set; choose a separate meter")
)

type MeterSettings struct {
	Name        string           `json:"name"`
	Dimension   garage.Dimension `json:"dimension"`
	Mode        garage.MeterMode `json:"mode"`
	DisplayUnit string           `json:"displayUnit"`
	Primary     bool             `json:"primary"`
	PriorKnown  bool             `json:"priorKnown"`
	AnnualUse   *string          `json:"annualUse,omitempty" extensions:"x-nullable,x-omitempty"`
}

type MeterUpdate struct {
	MeterSettings
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
}

type MeterSummary struct {
	MeterSettings
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
}

type MeterList struct {
	GroupID         uuid.UUID          `json:"groupId"`
	EntityID        uuid.UUID          `json:"entityId"`
	CanWrite        bool               `json:"canWrite"`
	Eligible        bool               `json:"eligible"`
	HasPrimaryMeter bool               `json:"hasPrimaryMeter"`
	Lifecycle       garage.Lifecycle   `json:"lifecycle"`
	Today           string             `json:"today"`
	TimeZone        string             `json:"timeZone"`
	Meters          []MeterSummary     `json:"meters"`
	Units           []garage.MeterUnit `json:"units"`
	NextCursor      *uuid.UUID         `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type UsagePage struct {
	GroupID    uuid.UUID             `json:"groupId"`
	EntityID   uuid.UUID             `json:"entityId"`
	Meter      MeterSummary          `json:"meter"`
	Lifecycle  garage.Lifecycle      `json:"lifecycle"`
	Latest     *ReadingView          `json:"latest,omitempty"     extensions:"x-nullable,x-omitempty"`
	Stale      bool                  `json:"stale"`
	Forecast   *garage.UsageForecast `json:"forecast,omitempty"   extensions:"x-nullable,x-omitempty"`
	Readings   []ReadingView         `json:"readings"`
	NextCursor *uuid.UUID            `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ReadingView struct {
	garage.UsageObservation
	ID        uuid.UUID `json:"id"`
	SegmentID uuid.UUID `json:"segmentId"`
	Revision  int       `json:"revision"`
	Source    string    `json:"source"`
	Display   string    `json:"display"`
	Known     string    `json:"known"`
	Lifetime  bool      `json:"lifetime"`
}

type ReadingUpdate struct {
	garage.UsageObservation
	ExpectedRevision int    `json:"expectedRevision"`
	RequestKey       string `json:"requestKey"`
	SourceKey        string `json:"sourceKey,omitempty" extensions:"x-nullable,x-omitempty"`
	Reason           string `json:"reason,omitempty"    extensions:"x-nullable,x-omitempty"`
}

type ReadingCorrection struct {
	ID         uuid.UUID               `json:"id"`
	At         time.Time               `json:"at"`
	Actor      string                  `json:"actor"`
	Historical bool                    `json:"historical"`
	Reason     string                  `json:"reason"`
	Before     garage.UsageObservation `json:"before"`
	After      garage.UsageObservation `json:"after"`
}

type ReadingCorrectionPage struct {
	Corrections []ReadingCorrection `json:"corrections"`
	NextCursor  *uuid.UUID          `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

func meterSummary(meter *ent.UsageMeter) (MeterSummary, error) {
	out := MeterSummary{ID: meter.ID, Revision: meter.Revision, MeterSettings: MeterSettings{
		Name: meter.Name, Dimension: garage.Dimension(meter.Dimension), Mode: garage.MeterMode(meter.Mode),
		DisplayUnit: meter.DisplayUnit, Primary: meter.IsPrimary, PriorKnown: meter.PriorKnown,
	}}
	if meter.AnnualOverride != nil {
		display, err := garage.DisplayQuantity(*meter.AnnualOverride, out.DisplayUnit, out.Dimension)
		if err != nil {
			return MeterSummary{}, err
		}
		out.AnnualUse = &display
	}
	return out, nil
}

func usageItem(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (*ent.Entity, error) {
	return db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).WithEntityType().Only(ctx)
}

func meterEligible(item *ent.Entity) bool {
	return item.Quantity == 1 && item.Edges.EntityType != nil && !item.Edges.EntityType.IsLocation
}

func usageMetersForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.UsageMeterQuery {
	return db.UsageMeter.Query().Where(usagemeter.EntityID(itemID),
		usagemeter.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func (r *GarageRepository) ListUsageMeters(ctx context.Context, gid, itemID, cursor uuid.UUID, pageSize int, now time.Time, paused bool) (MeterList, error) {
	item, err := usageItem(ctx, r.db, gid, itemID)
	if err != nil {
		return MeterList{}, err
	}
	collection, err := r.db.Group.Get(ctx, gid)
	if err != nil {
		return MeterList{}, err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return MeterList{}, err
	}
	out := MeterList{GroupID: gid, EntityID: itemID, Eligible: meterEligible(item),
		Lifecycle: itemLifecycle(item), Today: now.In(zone).Format(time.DateOnly), TimeZone: zone.String(),
		Meters: []MeterSummary{}, Units: garage.MeterUnits()}
	stock, err := hasSupplyHistory(ctx, r.db, gid, itemID)
	if err != nil {
		return MeterList{}, err
	}
	out.CanWrite = out.Eligible && !stock && collection.GarageEnabled && !paused
	query := usageMetersForItem(r.db, gid, itemID)
	out.HasPrimaryMeter, err = query.Clone().Where(usagemeter.IsPrimary(true)).Exist(ctx)
	if err != nil {
		return MeterList{}, err
	}
	if cursor != uuid.Nil {
		exists, err := query.Clone().Where(usagemeter.ID(cursor)).Exist(ctx)
		if err != nil {
			return MeterList{}, err
		}
		if !exists {
			return MeterList{}, &ent.NotFoundError{}
		}
		query.Where(usagemeter.IDGT(cursor))
	}
	meters, err := query.Order(ent.Asc(usagemeter.FieldID)).Limit(pageSize + 1).All(ctx)
	if err != nil {
		return MeterList{}, err
	}
	for i, meter := range meters {
		if i == pageSize {
			out.NextCursor = &meters[i-1].ID
			break
		}
		summary, err := meterSummary(meter)
		if err != nil {
			return MeterList{}, err
		}
		out.Meters = append(out.Meters, summary)
	}
	return out, nil
}

func checkPrimaryUsageMeter(ctx context.Context, tx *ent.Tx, itemID, meterID uuid.UUID) error {
	exists, err := tx.UsageMeter.Query().Where(usagemeter.EntityID(itemID), usagemeter.IsPrimary(true),
		usagemeter.IDNEQ(meterID)).Exist(ctx)
	if exists {
		return ErrUsagePrimary
	}
	return err
}

func (r *GarageRepository) SaveUsageMeter(ctx context.Context, tx *ent.Tx, gid, itemID, meterID uuid.UUID, update MeterUpdate, now time.Time) (uuid.UUID, error) {
	item, err := usageItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if !meterEligible(item) {
		return uuid.Nil, ErrGarageIdentity
	}
	if err := requirePhysicalItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	if update.Primary {
		if err := checkPrimaryUsageMeter(ctx, tx, itemID, meterID); err != nil {
			return uuid.Nil, err
		}
	}
	var annual *string
	if update.AnnualUse != nil && *update.AnnualUse != "" {
		value, err := garage.NormalizeQuantity(*update.AnnualUse, update.DisplayUnit, update.Dimension)
		if err != nil {
			return uuid.Nil, err
		}
		annual = &value
	}
	if meterID == uuid.Nil {
		meter, err := tx.UsageMeter.Create().SetEntityID(itemID).SetName(update.Name).
			SetDimension(usagemeter.Dimension(update.Dimension)).SetMode(usagemeter.Mode(update.Mode)).
			SetDisplayUnit(update.DisplayUnit).SetIsPrimary(update.Primary).SetPriorKnown(update.PriorKnown).
			SetNillableAnnualOverride(annual).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		err = tx.MeterSegment.Create().SetMeterID(meter.ID).SetKind(metersegment.KindInitial).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		return meter.ID, err
	}
	meter, err := usageMetersForItem(tx.Client(), gid, itemID).Where(usagemeter.ID(meterID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if meter.Revision != update.ExpectedRevision {
		return uuid.Nil, ErrUsageRevision
	}
	if meter.Dimension != usagemeter.Dimension(update.Dimension) || meter.Mode != usagemeter.Mode(update.Mode) {
		return uuid.Nil, ErrUsageMeterHistory
	}
	if meter.PriorKnown != update.PriorKnown {
		hasReadings, err := meter.QueryReadings().Exist(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		if hasReadings {
			return uuid.Nil, ErrUsageMeterHistory
		}
	}
	builder := tx.UsageMeter.UpdateOneID(meterID).SetName(update.Name).SetDisplayUnit(update.DisplayUnit).
		SetIsPrimary(update.Primary).SetPriorKnown(update.PriorKnown).AddRevision(1).SetUpdatedAt(now)
	switch {
	case annual != nil:
		builder.SetAnnualOverride(*annual)
	case update.AnnualUse != nil:
		builder.ClearAnnualOverride()
	}
	return meterID, builder.Exec(ctx)
}

func (r *GarageRepository) UsageMeter(ctx context.Context, gid, itemID, meterID uuid.UUID) (MeterSummary, error) {
	meter, err := usageMetersForItem(r.db, gid, itemID).Where(usagemeter.ID(meterID)).Only(ctx)
	if err != nil {
		return MeterSummary{}, err
	}
	return meterSummary(meter)
}

func usageReadTx(ctx context.Context, db *ent.Client) (*ent.Tx, error) {
	if db.Dialect() == dialect.Postgres {
		ctx = withChangeSet(ctx)
		return db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	}
	ctx = withChangeSet(ctx)
	return db.Tx(ctx)
}

func usageLocalDay(ctx context.Context, db *ent.Client, gid uuid.UUID, now time.Time) (string, error) {
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return "", err
	}
	zone, err := time.LoadLocation(collection.GarageTimeZone)
	if err != nil {
		return "", err
	}
	return now.In(zone).Format(time.DateOnly), nil
}

func checkUsageSale(item *ent.Entity, date, source string) error {
	lifecycle := itemLifecycle(item)
	if lifecycle != garage.Active && source != "manual" {
		return fmt.Errorf("%w: only manual history can be recorded for former or archived items", garage.ErrUsageInput)
	}
	if lastDay := dispositionLastDay(item); lastDay != "" && date > lastDay {
		return fmt.Errorf("%w: the observation follows the known disposition period", garage.ErrUsageInput)
	}
	return nil
}

func ValidateMeterSettings(update MeterUpdate) error {
	if strings.TrimSpace(update.Name) == "" || len(update.Name) > 100 || strings.ContainsRune(update.Name, 0) {
		return fmt.Errorf("%w: enter a meter name up to 100 bytes", garage.ErrUsageInput)
	}
	if update.Mode != garage.Counter && update.Mode != garage.Trips {
		return fmt.Errorf("%w: choose counter or trips", garage.ErrUsageInput)
	}
	if update.Primary && (update.Dimension != garage.Distance || update.Mode != garage.Counter) {
		return fmt.Errorf("%w: only a distance counter can be primary", garage.ErrUsageInput)
	}
	if update.PriorKnown && update.Mode != garage.Counter {
		return fmt.Errorf("%w: original counter coverage only applies to counters", garage.ErrUsageInput)
	}
	return garage.ValidateMeterUnit(update.Dimension, update.DisplayUnit)
}

func meterReadingCount(ctx context.Context, db *ent.Client, entityIDs ...uuid.UUID) (int, error) {
	return db.UsageReading.Query().Where(usagereading.HasMeterWith(usagemeter.EntityIDIn(entityIDs...))).Count(ctx)
}
