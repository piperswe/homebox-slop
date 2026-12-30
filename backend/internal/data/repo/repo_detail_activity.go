package repo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecorrection"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageenergyevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageexpense"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageissue"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

// ErrActivityCursor indicates an invalid activity page boundary.
var ErrActivityCursor = errors.New("invalid activity cursor")

// DetailEvent represents one entry in the item timeline.
// At orders events. For imprecise historical evidence it is the time the
// evidence was recorded. DateFrom/DateTo retain the stated precision.
type DetailEvent struct {
	At        time.Time  `json:"at"`
	Kind      string     `json:"kind"`
	RecordID  uuid.UUID  `json:"recordId"`
	Precision string     `json:"precision"`
	DateFrom  string     `json:"dateFrom,omitempty" extensions:"x-nullable,x-omitempty"`
	DateTo    string     `json:"dateTo,omitempty"   extensions:"x-nullable,x-omitempty"`
	VisitID   *uuid.UUID `json:"visitId,omitempty"  extensions:"x-nullable,x-omitempty"`
	Name      string     `json:"name,omitempty"     extensions:"x-nullable,x-omitempty"`
	// Stream, Quantity and Unit describe a fuel stop, a charge session or a meter reading.
	Stream   string `json:"stream,omitempty"   extensions:"x-nullable,x-omitempty"`
	Quantity string `json:"quantity,omitempty" extensions:"x-nullable,x-omitempty"`
	Unit     string `json:"unit,omitempty"     extensions:"x-nullable,x-omitempty"`
	// Expense is missing its amount when the price is not known.
	Expense *EnergyExpenseView `json:"expense,omitempty" extensions:"x-nullable,x-omitempty"`
}

// DetailActivity contains a page of timeline entries and its continuation.
type DetailActivity struct {
	GroupID    uuid.UUID     `json:"groupId"`
	ItemID     uuid.UUID     `json:"itemId"`
	Events     []DetailEvent `json:"events"`
	NextCursor string        `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type activityCursor struct {
	Group, Item, ID uuid.UUID
	At              time.Time
	Kind            string
}

func compareActivity(a, b DetailEvent) int {
	if cmp := b.At.Compare(a.At); cmp != 0 {
		return cmp
	}
	if cmp := strings.Compare(a.Kind, b.Kind); cmp != 0 {
		return cmp
	}
	return strings.Compare(b.RecordID.String(), a.RecordID.String())
}

// SQLite stores RFC3339 offsets and variable fractional precision in text.
// Convert the whole seconds separately so SQLite cannot round sub-millisecond
// events across the cursor. Preserve all nine fractional digits for ordering.
func activityInstant(s *sql.Selector, field string) string {
	col := s.C(field)
	if s.Dialect() == dialect.Postgres {
		return col
	}
	return fmt.Sprintf(`(strftime('%%Y-%%m-%%d %%H:%%M:%%S',substr(%[1]s,1,19) ||
 case when substr(%[1]s,-6,1) in ('+','-') then substr(%[1]s,-6) else '' end)
 || '.' || substr(case when substr(%[1]s,20,1)='.' then rtrim(substr(%[1]s,21,case when substr(%[1]s,-6,1) in ('+','-') then length(%[1]s)-26 else 9 end),'Z') else '' end || '000000000',1,9))`, col)
}
func activityOrder(field string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.OrderExpr(sql.Expr(activityInstant(s, field) + " DESC, " + s.C("id") + " DESC"))
	}
}

// Each source reads at most one page beyond the same keyset boundary.
// Applying the tie breaker in SQL also handles entire pages on one day.
func (c activityCursor) before(kind, field string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if c.ID == uuid.Nil {
			return
		}
		date := activityInstant(s, field)
		var at any = c.At
		if s.Dialect() != dialect.Postgres {
			at = c.At.UTC().Format("2006-01-02 15:04:05.000000000")
		}
		cmp := func(op string) *sql.Predicate {
			return sql.P(func(b *sql.Builder) { b.WriteString(date + op).Arg(at) })
		}
		switch strings.Compare(kind, c.Kind) {
		case -1:
			s.Where(cmp(" < "))
		case 1:
			s.Where(cmp(" <= "))
		default:
			s.Where(sql.Or(cmp(" < "), sql.And(cmp(" = "), sql.LT(s.C("id"), c.ID))))
		}
	}
}

// DetailActivity combines item history with permitted vehicle events.
func (r *GarageRepository) DetailActivity(ctx context.Context, gid, id uuid.UUID, cursor string, limit int) (DetailActivity, error) {
	var out DetailActivity
	var c activityCursor
	if limit < 1 || limit > 50 || len(cursor) > 512 {
		return out, ErrActivityCursor
	}
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(raw, &c) != nil || c.Group != gid || c.Item != id || c.ID == uuid.Nil || c.At.IsZero() || c.Kind == "" {
			return out, ErrActivityCursor
		}
	}
	item, err := vehicleItem(ctx, r.db, gid, id)
	if err != nil {
		return out, err
	}
	p := item.Edges.VehicleProfile
	if p == nil {
		return out, &ent.NotFoundError{}
	}
	out.GroupID, out.ItemID = gid, id
	out.Events = []DetailEvent{}
	add := func(e DetailEvent) {
		if c.ID != uuid.Nil && compareActivity(e, DetailEvent{At: c.At, Kind: c.Kind, RecordID: c.ID}) <= 0 {
			return
		}
		if e.Precision == "" {
			e.Precision = "instant"
		}
		out.Events = append(out.Events, e)
	}
	add(DetailEvent{Kind: "enabled", At: p.CreatedAt, RecordID: p.ID})
	if !p.CreatedAt.Equal(p.UpdatedAt) {
		add(DetailEvent{Kind: "profile_updated", At: p.UpdatedAt, RecordID: p.ID})
	}
	if garage.HasInventoryDate(item.PurchaseDate) {
		add(DetailEvent{Kind: "purchased", At: item.PurchaseDate, RecordID: id, Precision: "day"})
	}
	if d := dispositionFields(item); d != nil {
		kind := "disposition"
		if d.Kind == garage.DispositionSale {
			kind = "sold"
		}
		at := item.UpdatedAt
		if d.Precision == garage.DispositionDay {
			at = types.DateFromString(d.Date).Time()
		}
		add(DetailEvent{At: at, Kind: kind, RecordID: id, Precision: string(d.Precision), DateFrom: d.Date})
	}
	if err := r.appendActivityRows(ctx, gid, id, c, limit, add); err != nil {
		return out, err
	}
	slices.SortFunc(out.Events, compareActivity)
	if len(out.Events) > limit {
		out.Events = out.Events[:limit]
		last := out.Events[limit-1]
		raw, err := json.Marshal(activityCursor{Group: gid, Item: id, ID: last.RecordID, Kind: last.Kind, At: last.At})
		if err != nil {
			return out, err
		}
		out.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return out, nil
}

func (r *GarageRepository) appendActivityRows(ctx context.Context, gid, id uuid.UUID, c activityCursor, limit int, add func(DetailEvent)) error {
	day, err := usageLocalDay(ctx, r.db, gid, time.Now())
	if err != nil {
		return err
	}
	work, err := r.db.MaintenanceEntry.Query().Where(maintenanceentry.EntityID(id), completedMaintenance(types.DateFromString(day).Time()), c.before("maintenance", maintenanceentry.FieldDate)).Order(activityOrder(maintenanceentry.FieldDate)).Limit(limit+1).Select(maintenanceentry.FieldDate, maintenanceentry.FieldName).All(ctx)
	if err != nil {
		return err
	}
	entries := make([]uuid.UUID, 0, len(work))
	for _, row := range work {
		entries = append(entries, row.ID)
	}
	if len(entries) > 0 {
		visits, err := r.db.ServiceVisit.Query().Where(servicevisit.GroupID(gid), servicevisit.EntityID(id), servicevisit.EntryIDIn(entries...)).Select(servicevisit.FieldEntryID).All(ctx)
		if err != nil {
			return err
		}
		byEntry := map[uuid.UUID]*uuid.UUID{}
		for _, v := range visits {
			byEntry[v.EntryID] = &v.ID
		}
		for _, row := range work {
			add(DetailEvent{Kind: "maintenance", At: row.Date, Precision: "day", RecordID: row.ID, Name: row.Name, VisitID: byEntry[row.ID]})
		}
	}
	correctionRows, err := r.db.GarageCorrection.Query().Where(garagecorrection.EntityID(id), c.before("correction", garagecorrection.FieldCreatedAt)).Order(activityOrder(garagecorrection.FieldCreatedAt)).Limit(limit + 1).Select(garagecorrection.FieldCreatedAt).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range correctionRows {
		add(DetailEvent{Kind: "correction", At: row.CreatedAt, RecordID: row.ID})
	}
	documentRows, err := r.db.GarageDocument.Query().Where(garagedocument.EntityID(id), c.before("document", garagedocument.FieldCreatedAt)).Order(activityOrder(garagedocument.FieldCreatedAt)).Limit(limit+1).Select(garagedocument.FieldCreatedAt, garagedocument.FieldTitle).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range documentRows {
		add(DetailEvent{Kind: "document", At: row.CreatedAt, RecordID: row.ID, Name: row.Title})
	}
	energyRows, err := r.db.GarageEnergyEvent.Query().Where(garageenergyevent.EntityID(id), garageenergyevent.Removed(false), c.before("energy", garageenergyevent.FieldOccurredAt)).Order(activityOrder(garageenergyevent.FieldOccurredAt)).Limit(limit + 1).
		WithExpense(func(q *ent.GarageExpenseQuery) { q.Where(garageexpense.GroupID(gid), garageexpense.EntityID(id)) }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range energyRows {
		event := DetailEvent{Kind: "energy", At: row.OccurredAt, RecordID: row.ID, Stream: row.Stream.String(), Quantity: row.Quantity, Unit: row.Unit}
		if row.Edges.Expense != nil {
			expense := energyExpenseView(row.Edges.Expense)
			event.Expense = &expense
		}
		add(event)
	}
	issueRows, err := r.db.GarageIssue.Query().Where(garageissue.EntityID(id), c.before("issue", garageissue.FieldCreatedAt)).Order(activityOrder(garageissue.FieldCreatedAt)).Limit(limit+1).Select(garageissue.FieldCreatedAt, garageissue.FieldTitle).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range issueRows {
		add(DetailEvent{Kind: "issue", At: row.CreatedAt, RecordID: row.ID, Name: row.Title})
	}
	readingRows, err := r.db.UsageReading.Query().Where(usagereading.HasMeterWith(usagemeter.EntityID(id)), func(s *sql.Selector) {
		t := sql.Table(garageenergyevent.Table)
		s.Where(sql.NotIn(s.C(usagereading.FieldID), sql.Select(t.C(garageenergyevent.FieldReadingID)).From(t).Where(sql.And(sql.EQ(t.C(garageenergyevent.FieldEntityID), id), sql.EQ(t.C(garageenergyevent.FieldRemoved), false), sql.NotNull(t.C(garageenergyevent.FieldReadingID))))))
	}, c.before("reading", usagereading.FieldCreatedAt)).Order(activityOrder(usagereading.FieldCreatedAt)).Limit(limit+1).Select(usagereading.FieldCreatedAt, usagereading.FieldObservedDate, usagereading.FieldRawValue, usagereading.FieldRawUnit).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range readingRows {
		add(DetailEvent{Kind: "reading", At: row.CreatedAt, RecordID: row.ID, DateFrom: row.ObservedDate, Precision: "day", Quantity: row.RawValue, Unit: row.RawUnit})
	}
	historicalRows, err := r.db.HistoricalEvent.Query().Where(historicalevent.GroupID(gid), historicalevent.EntityID(id), historicalevent.ReconciledVisitIDIsNil(), c.before("historical", historicalevent.FieldCreatedAt)).Order(activityOrder(historicalevent.FieldCreatedAt)).Limit(limit+1).Select(historicalevent.FieldCreatedAt, historicalevent.FieldTitle, historicalevent.FieldDateFrom, historicalevent.FieldDateTo, historicalevent.FieldPrecision).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range historicalRows {
		add(DetailEvent{Kind: "historical", At: row.CreatedAt, RecordID: row.ID, Name: row.Title, DateFrom: row.DateFrom, DateTo: row.DateTo, Precision: row.Precision})
	}
	return nil
}
