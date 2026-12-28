package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type GarageCoverageFields struct {
	garage.WarrantyTerms
	MeterID           *uuid.UUID `json:"meterId,omitempty"           extensions:"x-nullable,x-omitempty"`
	BaselineReadingID *uuid.UUID `json:"baselineReadingId,omitempty" extensions:"x-nullable,x-omitempty"`
	Kind              string     `json:"kind"`
	Name              string     `json:"name"`
	Provider          string     `json:"provider"`
	Reference         string     `json:"reference"`
	ClaimContact      string     `json:"claimContact"`
	Exclusions        string     `json:"exclusions"`
	Notes             string     `json:"notes"`
	Remind            bool       `json:"remind"`
}

type GarageCoverageUpdate struct {
	ServiceCommand
	GarageCoverageFields
	PreviousID  *uuid.UUID `json:"previousId,omitempty" extensions:"x-nullable,x-omitempty"`
	LegacyToken string     `json:"legacyToken"`
}

type GarageCoverageView struct {
	GarageCoverageFields
	ID                uuid.UUID             `json:"id"`
	Revision          int                   `json:"revision"`
	WheelSourceID     *uuid.UUID            `json:"wheelSourceId,omitempty" extensions:"x-nullable,x-omitempty"`
	PreviousID        *uuid.UUID            `json:"previousId,omitempty"    extensions:"x-nullable,x-omitempty"`
	LegacyLinked      bool                  `json:"legacyLinked"`
	LegacyToken       string                `json:"legacyToken"`
	Status            garage.WarrantyStatus `json:"status"`
	Superseded        bool                  `json:"superseded"`
	ReminderQuiet     bool                  `json:"reminderQuiet"`
	ReminderDelivered bool                  `json:"reminderDelivered"`
}

type GarageLegacyWarranty struct {
	Available bool   `json:"available"`
	OptedIn   bool   `json:"optedIn"`
	Lifetime  bool   `json:"lifetime"`
	ExpiresOn string `json:"expiresOn"`
	Notes     string `json:"notes"`
	Quiet     bool   `json:"quiet"`
	ReviewKey string `json:"reviewKey"`
}

type GarageLegacyEnrollment struct {
	RequestKey string `json:"requestKey"`
	ReviewKey  string `json:"reviewKey"`
}

const legacyCoverageKind = "legacy"

var garageCoverageKinds = []string{"factory", "powertrain", "tire", "extended", "aftermarket", garageOwnershipOther, legacyCoverageKind}

func coverageTermsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageCoverageTermQuery {
	return db.GarageCoverageTerm.Query().Where(garagecoverageterm.EntityID(itemID),
		garagecoverageterm.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func ResolveGarageCoverageTerm(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID) (*ent.GarageCoverageTerm, error) {
	return coverageTermsForItem(db, gid, itemID).Where(garagecoverageterm.ID(id)).Only(ctx)
}

func garageCoverageFields(row *ent.GarageCoverageTerm, item *ent.Entity) GarageCoverageFields {
	in := GarageCoverageFields{WarrantyTerms: garage.WarrantyTerms{
		StartsOn: row.StartsOn, ExpiresOn: row.ExpiresOn, DurationMonths: row.DurationMonths, DurationDays: row.DurationDays,
		Lifetime: row.Lifetime, UsageLimit: row.UsageLimit, UsageUnit: row.UsageUnit, UsageMode: row.UsageMode,
		UsageSource: row.UsageSource, UsageInclusive: row.UsageInclusive,
	}, MeterID: row.MeterID, BaselineReadingID: row.BaselineReadingID, Kind: row.Kind, Name: row.Name,
		Provider: row.Provider, Reference: row.Reference, ClaimContact: row.ClaimContact, Exclusions: row.Exclusions,
		Notes: row.Notes, Remind: row.Remind}
	if row.LegacyLinked {
		in.ExpiresOn, in.Lifetime, in.Notes, in.Remind = legacyWarrantyFields(item)
	}
	return in
}

func legacyWarrantyFields(item *ent.Entity) (expiresOn string, lifetime bool, notes string, optedIn bool) {
	if garage.HasInventoryDate(item.WarrantyExpires) {
		expiresOn = types.DateFromDBTime(item.WarrantyExpires).String()
	}
	return expiresOn, item.LifetimeWarranty, item.WarrantyDetails, item.NotifyWarrantyExpiration
}

func legacyWarrantyReview(item *ent.Entity, now time.Time) (GarageLegacyWarranty, error) {
	expiry, lifetime, notes, remind := legacyWarrantyFields(item)
	out := GarageLegacyWarranty{Available: expiry != "" || lifetime || notes != "" || remind, OptedIn: remind,
		Lifetime: lifetime, ExpiresOn: expiry, Notes: notes}
	payload, err := json.Marshal(out)
	if err != nil {
		return GarageLegacyWarranty{}, err
	}
	hash := sha256.Sum256(payload)
	out.ReviewKey = hex.EncodeToString(hash[:])
	out.Quiet = remind && !lifetime && expiry != "" &&
		expiry <= now.AddDate(0, 0, garage.WarrantyReminderLeadDays).Format(time.DateOnly)
	return out, nil
}

func validateGarageCoverage(in GarageCoverageFields, allowLegacy bool) (garage.Dimension, error) {
	if !slices.Contains(garageCoverageKinds, in.Kind) || (in.Kind == legacyCoverageKind && !allowLegacy) ||
		!garage.ValidateOwnershipLabel(in.Name, 255, true) || !garage.ValidateOwnershipLabel(in.Provider, 255, false) ||
		!garage.ValidateOwnershipLabel(in.Reference, 160, false) || !garage.ValidateOwnershipLabel(in.ClaimContact, 500, false) ||
		!garage.ValidateOwnershipLabel(in.Notes, 2500, false) || !garage.ValidateOwnershipLabel(in.Exclusions, 2500, false) {
		return "", fmt.Errorf("%w: enter a warranty name and kind", garage.ErrOwnershipInput)
	}
	if err := in.Validate(); err != nil {
		return "", err
	}
	if in.MeterID != nil && in.UsageSource != garage.UsageMeter ||
		in.BaselineReadingID != nil && (in.MeterID == nil || in.UsageMode != garage.UsageRelative) {
		return "", fmt.Errorf("%w: the baseline belongs to the warranty meter", garage.ErrOwnershipInput)
	}
	if in.UsageLimit == "" {
		return "", nil
	}
	dimension, err := garageCoverageDimension(in)
	if err != nil {
		return "", err
	}
	_, err = garage.NormalizeQuantity(in.UsageLimit, in.UsageUnit, dimension)
	return dimension, err
}

func garageCoverageDimension(in GarageCoverageFields) (garage.Dimension, error) {
	for _, unit := range garage.MeterUnits() {
		if unit.Key == in.UsageUnit && (in.UsageSource != garage.UsageMounted || unit.Dimension == garage.Distance) {
			return unit.Dimension, nil
		}
	}
	return "", fmt.Errorf("%w: choose a unit for the usage limit", garage.ErrOwnershipInput)
}

func validateGarageWarrantyUsage(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, in GarageCoverageFields, dimension garage.Dimension) error {
	if in.UsageSource == garage.UsageMounted {
		tracked, err := wheelItems(db, gid).Where(garagewheelitem.ItemID(itemID)).Exist(ctx)
		if err != nil {
			return err
		}
		if !tracked {
			return fmt.Errorf("%w: choose a tracked tire or wheel set for mounted distance", garage.ErrOwnershipInput)
		}
	}
	if in.MeterID == nil {
		return nil
	}
	meter, err := usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(*in.MeterID)).Only(ctx)
	if err != nil {
		return err
	}
	if garage.Dimension(meter.Dimension) != dimension || (in.UsageMode == garage.UsageAbsolute && meter.Mode != usagemeter.ModeCounter) {
		return fmt.Errorf("%w: select a compatible meter for the contract", garage.ErrOwnershipInput)
	}
	if in.BaselineReadingID == nil {
		return nil
	}
	reading, err := meter.QueryReadings().Where(usagereading.ID(*in.BaselineReadingID)).Only(ctx)
	if err != nil {
		return err
	}
	if in.StartsOn != "" && in.StartsOn != reading.ObservedDate {
		return fmt.Errorf("%w: select a starting reading on the term's effective day", garage.ErrOwnershipInput)
	}
	return nil
}

func garageCoverageViews(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, today string) ([]GarageCoverageView, error) {
	rows, err := coverageTermsForItem(db, gid, item.ID).
		Order(ent.Desc(garagecoverageterm.FieldCreatedAt), ent.Asc(garagecoverageterm.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	successors := coverageSuccessors(rows)
	quiet, delivered, err := coverageReminderHistory(ctx, db, item.ID)
	if err != nil {
		return nil, err
	}
	histories := make(map[uuid.UUID]garage.UsageHistory)
	out := make([]GarageCoverageView, 0, len(rows))
	for _, row := range rows {
		fields := garageCoverageFields(row, item)
		status, err := garageWarrantyStatus(ctx, db, gid, item.ID, today, fields, histories)
		if err != nil {
			return nil, err
		}
		entry := GarageCoverageView{GarageCoverageFields: fields, ID: row.ID, Revision: row.Revision,
			PreviousID: row.PreviousID, WheelSourceID: row.WheelSourceID, LegacyLinked: row.LegacyLinked, Status: status,
			Superseded:    coverageSuccessorEffective(successors[row.ID], today),
			ReminderQuiet: quiet[row.ID], ReminderDelivered: delivered[row.ID]}
		if row.LegacyLinked {
			review, err := legacyWarrantyReview(item, time.Time{})
			if err != nil {
				return nil, err
			}
			entry.LegacyToken = review.ReviewKey
		}
		out = append(out, entry)
	}
	return out, nil
}

func coverageReminderHistory(ctx context.Context, db *ent.Client, itemID uuid.UUID) (map[uuid.UUID]bool, map[uuid.UUID]bool, error) {
	scope := garagedeadline.And(garagedeadline.EntityID(itemID), garagedeadline.CoverageTermIDNotNil())
	deadlines, err := db.GarageDeadline.Query().Where(scope, garagedeadline.QuietThroughStageNEQ("")).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	receipts, err := db.GarageDelivery.Query().Where(garagedelivery.HasDeadlineWith(scope),
		garagedelivery.StateEQ(garagedelivery.StateDelivered)).QueryDeadline().All(ctx)
	if err != nil {
		return nil, nil, err
	}
	quiet, delivered := make(map[uuid.UUID]bool, len(deadlines)), make(map[uuid.UUID]bool, len(receipts))
	for _, row := range deadlines {
		quiet[*row.CoverageTermID] = true
	}
	for _, row := range receipts {
		delivered[*row.CoverageTermID] = true
	}
	return quiet, delivered, nil
}

func garageWarrantyStatus(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, today string, fields GarageCoverageFields, histories map[uuid.UUID]garage.UsageHistory) (garage.WarrantyStatus, error) {
	var usage garage.WarrantyUsage
	if fields.UsageLimit == "" {
		return fields.Status(today, "", "", usage)
	}
	dimension, err := garageCoverageDimension(fields)
	if err != nil {
		return garage.WarrantyStatus{}, err
	}
	normalized, err := garage.NormalizeQuantity(fields.UsageLimit, fields.UsageUnit, dimension)
	if err != nil {
		return garage.WarrantyStatus{}, err
	}
	if fields.UsageSource == garage.UsageMounted {
		usage, err = garageMountedWarrantyEvidence(ctx, db, gid, itemID, today, fields)
		if err != nil {
			return garage.WarrantyStatus{}, err
		}
	}
	if fields.UsageSource == garage.UsageMeter && fields.MeterID != nil {
		history, ok := histories[*fields.MeterID]
		if !ok {
			loaded, err := loadMeterHistory(ctx, usageMetersForItem(db, gid, itemID).Where(usagemeter.ID(*fields.MeterID)))
			if err != nil {
				return garage.WarrantyStatus{}, err
			}
			history, err = loaded.replay()
			if err != nil {
				return garage.WarrantyStatus{}, err
			}
			history.Samples = slices.DeleteFunc(history.Samples, func(sample garage.UsageSample) bool { return sample.Date > today })
			histories[*fields.MeterID] = history
		}
		baseline := optionalScheduleID(fields.BaselineReadingID)
		index := slices.IndexFunc(history.Samples, func(sample garage.UsageSample) bool { return sample.ID == baseline })
		usage = garage.WarrantyMeterEvidence(history, index, fields.UsageMode, fields.StartsOn, today)
	}
	return fields.Status(today, normalized, dimension, usage)
}

func coverageSuccessors(rows []*ent.GarageCoverageTerm) map[uuid.UUID]*ent.GarageCoverageTerm {
	out := make(map[uuid.UUID]*ent.GarageCoverageTerm)
	for _, row := range rows {
		if row.PreviousID != nil {
			out[*row.PreviousID] = row
		}
	}
	return out
}

func coverageSuccessorEffective(successor *ent.GarageCoverageTerm, today string) bool {
	return successor != nil && (successor.StartsOn == "" || successor.StartsOn <= today)
}

func normalizeCoverageFlags(fields *GarageCoverageFields) {
	if strings.TrimSpace(fields.UsageLimit) == "" {
		fields.UsageInclusive = false
	}
	if fields.Lifetime {
		fields.Remind = false
	}
}

func (r *GarageRepository) SaveGarageCoverage(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in GarageCoverageUpdate, now time.Time) (uuid.UUID, error) {
	item, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	in.Name, in.Provider = strings.TrimSpace(in.Name), strings.TrimSpace(in.Provider)
	isLinked, err := prepareCoverageEdit(ctx, tx, gid, item, id, &in, now)
	if err != nil {
		return uuid.Nil, err
	}
	if !isLinked {
		normalizeCoverageFlags(&in.GarageCoverageFields)
	}
	dimension, err := validateGarageCoverage(in.GarageCoverageFields, isLinked)
	if err != nil {
		return uuid.Nil, err
	}
	if err := validateGarageWarrantyUsage(ctx, tx.Client(), gid, itemID, in.GarageCoverageFields, dimension); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		return createGarageCoverage(ctx, tx, itemID, in, isLinked, nil, now)
	}
	return id, updateGarageCoverage(ctx, tx, id, in.GarageCoverageFields, now)
}

func prepareCoverageEdit(ctx context.Context, tx *ent.Tx, gid uuid.UUID, item *ent.Entity, id uuid.UUID, in *GarageCoverageUpdate, now time.Time) (bool, error) {
	if id != uuid.Nil && in.PreviousID != nil {
		return false, garage.ErrOwnershipInput
	}
	checkedID := id
	if in.PreviousID != nil {
		checkedID = *in.PreviousID
	}
	if checkedID == uuid.Nil {
		if in.ExpectedRevision != 0 || in.PreviousID != nil {
			return false, ErrOwnershipRevision
		}
		return false, nil
	}
	old, err := ResolveGarageCoverageTerm(ctx, tx.Client(), gid, item.ID, checkedID)
	if err != nil {
		return false, err
	}
	if old.Revision != in.ExpectedRevision {
		return false, ErrOwnershipRevision
	}
	if err := validateCoverageOrder(ctx, tx.Client(), gid, item.ID, old, *in); err != nil {
		return false, err
	}
	if old.LegacyLinked {
		return true, applyLinkedWarrantyEdit(ctx, tx, item, old, in, now)
	}
	if old.Kind == legacyCoverageKind && id != uuid.Nil {
		return false, fmt.Errorf("%w: the original linked warranty was retained as history", ErrOwnershipConflict)
	}
	return false, nil
}

func validateCoverageOrder(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, old *ent.GarageCoverageTerm, in GarageCoverageUpdate) error {
	query := coverageTermsForItem(db, gid, itemID)
	next, err := query.Clone().Where(garagecoverageterm.PreviousID(old.ID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if in.PreviousID != nil {
		if next != nil {
			return fmt.Errorf("%w: this warranty already has a renewal", ErrOwnershipConflict)
		}
		if old.StartsOn != "" && in.StartsOn != "" && old.StartsOn >= in.StartsOn {
			return fmt.Errorf("%w: the successor must start after its predecessor", garage.ErrOwnershipInput)
		}
		return nil
	}
	if in.StartsOn == "" {
		return nil
	}
	if next != nil && next.StartsOn != "" && next.StartsOn <= in.StartsOn {
		return ErrOwnershipConflict
	}
	if old.PreviousID == nil {
		return nil
	}
	previous, err := query.Where(garagecoverageterm.ID(*old.PreviousID)).Only(ctx)
	if err == nil && previous.StartsOn != "" && previous.StartsOn >= in.StartsOn {
		return ErrOwnershipConflict
	}
	return err
}

func applyLinkedWarrantyEdit(ctx context.Context, tx *ent.Tx, item *ent.Entity, old *ent.GarageCoverageTerm, in *GarageCoverageUpdate, now time.Time) error {
	review, err := legacyWarrantyReview(item, now)
	if err != nil {
		return err
	}
	if review.ReviewKey != in.LegacyToken {
		return ErrOwnershipRevision
	}
	if in.Kind != legacyCoverageKind || in.StartsOn != "" || in.UsageLimit != "" || in.DurationDays != 0 || in.DurationMonths != 0 {
		return fmt.Errorf("%w: the linked term uses the item's warranty fields", garage.ErrOwnershipInput)
	}
	if in.PreviousID == nil {
		if in.ExpiresOn != review.ExpiresOn || in.Lifetime != review.Lifetime || in.Notes != review.Notes || in.Remind != review.OptedIn {
			return fmt.Errorf("%w: update linked warranty dates, details and reminders on the item", garage.ErrOwnershipInput)
		}
	} else {
		if err := garage.ValidateOwnershipDates("", in.ExpiresOn); err != nil {
			return err
		}
		if !garage.ValidateOwnershipLabel(in.Notes, 1000, false) || (in.Lifetime && in.ExpiresOn != "") {
			return garage.ErrOwnershipInput
		}
		if err := tx.GarageCoverageTerm.UpdateOne(old).SetLegacyLinked(false).SetExpiresOn(review.ExpiresOn).
			SetLifetime(review.Lifetime).SetNotes(review.Notes).SetRemind(review.OptedIn).AddRevision(1).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
		set := tx.Entity.UpdateOne(item).SetLifetimeWarranty(in.Lifetime).SetWarrantyDetails(in.Notes).
			SetNotifyWarrantyExpiration(in.Remind).SetUpdatedAt(now)
		if in.ExpiresOn == "" {
			set.ClearWarrantyExpires()
		} else {
			expiry, err := time.Parse(time.DateOnly, in.ExpiresOn)
			if err != nil {
				return err
			}
			set.SetWarrantyExpires(expiry)
		}
		if err := set.Exec(ctx); err != nil {
			return err
		}
	}
	// Live legacy facts are projected from the item and never copied into the
	// linked term. Detached predecessors retain their last authoritative values.
	in.ExpiresOn, in.Lifetime, in.Notes, in.Remind = "", false, "", false
	return nil
}

func createGarageCoverage(ctx context.Context, tx *ent.Tx, itemID uuid.UUID, in GarageCoverageUpdate, legacy bool, wheelSource *uuid.UUID, now time.Time) (uuid.UUID, error) {
	row, err := tx.GarageCoverageTerm.Create().SetEntityID(itemID).SetNillablePreviousID(in.PreviousID).
		SetNillableMeterID(in.MeterID).SetNillableBaselineReadingID(in.BaselineReadingID).SetNillableWheelSourceID(wheelSource).
		SetLegacyLinked(legacy).SetKind(in.Kind).SetName(in.Name).SetStartsOn(in.StartsOn).SetExpiresOn(in.ExpiresOn).
		SetDurationMonths(in.DurationMonths).SetDurationDays(in.DurationDays).SetLifetime(in.Lifetime).
		SetUsageLimit(in.UsageLimit).SetUsageUnit(in.UsageUnit).SetUsageMode(in.UsageMode).SetUsageSource(in.UsageSource).
		SetUsageInclusive(in.UsageInclusive).SetProvider(in.Provider).SetReference(in.Reference).SetClaimContact(in.ClaimContact).
		SetExclusions(in.Exclusions).SetNotes(in.Notes).SetRemind(in.Remind).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, ownershipConstraint(err)
	}
	return row.ID, nil
}

func updateGarageCoverage(ctx context.Context, tx *ent.Tx, id uuid.UUID, in GarageCoverageFields, now time.Time) error {
	write := tx.GarageCoverageTerm.UpdateOneID(id).SetKind(in.Kind).SetName(in.Name).
		SetStartsOn(in.StartsOn).SetExpiresOn(in.ExpiresOn).SetDurationMonths(in.DurationMonths).SetDurationDays(in.DurationDays).
		SetLifetime(in.Lifetime).SetUsageLimit(in.UsageLimit).SetUsageUnit(in.UsageUnit).SetUsageMode(in.UsageMode).SetUsageSource(in.UsageSource).
		SetUsageInclusive(in.UsageInclusive).SetProvider(in.Provider).SetReference(in.Reference).SetClaimContact(in.ClaimContact).
		SetExclusions(in.Exclusions).SetNotes(in.Notes).SetRemind(in.Remind).AddRevision(1).SetUpdatedAt(now)
	if in.MeterID == nil {
		write.ClearMeterID()
	} else {
		write.SetMeterID(*in.MeterID)
	}
	if in.BaselineReadingID == nil {
		write.ClearBaselineReadingID()
	} else {
		write.SetBaselineReadingID(*in.BaselineReadingID)
	}
	return write.Exec(ctx)
}
