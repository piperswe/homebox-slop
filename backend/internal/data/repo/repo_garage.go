package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // Use IANA zones even in minimal containers.

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecommandreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

type GarageSettings struct {
	Enabled         bool   `json:"enabled"`
	TimeZone        string `json:"timeZone"`
	RemindersPaused bool   `json:"remindersPaused"`
}

// UsesCollectionCalendar preserves the legacy local clock for collections
// that never enabled Garage or chose a non-default time zone.
func (g GarageSettings) UsesCollectionCalendar() bool {
	return g.Enabled || (g.TimeZone != "" && g.TimeZone != "UTC")
}

type GarageSettingsUpdate struct {
	Enabled         *bool   `json:"enabled,omitempty"         extensions:"x-nullable,x-omitempty"`
	TimeZone        *string `json:"timeZone,omitempty"        extensions:"x-nullable,x-omitempty"`
	RemindersPaused *bool   `json:"remindersPaused,omitempty" extensions:"x-nullable,x-omitempty"`
}

func ValidateGarageTimeZone(zone string) error {
	if zone == "" || zone == "Local" || len(zone) > 128 {
		return errors.New("choose a time zone by region and city, such as America/Chicago, or UTC")
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return errors.New("choose a time zone by region and city, such as America/Chicago, or UTC")
	}
	return nil
}

var (
	ErrGarageDisabled        = errors.New("enable Garage in collection settings before writing Garage records")
	ErrGarageEmergencyStop   = errors.New("garage writes and reminder jobs are paused by the server administrator")
	ErrGarageRequestConflict = errors.New("this change was already sent with other values; reload before trying again")
	ErrGarageCurrencyLocked  = errors.New("currency cannot change while the collection contains priced Garage records")
	ErrGarageIdentity        = errors.New("this item has Garage history and must remain a single non-location item")
	ErrGarageMerge           = errors.New("items with Garage history cannot be merged")
	ErrGarageReview          = errors.New("review identity and sale or archive changes on the item before applying them")
	ErrGarageDelete          = errors.New("review the Garage history before permanently deleting this item, or archive it")
)

const garageReceiptRetention = 30 * 24 * time.Hour

// GarageRepository hosts the shared write boundary for structured Garage
// commands. Reads and collection backups do not require Garage to be enabled.
type GarageRepository struct{ db *ent.Client }

type GarageCommand struct {
	// Caller is a stable authenticated principal ID, including its principal
	// kind. Use an identity shared by direct and code-mode calls.
	Caller string
	Name   string
	Key    string
	Digest string
}

// Command runs apply in the same transaction as the receipt. The caller must
// compute a digest of its canonical validated command, and must publish effects
// only after this method returns. The result reference is opaque to the receipt.
func (r *GarageRepository) Command(ctx context.Context, gid uuid.UUID, emergencyStop bool, now time.Time, cmd GarageCommand, apply func(*ent.Tx) (string, error)) (result string, replayed bool, err error) {
	if emergencyStop {
		return "", false, ErrGarageEmergencyStop
	}
	if cmd.Caller == "" || cmd.Name == "" || cmd.Key == "" || cmd.Digest == "" {
		return "", false, errors.New("garage commands require a caller, name, key and digest")
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return "", false, err
	}
	if !g.GarageEnabled {
		return "", false, ErrGarageDisabled
	}

	key := []predicate.GarageCommandReceipt{
		garagecommandreceipt.GroupID(gid), garagecommandreceipt.Caller(cmd.Caller),
		garagecommandreceipt.Command(cmd.Name), garagecommandreceipt.RequestKey(cmd.Key),
	}
	old, err := tx.GarageCommandReceipt.Query().Where(key...).Only(ctx)
	if err == nil && old.ExpiresAt.After(now) {
		if old.PayloadDigest != cmd.Digest {
			return "", false, ErrGarageRequestConflict
		}
		return old.ResultRef, true, nil
	}
	if err != nil && !ent.IsNotFound(err) {
		return "", false, err
	}
	if old != nil {
		if err := tx.GarageCommandReceipt.DeleteOneID(old.ID).Exec(ctx); err != nil {
			return "", false, err
		}
	}
	result, err = apply(tx)
	if err != nil {
		return "", false, err
	}
	if !g.GarageEffectsPaused {
		if err := markGarageRemindersDirty(ctx, tx, gid); err != nil {
			return "", false, err
		}
	}
	if err := tx.GarageCommandReceipt.Create().SetGroupID(gid).
		SetCaller(cmd.Caller).SetCommand(cmd.Name).SetRequestKey(cmd.Key).
		SetPayloadDigest(cmd.Digest).SetResultRef(result).SetCreatedAt(now).SetUpdatedAt(now).
		SetExpiresAt(now.Add(garageReceiptRetention)).Exec(ctx); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return result, false, nil
}

func (r *GarageRepository) PurgeReceipts(ctx context.Context, now time.Time) error {
	_, err := r.db.GarageCommandReceipt.Delete().Where(func(s *sql.Selector) {
		if s.Dialect() == dialect.Postgres {
			garagecommandreceipt.ExpiresAtLTE(now)(s)
			return
		}
		whereSQLiteInstantLTE(s, garagecommandreceipt.FieldExpiresAt, now)
	}).Exec(ctx)
	return err
}

// NewCorrection must be called by the command writing the corrected history.
func NewCorrection(ctx context.Context, tx *ent.Tx, gid, entityID, actorID uuid.UUID, actorLabel, reason, oldValue, newValue string, now time.Time) (*ent.GarageCorrection, error) {
	owned, err := tx.Entity.Query().Where(entity.ID(entityID), entity.HasGroupWith(group.ID(gid)),
		entity.QuantityEQ(1), entity.HasEntityTypeWith(entitytype.IsLocation(false))).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, errors.New("correction parent must be a single item in this collection")
	}
	if err := requirePhysicalItem(ctx, tx.Client(), gid, entityID); err != nil {
		return nil, err
	}
	b := tx.GarageCorrection.Create().SetEntityID(entityID).SetCreatedAt(now).SetUpdatedAt(now).
		SetActorLabel(strings.TrimSpace(actorLabel)).SetReason(strings.TrimSpace(reason)).
		SetOldValue(oldValue).SetNewValue(newValue)
	if actorID != uuid.Nil {
		member, err := tx.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(actorID)).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !member {
			return nil, errors.New("correction actor is outside this collection")
		}
		b.SetActorID(actorID)
	}
	return b.Save(ctx)
}

// garageHistoryCount tracks the owned history used by inventory guards and
// permanent deletion preview. Extend this alongside each relationship.
func garageHistoryCount(ctx context.Context, db *ent.Client, gid uuid.UUID, entityIDs ...uuid.UUID) (int, error) {
	scope := entity.HasGroupWith(group.ID(gid))
	corrections, err := db.GarageCorrection.Query().Where(garagecorrection.EntityIDIn(entityIDs...),
		garagecorrection.HasEntityWith(scope)).Count(ctx)
	if err != nil {
		return 0, err
	}
	profiles, err := db.Entity.Query().Where(scope, entity.IDIn(entityIDs...),
		entity.Or(entity.HasVehicleProfile(), entity.GarageDispositionKindNEQ(""))).Count(ctx)
	if err != nil {
		return 0, err
	}
	meters, err := db.UsageMeter.Query().Where(usagemeter.EntityIDIn(entityIDs...), usagemeter.HasEntityWith(scope)).Count(ctx)
	if err != nil {
		return 0, err
	}
	service, err := countServiceInventory(ctx, db, gid, entityIDs...)
	if err != nil {
		return 0, err
	}
	parts, err := countPartHistory(ctx, db, gid, entityIDs...)
	if err != nil {
		return 0, err
	}
	schedules, err := countScheduleInventory(ctx, db, gid, entityIDs...)
	if err != nil {
		return 0, err
	}
	issues, err := countIssueInventory(ctx, db, gid, entityIDs...)
	if err != nil {
		return 0, err
	}
	terms, err := countOwnershipInventory(ctx, db, gid, entityIDs...)
	if err != nil {
		return 0, err
	}
	ownership, err := countOwnershipHistory(ctx, db, gid, entityIDs)
	if err != nil {
		return 0, err
	}
	return ownership + corrections + profiles + meters + service.ServiceVisits + service.HistoricalServices + service.EquipmentRoles +
		schedules.SchedulePlans + schedules.ScheduleContexts + schedules.ScheduleConditions + schedules.ServiceAppointments + terms.total() + parts + issues.total(), nil
}

// ValidateGarageShape prevents a history-bearing item from losing its identity.
func validateGarageShape(ctx context.Context, db *ent.Client, gid, id uuid.UUID, quantity *float64, typeID uuid.UUID) error {
	becomingLocation := false
	if typeID != uuid.Nil {
		var err error
		becomingLocation, err = db.EntityType.Query().Where(entitytype.ID(typeID),
			entitytype.HasGroupWith(group.ID(gid)), entitytype.IsLocation(true)).Exist(ctx)
		if err != nil {
			return err
		}
		if err := validateRestorationReferenceType(ctx, db, gid, becomingLocation, entity.ID(id)); err != nil {
			return err
		}
	}
	if err := validateSupplyShape(ctx, db, gid, id, becomingLocation, quantity); err != nil {
		return err
	}
	if !becomingLocation && (quantity == nil || *quantity == 1) {
		return nil
	}
	if err := rejectCableProfiles(ctx, db, gid, entity.ID(id)); err != nil {
		return err
	}
	count, err := garageHistoryCount(ctx, db, gid, id)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrGarageIdentity
	}
	return nil
}

// HasGarageHistory checks a caller-visible item. Tagged candidates remain
// ordinary inventory until a Garage relationship has actually been created.
func (r *EntityRepository) HasGarageHistory(ctx context.Context, gid, id uuid.UUID) (bool, error) {
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, id); err != nil {
		return false, err
	}
	count, err := garageHistoryCount(ctx, r.db, gid, id)
	return count > 0, err
}

func checkGarageMerge(ctx context.Context, db *ent.Client, gid, source, target uuid.UUID, deletingSource bool) error {
	if err := rejectCableProfiles(ctx, db, gid, entity.IDIn(source, target)); err != nil {
		return err
	}
	if deletingSource {
		if err := guardCableRemoval(ctx, db, gid, source); err != nil {
			return err
		}
	}
	links, err := activeCableLinks(ctx, db, gid, source)
	if err != nil {
		return err
	}
	if len(links) > 0 {
		return ErrCableLinks
	}
	count, err := garageHistoryCount(ctx, db, gid, source, target)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrGarageMerge
	}
	stock, err := hasSupplyHistory(ctx, db, gid, source, target)
	if stock {
		return ErrGarageMerge
	}
	if err != nil || !deletingSource {
		return err
	}
	used, err := hasRestorationTaskReference(ctx, db, gid, source)
	if used {
		return fmt.Errorf("%w: the source is linked to a restoration task", ErrGarageMerge)
	}
	return err
}

// vehicleClassificationTags is shared by inventory suggestions and Value.
func vehicleClassificationTags(ctx context.Context, db *ent.Client, gid uuid.UUID) ([]ValueTag, error) {
	tags, err := db.Tag.Query().Where(tag.HasGroupWith(group.ID(gid))).
		WithParent().Order(ent.Asc(tag.FieldName)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ValueTag, 0, len(tags))
	for _, t := range tags {
		view := ValueTag{ID: t.ID, Name: t.Name, Color: t.Color, Icon: t.Icon, IsVehicle: t.IsVehicle}
		if t.Edges.Parent != nil {
			view.ParentID = &t.Edges.Parent.ID
		}
		out = append(out, view)
	}
	return out, nil
}

// vehicleTagIDs returns the tags that are marked as vehicles or sit under one
// that is.
func vehicleTagIDs(tags []ValueTag) map[uuid.UUID]bool {
	byID := make(map[uuid.UUID]ValueTag, len(tags))
	for _, t := range tags {
		byID[t.ID] = t
	}
	out := map[uuid.UUID]bool{}
	for _, t := range tags {
		cur := t
		for depth := 0; depth < maxAncestorDepth; depth++ {
			if cur.IsVehicle {
				out[t.ID] = true
				break
			}
			if cur.ParentID == nil {
				break
			}
			cur = byID[*cur.ParentID]
		}
	}
	return out
}

// CandidateIDs resolves inherited vehicle tags independently of a market
// estimate. An untagged item can still be explicitly selected.
func (r *GarageRepository) CandidateIDs(ctx context.Context, gid uuid.UUID) ([]uuid.UUID, error) {
	tagIDs, err := vehicleSuggestionTags(ctx, r.db, gid)
	if err != nil {
		return nil, err
	}
	return vehicleCandidateQuery(r.db, gid).Where(entity.HasTagWith(tag.IDIn(tagIDs...))).
		Order(ent.Asc(entity.FieldName, entity.FieldID)).IDs(ctx)
}

func vehicleSuggestionTags(ctx context.Context, db *ent.Client, gid uuid.UUID) ([]uuid.UUID, error) {
	tags, err := vehicleClassificationTags(ctx, db, gid)
	if err != nil {
		return nil, err
	}
	vehicles := vehicleTagIDs(tags)
	tagIDs := make([]uuid.UUID, 0, len(vehicles))
	for id := range vehicles {
		tagIDs = append(tagIDs, id)
	}
	return tagIDs, nil
}
