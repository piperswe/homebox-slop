// Package searchfold keeps persisted PostgreSQL search values aligned with the
// canonical Unicode folding implementation used by SQLite.
package searchfold

import (
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

// WriteMarker identifies mutations that supply folded fields alongside source text.
const WriteMarker = "search_fold_write"

// Tables defines the source columns covered by database search.
var Tables = []struct {
	Name    string
	Sources []string
}{
	{"entities", []string{"name", "description", "serial_number", "model_number", "manufacturer", "notes", "purchase_from", "ai_description", "product_barcode"}},
	{"tags", []string{"name"}},
	{"entity_fields", []string{"text_value"}},
}

// Sources returns the columns to fold on the given table.
func Sources(table string) []string {
	for _, entry := range Tables {
		if entry.Name == table {
			return entry.Sources
		}
	}
	return nil
}

// Column returns the derived field corresponding to a searchable field.
func Column(source string) string {
	return "search_fold_" + source
}

// DerivedColumns lists the storage-only values to omit from archives.
func DerivedColumns(table string) []string {
	sources := Sources(table)
	if len(sources) == 0 {
		return nil
	}
	columns := make([]string, 0, len(sources)+1)
	for _, source := range sources {
		columns = append(columns, Column(source))
	}
	return append(columns, WriteMarker)
}

// FoldBytes returns UTF-8 data even when the database uses another encoding.
func FoldBytes(source string) []byte {
	return []byte(textutils.Fold(source))
}

// Restore regenerates storage-only search values from an archive's source values.
func Restore(table string, row map[string]any) {
	sources := Sources(table)
	if len(sources) == 0 {
		return
	}
	for _, source := range sources {
		if value, ok := row[source].(string); ok {
			row[Column(source)] = FoldBytes(value)
		}
	}
	row[WriteMarker] = uuid.NewString()
}
