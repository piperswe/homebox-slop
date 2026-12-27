package repo

import (
	"entgo.io/ent/dialect"

	"github.com/samber/lo"
)

// statsTimeExpr compares SQLite timestamps as instants instead of comparing
// their textual representations; Postgres compares typed timestamptz values.
// Inputs are static SQL expressions (never user-provided identifiers).
func statsTimeExpr(dialectName, expr string) string {
	if dialectName == dialect.SQLite {
		return "julianday(" + expr + ")"
	}
	return expr
}

// orDefault returns the value of the pointer if it is not nil, otherwise it returns the default value
//
// This is used for nullable or potentially nullable fields (or aggregates) in the database when running
// queries. If the field is null, the pointer will be nil, so we return the default value instead.
func orDefault[T any](v *T, def T) T {
	return lo.FromPtrOr(v, def)
}
