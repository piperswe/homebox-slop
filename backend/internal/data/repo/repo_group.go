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
	ErrInvitationAlreadyMember = errors.New("user already a member of this group")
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

	GroupStatistics struct {
		TotalUsers        int     `json:"totalUsers"`
		TotalItems        int     `json:"totalItems"`
		TotalLocations    int     `json:"totalLocations"`
		TotalTags         int     `json:"totalTags"`
		TotalItemPrice    float64 `json:"totalItemPrice"`
		TotalWithWarranty int     `json:"totalWithWarranty"`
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

func (r *GroupRepository) StatsLocationsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	var v []TotalsByOrganizer

	q := effectiveLocationCTE + `
		SELECT parent.id, parent.name,
			COALESCE(SUM(COALESCE(child.estimated_market_value, child.purchase_price)), 0) AS total
		FROM effective_location p
		JOIN entities parent ON parent.id = p.location_id
		JOIN entities child ON child.id = p.item_id AND child.archived = false
		JOIN entity_types et ON et.id = child.entity_type_entities AND et.is_location = false
		GROUP BY parent.id, parent.name
		HAVING COALESCE(SUM(COALESCE(child.estimated_market_value, child.purchase_price)), 0) > 0
	`

	rows, err := r.db.Sql().QueryContext(ctx, q, gid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var item TotalsByOrganizer
		if err := rows.Scan(&item.ID, &item.Name, &item.Total); err != nil {
			return nil, err
		}
		v = append(v, item)
	}

	return v, rows.Err()
}

func (r *GroupRepository) StatsTagsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	var v []TotalsByOrganizer

	err := r.db.Tag.Query().
		Where(
			tag.HasGroupWith(group.ID(gid)),
		).
		GroupBy(tag.FieldID, tag.FieldName).
		Aggregate(func(sq *sql.Selector) string {
			entityTable := sql.Table(entity.Table)

			jt := sql.Table(tag.EntitiesTable)

			sq.Join(jt).On(sq.C(tag.FieldID), jt.C(tag.EntitiesPrimaryKey[0]))
			sq.Join(entityTable).On(jt.C(tag.EntitiesPrimaryKey[1]), entityTable.C(entity.FieldID))
			et := sql.Table(entitytype.Table)
			sq.Join(et).On(entityTable.C(entity.EntityTypeColumn), et.C(entitytype.FieldID))
			sq.Where(sql.And(
				sql.EQ(entityTable.C(entity.FieldArchived), false),
				sql.EQ(entityTable.C(entity.GroupColumn), gid),
				sql.EQ(et.C(entitytype.FieldIsLocation), false),
			))

			return sql.As(
				fmt.Sprintf("SUM(COALESCE(%s, %s))",
					entityTable.C(entity.FieldEstimatedMarketValue),
					entityTable.C(entity.FieldPurchasePrice),
				),
				"total",
			)
		}).
		Scan(ctx, &v)
	if err != nil {
		return nil, err
	}

	return v, err
}

func (r *GroupRepository) StatsPurchasePrice(ctx context.Context, gid uuid.UUID, start, end time.Time) (*ValueOverTime, error) {
	// Get the Totals for the Start and End of the Given Time Period
	createdAt := statsTimeExpr(r.db.Dialect(), "e.created_at")
	startBound := statsTimeExpr(r.db.Dialect(), "$1")
	endBound := statsTimeExpr(r.db.Dialect(), "$2")
	q := fmt.Sprintf(`
	SELECT
		SUM(CASE WHEN %s < %s THEN COALESCE(e.estimated_market_value, e.purchase_price) ELSE 0 END) AS price_at_start,
		SUM(CASE WHEN %s < %s THEN COALESCE(e.estimated_market_value, e.purchase_price) ELSE 0 END) AS price_at_end
	FROM entities e
	JOIN entity_types et ON et.id = e.entity_type_entities
	WHERE e.group_entities = $3 AND e.archived = false AND et.is_location = false
`, createdAt, startBound, createdAt, endBound)
	stats := ValueOverTime{
		Start: start,
		End:   end,
	}

	var maybeStart *float64
	var maybeEnd *float64

	row := r.db.Sql().QueryRowContext(ctx, q, statsTimeArg(r.db.Dialect(), start), statsTimeArg(r.db.Dialect(), end), gid)
	err := row.Scan(&maybeStart, &maybeEnd)
	if err != nil {
		return nil, err
	}

	stats.PriceAtStart = orDefault(maybeStart, 0)
	stats.PriceAtEnd = orDefault(maybeEnd, 0)

	type itemPriceEntry struct {
		Name                 string    `json:"name"`
		CreatedAt            time.Time `json:"created_at"`
		PurchasePrice        float64   `json:"purchase_price"`
		EstimatedMarketValue *float64  `json:"estimated_market_value"`
	}

	q = fmt.Sprintf(`
		SELECT e.name, e.created_at, e.purchase_price, e.estimated_market_value
		FROM entities e JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE e.group_entities = $3 AND e.archived = false AND et.is_location = false
		AND %s >= %s AND %s < %s
		ORDER BY %s, e.id
	`, createdAt, startBound, createdAt, endBound, createdAt)
	rows, err := r.db.Sql().QueryContext(ctx, q, statsTimeArg(r.db.Dialect(), start), statsTimeArg(r.db.Dialect(), end), gid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var v []itemPriceEntry
	for rows.Next() {
		var item itemPriceEntry
		var rawCreatedAt any
		if err := rows.Scan(&item.Name, &rawCreatedAt, &item.PurchasePrice, &item.EstimatedMarketValue); err != nil {
			return nil, err
		}
		item.CreatedAt, err = statsTimestamp(rawCreatedAt)
		if err != nil {
			return nil, err
		}
		v = append(v, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	stats.Entries = lo.Map(v, func(vv itemPriceEntry, _ int) ValueOverTimeEntry {
		effectiveValue := vv.PurchasePrice
		if vv.EstimatedMarketValue != nil {
			effectiveValue = *vv.EstimatedMarketValue
		}
		return ValueOverTimeEntry{
			Name:  vv.Name,
			Date:  vv.CreatedAt,
			Value: effectiveValue,
		}
	})

	return &stats, nil
}

func (r *GroupRepository) StatsGroup(ctx context.Context, gid uuid.UUID) (GroupStatistics, error) {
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
	// The active-item population must exclude both legacy sales and explicit
	// dispositions even when the item has not been archived.
	active := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Archived(false),
		entity.Or(entity.Not(entity.HasVehicleProfile()), entity.Not(vehicleDispositionPredicate())))
	var totals []struct {
		Count int      `json:"count"`
		Value *float64 `json:"value"`
	}
	err = active.Clone().Aggregate(ent.Count(), func(sq *sql.Selector) string {
		return sql.As(fmt.Sprintf("SUM(COALESCE(%s, %s))", sq.C(entity.FieldEstimatedMarketValue),
			sq.C(entity.FieldPurchasePrice)), "value")
	}).Scan(ctx, &totals)
	if err != nil {
		return stats, err
	}
	if len(totals) == 1 {
		stats.TotalItems = totals[0].Count
		stats.TotalItemPrice = orDefault(totals[0].Value, 0)
	}
	now := time.Now()
	stats.TotalWithWarranty, err = active.Where(entity.Or(entity.LifetimeWarranty(true),
		func(s *sql.Selector) {
			// Retain instant comparisons for the same active population. SQLite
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
			maintenanceentry.And(maintenanceentry.LegacyCostStatus(maintenanceCostHistorical), maintenanceentry.CostNEQ(0))),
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

var ErrLastCollectionMember = errors.New("cannot remove the last member from the group")

var ErrLeaveNeedsOwner = errors.New("cannot remove yourself without another collection owner")

func (r *GroupRepository) RemoveMember(ctx context.Context, groupID, userID, actorID uuid.UUID) ([]uuid.UUID, error) {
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
