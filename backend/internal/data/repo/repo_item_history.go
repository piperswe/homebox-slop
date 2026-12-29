package repo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

const (
	itemHistoryDefaultLimit = 50
	itemHistoryMaxLimit     = 200
)

// ItemHistoryRepository reads the recorded changes of items. Rows are written
// by the hooks RegisterHistory installs, never through this repository.
type ItemHistoryRepository struct {
	db *ent.Client
}

type (
	// ItemChange is one recorded change to an item.
	ItemChange struct {
		ID        uuid.UUID `json:"id"`
		EntityID  uuid.UUID `json:"entityId"`
		At        time.Time `json:"at"`
		ChangeSet uuid.UUID `json:"changeSet"`
		Actor     Actor     `json:"actor"`
		Kind      string    `json:"kind"`
		Field     string    `json:"field"`
		// Old and New are JSON values. Either is null when the change had no
		// value on that side, or when the caller may not see the value.
		Old      json.RawMessage `json:"old"                swaggertype:"object"`
		New      json.RawMessage `json:"new"                swaggertype:"object"`
		RefID    *uuid.UUID      `json:"refId,omitempty"    extensions:"x-nullable"`
		RefLabel string          `json:"refLabel"`
		Basis    string          `json:"basis,omitempty"`
		Source   json.RawMessage `json:"source,omitempty"   swaggertype:"object"`
		Imported bool            `json:"imported,omitempty"`
		// Masked is true when a value exists and was withheld from this caller.
		Masked bool `json:"masked,omitempty"`
	}

	// ItemHistoryPage is one page of an item's history, newest first.
	ItemHistoryPage struct {
		Changes    []ItemChange `json:"changes"`
		NextCursor string       `json:"nextCursor,omitempty"`
	}
)

func rawJSON(s string) json.RawMessage {
	if s == "" || !json.Valid([]byte(s)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(s)
}

func mapItemChange(row *ent.ItemHistory) ItemChange {
	out := ItemChange{
		ID:        row.ID,
		EntityID:  row.EntityID,
		At:        row.CreatedAt,
		ChangeSet: row.ChangeSet,
		Actor:     Actor{Kind: row.ActorKind, Origin: row.ActorOrigin, Label: row.ActorLabel},
		Kind:      row.Kind,
		Field:     row.Field,
		Old:       rawJSON(row.OldValue),
		New:       rawJSON(row.NewValue),
		RefID:     row.RefID,
		RefLabel:  row.RefLabel,
		Basis:     row.Basis,
		Imported:  row.Imported,
	}
	if row.ActorUserID != nil {
		out.Actor.UserID = *row.ActorUserID
	}
	if row.RunID != nil {
		out.Actor.RunID = *row.RunID
	}
	if row.AttemptID != nil {
		out.Actor.AttemptID = *row.AttemptID
	}
	if row.Source != "" && json.Valid([]byte(row.Source)) {
		out.Source = json.RawMessage(row.Source)
	}
	return out
}

func encodeHistoryCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + ":" + id.String()))
}

func decodeHistoryCursor(cursor string) (time.Time, uuid.UUID, error) {
	bad := validate.NewFieldErrors(validate.NewFieldError("cursor", "is not a valid cursor"))
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, uuid.Nil, bad
	}
	micros, idText, ok := strings.Cut(string(raw), ":")
	if !ok {
		return time.Time{}, uuid.Nil, bad
	}
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return time.Time{}, uuid.Nil, bad
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return time.Time{}, uuid.Nil, bad
	}
	return time.UnixMicro(n).UTC(), id, nil
}

// List returns one page of an item's history, newest first. cursor is the
// NextCursor of the previous page, or empty for the first. limit is clamped
// to 1–200 and defaults to 50. An item in another collection has no history
// here, so the page is empty.
func (r *ItemHistoryRepository) List(ctx context.Context, gid, entityID uuid.UUID, cursor string, limit int) (ItemHistoryPage, error) {
	switch {
	case limit <= 0:
		limit = itemHistoryDefaultLimit
	case limit > itemHistoryMaxLimit:
		limit = itemHistoryMaxLimit
	}
	q := r.db.ItemHistory.Query().Where(itemhistory.GroupID(gid), itemhistory.EntityID(entityID))
	if cursor != "" {
		at, id, err := decodeHistoryCursor(cursor)
		if err != nil {
			return ItemHistoryPage{}, err
		}
		q = q.Where(itemhistory.Or(
			itemhistory.CreatedAtLT(at),
			itemhistory.And(itemhistory.CreatedAtEQ(at), itemhistory.IDLT(id)),
		))
	}
	rows, err := q.Order(ent.Desc(itemhistory.FieldCreatedAt), ent.Desc(itemhistory.FieldID)).Limit(limit + 1).All(ctx)
	if err != nil {
		return ItemHistoryPage{}, err
	}
	page := ItemHistoryPage{Changes: make([]ItemChange, 0, min(len(rows), limit))}
	if len(rows) > limit {
		last := rows[limit-1]
		page.NextCursor = encodeHistoryCursor(last.CreatedAt, last.ID)
		rows = rows[:limit]
	}
	for _, row := range rows {
		page.Changes = append(page.Changes, mapItemChange(row))
	}
	return page, nil
}

// ByRun returns every change one enrichment run wrote, oldest first.
func (r *ItemHistoryRepository) ByRun(ctx context.Context, gid, runID uuid.UUID) ([]ItemChange, error) {
	if runID == uuid.Nil {
		return nil, errors.New("item history: run id is required")
	}
	rows, err := r.db.ItemHistory.Query().
		Where(itemhistory.GroupID(gid), itemhistory.RunID(runID)).
		Order(ent.Asc(itemhistory.FieldCreatedAt), ent.Asc(itemhistory.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ItemChange, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapItemChange(row))
	}
	return out, nil
}
