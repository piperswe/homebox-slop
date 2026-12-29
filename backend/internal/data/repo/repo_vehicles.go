package repo

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceappointment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

var (
	ErrVehicleRevision   = errors.New("the vehicle profile changed; reload it before trying again")
	ErrVehicleIneligible = errors.New("choose an active, single-unit item that is not a location")
	ErrVehicleReview     = errors.New("review the identifier warnings before saving")
	ErrVehicleKind       = errors.New("this version cannot edit the vehicle kind or definition")
	ErrGarageResume      = errors.New("review pending work before returning this vehicle to Active")
	firstInventoryDate   = time.Date(100, 1, 1, 0, 0, 0, 0, time.UTC)
	standardVIN          = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)
)

type VehicleSummary struct {
	EntityID     uuid.UUID        `json:"entityId"`
	Name         string           `json:"name"`
	Manufacturer string           `json:"manufacturer"`
	Model        string           `json:"model"`
	Kind         string           `json:"kind,omitempty"      extensions:"x-nullable,x-omitempty"`
	OpenIssues   int              `json:"openIssues"`
	ModelYear    *int             `json:"modelYear,omitempty" extensions:"x-nullable,x-omitempty"`
	Lifecycle    garage.Lifecycle `json:"lifecycle"`
}

type VehicleListEntry struct {
	VehicleSummary
	Item *EntitySummary `json:"item,omitempty" extensions:"x-nullable,x-omitempty"`
}

type VehiclePage struct {
	GroupID    uuid.UUID          `json:"groupId"`
	Enabled    bool               `json:"enabled"`
	CanWrite   bool               `json:"canWrite"`
	Vehicles   []VehicleListEntry `json:"vehicles"`
	NextCursor *uuid.UUID         `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type VehicleQuery struct {
	Lifecycle   garage.Lifecycle
	Kind        string
	Search      string
	Cursor      uuid.UUID
	Limit       int
	IncludeItem bool
}

type VehicleDescription struct {
	ModelYear  *int   `json:"modelYear,omitempty" validate:"omitempty,min=1800,max=2200" extensions:"x-nullable,x-omitempty"`
	Market     string `json:"market"              validate:"max_bytes=64"`
	Generation string `json:"generation"          validate:"max_bytes=64"`
	Trim       string `json:"trim"                validate:"max_bytes=64"`
	Powertrain string `json:"powertrain"          validate:"max_bytes=64"`
	Drivetrain string `json:"drivetrain"          validate:"max_bytes=64"`
	PaintCode  string `json:"paintCode"           validate:"max_bytes=64"`
}

type VehicleIdentifiers struct {
	VIN         string `json:"vin"`
	FrameNumber string `json:"frameNumber"`
	ItemSerial  string `json:"itemSerial"`
}

type VehicleProfileData struct {
	VehicleDescription
	Kind              string                     `json:"kind"`
	DefinitionVersion int                        `json:"definitionVersion"`
	Revision          int                        `json:"revision"`
	Capabilities      garage.VehicleCapabilities `json:"capabilities"`
	Identifiers       *VehicleIdentifiers        `json:"identifiers,omitempty" extensions:"x-nullable,x-omitempty"`
	Editable          bool                       `json:"editable"`
}

type VehicleActivity struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Name string    `json:"name,omitempty" extensions:"x-nullable,x-omitempty"`

	// How exact the event's date is, and the days it falls between when it is a
	// partial date. At is then only the time it was recorded.
	Precision string `json:"precision,omitempty" extensions:"x-nullable,x-omitempty"`
	DateFrom  string `json:"dateFrom,omitempty"  extensions:"x-nullable,x-omitempty"`
	DateTo    string `json:"dateTo,omitempty"    extensions:"x-nullable,x-omitempty"`
}

type VehicleDetail struct {
	VehicleSummary
	GroupID                   uuid.UUID                 `json:"groupId"`
	Enabled                   bool                      `json:"enabled"`
	CanWrite                  bool                      `json:"canWrite"`
	CanEnable                 bool                      `json:"canEnable"`
	HasIssueHistory           bool                      `json:"hasIssueHistory"`
	Profile                   *VehicleProfileData       `json:"profile,omitempty"                   extensions:"x-nullable,x-omitempty"`
	ItemSerial                *string                   `json:"itemSerial,omitempty"                extensions:"x-nullable,x-omitempty"`
	PhotoID                   *uuid.UUID                `json:"photoId,omitempty"                   extensions:"x-nullable,x-omitempty"`
	Location                  *VehicleLocation          `json:"location,omitempty"                  extensions:"x-nullable,x-omitempty"`
	Currency                  string                    `json:"currency"`
	TimeZone                  string                    `json:"timeZone"`
	PurchasePrice             float64                   `json:"purchasePrice"`
	EstimatedMarketValue      *float64                  `json:"estimatedMarketValue,omitempty"      extensions:"x-nullable,x-omitempty"`
	PendingMaintenance        int                       `json:"pendingMaintenance"`
	PendingSchedules          int                       `json:"pendingSchedules"`
	ScheduleProjectionLimited bool                      `json:"scheduleProjectionLimited,omitempty"`
	Disposition               *garage.DispositionFields `json:"disposition,omitempty"               extensions:"x-nullable,x-omitempty"`
	Activity                  []VehicleActivity         `json:"activity"`
}

type VehicleLocation struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type VehicleUpdate struct {
	VehicleDescription
	Kind              string                      `json:"kind"                   validate:"required,max_bytes=64"`
	ExpectedRevision  int                         `json:"expectedRevision"       validate:"min=0"`
	RequestKey        string                      `json:"requestKey"             validate:"required,max_bytes=255"`
	Capabilities      *garage.VehicleCapabilities `json:"capabilities,omitempty" extensions:"x-nullable,x-omitempty"`
	VIN               string                      `json:"vin"                    validate:"max_bytes=255"`
	FrameNumber       string                      `json:"frameNumber"            validate:"max_bytes=255"`
	ReviewIdentifiers bool                        `json:"reviewIdentifiers"`
}

type VehicleReview struct {
	Warnings []string `json:"warnings"`
}

func vehicleDispositionPredicate() predicate.Entity {
	return entity.Or(entity.GarageDispositionKindNEQ(""), entity.And(entity.SoldDateNotNil(), entity.SoldDateGTE(firstInventoryDate)))
}

func vehicleActivePredicate() predicate.Entity {
	return entity.And(entity.Archived(false), entity.Not(vehicleDispositionPredicate()))
}

func vehicleCandidateQuery(db *ent.Client, gid uuid.UUID) *ent.EntityQuery {
	return db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		entity.QuantityEQ(1), vehicleActivePredicate(), entity.Not(entity.HasVehicleProfile()), entity.Not(entity.HasCableProfile()),
		func(sel *entsql.Selector) {
			itemID := sel.C(entity.FieldID)
			wheels := entsql.Table(garagewheelitem.Table)
			sel.Where(entsql.NotExists(entsql.Select(wheels.C(garagewheelitem.FieldID)).From(wheels).
				Where(entsql.ColumnsEQ(wheels.C(garagewheelitem.FieldItemID), itemID))))
			stock := entsql.Table(garagestockmovement.Table)
			sel.Where(entsql.NotExists(entsql.Select(stock.C(garagestockmovement.FieldID)).From(stock).
				Where(entsql.And(entsql.EQ(stock.C(garagestockmovement.FieldGroupID), gid), entsql.Or(
					entsql.ColumnsEQ(stock.C(garagestockmovement.FieldItemID), itemID),
					entsql.ColumnsEQ(stock.C(garagestockmovement.FieldPurchaseItemID), itemID),
				)))))
		},
	)
}

func (r *GarageRepository) ListVehicles(ctx context.Context, gid uuid.UUID, options VehicleQuery) (VehiclePage, error) {
	q := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.HasVehicleProfile())
	switch options.Lifecycle {
	case garage.Active:
		q.Where(vehicleActivePredicate())
	case garage.Former:
		q.Where(vehicleDispositionPredicate())
	case garage.Archived:
		q.Where(entity.Archived(true), entity.Not(vehicleDispositionPredicate()))
	}
	if options.Kind != "" {
		q.Where(entity.HasVehicleProfileWith(vehicleprofile.Kind(options.Kind)))
	}
	q.WithVehicleProfile(func(q *ent.VehicleProfileQuery) {
		q.Select(vehicleprofile.FieldKind, vehicleprofile.FieldModelYear)
	})
	return vehiclePage(ctx, q, options)
}

func (r *GarageRepository) ListVehicleCandidates(ctx context.Context, gid uuid.UUID, options VehicleQuery, suggested bool) (VehiclePage, error) {
	q := vehicleCandidateQuery(r.db, gid)
	if suggested {
		ids, err := vehicleSuggestionTags(ctx, r.db, gid)
		if err != nil {
			return VehiclePage{}, err
		}
		q.Where(entity.HasTagWith(tag.IDIn(ids...)))
	}
	return vehiclePage(ctx, q, options)
}

func vehiclePage(ctx context.Context, q *ent.EntityQuery, options VehicleQuery) (VehiclePage, error) {
	maxRows := options.Limit
	if maxRows < 1 || maxRows > 100 {
		maxRows = 30
	}
	if options.Cursor != uuid.Nil {
		q.Where(entity.IDGT(options.Cursor))
	}
	if search := strings.TrimSpace(options.Search); search != "" {
		q.Where(entity.Or(entity.NameContainsFold(search),
			entity.ManufacturerContainsFold(search), entity.ModelNumberContainsFold(search)))
	}
	if options.IncludeItem {
		q = withEntitySummaryEdges(q)
	} else {
		q.Select(entity.FieldName, entity.FieldManufacturer, entity.FieldModelNumber, entity.FieldArchived, entity.FieldSoldDate, entity.FieldGarageDispositionKind)
	}
	rows, err := q.Order(ent.Asc(entity.FieldID)).Limit(maxRows + 1).All(ctx)
	if err != nil {
		return VehiclePage{}, err
	}
	out := VehiclePage{Vehicles: make([]VehicleListEntry, 0, min(len(rows), maxRows))}
	for _, item := range rows[:min(len(rows), maxRows)] {
		entry := VehicleListEntry{VehicleSummary: summarizeVehicle(item)}
		if options.IncludeItem {
			summary := mapEntitySummary(item)
			entry.Item = &summary
		}
		out.Vehicles = append(out.Vehicles, entry)
	}
	if len(rows) > maxRows {
		out.NextCursor = &rows[maxRows-1].ID
	}
	return out, nil
}

func summarizeVehicle(item *ent.Entity) VehicleSummary {
	out := VehicleSummary{EntityID: item.ID, Name: item.Name, Manufacturer: item.Manufacturer,
		Model: item.ModelNumber, Lifecycle: itemLifecycle(item)}
	if p := item.Edges.VehicleProfile; p != nil {
		out.Kind, out.ModelYear = p.Kind, p.ModelYear
	}
	return out
}

func vehicleItem(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (*ent.Entity, error) {
	return db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		WithEntityType().WithVehicleProfile().Only(ctx)
}

func eligibleVehicle(item *ent.Entity) bool {
	return item.Quantity == 1 && item.Edges.EntityType != nil && !item.Edges.EntityType.IsLocation &&
		itemLifecycle(item) == garage.Active
}

func hasWheelMetadata(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (bool, error) {
	return wheelItems(db, gid).Where(garagewheelitem.ItemID(id)).Exist(ctx)
}

func (r *GarageRepository) GetVehicle(ctx context.Context, gid, id uuid.UUID, itemDetails EntityOut, definitions garage.VehicleDefinitions, identifiers bool) (VehicleDetail, error) {
	item, err := vehicleItem(ctx, r.db, gid, id)
	if err != nil {
		return VehicleDetail{}, err
	}
	out := VehicleDetail{VehicleSummary: summarizeVehicle(item), GroupID: gid, CanEnable: eligibleVehicle(item) && item.Edges.VehicleProfile == nil,
		PhotoID: itemDetails.ImageID, PurchasePrice: item.PurchasePrice, EstimatedMarketValue: item.EstimatedMarketValue,
		Activity: []VehicleActivity{}, Disposition: dispositionFields(item)}
	if out.CanEnable {
		stock, err := hasSupplyHistory(ctx, r.db, gid, id)
		if err != nil {
			return VehicleDetail{}, err
		}
		cable, err := r.db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.HasCableProfile()).Exist(ctx)
		if err != nil {
			return VehicleDetail{}, err
		}
		if stock || cable {
			out.CanEnable = false
		} else {
			wheel, err := hasWheelMetadata(ctx, r.db, gid, id)
			if err != nil {
				return VehicleDetail{}, err
			}
			out.CanEnable = !wheel
		}
	}
	records, err := countIssueInventory(ctx, r.db, gid, id)
	if err != nil {
		return VehicleDetail{}, err
	}
	out.HasIssueHistory = records.total() > 0
	if itemDetails.Location != nil {
		out.Location = &VehicleLocation{ID: itemDetails.Location.ID, Name: itemDetails.Location.Name}
	}
	if identifiers {
		out.ItemSerial = &item.SerialNumber
	}
	if p := item.Edges.VehicleProfile; p != nil {
		out.Profile = profileData(p, definitions)
		if identifiers {
			out.Profile.Identifiers = &VehicleIdentifiers{VIN: p.Vin, FrameNumber: p.FrameNumber, ItemSerial: item.SerialNumber}
		}
		out.Activity, out.PendingMaintenance, err = r.vehicleActivity(ctx, gid, item, p)
	}
	return out, err
}

func profileData(p *ent.VehicleProfile, definitions garage.VehicleDefinitions) *VehicleProfileData {
	capabilities := garage.VehicleCapabilities{
		IdentifierFormat: p.IdentifierFormat, WheelLayout: p.WheelLayout, Propulsion: p.Propulsion,
		FinalDrive: p.FinalDrive, Suspension: p.Suspension, Battery: p.Battery, Registration: p.Registration,
		DistanceUnit: p.DistanceUnit, RidingHours: p.RidingHours,
	}
	kind, supported := definitions.Kind(p.Kind)
	return &VehicleProfileData{
		VehicleDescription: VehicleDescription{ModelYear: p.ModelYear, Market: p.Market, Generation: p.Generation,
			Trim: p.Trim, Powertrain: p.Powertrain, Drivetrain: p.Drivetrain, PaintCode: p.PaintCode},
		Kind: p.Kind, DefinitionVersion: p.DefinitionVersion, Revision: p.Revision, Capabilities: capabilities,
		Editable: supported && p.DefinitionVersion <= kind.Version && definitions.Options.Validate(capabilities) == nil,
	}
}

func (r *GarageRepository) vehicleActivity(ctx context.Context, gid uuid.UUID, item *ent.Entity, profile *ent.VehicleProfile) ([]VehicleActivity, int, error) {
	const maxEvents = 30
	activity := []VehicleActivity{{At: profile.CreatedAt, Kind: "enabled"}}
	if !profile.UpdatedAt.Equal(profile.CreatedAt) {
		activity = append(activity, VehicleActivity{At: profile.UpdatedAt, Kind: "profile_updated"})
	}
	if disposition := dispositionFields(item); disposition != nil && disposition.Precision == garage.DispositionDay {
		kind := "disposition"
		if disposition.Kind == garage.DispositionSale {
			kind = "sold"
		}
		activity = append(activity, VehicleActivity{At: types.DateFromString(disposition.Date).Time(), Kind: kind, Precision: string(disposition.Precision)})
	}
	if garage.HasInventoryDate(item.PurchaseDate) {
		activity = append(activity, VehicleActivity{At: item.PurchaseDate, Kind: "purchased"})
	}
	day, err := usageLocalDay(ctx, r.db, gid, time.Now())
	if err != nil {
		return nil, 0, err
	}
	completion := completedMaintenance(types.DateFromString(day).Time())
	completed, err := r.db.MaintenanceEntry.Query().Where(maintenanceentry.EntityID(item.ID), completion).Order(ent.Desc(maintenanceentry.FieldDate, maintenanceentry.FieldID)).
		Limit(maxEvents).Select(maintenanceentry.FieldDate, maintenanceentry.FieldName).All(ctx)
	if err != nil {
		return nil, 0, err
	}
	for _, entry := range completed {
		activity = append(activity, VehicleActivity{At: entry.Date, Kind: "maintenance", Name: entry.Name})
	}
	corrections, err := r.db.GarageCorrection.Query().Where(garagecorrection.EntityID(item.ID)).
		Order(ent.Desc(garagecorrection.FieldCreatedAt, garagecorrection.FieldID)).
		Limit(maxEvents).Select(garagecorrection.FieldCreatedAt).All(ctx)
	if err != nil {
		return nil, 0, err
	}
	for _, correction := range corrections {
		activity = append(activity, VehicleActivity{At: correction.CreatedAt, Kind: "correction"})
	}
	slices.SortStableFunc(activity, func(a, b VehicleActivity) int { return b.At.Compare(a.At) })
	pending, err := r.db.MaintenanceEntry.Query().Where(maintenanceentry.EntityID(item.ID),
		maintenanceentry.ScheduledDateGTE(firstInventoryDate),
		withoutAppointment(serviceappointment.StateCancelled),
		scheduledMaintenance(types.DateFromString(day).Time())).Count(ctx)
	return activity[:min(len(activity), maxEvents)], pending, err
}

func (r *GarageRepository) PreviewVehicle(ctx context.Context, gid, id uuid.UUID, update VehicleUpdate, definitions garage.VehicleDefinitions) (VehicleReview, error) {
	item, err := vehicleItem(ctx, r.db, gid, id)
	if err != nil {
		return VehicleReview{}, err
	}
	return reviewVehicle(ctx, r.db, gid, item, update, definitions)
}

func reviewVehicle(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, update VehicleUpdate, definitions garage.VehicleDefinitions) (VehicleReview, error) {
	if err := rejectCableProfiles(ctx, db, gid, entity.ID(item.ID)); err != nil {
		return VehicleReview{}, err
	}
	existing := item.Edges.VehicleProfile
	if existing == nil && !eligibleVehicle(item) {
		return VehicleReview{}, ErrVehicleIneligible
	}
	if err := requirePhysicalItem(ctx, db, gid, item.ID); err != nil {
		return VehicleReview{}, err
	}
	if existing == nil {
		tracked, err := hasWheelMetadata(ctx, db, gid, item.ID)
		if err != nil {
			return VehicleReview{}, err
		}
		if tracked {
			return VehicleReview{}, ErrVehicleIneligible
		}
	}
	if existing != nil && !profileData(existing, definitions).Editable {
		return VehicleReview{}, ErrVehicleKind
	}
	revision := 0
	if existing != nil {
		revision = existing.Revision
	}
	if revision != update.ExpectedRevision {
		return VehicleReview{}, ErrVehicleRevision
	}
	out := VehicleReview{Warnings: []string{}}
	if existing != nil && update.VIN == existing.Vin && update.FrameNumber == existing.FrameNumber {
		return out, nil
	}
	if update.VIN != "" {
		if !standardVIN.MatchString(strings.ToUpper(update.VIN)) {
			out.Warnings = append(out.Warnings, "nonstandard_vin")
		}
		duplicate, err := db.VehicleProfile.Query().Where(vehicleprofile.VinEqualFold(update.VIN),
			vehicleprofile.HasEntityWith(entity.IDNEQ(item.ID), entity.HasGroupWith(group.ID(gid)))).Exist(ctx)
		if err != nil {
			return VehicleReview{}, err
		}
		if duplicate {
			out.Warnings = append(out.Warnings, "duplicate_vin")
		}
	}
	if serial := strings.TrimSpace(item.SerialNumber); serial != "" {
		if (update.VIN != "" && !strings.EqualFold(serial, update.VIN)) ||
			(update.FrameNumber != "" && !strings.EqualFold(serial, update.FrameNumber)) {
			out.Warnings = append(out.Warnings, "serial_conflict")
		}
	}
	return out, nil
}

func (r *GarageRepository) SaveVehicle(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, update VehicleUpdate, definitions garage.VehicleDefinitions, now time.Time) (string, error) {
	item, err := vehicleItem(ctx, tx.Client(), gid, id)
	if err != nil {
		return "", err
	}
	review, err := reviewVehicle(ctx, tx.Client(), gid, item, update, definitions)
	if err != nil {
		return "", err
	}
	if len(review.Warnings) > 0 && !update.ReviewIdentifiers {
		return "", ErrVehicleReview
	}
	kind, ok := definitions.Kind(update.Kind)
	if !ok {
		return "", ErrVehicleKind
	}
	p := item.Edges.VehicleProfile
	if p == nil || p.WheelLayout != update.Capabilities.WheelLayout {
		if err := checkVehicleWheelLayout(ctx, tx.Client(), gid, id, update.Capabilities.WheelLayout); err != nil {
			return "", err
		}
	}
	if p == nil {
		return id.String(), tx.VehicleProfile.Create().SetEntityID(id).SetCreatedAt(now).SetUpdatedAt(now).
			SetRevision(1).SetKind(kind.Key).SetDefinitionVersion(kind.Version).
			SetNillableModelYear(update.ModelYear).SetMarket(update.Market).SetGeneration(update.Generation).
			SetTrim(update.Trim).SetPowertrain(update.Powertrain).SetDrivetrain(update.Drivetrain).
			SetPaintCode(update.PaintCode).SetVin(update.VIN).SetFrameNumber(update.FrameNumber).
			SetIdentifierFormat(update.Capabilities.IdentifierFormat).SetWheelLayout(update.Capabilities.WheelLayout).
			SetPropulsion(update.Capabilities.Propulsion).SetFinalDrive(update.Capabilities.FinalDrive).
			SetSuspension(update.Capabilities.Suspension).SetBattery(update.Capabilities.Battery).
			SetDistanceUnit(update.Capabilities.DistanceUnit).SetRegistration(update.Capabilities.Registration).
			SetRidingHours(update.Capabilities.RidingHours).Exec(ctx)
	}
	q := p.Update().SetUpdatedAt(now).AddRevision(1).SetKind(kind.Key).SetDefinitionVersion(kind.Version).
		SetMarket(update.Market).SetGeneration(update.Generation).
		SetTrim(update.Trim).SetPowertrain(update.Powertrain).SetDrivetrain(update.Drivetrain).
		SetPaintCode(update.PaintCode).SetVin(update.VIN).SetFrameNumber(update.FrameNumber).
		SetIdentifierFormat(update.Capabilities.IdentifierFormat).SetWheelLayout(update.Capabilities.WheelLayout).
		SetPropulsion(update.Capabilities.Propulsion).SetFinalDrive(update.Capabilities.FinalDrive).
		SetSuspension(update.Capabilities.Suspension).SetBattery(update.Capabilities.Battery).
		SetDistanceUnit(update.Capabilities.DistanceUnit).SetRegistration(update.Capabilities.Registration).
		SetRidingHours(update.Capabilities.RidingHours)
	if update.ModelYear == nil {
		q.ClearModelYear()
	} else {
		q.SetModelYear(*update.ModelYear)
	}
	return id.String(), q.Exec(ctx)
}

// prepareGarageResume checks the old lifecycle before writing the new one. An
// active resumption invalidates reminders once, including ownership deadlines.
// Invalidation shares the inventory transaction and is rolled back on failure.
func prepareGarageResume(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, archived *bool, soldDate *time.Time, confirmed bool) error {
	if archived == nil || *archived || (soldDate != nil && garage.HasInventoryDate(*soldDate)) {
		return markLinkedWarrantyRemindersDirty(ctx, tx, gid, id)
	}
	retired := entity.Archived(true)
	if soldDate != nil {
		retired = entity.Or(retired, vehicleDispositionPredicate())
	} else {
		// A patch that only unarchives a sold vehicle keeps it in Former.
		retired = entity.And(retired, entity.Not(vehicleDispositionPredicate()))
	}
	item, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), retired,
		entity.Or(entity.HasVehicleProfile(), hasEnabledSchedulePlan, hasOwnershipReminderTerms(), hasOpenIssueFollowup)).
		WithVehicleProfile().Only(ctx)
	if ent.IsNotFound(err) {
		return markLinkedWarrantyRemindersDirty(ctx, tx, gid, id)
	}
	if err != nil {
		return err
	}
	if item.Edges.VehicleProfile != nil && !confirmed {
		return ErrGarageResume
	}
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return err
	}
	if !collection.GarageEnabled || collection.GarageEffectsPaused {
		return markLinkedWarrantyRemindersDirty(ctx, tx, gid, id)
	}
	return markGarageRemindersDirty(ctx, tx, gid)
}
