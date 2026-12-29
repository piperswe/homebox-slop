package services

import (
	"bytes"
	"encoding/csv"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestCSVExactNameRoundTrip(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			source, err := f.repos.Groups.GroupCreate(ctx, "Source inventory", uuid.Nil)
			require.NoError(t, err)
			dest, err := f.repos.Groups.GroupCreate(ctx, "Restored inventory", uuid.Nil)
			require.NoError(t, err)
			const place = " Storage / 書斎 "
			const tagName = ` =Spare; "Parts" `
			apply := func(gid uuid.UUID, comma rune, rows ...[]string) error {
				t.Helper()
				var buf bytes.Buffer
				writer := csv.NewWriter(&buf)
				writer.Comma = comma
				require.NoError(t, writer.WriteAll(rows))
				_, err := f.svc.Entities.CsvImport(ctx, gid, &buf)
				return err
			}
			const ref = "tool-ref"
			const importRefColumn = "HB.import_ref"
			const name = "Precise names fixture"
			headers := []string{importRefColumn, "HB.name", reporting.CSVLocationPathJSON, reporting.CSVTagsJSON}
			require.NoError(t, apply(source.ID, '\t', headers,
				[]string{ref, name, `[" Storage / 書斎 "]`, `[" =Spare; \"Parts\" "," =Spare; \"Parts\" "]`}))
			rows, err := f.svc.Entities.ExportCSV(ctx, source.ID, "https://homebox.example")
			require.NoError(t, err)
			pathColumn := slices.Index(rows[0], reporting.CSVLocationPathJSON)
			tagsColumn := slices.Index(rows[0], reporting.CSVTagsJSON)
			require.NotEqual(t, -1, pathColumn)
			require.NotEqual(t, -1, tagsColumn)
			nameColumn := slices.Index(rows[0], "HB.name")
			require.NotEqual(t, -1, nameColumn)
			for _, row := range rows[1:] {
				if row[nameColumn] == name {
					require.NotEmpty(t, row[pathColumn])
					require.NotEmpty(t, row[tagsColumn])
				} else {
					require.Empty(t, row[pathColumn])
					require.Empty(t, row[tagsColumn])
				}
			}
			require.NoError(t, apply(dest.ID, ',', rows...))
			load := func() repo.EntityOut {
				t.Helper()
				item, err := f.repos.Entities.GetByRef(ctx, dest.ID, ref)
				require.NoError(t, err)
				return item
			}
			item := load()
			require.NotNil(t, item.Location)
			require.Equal(t, place, item.Location.Name)
			require.Len(t, item.Tags, 1)
			require.Equal(t, tagName, item.Tags[0].Name)

			locationRef := item.Location.ImportRef
			require.NotEmpty(t, locationRef)
			require.NoError(t, apply(dest.ID, ',', []string{importRefColumn, "HB.location_import_ref", reporting.CSVLocationPathJSON},
				[]string{ref, locationRef, "[]"}))
			require.Equal(t, place, load().Location.Name)

			require.NoError(t, apply(dest.ID, ',', []string{importRefColumn, "HB.location", "HB.tags", reporting.CSVLocationPathJSON, reporting.CSVTagsJSON},
				[]string{ref, "Ignored location", "Ignored tag", "[]", "[]"}))
			item = load()
			require.Nil(t, item.Location)
			require.Empty(t, item.Tags)
			require.NoError(t, apply(dest.ID, ',', []string{importRefColumn, "HB.location", "HB.tags", reporting.CSVLocationPathJSON, reporting.CSVTagsJSON},
				[]string{ref, "Legacy location", "Legacy tag", "", ""}))
			item = load()
			require.Equal(t, "Legacy location", item.Location.Name)
			require.Equal(t, "Legacy tag", item.Tags[0].Name)

			err = apply(dest.ID, ',', headers, []string{ref, "Must roll back", "[]", "[]"},
				[]string{"invalid", "Invalid", `[null]`, "[]"})
			require.ErrorIs(t, err, reporting.ErrInvalidCSV)
			require.ErrorContains(t, err, "CSV row 3 "+reporting.CSVLocationPathJSON)
			require.Equal(t, name, load().Name)
			require.Equal(t, "Legacy location", load().Location.Name)
		})
	}
}

func TestReviewCSVAutoAssetIDRejectsOverflow(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			collection, err := f.repos.Groups.GroupCreate(ctx, "Exhausted inventory", uuid.Nil)
			require.NoError(t, err)
			const header = "HB.import_ref,HB.name,HB.asset_id,HB.tags\n"
			const explicit = "explicit,Existing,9223372036854775807,\n"
			const auto = "auto,Automatic,,New tag\n"
			apply := func(groupID uuid.UUID, contents string) error {
				t.Helper()
				_, err := f.svc.Entities.CsvImport(ctx, groupID, strings.NewReader(header+contents))
				return err
			}
			require.NoError(t, apply(collection.ID, explicit))
			require.ErrorIs(t, apply(collection.ID, auto), reporting.ErrInvalidCSV)
			require.NoError(t, apply(collection.ID, "explicit,Renamed,,\n"))
			item, err := f.repos.Entities.GetByRef(ctx, collection.ID, "explicit")
			require.NoError(t, err)
			require.Equal(t, "Renamed", item.Name)
			require.Equal(t, repo.AssetID(math.MaxInt64), item.AssetID)
			tags, err := f.repos.Tags.GetAll(ctx, collection.ID)
			require.NoError(t, err)
			require.Empty(t, tags)
			all, err := f.repos.Entities.GetAll(ctx, collection.ID)
			require.NoError(t, err)
			require.Len(t, all, 1)

			fresh, err := f.repos.Groups.GroupCreate(ctx, "Fresh inventory", uuid.Nil)
			require.NoError(t, err)
			err = apply(fresh.ID, auto+explicit)
			require.ErrorIs(t, err, reporting.ErrInvalidCSV)
			require.ErrorContains(t, err, "CSV row 2: no asset IDs remain")
			items, err := f.repos.Entities.GetAll(ctx, fresh.ID)
			require.NoError(t, err)
			require.Empty(t, items)
			tags, err = f.repos.Tags.GetAll(ctx, fresh.ID)
			require.NoError(t, err)
			require.Empty(t, tags)
		})
	}
}
