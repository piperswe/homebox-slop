package repo

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/capturedraft"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// SerialTwin describes an ordered pair and a collection-specific serial fingerprint.
type SerialTwin struct {
	LowID, HighID          uuid.UUID
	LowName, HighName, Key string
	Vehicle                bool
}

// SerialTwins builds a linear index, then yields pairs in (low, high) order
// without materializing the potentially quadratic set of matches.
func (r *EntityRepository) SerialTwins(ctx context.Context, gid uuid.UUID) iter.Seq2[SerialTwin, error] {
	return func(yield func(SerialTwin, error) bool) {
		type candidate struct {
			id        uuid.UUID
			name, key string
			vehicle   bool
		}
		var items []candidate
		buckets := map[string][]int{}
		normalize := strings.NewReplacer(" ", "", "-", "")
		const page = 5000
		var after uuid.UUID
		for {
			q := r.db.Entity.Query().Where(
				entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
				vehicleActivePredicate(), entity.SerialNumberNEQ(""),
			)
			if after != uuid.Nil {
				q.Where(entity.IDGT(after))
			}
			rows, err := q.Order(ent.Asc(entity.FieldID)).Limit(page).
				Select(entity.FieldID, entity.FieldName, entity.FieldSerialNumber).
				WithVehicleProfile(func(q *ent.VehicleProfileQuery) { q.Select(vehicleprofile.FieldID, vehicleprofile.FieldEntityID) }).All(ctx)
			if err != nil {
				yield(SerialTwin{}, err)
				return
			}
			for _, row := range rows {
				key := strings.ToUpper(normalize.Replace(row.SerialNumber))
				if utf8.RuneCountInString(key) < 4 {
					continue
				}
				buckets[key] = append(buckets[key], len(items))
				items = append(items, candidate{row.ID, row.Name, key, row.Edges.VehicleProfile != nil})
			}
			if len(rows) < page {
				break
			}
			after = rows[len(rows)-1].ID
		}
		for _, a := range items {
			indices := buckets[a.key]
			buckets[a.key] = indices[1:]
			if len(indices) < 2 {
				continue
			}
			hash := sha256.Sum256([]byte(gid.String() + ":" + a.key))
			key := fmt.Sprintf("%x", hash[:8])
			for _, j := range indices[1:] {
				b := items[j]
				if !yield(SerialTwin{a.id, b.id, a.name, b.name, key, a.vehicle || b.vehicle}, nil) {
					return
				}
			}
		}
	}
}

// WarrantyRow holds an ordinary item's warranty end date.
type WarrantyRow struct {
	ID      uuid.UUID
	Name    string
	Expires types.Date
}

// WarrantiesExpiringBetween lists active, non-lifetime warranties in an inclusive calendar window.
func (r *EntityRepository) WarrantiesExpiringBetween(ctx context.Context, gid uuid.UUID, from, to types.Date) ([]WarrantyRow, error) {
	rows, err := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		vehicleActivePredicate(), entity.LifetimeWarranty(false),
		entity.WarrantyExpiresGTE(from.Time()), entity.WarrantyExpiresLT(to.Time().AddDate(0, 0, 1)),
	).Select(entity.FieldID, entity.FieldName, entity.FieldWarrantyExpires).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WarrantyRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, WarrantyRow{r.ID, r.Name, types.DateFromDBTime(r.WarrantyExpires)})
	}
	return out, nil
}

// CaptureDraftRow identifies a reviewable draft without reading its contents.
type CaptureDraftRow struct {
	ID, ItemID     uuid.UUID
	ItemName, Task string
	CreatedAt      time.Time
}

func reviewableDraft(gid uuid.UUID, now time.Time) predicate.CaptureDraft {
	return capturedraft.And(capturedraft.GroupID(gid), capturedraft.ExpiresAtGT(now.UTC()),
		capturedraft.HasEntityWith(
			entity.HasGroupWith(group.ID(gid), group.GarageEnabled(true)), vehicleActivePredicate(),
			entity.QuantityEQ(1), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
			entity.HasVehicleProfile(), entity.Not(entity.HasCableProfile()),
		))
}

// CaptureDraftsForGroup lists up to 200 recent drafts on writable vehicles.
func (r *GarageRepository) CaptureDraftsForGroup(ctx context.Context, gid uuid.UUID, now time.Time) ([]CaptureDraftRow, error) {
	rows, err := r.db.CaptureDraft.Query().Where(reviewableDraft(gid, now)).
		Order(ent.Desc(capturedraft.FieldCreatedAt), ent.Asc(capturedraft.FieldID)).Limit(200).
		Select(capturedraft.FieldID, capturedraft.FieldTask, capturedraft.FieldCreatedAt, capturedraft.FieldEntityID).
		WithEntity(func(q *ent.EntityQuery) { q.Select(entity.FieldID, entity.FieldName) }).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CaptureDraftRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, CaptureDraftRow{row.ID, row.EntityID, row.Edges.Entity.Name, row.Task, row.CreatedAt})
	}
	return out, nil
}

// GarageDeadlineRow describes one reminder occurrence independently of delivery state.
type GarageDeadlineRow struct {
	ID, ItemID                         uuid.UUID
	ItemName, Title, Stage, DueOn, Tab string
}

// ReminderNotices projects outstanding reminders without creating deadlines or claims.
func (r *GarageRepository) ReminderNotices(ctx context.Context, gid uuid.UUID, now time.Time) ([]GarageDeadlineRow, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	return reminderNotices(ctx, tx.Client(), gid, now)
}

func reminderNotices(ctx context.Context, db *ent.Client, gid uuid.UUID, now time.Time) ([]GarageDeadlineRow, error) {
	g, err := db.Group.Get(ctx, gid)
	if err != nil || !g.GarageEnabled || g.GarageEffectsPaused {
		return nil, err
	}
	var after uuid.UUID
	var out []GarageDeadlineRow
	for {
		items, err := reminderCollectionItems(ctx, db, gid, after, reminderPageSize)
		if err != nil || len(items) == 0 {
			return out, err
		}
		plans, err := projectReminders(ctx, db, g, items, now, false)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, len(items))
		for i, item := range items {
			ids[i] = item.ID
		}
		deadlines, err := db.GarageDeadline.Query().Where(garagedeadline.EntityIDIn(ids...), garagedeadline.QuietThroughStageNEQ("")).All(ctx)
		if err != nil {
			return nil, err
		}
		quiet := map[string]reminders.Stage{}
		for _, d := range deadlines {
			quiet[d.EntityID.String()+"/"+d.OccurrenceKey] = reminders.Stage(d.QuietThroughStage)
		}
		for i, plan := range plans {
			for _, notice := range plan.Notices {
				for _, src := range notice.Sources {
					identity := plan.ID.String() + "/" + reminderSourceIdentity(src.Key)
					if !visibleReminder(src, quiet[identity]) {
						continue
					}
					tab := "service"
					if src.RenewalID != uuid.Nil {
						tab = "ownership"
					} else if src.IssueFollowupID != uuid.Nil {
						tab = "issues"
					}
					out = append(out, GarageDeadlineRow{uuid.NewSHA1(gid, []byte(identity)), plan.ID, items[i].Name, src.Name, string(src.Stage), src.Day, tab})
				}
			}
		}
		if len(items) < reminderPageSize {
			return out, nil
		}
		after = items[len(items)-1].ID
	}
}

func visibleReminder(src reminders.Source, quiet reminders.Stage) bool {
	return src.CoverageID == uuid.Nil && !reminders.StageCovered(src.Stage, quiet) && (src.Stage == reminders.Due || src.Stage == reminders.CheckReading || src.RenewalID != uuid.Nil && src.Stage == reminders.Approaching)
}

// DueMaintenance checks completion eligibility and returns the local completion date.
func (r *InboxRepository) DueMaintenance(ctx context.Context, gid, id uuid.UUID, now time.Time) (types.Date, error) {
	g, err := r.db.Group.Get(ctx, gid)
	if err != nil {
		return types.Date{}, err
	}
	today, _, err := maintenanceCalendar(g, now)
	if err != nil {
		return types.Date{}, err
	}
	date := types.DateFromString(today)
	ok, err := r.db.MaintenanceEntry.Query().Where(
		maintenanceentry.ID(id), maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
		maintenanceentry.ScheduledDateGTE(firstInventoryDate), maintenanceentry.ScheduledDateLT(date.Time().AddDate(0, 0, 1)),
		maintenanceentry.Or(maintenanceentry.DateIsNil(), maintenanceentry.DateEQ(time.Time{})),
		withoutAppointment(""),
	).Exist(ctx)
	if err == nil && ok {
		err = requireLegacyMaintenance(ctx, r.db, id)
		if errors.Is(err, ErrBookedMaintenance) || errors.Is(err, ErrStructuredMaintenance) {
			err = ErrInboxStale
		}
	}
	if err == nil && !ok {
		err = ErrInboxStale
	}
	return date, err
}

// DiscardReviewableDraft rechecks expiry, ownership and vehicle state in the delete statement.
func (r *GarageRepository) DiscardReviewableDraft(ctx context.Context, gid, itemID, id uuid.UUID, now time.Time) error {
	n, err := r.db.CaptureDraft.Delete().Where(capturedraft.ID(id), capturedraft.EntityID(itemID), reviewableDraft(gid, now)).Exec(ctx)
	if err == nil && n != 1 {
		return ErrInboxStale
	}
	return err
}

// Twins uses the same client as the dismissal transaction when revalidating a pair.
func (r *InboxRepository) Twins(ctx context.Context, gid uuid.UUID) iter.Seq2[SerialTwin, error] {
	return (&EntityRepository{db: r.db}).SerialTwins(ctx, gid)
}

// Reminders reprojects notices inside a dismissal transaction.
func (r *InboxRepository) Reminders(ctx context.Context, gid uuid.UUID, now time.Time) ([]GarageDeadlineRow, error) {
	return reminderNotices(ctx, r.db, gid, now)
}

// Warranties reads the collection's lead time and local calendar on the current transaction or client.
func (r *InboxRepository) Warranties(ctx context.Context, gid uuid.UUID, now time.Time, private bool) ([]WarrantyRow, GarageWarrantyOverview, types.Date, types.Date, error) {
	var terms GarageWarrantyOverview
	var from, to types.Date
	g, err := r.db.Group.Get(ctx, gid)
	if err != nil {
		return nil, terms, from, to, err
	}
	today, _, err := maintenanceCalendar(g, now)
	if err != nil {
		return nil, terms, from, to, err
	}
	settings, err := (&EnrichRepository{db: r.db}).Settings(ctx, gid)
	if err != nil {
		return nil, terms, from, to, err
	}
	from = types.DateFromString(today)
	to = types.DateFromTime(from.Time().AddDate(0, 0, settings.WarrantyLeadDays))
	rows, err := (&EntityRepository{db: r.db}).WarrantiesExpiringBetween(ctx, gid, from, to)
	if err == nil && private && g.GarageEnabled {
		terms, err = garageWarrantyOverview(ctx, r.db, gid, now)
	}
	return rows, terms, from, to, err
}
