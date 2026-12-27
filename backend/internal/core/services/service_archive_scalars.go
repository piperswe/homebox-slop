package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// archiveScalarTypes records destination column types once per table. Archive
// JSON numbers retain their exact spelling through both decode stages; here
// we bind the correct SQL scalar rather than implicitly rounding bigint IDs
// through float64 or relying on a driver's string-to-number coercion.
func archiveScalarTypes(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]string, error) {
	query := `SELECT name, lower(type) FROM pragma_table_info(?)`
	if dialect == config.DriverPostgres {
		query = `SELECT column_name, data_type FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1`
	}
	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	types := make(map[string]string)
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return nil, err
		}
		types[name] = kind
	}
	return types, rows.Err()
}

func bindArchiveScalars(row map[string]any, types map[string]string) error {
	for col, val := range row {
		switch raw := val.(type) {
		case json.Number:
			var value any
			var err error
			kind := types[col]
			switch {
			case strings.Contains(kind, "int"):
				value, err = raw.Int64()
			case kind == "real" || strings.Contains(kind, "float") || strings.Contains(kind, "double") || kind == "numeric" || kind == "decimal":
				value, err = raw.Float64()
			default:
				value, err = raw.Int64()
				if err != nil {
					value, err = raw.Float64()
				}
			}
			if err != nil {
				return fmt.Errorf("column %q contains an invalid number: %w", col, err)
			}
			row[col] = value
		case string:
			kind := types[col]
			if kind == "datetime" || kind == "date" || strings.HasPrefix(kind, "timestamp") {
				if strings.TrimSpace(raw) == "" {
					row[col] = nil
					continue
				}
				at, err := parseArchiveTime(raw)
				if err != nil {
					return fmt.Errorf("column %q contains an invalid timestamp: %w", col, err)
				}
				// Binding time.Time uses the same representation SQLite uses
				// for live writes, including exact timestamp equality predicates.
				row[col] = at.UTC()
			}
		}
	}
	return nil
}

func parseArchiveTime(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999", "2006-01-02"} {
		if at, err := time.Parse(layout, raw); err == nil && at.Year() >= 1 {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", raw)
}

// A date-only value represents the original written day, not an instant.
// Keep that civil date for legacy offset-bearing archives, then normalize the
// stored value to UTC midnight. The disposition validator still reads strings
// before bindArchiveScalars converts these to driver-native timestamps.
func normalizeArchiveDates(row map[string]any, version int, columns ...string) error {
	for _, col := range columns {
		raw, ok := row[col].(string)
		if !ok {
			continue
		}
		if strings.TrimSpace(raw) == "" {
			row[col] = nil
			continue
		}
		// Version 1 exports wrote UTC calendar midnights using a server-local
		// offset, including historical second-based offsets rounded to minutes.
		// Retain that archive contract and restore its zero-date sentinel.
		if version == 1 {
			if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
				_, offset := parsed.Zone()
				utc := parsed.UTC()
				midnight := utc.Truncate(24 * time.Hour)
				if offset != 0 && utc.Sub(midnight) > 24*time.Hour-time.Minute {
					utc = midnight.Add(24 * time.Hour)
				}
				if utc.Year() < 1 {
					utc = time.Time{}
				}
				row[col] = utc.Format(time.RFC3339Nano)
				continue
			}
		}
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil && parsed.Year() < 1 {
			row[col] = time.Time{}.Format(time.RFC3339Nano)
			continue
		}
		at, err := parseArchiveTime(raw)
		if err != nil {
			return err
		}
		row[col] = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	}
	return nil
}

// normalizeLegacyCustomFieldTime restores the Go zero sentinel from version
// 1 archives. SQLite's historical local offset may contain seconds, but
// RFC3339 can only encode offset minutes, shifting the decoded instant by
// less than a minute. Limit this exception to the known pre-year-one sentinel
// shape and leave real custom-field timestamp instants unchanged.
func normalizeLegacyCustomFieldTime(row map[string]any, version int) {
	if version != 1 {
		return
	}
	raw, ok := row["time_value"].(string)
	if !ok {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || at.Year() != 0 {
		return
	}
	_, offset := at.Zone()
	delta := at.UTC().Sub(time.Time{})
	if offset != 0 && delta > -time.Minute && delta < time.Minute {
		row["time_value"] = time.Time{}.Format(time.RFC3339Nano)
	}
}

func remapTemplateTagDefaults(row map[string]any, remapFK func(string, any) (any, error)) error {
	if row["default_tag_ids"] == nil {
		return nil
	}
	raw, ok := row["default_tag_ids"].(string)
	if !ok {
		return fmt.Errorf("invalid template default tag list")
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return fmt.Errorf("invalid template default tag list: %w", err)
	}
	mapped := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return fmt.Errorf("invalid template default tag %q: %w", id, err)
		}
		remapped, err := remapFK("tags", id)
		newID, ok := remapped.(string)
		if err != nil || !ok || newID == "" {
			// Tag deletion historically left dangling UUIDs in this JSON
			// list. As in the live template reader, ignore missing tags.
			// Never retain an original ID outside the archive's mapping.
			continue
		}
		mapped = append(mapped, newID)
	}
	encoded, err := json.Marshal(mapped)
	if err != nil {
		return err
	}
	row["default_tag_ids"] = string(encoded)
	return nil
}
