package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
func normalizeArchiveDates(row map[string]any, columns ...string) error {
	for _, col := range columns {
		raw, ok := row[col].(string)
		if !ok {
			continue
		}
		if strings.TrimSpace(raw) == "" {
			row[col] = nil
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
	for i, id := range ids {
		remapped, err := remapFK("tags", id)
		newID, ok := remapped.(string)
		if err != nil || !ok || newID == "" {
			return fmt.Errorf("template default tag %q is not part of the archive", id)
		}
		ids[i] = newID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	row["default_tag_ids"] = string(encoded)
	return nil
}
