package repo

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/hook"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
)

// ErrHistoryNoTx is returned for a change to an item that would be recorded
// in history but is not running in a transaction. A history row and the
// change it describes commit together, so there is no other way to write one.
var ErrHistoryNoTx = errors.New("item history: a recorded change must run in a transaction")

// historyChunk bounds the IDs in one IN list and the rows in one insert, to
// stay well inside SQLite's and PostgreSQL's parameter limits.
const historyChunk = 400

var historyClients sync.Map

// RegisterHistory makes every recorded change to an item through client, and
// through every transaction started from it, write history in the same
// transaction. Registering a client twice has no further effect.
func RegisterHistory(client *ent.Client) {
	if _, loaded := historyClients.LoadOrStore(client, struct{}{}); loaded {
		return
	}
	client.Entity.Use(entityHistoryHook)
	client.Tag.Use(tagHistoryHook)
	registerDetailHistory(client)
}

// ---------------------------------------------------------------------------
// Change sets

// changeSet groups the rows of one operation and remembers the items the
// operation is creating, for which only the "created" row is written.
type changeSet struct {
	id uuid.UUID

	mu       sync.Mutex
	last     time.Time
	creating map[uuid.UUID]struct{}
}

type (
	changeSetCtxKey    struct{}
	historyNoteCtxKey  struct{}
	historyLabelCtxKey struct{}
)

// withChangeSet opens a change set for the operation that owns ctx. It is a
// no-op when one is already open, so the outermost operation decides.
func withChangeSet(ctx context.Context) context.Context {
	if changeSetFrom(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, changeSetCtxKey{}, &changeSet{id: uuid.New(), creating: map[uuid.UUID]struct{}{}})
}

func changeSetFrom(ctx context.Context) *changeSet {
	cs, _ := ctx.Value(changeSetCtxKey{}).(*changeSet)
	return cs
}

// stamp returns the time for the next batch of rows. Batches of one change
// set never share a time, so "the newest row for a field" is well defined.
func (cs *changeSet) stamp() time.Time {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Microsecond)
	if !now.After(cs.last) {
		now = cs.last.Add(time.Microsecond)
	}
	cs.last = now
	return now
}

func (cs *changeSet) markCreating(id uuid.UUID) {
	cs.mu.Lock()
	cs.creating[id] = struct{}{}
	cs.mu.Unlock()
}

func (cs *changeSet) isCreating(id uuid.UUID) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	_, ok := cs.creating[id]
	return ok
}

type profileHistoryKey struct{}

// ProfileHistory binds evidence and the native revision to one profile save.
func (w *EnrichWrite) ProfileHistory(id uuid.UUID, sources map[string]string) {
	w.ctx = context.WithValue(w.ctx, profileHistoryKey{}, sources)
	w.ctx = context.WithValue(w.ctx, changeSetCtxKey{}, &changeSet{id: id, creating: map[uuid.UUID]struct{}{}})
}

type historyNote struct{ basis, source string }

// WithHistoryBasis records why the changes made with ctx were allowed, and
// the evidence for them, on the rows they write. source is JSON or empty.
func WithHistoryBasis(ctx context.Context, basis, source string) context.Context {
	return context.WithValue(ctx, historyNoteCtxKey{}, historyNote{basis: basis, source: source})
}

// withHistoryLabel names the other item of an event such as a merge.
func withHistoryLabel(ctx context.Context, label string) context.Context {
	return context.WithValue(ctx, historyLabelCtxKey{}, label)
}

// ---------------------------------------------------------------------------
// Writing rows

type historyRow struct {
	entityID uuid.UUID
	groupID  uuid.UUID
	kind     string
	field    string
	old      string
	new      string
	refID    uuid.UUID
	refLabel string
}

// historyWriteFault lets a test make the history insert fail.
var historyWriteFault func() error

// writeHistory inserts rows through tx. Rows for an item the open change set
// is creating are dropped, except the "created" row itself.
func writeHistory(ctx context.Context, tx *ent.Tx, rows []historyRow) error {
	return writeHistoryRows(ctx, tx.ItemHistory, rows)
}

// writeHistoryRows writes rows with db, which the caller has in the
// transaction of the change.
func writeHistoryRows(ctx context.Context, db *ent.ItemHistoryClient, rows []historyRow) error {
	if len(rows) == 0 || historyDisabled(ctx) {
		return nil
	}
	cs := changeSetFrom(ctx)
	if cs == nil {
		cs = &changeSet{id: uuid.New(), creating: map[uuid.UUID]struct{}{}}
	}
	kept := rows[:0:0]
	for _, row := range rows {
		if row.kind != HistoryCreated && cs.isCreating(row.entityID) {
			continue
		}
		kept = append(kept, row)
	}
	if len(kept) == 0 {
		return nil
	}
	if historyWriteFault != nil {
		if err := historyWriteFault(); err != nil {
			return err
		}
	}
	actor := ActorFrom(ctx)
	note, _ := ctx.Value(historyNoteCtxKey{}).(historyNote)
	at := cs.stamp()
	for chunk := range slices.Chunk(kept, historyChunk) {
		builders := make([]*ent.ItemHistoryCreate, 0, len(chunk))
		for _, row := range chunk {
			source := note.source
			if row.kind == HistoryCableProfile || row.kind == HistoryVehicleProfile {
				fields, _ := ctx.Value(profileHistoryKey{}).(map[string]string)
				if v := fields[row.field]; v != "" {
					source = v
				}
			}
			b := db.Create().
				SetGroupID(row.groupID).SetEntityID(row.entityID).SetChangeSet(cs.id).
				SetCreatedAt(at).SetUpdatedAt(at).
				SetActorKind(actor.Kind).SetActorOrigin(actor.Origin).SetActorLabel(truncateRunes(actor.Label, 255)).
				SetKind(row.kind).SetField(row.field).
				SetOldValue(orNull(row.old)).SetNewValue(orNull(row.new)).
				SetRefLabel(row.refLabel).SetBasis(note.basis).SetSource(source)
			if actor.UserID != uuid.Nil {
				b.SetActorUserID(actor.UserID)
			}
			if actor.RunID != uuid.Nil {
				b.SetRunID(actor.RunID)
			}
			if actor.AttemptID != uuid.Nil {
				b.SetAttemptID(actor.AttemptID)
			}
			if row.refID != uuid.Nil {
				b.SetRefID(row.refID)
			}
			builders = append(builders, b)
		}
		if err := db.CreateBulk(builders...).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func orNull(v string) string {
	if v == "" {
		return historyNull
	}
	return v
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ---------------------------------------------------------------------------
// Entity snapshots

// entitySnapshot is what history compares before and after a change.
type entitySnapshot struct {
	row        *ent.Entity
	group      uuid.UUID
	parent     uuid.UUID
	location   uuid.UUID
	entityType uuid.UUID
	tags       map[uuid.UUID]struct{}
}

type entityRefs struct {
	ID       uuid.UUID     `json:"id"`
	Group    uuid.NullUUID `json:"group_entities"`
	Parent   uuid.NullUUID `json:"entity_children"`
	Location uuid.NullUUID `json:"entity_location_entities"`
	Type     uuid.NullUUID `json:"entity_type_entities"`
}

// loadEntitySnapshots reads the recorded state of the given items. Tags are
// read only when asked for, since most changes do not touch them.
func loadEntitySnapshots(ctx context.Context, client *ent.Client, ids []uuid.UUID, withTags bool) (map[uuid.UUID]*entitySnapshot, error) {
	out := make(map[uuid.UUID]*entitySnapshot, len(ids))
	for chunk := range slices.Chunk(ids, historyChunk) {
		q := client.Entity.Query().Where(entity.IDIn(chunk...))
		if withTags {
			q = q.WithTag(func(tq *ent.TagQuery) { tq.Select(tag.FieldID) })
		}
		rows, err := q.All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			snap := &entitySnapshot{row: row}
			if withTags {
				snap.tags = make(map[uuid.UUID]struct{}, len(row.Edges.Tag))
				for _, t := range row.Edges.Tag {
					snap.tags[t.ID] = struct{}{}
				}
			}
			out[row.ID] = snap
		}
		var refs []entityRefs
		err = client.Entity.Query().Where(entity.IDIn(chunk...)).
			Select(entity.FieldID, entity.GroupColumn, entity.ParentColumn, entity.LocationColumn, entity.EntityTypeColumn).
			Scan(ctx, &refs)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			snap := out[ref.ID]
			if snap == nil {
				continue
			}
			snap.group, snap.parent, snap.location, snap.entityType = ref.Group.UUID, ref.Parent.UUID, ref.Location.UUID, ref.Type.UUID
		}
	}
	return out, nil
}

// values returns the item's recorded fields, each as the JSON text a history
// row stores. Fields made of several columns are one value.
func (s *entitySnapshot) values() map[string]string {
	e := s.row
	out := map[string]string{
		"name":                     historyJSON(e.Name),
		"description":              historyJSON(e.Description),
		"aiDescription":            historyJSON(e.AiDescription),
		"productBarcode":           historyJSON(e.ProductBarcode),
		"notes":                    historyJSON(e.Notes),
		"quantity":                 historyJSON(e.Quantity),
		"insured":                  historyJSON(e.Insured),
		"archived":                 historyJSON(e.Archived),
		"assetId":                  historyJSON(e.AssetID),
		HistoryFieldSerialNumber:   historyJSON(e.SerialNumber),
		"modelNumber":              historyJSON(e.ModelNumber),
		"manufacturer":             historyJSON(e.Manufacturer),
		"lifetimeWarranty":         historyJSON(e.LifetimeWarranty),
		"warrantyExpires":          historyJSON(e.WarrantyExpires),
		"warrantyDetails":          historyJSON(e.WarrantyDetails),
		"notifyWarrantyExpiration": historyJSON(e.NotifyWarrantyExpiration),
		"purchaseDate":             historyJSON(e.PurchaseDate),
		"purchaseFrom":             historyJSON(e.PurchaseFrom),
		"soldDate":                 historyJSON(e.SoldDate),
		"soldTo":                   historyJSON(e.SoldTo),
		"soldNotes":                historyJSON(e.SoldNotes),
		"syncChildEntityLocations": historyJSON(e.SyncChildEntityLocations),
		"importRef":                historyJSON(e.ImportRef),

		HistoryFieldPurchasePrice:     historyPrice(e.PurchasePrice, e.GaragePurchasePriceKnown),
		HistoryFieldSoldPrice:         historyPrice(e.SoldPrice, e.GarageSalePriceKnown),
		HistoryFieldValuesTransferred: historyJSON(e.MergeValuesTransferred),
	}
	out[HistoryFieldMarketValue] = historyNull
	if e.EstimatedMarketValue != nil || !e.EstimatedMarketValueDate.IsZero() || e.EstimatedMarketValueJustification != "" {
		out[HistoryFieldMarketValue] = historyObject(map[string]any{
			"value":         HistoryValue(e.EstimatedMarketValue),
			"date":          HistoryValue(e.EstimatedMarketValueDate),
			"justification": e.EstimatedMarketValueJustification,
		})
	}
	out[HistoryFieldDisposition] = historyNull
	if e.GarageDispositionKind != "" {
		out[HistoryFieldDisposition] = historyObject(map[string]any{
			"kind":       e.GarageDispositionKind,
			"date":       e.GarageDispositionDate,
			"note":       e.GarageDispositionNotes,
			"price":      HistoryValue(e.SoldPrice),
			"priceKnown": e.SoldPrice != 0 || e.GarageSalePriceKnown,
		})
	}
	return out
}

// ---------------------------------------------------------------------------
// Entity hook

func entityHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.EntityFunc(func(ctx context.Context, m *ent.EntityMutation) (ent.Value, error) {
		if historyDisabled(ctx) {
			return next.Mutate(ctx, m)
		}
		switch {
		case m.Op().Is(ent.OpCreate):
			return recordEntityCreate(ctx, next, m)
		case m.Op().Is(ent.OpUpdate | ent.OpUpdateOne):
			return recordEntityUpdate(ctx, next, m)
		default:
			return recordEntityDelete(ctx, next, m)
		}
	})
}

func recordEntityCreate(ctx context.Context, next ent.Mutator, m *ent.EntityMutation) (ent.Value, error) {
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	created, ok := value.(*ent.Entity)
	if !ok {
		return value, errors.New("item history: unexpected value from an item create")
	}
	gid, ok := m.GroupID()
	if !ok {
		snaps, err := loadEntitySnapshots(ctx, m.Client(), []uuid.UUID{created.ID}, false)
		if err != nil {
			return value, err
		}
		if snap := snaps[created.ID]; snap != nil {
			gid = snap.group
		}
	}
	row := historyRow{entityID: created.ID, groupID: gid, kind: HistoryCreated, new: historyJSON(created.Name)}
	if err := writeHistory(ctx, tx, []historyRow{row}); err != nil {
		return value, err
	}
	// Whatever the same operation goes on to set on the new item (tags,
	// custom fields, attachments, an asset ID) is part of creating it.
	if cs := changeSetFrom(ctx); cs != nil {
		cs.markCreating(created.ID)
	}
	return value, nil
}

// entityMutationRecorded reports whether m touches anything history records,
// and whether it touches tags.
func entityMutationRecorded(m *ent.EntityMutation) (recorded, tags bool) {
	for _, list := range [][]string{m.Fields(), m.AddedFields(), m.ClearedFields()} {
		for _, column := range list {
			if historyColumnTracked(column) {
				recorded = true
			}
		}
	}
	for _, list := range [][]string{m.AddedEdges(), m.RemovedEdges(), m.ClearedEdges()} {
		for _, name := range list {
			if historyEdges[name] {
				recorded = true
				tags = tags || name == entity.EdgeTag
			}
		}
	}
	return recorded, tags
}

func recordEntityUpdate(ctx context.Context, next ent.Mutator, m *ent.EntityMutation) (ent.Value, error) {
	recorded, withTags := entityMutationRecorded(m)
	if !recorded {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	ids, err := m.IDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return next.Mutate(ctx, m)
	}
	client := m.Client()
	before, err := loadEntitySnapshots(ctx, client, ids, withTags)
	if err != nil {
		return nil, err
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	after, err := loadEntitySnapshots(ctx, client, ids, withTags)
	if err != nil {
		return value, err
	}
	rows, err := diffEntitySnapshots(ctx, client, ids, before, after)
	if err != nil {
		return value, err
	}
	return value, writeHistory(ctx, tx, rows)
}

// historyNames resolves the names history stores in place of row IDs.
type historyNames struct {
	entities map[uuid.UUID]string
	types    map[uuid.UUID]string
	tags     map[uuid.UUID]string
}

func loadHistoryNames(ctx context.Context, client *ent.Client, entities, types, tags map[uuid.UUID]struct{}) (historyNames, error) {
	names := historyNames{entities: map[uuid.UUID]string{}, types: map[uuid.UUID]string{}, tags: map[uuid.UUID]string{}}
	for chunk := range slices.Chunk(setIDs(entities), historyChunk) {
		rows, err := client.Entity.Query().Where(entity.IDIn(chunk...)).Select(entity.FieldID, entity.FieldName).All(ctx)
		if err != nil {
			return names, err
		}
		for _, row := range rows {
			names.entities[row.ID] = row.Name
		}
	}
	for chunk := range slices.Chunk(setIDs(types), historyChunk) {
		rows, err := client.EntityType.Query().Where(entitytype.IDIn(chunk...)).Select(entitytype.FieldID, entitytype.FieldName).All(ctx)
		if err != nil {
			return names, err
		}
		for _, row := range rows {
			names.types[row.ID] = row.Name
		}
	}
	for chunk := range slices.Chunk(setIDs(tags), historyChunk) {
		rows, err := client.Tag.Query().Where(tag.IDIn(chunk...)).Select(tag.FieldID, tag.FieldName).All(ctx)
		if err != nil {
			return names, err
		}
		for _, row := range rows {
			names.tags[row.ID] = row.Name
		}
	}
	return names, nil
}

func setIDs(set map[uuid.UUID]struct{}) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(set))
	for id := range set {
		if id != uuid.Nil {
			out = append(out, id)
		}
	}
	return out
}

// nameJSON is a name as a history value, or null for no row.
func nameJSON(id uuid.UUID, names map[uuid.UUID]string) string {
	if id == uuid.Nil {
		return historyNull
	}
	return historyJSON(names[id])
}

func diffEntitySnapshots(ctx context.Context, client *ent.Client, ids []uuid.UUID, before, after map[uuid.UUID]*entitySnapshot) ([]historyRow, error) {
	entities, types, tags := map[uuid.UUID]struct{}{}, map[uuid.UUID]struct{}{}, map[uuid.UUID]struct{}{}
	type pending struct {
		id         uuid.UUID
		was, is    *entitySnapshot
		fields     []string
		wasV, isV  map[string]string
		added, cut []uuid.UUID
	}
	var changed []pending
	for _, id := range ids {
		was, is := before[id], after[id]
		if was == nil || is == nil {
			continue
		}
		p := pending{id: id, was: was, is: is, wasV: was.values(), isV: is.values()}
		for field, value := range p.isV {
			if p.wasV[field] != value {
				p.fields = append(p.fields, field)
			}
		}
		sort.Strings(p.fields)
		if was.parent != is.parent {
			entities[was.parent], entities[is.parent] = struct{}{}, struct{}{}
		}
		if was.location != is.location {
			entities[was.location], entities[is.location] = struct{}{}, struct{}{}
		}
		if was.entityType != is.entityType {
			types[was.entityType], types[is.entityType] = struct{}{}, struct{}{}
		}
		for tagID := range is.tags {
			if _, had := was.tags[tagID]; !had {
				p.added = append(p.added, tagID)
				tags[tagID] = struct{}{}
			}
		}
		for tagID := range was.tags {
			if _, has := is.tags[tagID]; !has {
				p.cut = append(p.cut, tagID)
				tags[tagID] = struct{}{}
			}
		}
		changed = append(changed, p)
	}
	names, err := loadHistoryNames(ctx, client, entities, types, tags)
	if err != nil {
		return nil, err
	}
	label, _ := ctx.Value(historyLabelCtxKey{}).(string)
	var rows []historyRow
	for _, p := range changed {
		base := historyRow{entityID: p.id, groupID: p.is.group}
		for _, field := range p.fields {
			row := base
			row.kind, row.field, row.old, row.new = HistoryFieldKind, field, p.wasV[field], p.isV[field]
			if field == HistoryFieldValuesTransferred {
				// An event, not an edit: the item's values went to, or came
				// back from, another item, named by the label.
				row.kind, row.refLabel = HistoryMerged, label
			}
			rows = append(rows, row)
		}
		if p.was.parent != p.is.parent {
			row := base
			row.kind, row.field = HistoryMoved, HistoryFieldParent
			row.old, row.new = nameJSON(p.was.parent, names.entities), nameJSON(p.is.parent, names.entities)
			row.refID, row.refLabel = p.is.parent, names.entities[p.is.parent]
			rows = append(rows, row)
		}
		if p.was.location != p.is.location {
			row := base
			row.kind, row.field = HistoryMoved, HistoryFieldLocation
			row.old, row.new = nameJSON(p.was.location, names.entities), nameJSON(p.is.location, names.entities)
			row.refID, row.refLabel = p.is.location, names.entities[p.is.location]
			rows = append(rows, row)
		}
		if p.was.entityType != p.is.entityType {
			row := base
			row.kind, row.field = HistoryFieldKind, HistoryFieldEntityType
			row.old, row.new = nameJSON(p.was.entityType, names.types), nameJSON(p.is.entityType, names.types)
			rows = append(rows, row)
		}
		slices.SortFunc(p.added, func(a, b uuid.UUID) int { return compareNames(names.tags, a, b) })
		slices.SortFunc(p.cut, func(a, b uuid.UUID) int { return compareNames(names.tags, a, b) })
		for _, tagID := range p.added {
			row := base
			row.kind, row.new, row.refID, row.refLabel = HistoryTagAdded, historyJSON(names.tags[tagID]), tagID, names.tags[tagID]
			rows = append(rows, row)
		}
		for _, tagID := range p.cut {
			row := base
			row.kind, row.old, row.refID, row.refLabel = HistoryTagRemoved, historyJSON(names.tags[tagID]), tagID, names.tags[tagID]
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func compareNames(names map[uuid.UUID]string, a, b uuid.UUID) int {
	switch {
	case names[a] < names[b]:
		return -1
	case names[a] > names[b]:
		return 1
	default:
		return 0
	}
}

// recordEntityDelete handles the items a delete leaves behind. History of the
// deleted items goes with them; an item that keeps existing but loses its
// parent or its location, because the database clears the reference, gets a
// row saying so.
func recordEntityDelete(ctx context.Context, next ent.Mutator, m *ent.EntityMutation) (ent.Value, error) {
	ids, err := m.IDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return next.Mutate(ctx, m)
	}
	client := m.Client()
	deleting := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		deleting[id] = struct{}{}
	}
	var orphans []entityRefs
	for chunk := range slices.Chunk(ids, historyChunk) {
		var refs []entityRefs
		err := client.Entity.Query().
			Where(entity.Or(entity.HasParentWith(entity.IDIn(chunk...)), entity.HasLocationWith(entity.IDIn(chunk...)))).
			Select(entity.FieldID, entity.GroupColumn, entity.ParentColumn, entity.LocationColumn, entity.EntityTypeColumn).
			Scan(ctx, &refs)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			if _, gone := deleting[ref.ID]; !gone {
				orphans = append(orphans, ref)
			}
		}
	}
	if len(orphans) == 0 {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	lost := map[uuid.UUID]struct{}{}
	for _, ref := range orphans {
		lost[ref.Parent.UUID], lost[ref.Location.UUID] = struct{}{}, struct{}{}
	}
	names, err := loadHistoryNames(ctx, client, lost, nil, nil)
	if err != nil {
		return nil, err
	}
	seen := map[[2]uuid.UUID]struct{}{}
	var rows []historyRow
	for _, ref := range orphans {
		for _, lostRef := range []struct {
			field string
			id    uuid.UUID
		}{{HistoryFieldParent, ref.Parent.UUID}, {HistoryFieldLocation, ref.Location.UUID}} {
			if _, gone := deleting[lostRef.id]; !gone || lostRef.id == uuid.Nil {
				continue
			}
			key := [2]uuid.UUID{ref.ID, uuid.NewSHA1(uuid.Nil, []byte(lostRef.field))}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			rows = append(rows, historyRow{
				entityID: ref.ID, groupID: ref.Group.UUID, kind: HistoryMoved, field: lostRef.field,
				old: nameJSON(lostRef.id, names.entities), new: historyNull,
			})
		}
	}
	// The rows are written first: they name items that still exist.
	if err := writeHistory(ctx, tx, rows); err != nil {
		return nil, err
	}
	return next.Mutate(ctx, m)
}

// ---------------------------------------------------------------------------
// Tag hook

// tagHistoryHook records, before a tag is deleted, its removal from every
// item that had it. Tag links are otherwise changed only from the item side.
func tagHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.TagFunc(func(ctx context.Context, m *ent.TagMutation) (ent.Value, error) {
		if historyDisabled(ctx) || !m.Op().Is(ent.OpDelete|ent.OpDeleteOne) {
			return next.Mutate(ctx, m)
		}
		ids, err := m.IDs(ctx)
		if err != nil {
			return nil, err
		}
		client := m.Client()
		var rows []historyRow
		for chunk := range slices.Chunk(ids, historyChunk) {
			tags, err := client.Tag.Query().Where(tag.IDIn(chunk...), tag.HasEntities()).
				WithEntities(func(q *ent.EntityQuery) { q.Select(entity.FieldID) }).
				WithGroup().
				All(ctx)
			if err != nil {
				return nil, err
			}
			for _, t := range tags {
				if t.Edges.Group == nil {
					continue
				}
				for _, e := range t.Edges.Entities {
					rows = append(rows, historyRow{
						entityID: e.ID, groupID: t.Edges.Group.ID, kind: HistoryTagRemoved,
						old: historyJSON(t.Name), refID: t.ID, refLabel: t.Name,
					})
				}
			}
		}
		if len(rows) == 0 {
			return next.Mutate(ctx, m)
		}
		tx, err := m.Tx()
		if err != nil {
			return nil, ErrHistoryNoTx
		}
		if err := writeHistory(ctx, tx, rows); err != nil {
			return nil, err
		}
		return next.Mutate(ctx, m)
	})
}
