package repo

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

// statsTimeExpr compares SQLite timestamps as instants instead of comparing
// their textual representations; Postgres compares typed timestamptz values.
// Inputs are static SQL expressions (never user-provided identifiers).
func statsTimeExpr(dialectName, expr string) string {
	if dialectName == dialect.SQLite {
		// When _time_format=sqlite is absent, modernc can persist time.String()
		// (including the compact numeric offset and zone abbreviation). Strip
		// the abbreviation and insert a colon in the offset.
		offsetStart := "(instr(substr(" + expr + ", 12), ' ') + 12)"
		legacy := "substr(" + expr + ", 1, " + offsetStart + " - 2) || " +
			"substr(" + expr + ", " + offsetStart + ", 3) || ':' || substr(" + expr + ", " + offsetStart + " + 3, 2)"
		return "coalesce(julianday(" + expr + "), julianday(" + legacy + "))"
	}
	return expr
}

// statsTimeArg passes PostgreSQL a typed instant, but binds an unambiguous
// SQLite-compatible timestamp irrespective of the connection's time formatter.
func statsTimeArg(dialectName string, t time.Time) any {
	if dialectName == dialect.SQLite {
		return t.UTC().Format(time.RFC3339Nano)
	}
	return t.UTC()
}

// statsTimestamp decodes detail-row timestamps. The SQLite driver usually
// returns time.Time, but may leave legacy Go timestamps with nonstandard zone
// abbreviations as strings. Their numeric offset determines the instant.
func statsTimestamp(raw any) (time.Time, error) {
	if at, ok := raw.(time.Time); ok {
		return at, nil
	}
	var text string
	switch v := raw.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		return time.Time{}, fmt.Errorf("invalid statistics timestamp type %T", raw)
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999 Z07:00",
		"2006-01-02 15:04:05.999999999",
		time.DateOnly,
	} {
		if at, err := time.Parse(layout, text); err == nil {
			return at, nil
		}
	}
	fields := strings.Fields(text)
	if len(fields) >= 3 {
		if at, err := time.Parse("2006-01-02 15:04:05.999999999 -0700", strings.Join(fields[:3], " ")); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid statistics timestamp %q", text)
}

// orDefault returns the value of the pointer if it is not nil, otherwise it returns the default value
//
// This is used for nullable or potentially nullable fields (or aggregates) in the database when running
// queries. If the field is null, the pointer will be nil, so we return the default value instead.
func orDefault[T any](v *T, def T) T {
	return lo.FromPtrOr(v, def)
}

// sortByName sorts in the order that orderNaturally gives a query: by natural
// key, then by the text of the name, then by ID.
func sortByName[T any](list []T, of func(T) (string, uuid.UUID)) {
	type keyed struct {
		value T
		key   nameKey
	}
	rows := make([]keyed, len(list))
	for i, value := range list {
		rows[i] = keyed{value, newNameKey(of(value))}
	}
	slices.SortFunc(rows, func(a, b keyed) int { return a.key.compare(b.key) })
	for i, row := range rows {
		list[i] = row.value
	}
}

type nameKey struct {
	natural, lower string
	id             uuid.UUID
}

func newNameKey(name string, id uuid.UUID) nameKey {
	return nameKey{natural: textutils.NaturalKey(name), lower: strings.ToLower(name), id: id}
}

func (k nameKey) compare(other nameKey) int {
	return cmp.Or(
		cmp.Compare(k.natural, other.natural),
		cmp.Compare(k.lower, other.lower),
		bytes.Compare(k.id[:], other.id[:]),
	)
}
