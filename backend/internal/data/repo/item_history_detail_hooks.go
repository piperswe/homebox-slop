package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/hook"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

// registerDetailHistory installs the hooks for the rows an item owns: custom
// fields, attachments, and the vehicle and cable profiles.
func registerDetailHistory(client *ent.Client) {
	client.EntityField.Use(entityFieldHistoryHook)
	client.Attachment.Use(attachmentHistoryHook)
	client.VehicleProfile.Use(vehicleProfileHistoryHook)
	client.CableProfile.Use(cableProfileHistoryHook)
}

// withItemsBeingDeleted marks ctx as deleting whole items, so removing their
// attachments first does not write rows that the delete then removes.
func withItemsBeingDeleted(ctx context.Context) context.Context {
	return context.WithValue(ctx, historyPurgeCtxKey{}, true)
}

func itemsBeingDeleted(ctx context.Context) bool {
	v, _ := ctx.Value(historyPurgeCtxKey{}).(bool)
	return v
}

type historyPurgeCtxKey struct{}

// entityGroups returns the collection of each item. An item that does not
// exist is left out.
func entityGroups(ctx context.Context, client *ent.Client, ids []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	out := make(map[uuid.UUID]uuid.UUID, len(ids))
	for chunk := range slices.Chunk(ids, historyChunk) {
		var refs []entityRefs
		err := client.Entity.Query().Where(entity.IDIn(chunk...)).
			Select(entity.FieldID, entity.GroupColumn, entity.ParentColumn, entity.LocationColumn, entity.EntityTypeColumn).
			Scan(ctx, &refs)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			out[ref.ID] = ref.Group.UUID
		}
	}
	return out, nil
}

// creatingItem reports whether the open change set is creating the item, in
// which case nothing but its "created" row is written.
func creatingItem(ctx context.Context, id uuid.UUID) bool {
	cs := changeSetFrom(ctx)
	return cs != nil && cs.isCreating(id)
}

// ---------------------------------------------------------------------------
// Custom fields

// customFieldValue is the history value of a custom field: its name, type
// and the value of the column its type uses. Columns the type does not use
// are ignored, so a default in one of them is never a change. A time keeps
// its full timestamp.
func customFieldValue(f *ent.EntityField) string {
	var value string
	switch f.Type {
	case entityfield.TypeNumber:
		value = HistoryValue(f.NumberValue)
	case entityfield.TypeBoolean:
		value = HistoryValue(f.BooleanValue)
	case entityfield.TypeTime:
		if !f.TimeValue.IsZero() {
			value = f.TimeValue.UTC().Format(time.RFC3339Nano)
		}
	default:
		value = f.TextValue
	}
	return historyObject(map[string]any{"name": f.Name, "type": string(f.Type), "value": value})
}

type fieldSnapshot struct {
	row    *ent.EntityField
	entity uuid.UUID
}

func loadFieldSnapshots(ctx context.Context, client *ent.Client, ids []uuid.UUID) (map[uuid.UUID]*fieldSnapshot, error) {
	out := make(map[uuid.UUID]*fieldSnapshot, len(ids))
	for chunk := range slices.Chunk(ids, historyChunk) {
		rows, err := client.EntityField.Query().Where(entityfield.IDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = &fieldSnapshot{row: row}
		}
		var owners []struct {
			ID     uuid.UUID     `json:"id"`
			Entity uuid.NullUUID `json:"entity_fields"`
		}
		err = client.EntityField.Query().Where(entityfield.IDIn(chunk...)).
			Select(entityfield.FieldID, entityfield.EntityColumn).Scan(ctx, &owners)
		if err != nil {
			return nil, err
		}
		for _, owner := range owners {
			if snap := out[owner.ID]; snap != nil {
				snap.entity = owner.Entity.UUID
			}
		}
	}
	return out, nil
}

func fieldRow(snap *fieldSnapshot, group uuid.UUID, old, updated string) historyRow {
	return historyRow{
		entityID: snap.entity, groupID: group, kind: HistoryCustomField,
		field: snap.row.Name, refID: snap.row.ID, refLabel: snap.row.Name, old: old, new: updated,
	}
}

func entityFieldHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.EntityFieldFunc(func(ctx context.Context, m *ent.EntityFieldMutation) (ent.Value, error) {
		if historyDisabled(ctx) {
			return next.Mutate(ctx, m)
		}
		if m.Op().Is(ent.OpCreate) {
			return recordFieldCreate(ctx, next, m)
		}
		return recordFieldChange(ctx, next, m)
	})
}

func recordFieldCreate(ctx context.Context, next ent.Mutator, m *ent.EntityFieldMutation) (ent.Value, error) {
	owner, ok := m.EntityID()
	if !ok || creatingItem(ctx, owner) {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	created, ok := value.(*ent.EntityField)
	if !ok {
		return value, nil
	}
	groups, err := entityGroups(ctx, m.Client(), []uuid.UUID{owner})
	if err != nil {
		return value, err
	}
	snap := &fieldSnapshot{row: created, entity: owner}
	return value, writeHistory(ctx, tx, []historyRow{fieldRow(snap, groups[owner], historyNull, customFieldValue(created))})
}

// recordFieldChange handles updates and deletes. A delete's rows are written
// first, while the item they belong to is known.
func recordFieldChange(ctx context.Context, next ent.Mutator, m *ent.EntityFieldMutation) (ent.Value, error) {
	ids, err := m.IDs(ctx)
	if err != nil {
		return nil, err
	}
	client := m.Client()
	before, err := loadFieldSnapshots(ctx, client, ids)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	for _, snap := range before {
		if snap.entity != uuid.Nil && !creatingItem(ctx, snap.entity) {
			owners = append(owners, snap.entity)
		}
	}
	if len(owners) == 0 {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	groups, err := entityGroups(ctx, client, owners)
	if err != nil {
		return nil, err
	}
	var rows []historyRow
	if m.Op().Is(ent.OpDelete | ent.OpDeleteOne) {
		for _, id := range ids {
			if snap := before[id]; snap != nil && snap.entity != uuid.Nil {
				rows = append(rows, fieldRow(snap, groups[snap.entity], customFieldValue(snap.row), historyNull))
			}
		}
		if err := writeHistory(ctx, tx, rows); err != nil {
			return nil, err
		}
		return next.Mutate(ctx, m)
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	after, err := loadFieldSnapshots(ctx, client, ids)
	if err != nil {
		return value, err
	}
	for _, id := range ids {
		was, is := before[id], after[id]
		if was == nil || is == nil || is.entity == uuid.Nil {
			continue
		}
		old, updated := customFieldValue(was.row), customFieldValue(is.row)
		if old != updated {
			// field holds the name after the change.
			rows = append(rows, fieldRow(is, groups[is.entity], old, updated))
		}
	}
	return value, writeHistory(ctx, tx, rows)
}

// ---------------------------------------------------------------------------
// Attachments

// attachmentOwner is what history needs of an attachment. Thumbnails and
// other rows with no item are not originals and are not recorded.
type attachmentOwner struct {
	ID     uuid.UUID      `json:"id"`
	Title  sql.NullString `json:"title"`
	Type   string         `json:"type"`
	Entity uuid.NullUUID  `json:"entity_attachments"`
}

func (a attachmentOwner) recorded() bool {
	return a.Entity.Valid && a.Type != string(attachment.TypeThumbnail)
}

func (a attachmentOwner) row(kind string, group uuid.UUID) historyRow {
	row := historyRow{
		entityID: a.Entity.UUID, groupID: group, kind: kind, field: a.Type,
		refID: a.ID, refLabel: a.Title.String,
	}
	if kind == HistoryAttachmentAdded {
		row.new = historyJSON(a.Title.String)
	} else {
		row.old = historyJSON(a.Title.String)
	}
	return row
}

func loadAttachmentOwners(ctx context.Context, client *ent.Client, ids []uuid.UUID) (map[uuid.UUID]attachmentOwner, error) {
	out := make(map[uuid.UUID]attachmentOwner, len(ids))
	for chunk := range slices.Chunk(ids, historyChunk) {
		var owners []attachmentOwner
		err := client.Attachment.Query().Where(attachment.IDIn(chunk...)).
			Select(attachment.FieldID, attachment.FieldTitle, attachment.FieldType, attachment.EntityColumn).
			Scan(ctx, &owners)
		if err != nil {
			return nil, err
		}
		for _, owner := range owners {
			out[owner.ID] = owner
		}
	}
	return out, nil
}

func attachmentHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.AttachmentFunc(func(ctx context.Context, m *ent.AttachmentMutation) (ent.Value, error) {
		if historyDisabled(ctx) {
			return next.Mutate(ctx, m)
		}
		switch {
		case m.Op().Is(ent.OpCreate):
			return recordAttachmentCreate(ctx, next, m)
		case m.Op().Is(ent.OpDelete | ent.OpDeleteOne):
			return recordAttachmentDelete(ctx, next, m)
		default:
			return recordAttachmentMove(ctx, next, m)
		}
	})
}

func recordAttachmentCreate(ctx context.Context, next ent.Mutator, m *ent.AttachmentMutation) (ent.Value, error) {
	owner, ok := m.EntityID()
	kind, _ := m.GetType()
	if !ok || kind == attachment.TypeThumbnail || creatingItem(ctx, owner) {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	created, ok := value.(*ent.Attachment)
	if !ok {
		return value, nil
	}
	groups, err := entityGroups(ctx, m.Client(), []uuid.UUID{owner})
	if err != nil {
		return value, err
	}
	added := attachmentOwner{
		ID: created.ID, Title: sql.NullString{String: created.Title, Valid: true},
		Type: string(created.Type), Entity: uuid.NullUUID{UUID: owner, Valid: true},
	}
	return value, writeHistory(ctx, tx, []historyRow{added.row(HistoryAttachmentAdded, groups[owner])})
}

func recordAttachmentDelete(ctx context.Context, next ent.Mutator, m *ent.AttachmentMutation) (ent.Value, error) {
	if itemsBeingDeleted(ctx) {
		return next.Mutate(ctx, m)
	}
	ids, err := m.IDs(ctx)
	if err != nil {
		return nil, err
	}
	client := m.Client()
	owners, err := loadAttachmentOwners(ctx, client, ids)
	if err != nil {
		return nil, err
	}
	var items []uuid.UUID
	for _, owner := range owners {
		if owner.recorded() {
			items = append(items, owner.Entity.UUID)
		}
	}
	if len(items) == 0 {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	groups, err := entityGroups(ctx, client, items)
	if err != nil {
		return nil, err
	}
	var rows []historyRow
	for _, id := range ids {
		if owner, ok := owners[id]; ok && owner.recorded() {
			rows = append(rows, owner.row(HistoryAttachmentRemoved, groups[owner.Entity.UUID]))
		}
	}
	if err := writeHistory(ctx, tx, rows); err != nil {
		return nil, err
	}
	return next.Mutate(ctx, m)
}

// recordAttachmentMove records an attachment changing items as a removal
// from one and an addition to the other. Edits to an attachment's own
// details are not recorded.
func recordAttachmentMove(ctx context.Context, next ent.Mutator, m *ent.AttachmentMutation) (ent.Value, error) {
	if !slices.Contains(m.AddedEdges(), attachment.EdgeEntity) && !slices.Contains(m.ClearedEdges(), attachment.EdgeEntity) {
		return next.Mutate(ctx, m)
	}
	ids, err := m.IDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return next.Mutate(ctx, m)
	}
	tx, err := m.Tx()
	if err != nil {
		return nil, ErrHistoryNoTx
	}
	client := m.Client()
	before, err := loadAttachmentOwners(ctx, client, ids)
	if err != nil {
		return nil, err
	}
	value, err := next.Mutate(ctx, m)
	if err != nil {
		return value, err
	}
	after, err := loadAttachmentOwners(ctx, client, ids)
	if err != nil {
		return value, err
	}
	var items []uuid.UUID
	for _, id := range ids {
		items = append(items, before[id].Entity.UUID, after[id].Entity.UUID)
	}
	groups, err := entityGroups(ctx, client, items)
	if err != nil {
		return value, err
	}
	var rows []historyRow
	for _, id := range ids {
		was, is := before[id], after[id]
		if was.Entity == is.Entity {
			continue
		}
		if was.recorded() {
			rows = append(rows, was.row(HistoryAttachmentRemoved, groups[was.Entity.UUID]))
		}
		if is.recorded() {
			rows = append(rows, is.row(HistoryAttachmentAdded, groups[is.Entity.UUID]))
		}
	}
	return value, writeHistory(ctx, tx, rows)
}

// ---------------------------------------------------------------------------
// Vehicle and cable profiles

// profileBookkeeping are profile columns that are not facts about the item.
var profileBookkeeping = map[string]bool{
	"id": true, "created_at": true, "updated_at": true, "entity_id": true, "group_id": true,
	"definition_version": true, "revision": true, "edges": true,
}

// profileValues returns a profile row's fields under their API names, each
// as a history value. It goes through the row's JSON form, so a column added
// to a profile later is recorded without a change here.
func profileValues(row any) map[string]string {
	out := map[string]string{}
	if row == nil {
		return out
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return out
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return out
	}
	for key, value := range decoded {
		if profileBookkeeping[key] {
			continue
		}
		out[camelCase(key)] = HistoryValue(value)
	}
	return out
}

func camelCase(snake string) string {
	parts := strings.Split(snake, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// profileRows compares two sets of profile values. A field absent from one
// side is empty there. Fields named in secret are recorded as changed, with
// no value on either side.
func profileRows(kind string, item, group uuid.UUID, was, is map[string]string, secret map[string]bool) []historyRow {
	names := map[string]struct{}{}
	for name := range was {
		names[name] = struct{}{}
	}
	for name := range is {
		names[name] = struct{}{}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	var rows []historyRow
	for _, name := range ordered {
		if was[name] == is[name] {
			continue
		}
		row := historyRow{entityID: item, groupID: group, kind: kind, field: name, old: historyNull, new: historyNull}
		if !secret[name] {
			row.old, row.new = historyJSON(was[name]), historyJSON(is[name])
		}
		rows = append(rows, row)
	}
	return rows
}

// vehicleSecrets are identifiers: history says that they changed, never to
// what.
var vehicleSecrets = map[string]bool{"vin": true, "frameNumber": true}

func vehicleValues(p *ent.VehicleProfile) map[string]string {
	if p == nil {
		return map[string]string{}
	}
	out := profileValues(p)
	out["vin"], out["frameNumber"] = p.Vin, p.FrameNumber
	return out
}

func vehicleProfileHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.VehicleProfileFunc(func(ctx context.Context, m *ent.VehicleProfileMutation) (ent.Value, error) {
		if historyDisabled(ctx) || m.Op().Is(ent.OpDelete|ent.OpDeleteOne) {
			return next.Mutate(ctx, m)
		}
		tx, err := m.Tx()
		if err != nil {
			return nil, ErrHistoryNoTx
		}
		client := m.Client()
		before := map[uuid.UUID]*ent.VehicleProfile{}
		var ids []uuid.UUID
		if !m.Op().Is(ent.OpCreate) {
			if ids, err = m.IDs(ctx); err != nil {
				return nil, err
			}
			rows, err := client.VehicleProfile.Query().Where(vehicleprofile.IDIn(ids...)).All(ctx)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				before[row.ID] = row
			}
		}
		value, err := next.Mutate(ctx, m)
		if err != nil {
			return value, err
		}
		if created, ok := value.(*ent.VehicleProfile); ok && m.Op().Is(ent.OpCreate) {
			ids = []uuid.UUID{created.ID}
		}
		after, err := client.VehicleProfile.Query().Where(vehicleprofile.IDIn(ids...)).All(ctx)
		if err != nil {
			return value, err
		}
		items := make([]uuid.UUID, 0, len(after))
		for _, row := range after {
			items = append(items, row.EntityID)
		}
		groups, err := entityGroups(ctx, client, items)
		if err != nil {
			return value, err
		}
		var rows []historyRow
		for _, row := range after {
			rows = append(rows, profileRows(HistoryVehicleProfile, row.EntityID, groups[row.EntityID],
				vehicleValues(before[row.ID]), vehicleValues(row), vehicleSecrets)...)
		}
		return value, writeHistory(ctx, tx, rows)
	})
}

func cableValues(p *ent.CableProfile) map[string]string {
	if p == nil {
		return map[string]string{}
	}
	return profileValues(p)
}

func cableProfileHistoryHook(next ent.Mutator) ent.Mutator {
	return hook.CableProfileFunc(func(ctx context.Context, m *ent.CableProfileMutation) (ent.Value, error) {
		if historyDisabled(ctx) || m.Op().Is(ent.OpDelete|ent.OpDeleteOne) {
			return next.Mutate(ctx, m)
		}
		tx, err := m.Tx()
		if err != nil {
			return nil, ErrHistoryNoTx
		}
		client := m.Client()
		before := map[uuid.UUID]*ent.CableProfile{}
		var ids []uuid.UUID
		if !m.Op().Is(ent.OpCreate) {
			if ids, err = m.IDs(ctx); err != nil {
				return nil, err
			}
			rows, err := client.CableProfile.Query().Where(cableprofile.IDIn(ids...)).All(ctx)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				before[row.ID] = row
			}
		}
		value, err := next.Mutate(ctx, m)
		if err != nil {
			return value, err
		}
		if created, ok := value.(*ent.CableProfile); ok && m.Op().Is(ent.OpCreate) {
			ids = []uuid.UUID{created.ID}
		}
		after, err := client.CableProfile.Query().Where(cableprofile.IDIn(ids...)).All(ctx)
		if err != nil {
			return value, err
		}
		var rows []historyRow
		for _, row := range after {
			if before[row.ID] == nil && ctx.Value(profileHistoryKey{}) != nil {
				rows = append(rows, historyRow{entityID: row.EntityID, groupID: row.GroupID, kind: HistoryCableProfile, field: "created", old: historyNull, new: historyJSON("created")})
				continue
			}
			rows = append(rows, profileRows(HistoryCableProfile, row.EntityID, row.GroupID,
				cableValues(before[row.ID]), cableValues(row), nil)...)
		}
		return value, writeHistory(ctx, tx, rows)
	})
}
