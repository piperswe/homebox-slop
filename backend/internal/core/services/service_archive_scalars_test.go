package services

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestArchivePreservesScalarsAndTemplateTags(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, _ := usageFixture(t, f)
			const firstAsset = repo.AssetID(9007199254740993)
			first, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "First large asset", Quantity: 1, AssetID: firstAsset})
			require.NoError(t, err)
			_, err = f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Adjacent large asset", Quantity: 1.5, AssetID: firstAsset + 1})
			require.NoError(t, err)
			day := types.DateFromString("2028-10-02")
			_, err = f.repos.MaintEntry.Create(sc, sc.GID, first.ID, repo.MaintenanceEntryCreate{Name: "Scheduled restored maintenance", ScheduledDate: day})
			require.NoError(t, err)
			before, err := f.repos.MaintEntry.GetScheduled(sc, sc.GID, day)
			require.NoError(t, err)
			require.Len(t, before, 1)
			tag, err := f.repos.Tags.Create(sc, sc.GID, repo.TagCreate{Name: "Template tag"})
			require.NoError(t, err)
			deletedTag, err := f.repos.Tags.Create(sc, sc.GID, repo.TagCreate{Name: "Deleted default tag"})
			require.NoError(t, err)
			_, err = f.repos.EntityTemplates.Create(sc, sc.GID, repo.EntityTemplateCreate{Name: "Template with tag", DefaultTagIDs: new([]uuid.UUID{tag.ID, deletedTag.ID})})
			require.NoError(t, err)
			require.NoError(t, f.repos.Tags.DeleteByGroup(sc, sc.GID, deletedTag.ID))
			require.NoError(t, err)

			archive := exportReminderFixture(t, f, sc)
			// Older archives may carry an explicit offset on calendar dates.
			// Preserve the written dates on both sides of UTC, and retain exact
			// asset IDs even when another field in the same row is rewritten.
			archive = rewriteGarageArchive(t, archive, func(name string, data []byte) []byte {
				if name != entitiesArchiveFile {
					return data
				}
				var rows []map[string]any
				decoder := json.NewDecoder(bytes.NewReader(data))
				decoder.UseNumber()
				require.NoError(t, decoder.Decode(&rows))
				for _, row := range rows {
					if row["id"] == first.ID.String() {
						row["purchase_date"] = "2026-01-02T00:00:00+14:00"
						row["warranty_expires"] = "2028-10-02T23:30:00-10:00"
					}
				}
				encoded, err := json.Marshal(rows)
				require.NoError(t, err)
				return encoded
			})
			destination, err := f.repos.Groups.GroupCreate(sc, "Archive scalars destination", sc.UID)
			require.NoError(t, err)
			dest := sc
			dest.GID = destination.ID
			result := importReminderFixture(t, f, dest, archive)
			require.Equal(t, "completed", result.Status, result.Error)
			for _, match := range []struct {
				name     string
				asset    repo.AssetID
				quantity float64
			}{{first.Name, firstAsset, 1}, {"Adjacent large asset", firstAsset + 1, 1.5}} {
				row, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dest.GID)), entity.Name(match.name)).Only(dest)
				require.NoError(t, err)
				require.Equal(t, int64(match.asset), row.AssetID)
				require.InDelta(t, match.quantity, row.Quantity, 0.0001)
				// An optimistic equality predicate must match the read timestamp.
				matches, err := f.client.Entity.Query().Where(entity.ID(row.ID), entity.UpdatedAtEQ(row.UpdatedAt.UTC())).Count(dest)
				require.NoError(t, err)
				require.Equal(t, 1, matches)
				if match.asset == firstAsset {
					require.Equal(t, "2026-01-02", types.DateFromDBTime(row.PurchaseDate).String())
					require.Equal(t, "2028-10-02", types.DateFromDBTime(row.WarrantyExpires).String())
				}
			}
			after, err := f.repos.MaintEntry.GetScheduled(dest, dest.GID, day)
			require.NoError(t, err)
			require.Len(t, after, 1)
			templates, err := f.repos.EntityTemplates.GetAll(dest, dest.GID)
			require.NoError(t, err)
			require.Len(t, templates, 1)
			template, err := f.repos.EntityTemplates.GetOne(dest, dest.GID, templates[0].ID)
			require.NoError(t, err)
			require.Len(t, template.DefaultTags, 1)
			require.NotEqual(t, tag.ID, template.DefaultTags[0].ID)
			require.Equal(t, tag.Name, template.DefaultTags[0].Name)
			created, err := f.repos.Entities.CreateFromTemplate(dest, dest.GID, repo.EntityCreateFromTemplate{
				Name: "From restored template", Quantity: 1, TagIDs: []uuid.UUID{template.DefaultTags[0].ID},
			})
			require.NoError(t, err)
			require.Len(t, created.Tags, 1)
			require.Equal(t, template.DefaultTags[0].ID, created.Tags[0].ID)
		})
	}
}

func TestArchiveTimestampRepresentationUpgrade(t *testing.T) {
	const beforeTimestampMigration = 20261231000022
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			var sc Context
			var itemID uuid.UUID
			const storedVersion = "2026-01-02T03:04:05.123456Z"
			day := types.DateFromString("2028-10-02")
			f := newGarageFixtureFrom(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), beforeTimestampMigration, func(old garageFixture) {
				var item repo.EntityOut
				sc, item = usageFixture(t, old)
				itemID = item.ID
				entry, err := old.repos.MaintEntry.Create(sc, sc.GID, itemID, repo.MaintenanceEntryCreate{Name: "Legacy restored reminder", ScheduledDate: day})
				require.NoError(t, err)
				_, err = old.svc.Exports.db.Sql().ExecContext(sc, rebindPlaceholders("UPDATE maintenance_entries SET scheduled_date=? WHERE id=?", driver), "2028-10-02T00:00:00Z", entry.ID)
				require.NoError(t, err)
				_, err = old.svc.Exports.db.Sql().ExecContext(sc, rebindPlaceholders("UPDATE entities SET updated_at=? WHERE id=?", driver), storedVersion, itemID)
				require.NoError(t, err)
			})
			entries, err := f.repos.MaintEntry.GetScheduled(sc, sc.GID, day)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			row, err := f.client.Entity.Get(sc, itemID)
			require.NoError(t, err)
			require.Equal(t, storedVersion, row.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
			matched, err := f.client.Entity.Query().Where(entity.ID(itemID), entity.UpdatedAtEQ(row.UpdatedAt.UTC())).Count(sc)
			require.NoError(t, err)
			require.Equal(t, 1, matched)
		})
	}
}

func TestLegacyArchiveZeroDates(t *testing.T) {
	row := map[string]any{"date": "0000-12-31T18:09:24-05:50", "scheduled_date": "2026-12-24T18:00:00-06:00"}
	require.NoError(t, normalizeArchiveDates(row, 1, "date", "scheduled_date"))
	require.Equal(t, "0001-01-01T00:00:00Z", row["date"])
	require.Equal(t, "2026-12-25T00:00:00Z", row["scheduled_date"])
}
