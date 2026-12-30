package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentpreference"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/groupinvitationtoken"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

var (
	ErrInvitationExpired       = errors.New("invitation expired")
	ErrInvitationUsed          = errors.New("invitation used up")
	ErrInvitationAlreadyMember = errors.New("you are already a member of this collection")
)

// PersonalCollectionName fits a user's name and suffix within the group schema's byte limit.
func PersonalCollectionName(name string) string {
	const suffix = "'s Home"
	cut := 255 - len(suffix)
	if len(name) > cut {
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	return name + suffix
}

type GroupRepository struct {
	stats            *statsCache
	db               *ent.Client
	groupMapper      MapFunc[*ent.Group, Group]
	invitationMapper MapFunc[*ent.GroupInvitationToken, GroupInvitation]
}

func NewGroupRepository(db *ent.Client) *GroupRepository {
	gmap := func(g *ent.Group) Group {
		return Group{
			ID:        g.ID,
			Name:      g.Name,
			CreatedAt: g.CreatedAt,
			UpdatedAt: g.UpdatedAt,
			Currency:  strings.ToUpper(g.Currency),

			ContactMessage: g.ContactMessage,
			ContactDetails: g.ContactDetails,
			CablesEnabled:  g.CablesEnabled,
			Garage:         GarageSettings{Enabled: g.GarageEnabled, TimeZone: g.GarageTimeZone, RemindersPaused: g.GarageEffectsPaused},
		}
	}

	imap := func(i *ent.GroupInvitationToken) GroupInvitation {
		return GroupInvitation{
			ID:        i.ID,
			ExpiresAt: i.ExpiresAt,
			Uses:      i.Uses,
			Group:     gmap(i.Edges.Group),
		}
	}

	return &GroupRepository{
		db:               db,
		groupMapper:      gmap,
		invitationMapper: imap,
	}
}

type (
	Group struct {
		ID        uuid.UUID `json:"id,omitempty"`
		Name      string    `json:"name,omitempty"`
		CreatedAt time.Time `json:"createdAt,omitempty"`
		UpdatedAt time.Time `json:"updatedAt,omitempty"`
		Currency  string    `json:"currency,omitempty"`

		ContactMessage string         `json:"contactMessage"`
		ContactDetails string         `json:"contactDetails"`
		CablesEnabled  bool           `json:"cablesEnabled"`
		Garage         GarageSettings `json:"garage"`
	}

	GroupUpdate struct {
		Name     string `json:"name"`
		Currency string `json:"currency"`

		// Nil leaves the stored value alone, so callers that only know about
		// name and currency do not erase it.
		ContactMessage *string               `json:"contactMessage,omitempty" validate:"omitempty,max=1000"       extensions:"x-nullable,x-omitempty"`
		ContactDetails *string               `json:"contactDetails,omitempty" validate:"omitempty,max=500"        extensions:"x-nullable,x-omitempty"`
		CablesEnabled  *bool                 `json:"cablesEnabled,omitempty"  extensions:"x-nullable,x-omitempty"`
		Garage         *GarageSettingsUpdate `json:"garage,omitempty"         extensions:"x-nullable,x-omitempty"`
	}

	GroupInvitationCreate struct {
		Token     []byte    `json:"-"`
		ExpiresAt time.Time `json:"expiresAt"`
		Uses      int       `json:"uses"`
	}

	GroupInvitation struct {
		ID        uuid.UUID `json:"id"`
		ExpiresAt time.Time `json:"expiresAt"`
		Uses      int       `json:"uses"`
		Group     Group     `json:"group"`
	}

	// GroupStatistics counts and values the items a collection owns, leaving out
	// archived, sold and disposed ones. TotalItemPrice takes each item's market
	// estimate, or else its purchase price.
	GroupStatistics struct {
		TotalUsers     int     `json:"totalUsers"`
		TotalItems     int     `json:"totalItems"`
		TotalLocations int     `json:"totalLocations"`
		TotalTags      int     `json:"totalTags"`
		TotalItemPrice float64 `json:"totalItemPrice"`
		// ValuedItems is how many of the items have a known value.
		ValuedItems       int `json:"valuedItems"`
		TotalWithWarranty int `json:"totalWithWarranty"`
	}

	ValueOverTimeEntry struct {
		Date  time.Time `json:"date"`
		Value float64   `json:"value"`
		Name  string    `json:"name"`
	}

	ValueOverTime struct {
		PriceAtStart float64              `json:"valueAtStart"`
		PriceAtEnd   float64              `json:"valueAtEnd"`
		Start        time.Time            `json:"start"`
		End          time.Time            `json:"end"`
		Entries      []ValueOverTimeEntry `json:"entries"`
	}

	TotalsByOrganizer struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		Total float64   `json:"total"`
	}
)

func (r *GroupRepository) GetAllGroups(ctx context.Context, userID uuid.UUID) ([]Group, error) {
	q := r.db.Group.Query()
	if userID != uuid.Nil {
		q.Where(group.HasUsersWith(user.ID(userID)))
	}
	return r.groupMapper.MapEachErr(q.All(ctx))
}

// StatsLocationsByPurchasePrice totals the owned items stored directly in each
// location, leaving out locations worth nothing.
func (r *GroupRepository) StatsLocationsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	places, err := loadPlacement(ctx, r.db, gid)
	if err != nil {
		return nil, err
	}
	items, err := ownedItemValues(ctx, r.db.Entity, gid)
	if err != nil {
		return nil, err
	}
	sums := map[uuid.UUID]*ValueSum{}
	for _, item := range items {
		location, ok := places.location[item.ID]
		if !ok {
			continue
		}
		if sums[location] == nil {
			sums[location] = &ValueSum{}
		}
		value, _ := entityValue(item)
		sums[location].Add(value)
	}

	locations, err := r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(true))).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		Select(entity.FieldName).
		All(ctx)
	if err != nil {
		return nil, err
	}
	v := []TotalsByOrganizer{}
	for _, location := range locations {
		if sum := sums[location.ID]; sum != nil && sum.Float() > 0 {
			v = append(v, TotalsByOrganizer{ID: location.ID, Name: location.Name, Total: sum.Float()})
		}
	}
	return v, nil
}

// StatsTagsByPurchasePrice totals the owned items that carry each tag itself.
func (r *GroupRepository) StatsTagsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	tags, err := r.db.Tag.Query().
		Where(tag.HasGroupWith(group.ID(gid))).
		Order(ent.Asc(tag.FieldName), ent.Asc(tag.FieldID)).
		WithEntities(func(q *ent.EntityQuery) {
			q.Where(ownedItems(gid)).Select(entity.FieldPurchasePrice, entity.FieldEstimatedMarketValue, entity.FieldGaragePurchasePriceKnown)
		}).
		All(ctx)
	if err != nil {
		return nil, err
	}
	v := []TotalsByOrganizer{}
	for _, t := range tags {
		if len(t.Edges.Entities) == 0 {
			continue
		}
		var sum ValueSum
		for _, item := range t.Edges.Entities {
			value, _ := entityValue(item)
			sum.Add(value)
		}
		v = append(v, TotalsByOrganizer{ID: t.ID, Name: t.Name, Total: sum.Float()})
	}
	return v, nil
}

// StatsPurchasePrice reports what the items owned today were worth at both ends
// of a period, by when they were added.
func (r *GroupRepository) StatsPurchasePrice(ctx context.Context, gid uuid.UUID, start, end time.Time) (*ValueOverTime, error) {
	items, err := ownedItemValues(ctx, r.db.Entity, gid)
	if err != nil {
		return nil, err
	}
	owned := make(map[uuid.UUID]*ent.Entity, len(items))
	for _, item := range items {
		owned[item.ID] = item
	}

	// The database compares the times, as SQLite may hold them in two formats.
	createdAt := statsTimeExpr(r.db.Dialect(), "e.created_at")
	q := fmt.Sprintf(`
		SELECT e.id, e.created_at, CASE WHEN %s < %s THEN 1 ELSE 0 END
		FROM entities e
		WHERE e.group_entities = $3 AND %s < %s
		ORDER BY %s, e.id
	`, createdAt, statsTimeExpr(r.db.Dialect(), "$1"), createdAt, statsTimeExpr(r.db.Dialect(), "$2"), createdAt)
	rows, err := r.db.Sql().QueryContext(ctx, q, statsTimeArg(r.db.Dialect(), start), statsTimeArg(r.db.Dialect(), end), gid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	stats := ValueOverTime{Start: start, End: end, Entries: []ValueOverTimeEntry{}}
	var atStart, atEnd ValueSum
	for rows.Next() {
		var id uuid.UUID
		var rawCreatedAt any
		var before int
		if err := rows.Scan(&id, &rawCreatedAt, &before); err != nil {
			return nil, err
		}
		item, ok := owned[id]
		if !ok {
			continue
		}
		value, _ := entityValue(item)
		atEnd.Add(value)
		if before == 1 {
			atStart.Add(value)
			continue
		}
		created, err := statsTimestamp(rawCreatedAt)
		if err != nil {
			return nil, err
		}
		stats.Entries = append(stats.Entries, ValueOverTimeEntry{Name: item.Name, Date: created, Value: orDefault(value, 0)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	stats.PriceAtStart, stats.PriceAtEnd = atStart.Float(), atEnd.Float()
	return &stats, nil
}

func (r *GroupRepository) loadStats(ctx context.Context, gid uuid.UUID) (GroupStatistics, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GroupStatistics{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var stats GroupStatistics
	if stats.TotalUsers, err = tx.UserGroup.Query().Where(usergroup.GroupID(gid)).Count(ctx); err != nil {
		return stats, err
	}
	if stats.TotalLocations, err = tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(true))).Count(ctx); err != nil {
		return stats, err
	}
	if stats.TotalTags, err = tx.Tag.Query().Where(tag.HasGroupWith(group.ID(gid))).Count(ctx); err != nil {
		return stats, err
	}
	// Count equal valuations in SQL. Keep final addition in ValueSum so a
	// floating-point SUM cannot change totals across pages or dialects.
	var values []struct {
		Price    float64  `json:"purchase_price"`
		Estimate *float64 `json:"estimated_market_value"`
		Count    int      `json:"count"`
	}
	err = tx.Entity.Query().Where(ownedItems(gid)).
		GroupBy(entity.FieldPurchasePrice, entity.FieldEstimatedMarketValue).
		Aggregate(ent.As(ent.Count(), "count")).Scan(ctx, &values)
	if err != nil {
		return stats, err
	}
	var total ValueSum
	for _, bucket := range values {
		stats.TotalItems += bucket.Count
		value, _ := itemValue(bucket.Estimate, bucket.Price, false)
		if value == nil {
			// Whether a price of 0 was recorded is not in the index that the
			// query above reads, so only these records are looked up.
			known, err := tx.Entity.Query().Where(ownedItems(gid), entity.PurchasePrice(0),
				entity.EstimatedMarketValueIsNil(), entity.GaragePurchasePriceKnown(true)).Count(ctx)
			if err != nil {
				return stats, err
			}
			stats.ValuedItems += known
			continue
		}
		stats.ValuedItems += bucket.Count
		if *value != 0 {
			for range bucket.Count {
				total.Add(value)
			}
		}
	}
	stats.TotalItemPrice = total.Float()
	now := time.Now()
	stats.TotalWithWarranty, err = tx.Entity.Query().Where(ownedItems(gid), entity.Or(entity.LifetimeWarranty(true),
		func(s *sql.Selector) {
			// Retain instant comparisons. SQLite
			// custom DSNs can hold both Go-default and SQLite timestamps.
			if s.Dialect() == dialect.SQLite {
				column := statsTimeExpr(s.Dialect(), s.C(entity.FieldWarrantyExpires))
				s.Where(sql.ExprP(column+" > julianday(?)", statsTimeArg(s.Dialect(), now)))
				return
			}
			entity.WarrantyExpiresGT(now.UTC())(s)
		})).Count(ctx)
	return stats, err
}

func (r *GroupRepository) GroupCreate(ctx context.Context, name string, userID uuid.UUID) (Group, error) {
	if userID == uuid.Nil {
		return r.groupMapper.MapErr(r.db.Group.Create().SetName(name).Save(ctx))
	}

	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return Group{}, err
	}

	g, err := tx.Group.Create().SetName(name).Save(ctx)
	if err != nil {
		_ = tx.Rollback()
		return Group{}, err
	}

	// The user creating a group is its owner. This is the only place a fresh
	// owner membership comes from outside registration.
	if _, err := tx.UserGroup.Create().
		SetUserID(userID).
		SetGroupID(g.ID).
		SetRole(usergroup.RoleOwner).
		Save(ctx); err != nil {
		_ = tx.Rollback()
		return Group{}, err
	}

	if _, err := seedGroupTypes(ctx, tx, g.ID); err != nil {
		_ = tx.Rollback()
		return Group{}, err
	}
	if err := tx.Commit(); err != nil {
		return Group{}, err
	}
	return r.groupMapper.Map(g), nil
}

// GroupSettingsPatch preserves settings whose fields are nil.
type GroupSettingsPatch struct {
	Name, Currency                 *string
	ContactMessage, ContactDetails *string
	CablesEnabled                  *bool
	Garage                         *GarageSettingsUpdate
}

// AsPatch carries all required REST replacement fields into the shared write.
func (data GroupUpdate) AsPatch() GroupSettingsPatch {
	return GroupSettingsPatch{
		Name: &data.Name, Currency: &data.Currency, ContactMessage: data.ContactMessage,
		ContactDetails: data.ContactDetails, CablesEnabled: data.CablesEnabled, Garage: data.Garage,
	}
}

func (r *GroupRepository) GroupUpdate(ctx context.Context, id uuid.UUID, data GroupUpdate) (Group, error) {
	return r.PatchGroupSettings(ctx, id, data.AsPatch())
}

// Item-backed transactions and maintenance entries do not have the currency
// foreign key used by other priced records. Check under the storage write lock.
func checkCollectionCurrencyChange(ctx context.Context, tx *ent.Tx, id uuid.UUID) error {
	priced, err := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(id)), entity.HasVehicleProfile(),
		entity.Or(entity.PurchasePriceGT(0), entity.GaragePurchasePriceKnown(true),
			entity.And(vehicleDispositionPredicate(),
				entity.Or(entity.SoldPriceGT(0), entity.GarageSalePriceKnown(true))))).Exist(ctx)
	if err != nil {
		return err
	}
	if priced {
		return ErrGarageCurrencyLocked
	}
	maintenancePriced, err := tx.MaintenanceEntry.Query().Where(
		maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(id))),
		maintenanceentry.Or(maintenanceentry.EstimatedCostNotNil(), maintenanceentry.ActualCostNotNil(),
			maintenanceentry.CostNEQ(0)),
	).Exist(ctx)
	if err != nil {
		return err
	}
	if maintenancePriced {
		return ErrGarageCurrencyLocked
	}
	return nil
}

// PatchGroupSettings validates and writes changes under the collection storage lock.
func (r *GroupRepository) PatchGroupSettings(ctx context.Context, id uuid.UUID, data GroupSettingsPatch) (Group, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return Group{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if data.CablesEnabled != nil {
		if err := cableAccess(ctx, tx.Client(), id, true); err != nil {
			return Group{}, err
		}
	}
	current, err := tx.Group.Get(ctx, id)
	if err != nil {
		return Group{}, err
	}
	currency := current.Currency
	if data.Currency != nil {
		currency = strings.ToLower(*data.Currency)
	}
	q := tx.Group.UpdateOneID(id).SetNillableName(data.Name).SetNillableCablesEnabled(data.CablesEnabled)
	if currency != current.Currency {
		if err := checkCollectionCurrencyChange(ctx, tx, id); err != nil {
			return Group{}, err
		}
		q.SetCurrency(currency)
	}

	if data.Garage != nil {
		settings := data.Garage
		zone, err := garageZoneOnSettingsUpdate(ctx, tx, current, settings)
		if err != nil {
			return Group{}, err
		}
		q.SetNillableGarageTimeZone(zone).SetNillableGarageEnabled(settings.Enabled).SetNillableGarageEffectsPaused(settings.RemindersPaused)
	}

	if data.ContactMessage != nil {
		q.SetContactMessage(strings.TrimSpace(*data.ContactMessage))
	}
	if data.ContactDetails != nil {
		q.SetContactDetails(strings.TrimSpace(*data.ContactDetails))
	}

	ownerGroup, err := q.Save(ctx)
	if err != nil {
		if currency != current.Currency && ent.IsConstraintError(err) {
			return Group{}, errors.Join(ErrGarageCurrencyLocked, err)
		}
		return Group{}, err
	}
	if data.Garage != nil && ownerGroup.GarageEnabled && !ownerGroup.GarageEffectsPaused {
		if err := quietRestoredReminders(ctx, tx, ownerGroup, time.Now()); err != nil {
			return Group{}, err
		}
		if err := markGarageRemindersDirty(ctx, tx, ownerGroup.ID); err != nil {
			return Group{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Group{}, err
	}
	return r.groupMapper.Map(ownerGroup), nil
}

func garageZoneOnSettingsUpdate(ctx context.Context, tx *ent.Tx, current *ent.Group, in *GarageSettingsUpdate) (*string, error) {
	if in.TimeZone != nil {
		if err := ValidateGarageTimeZone(*in.TimeZone); err != nil {
			return nil, err
		}
	}
	changingVisibility := in.Enabled != nil && *in.Enabled != current.GarageEnabled
	if !changingVisibility || current.GarageTimeZone != "UTC" || (in.TimeZone != nil && *in.TimeZone != "UTC") {
		return in.TimeZone, nil
	}
	// Retain a previously chosen UTC zone if Garage is hidden and enabled
	// again or if this collection came from an archive.
	run, err := reminderRun(ctx, tx.Client(), current.ID)
	if err != nil || run != nil {
		return in.TimeZone, err
	}
	if err := tx.GarageReminderRun.Create().SetGroupID(current.ID).Exec(ctx); err != nil {
		return nil, err
	}
	if *in.Enabled && in.TimeZone == nil {
		return new(InitialGarageTimeZone()), nil
	}
	return in.TimeZone, nil
}

// InitialGarageTimeZone resolves the server's configured IANA zone, falling back to UTC.
func InitialGarageTimeZone() string {
	localtime, _ := os.Readlink("/etc/localtime")
	timezoneFile, _ := os.ReadFile("/etc/timezone")
	for _, zone := range []string{strings.TrimPrefix(os.Getenv("TZ"), ":"), time.Local.String(), localtime, strings.TrimSpace(string(timezoneFile))} {
		if _, name, ok := strings.Cut(zone, "/zoneinfo/"); ok {
			zone = name
		}
		if ValidateGarageTimeZone(zone) == nil {
			return zone
		}
	}
	return "UTC"
}

func (r *GroupRepository) GroupByID(ctx context.Context, id uuid.UUID) (Group, error) {
	return r.groupMapper.MapErr(r.db.Group.Get(ctx, id))
}

// GroupDelete deletes the group and everything in it. It returns the IDs of any
// personal collections created for members who had no other membership.
func (r *GroupRepository) GroupDelete(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := deleteGroupContents(ctx, tx, id); err != nil {
		return nil, err
	}

	// Move every member's default group off this one before it goes away.
	members, err := tx.UserGroup.Query().Where(usergroup.GroupID(id)).All(ctx)
	if err != nil {
		return nil, err
	}
	created, err := reassignDefaultGroups(ctx, tx, id, lo.Map(members, func(m *ent.UserGroup, _ int) uuid.UUID {
		return m.UserID
	}))
	if err != nil {
		return nil, err
	}
	if err := tx.Group.DeleteOneID(id).Exec(ctx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// deleteGroupContents is shared by collection deletion and final-member account deletion.
func deleteGroupContents(ctx context.Context, tx *ent.Tx, id uuid.UUID) error {
	if err := queueGroupReceipts(ctx, tx, id); err != nil {
		return err
	}
	if _, err := deleteEntities(ctx, tx, id, true); err != nil {
		return err
	}
	if _, err := tx.Notifier.Delete().Where(notifier.HasGroupWith(group.ID(id))).Exec(ctx); err != nil {
		return err
	}
	return nil
}

func (r *GroupRepository) InvitationGet(ctx context.Context, token []byte) (GroupInvitation, error) {
	return r.invitationMapper.MapErr(r.db.GroupInvitationToken.Query().
		Where(groupinvitationtoken.Token(token)).
		WithGroup().
		Only(ctx))
}

func (r *GroupRepository) InvitationGetAll(ctx context.Context, groupID uuid.UUID) ([]GroupInvitation, error) {
	invitations, err := r.db.GroupInvitationToken.Query().
		Where(groupinvitationtoken.HasGroupWith(group.ID(groupID))).
		WithGroup().
		All(ctx)
	if err != nil {
		return nil, err
	}

	return r.invitationMapper.MapEach(invitations), nil
}

func (r *GroupRepository) InvitationCreate(ctx context.Context, groupID uuid.UUID, invite GroupInvitationCreate) (GroupInvitation, error) {
	entity, err := r.db.GroupInvitationToken.Create().
		SetGroupID(groupID).
		SetToken(invite.Token).
		SetExpiresAt(invite.ExpiresAt).
		SetUses(invite.Uses).
		Save(ctx)
	if err != nil {
		return GroupInvitation{}, err
	}

	return r.InvitationGet(ctx, entity.Token)
}

func (r *GroupRepository) InvitationUpdate(ctx context.Context, id uuid.UUID, uses int) error {
	_, err := r.db.GroupInvitationToken.UpdateOneID(id).SetUses(uses).Save(ctx)
	return err
}

func (r *GroupRepository) InvitationDelete(ctx context.Context, groupID uuid.UUID, id uuid.UUID) error {
	n, err := r.db.GroupInvitationToken.Delete().
		Where(
			groupinvitationtoken.ID(id),
			groupinvitationtoken.HasGroupWith(group.ID(groupID)),
		).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// InvitationPurge removes all expired invitations or those that have been used up.
// It returns the number of deleted invitations.
func (r *GroupRepository) InvitationPurge(ctx context.Context) (amount int, err error) {
	q := r.db.GroupInvitationToken.Delete()
	q.Where(groupinvitationtoken.Or(
		groupinvitationtoken.ExpiresAtLT(time.Now()),
		groupinvitationtoken.UsesLTE(0),
	))

	return q.Exec(ctx)
}

func (r *GroupRepository) IsMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	return r.db.Group.Query().
		Where(group.ID(groupID), group.HasUsersWith(user.ID(userID))).
		Exist(ctx)
}

// IsOwnerOf reports whether userID has role=owner on groupID. This is the
// authoritative per-group ownership check and the only one authorization
// code should consult — there is intentionally no global owner flag.
func (r *GroupRepository) IsOwnerOf(ctx context.Context, userID, groupID uuid.UUID) (bool, error) {
	return r.db.UserGroup.Query().
		Where(
			usergroup.UserID(userID),
			usergroup.GroupID(groupID),
			usergroup.RoleEQ(usergroup.RoleOwner),
		).
		Exist(ctx)
}

// GroupMemberSummary includes a user's role in the collection being listed.
type GroupMemberSummary struct {
	UserSummary
	Role usergroup.Role `json:"role"`
}

// Members returns identities and roles from one collection snapshot.
func (r *GroupRepository) Members(ctx context.Context, gid uuid.UUID) ([]GroupMemberSummary, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	memberships, err := tx.UserGroup.Query().Where(usergroup.GroupID(gid)).
		WithUser(func(q *ent.UserQuery) { q.Select(user.FieldID, user.FieldName, user.FieldEmail) }).All(ctx)
	if err != nil {
		return nil, err
	}
	members := make([]GroupMemberSummary, 0, len(memberships))
	for _, membership := range memberships {
		if membership.Edges.User == nil {
			return nil, errors.New("collection membership has no assigned user")
		}
		members = append(members, GroupMemberSummary{UserSummary: mapUserSummary(membership.Edges.User), Role: membership.Role})
	}
	return members, tx.Commit()
}

// RemoveMember removes userID from groupID and, in the same transaction, moves
// the user's default group off groupID. A user left with no memberships gets a
// fresh personal collection: with zero groups every tenant-scoped route —
// including logout and self-deletion — rejects them, and only database surgery
// could restore the account. It returns the IDs of any collections it created
// so the caller can seed them.
// ErrCollectionNeedsOwner means the operation would leave a surviving
// shared collection without an owner.
var ErrCollectionNeedsOwner = errors.New("a shared collection must retain an owner; transfer ownership before removing the sole owner")

// ErrCollectionMembershipChanged indicates an administrative actor no longer
// has the required role inside the membership mutation transaction.
var ErrCollectionMembershipChanged = errors.New("only the owner of this collection can perform this action")

// ErrLastCollectionMember means that removing this member would leave nobody in the collection.
var ErrLastCollectionMember = errors.New("cannot remove the last member of the collection")

var ErrLeaveNeedsOwner = errors.New("cannot remove yourself without another collection owner")

func (r *GroupRepository) RemoveMember(ctx context.Context, groupID, userID, actorID uuid.UUID) ([]uuid.UUID, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Authorization and the last-owner/member invariant must be checked under
	// the same serialization lock as account deletion and other removals.
	if userID == actorID {
		return nil, ErrCollectionMembershipChanged
	}
	isOwner, err := tx.UserGroup.Query().Where(
		usergroup.UserID(actorID), usergroup.GroupID(groupID), usergroup.RoleEQ(usergroup.RoleOwner),
	).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !isOwner {
		return nil, ErrCollectionMembershipChanged
	}
	members, err := tx.UserGroup.Query().Where(usergroup.GroupID(groupID)).Count(ctx)
	if err != nil {
		return nil, err
	}
	if members <= 1 {
		return nil, ErrLastCollectionMember
	}

	created, err := removeGroupMembership(ctx, tx, groupID, userID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// LeaveMember removes only the authenticated actor's own membership. A
// surviving owner is required under the same lock as other membership changes.
func (r *GroupRepository) LeaveMember(ctx context.Context, groupID, userID uuid.UUID) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	hasOtherOwner, err := tx.UserGroup.Query().Where(
		usergroup.GroupID(groupID), usergroup.UserIDNEQ(userID), usergroup.RoleEQ(usergroup.RoleOwner),
	).Exist(ctx)
	if err != nil {
		return err
	}
	if !hasOtherOwner {
		return ErrLeaveNeedsOwner
	}
	if _, err := removeGroupMembership(ctx, tx, groupID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func removeGroupMembership(ctx context.Context, tx *ent.Tx, groupID, userID uuid.UUID) ([]uuid.UUID, error) {
	n, err := tx.UserGroup.Delete().
		Where(usergroup.UserID(userID), usergroup.GroupID(groupID)).
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, &ent.NotFoundError{}
	}

	if _, err := tx.AttachmentPreference.Delete().Where(attachmentpreference.GroupID(groupID),
		attachmentpreference.UserID(userID)).Exec(ctx); err != nil {
		return nil, err
	}
	// Keep notifier rows because historical Garage delivery evidence references
	// them with ON DELETE CASCADE. Membership-scoped queries and dispatch
	// rechecks already make a removed member's destinations inert.
	return reassignDefaultGroups(ctx, tx, groupID, []uuid.UUID{userID})
}

// seedGroupTypes is shared by personal account registration, collection
// creation, and orphaned-member recovery. It runs before transaction commit.
func seedGroupTypes(ctx context.Context, tx *ent.Tx, gid uuid.UUID) (uuid.UUID, error) {
	if _, err := resolveDefaultEntityType(ctx, tx.EntityType, gid, false); err != nil {
		return uuid.Nil, err
	}
	return resolveDefaultEntityType(ctx, tx.EntityType, gid, true)
}

// reassignDefaultGroups is run after userIDs have lost (or are about to lose)
// their membership in leavingGroupID. Each user whose default group is
// leavingGroupID, or unset, is pointed at another group they still belong to;
// a user with no other membership is given a new collection they own, so no
// account is ever left without a tenant. It returns the created group IDs.
func reassignDefaultGroups(ctx context.Context, tx *ent.Tx, leavingGroupID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	var created []uuid.UUID

	for _, uid := range userIDs {
		u, err := tx.User.Get(ctx, uid)
		if err != nil {
			return nil, err
		}

		remaining, err := tx.UserGroup.Query().
			Where(usergroup.UserID(uid), usergroup.GroupIDNEQ(leavingGroupID)).
			All(ctx)
		if err != nil {
			return nil, err
		}

		if len(remaining) == 0 {
			g, err := tx.Group.Create().SetName(PersonalCollectionName(u.Name)).Save(ctx)
			if err != nil {
				return nil, err
			}
			if _, err := tx.UserGroup.Create().
				SetUserID(uid).
				SetGroupID(g.ID).
				SetRole(usergroup.RoleOwner).
				Save(ctx); err != nil {
				return nil, err
			}
			if err := tx.User.UpdateOneID(uid).SetDefaultGroupID(g.ID).Exec(ctx); err != nil {
				return nil, err
			}
			if _, err := seedGroupTypes(ctx, tx, g.ID); err != nil {
				return nil, err
			}
			created = append(created, g.ID)
			continue
		}

		if u.DefaultGroupID == nil || *u.DefaultGroupID == leavingGroupID {
			if err := tx.User.UpdateOneID(uid).SetDefaultGroupID(remaining[0].GroupID).Exec(ctx); err != nil {
				return nil, err
			}
		}
	}

	return created, nil
}

func (r *GroupRepository) InvitationDecrement(ctx context.Context, id uuid.UUID) error {
	n, err := r.db.GroupInvitationToken.Update().
		Where(
			groupinvitationtoken.ID(id),
			groupinvitationtoken.UsesGT(0),
		).
		AddUses(-1).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrInvitationUsed
	}
	return nil
}

// InvitationRefund returns a use claimed with InvitationDecrement, for when the
// registration it was reserved for fails afterwards.
func (r *GroupRepository) InvitationRefund(ctx context.Context, id uuid.UUID) error {
	return r.db.GroupInvitationToken.UpdateOneID(id).AddUses(1).Exec(ctx)
}

func (r *GroupRepository) InvitationAccept(ctx context.Context, token []byte, userID uuid.UUID) (Group, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return Group{}, err
	}

	// 1. Get invitation
	invitation, err := tx.GroupInvitationToken.Query().
		Where(groupinvitationtoken.Token(token)).
		WithGroup().
		Only(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}

	// 2. Checks
	if invitation.ExpiresAt.Before(time.Now()) {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, ErrInvitationExpired
	}
	if invitation.Uses <= 0 {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, ErrInvitationUsed
	}

	// 3. Check membership
	isMember, err := tx.Group.Query().
		Where(group.ID(invitation.Edges.Group.ID), group.HasUsersWith(user.ID(userID))).
		Exist(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}
	if isMember {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, ErrInvitationAlreadyMember
	}

	// 4. Add member with role=user; ownership is reserved for whoever created the group.
	if _, err := tx.UserGroup.Create().
		SetUserID(userID).
		SetGroupID(invitation.Edges.Group.ID).
		SetRole(usergroup.RoleUser).
		Save(ctx); err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}

	// 5. Decrement uses atomically
	n, err := tx.GroupInvitationToken.Update().
		Where(
			groupinvitationtoken.ID(invitation.ID),
			groupinvitationtoken.UsesGT(0),
		).
		AddUses(-1).
		Save(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}
	if n == 0 {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, ErrInvitationUsed
	}

	if err := tx.Commit(); err != nil {
		return Group{}, err
	}

	return r.groupMapper.Map(invitation.Edges.Group), nil
}
