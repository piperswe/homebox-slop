package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	historyFixtureBarcode = "036000291452"
	historyFixtureLabel   = "Fixture owner"
)

// historyArchiveDestination makes an empty collection owned by a different
// user than the source's, as a restore onto another instance would have.
func historyArchiveDestination(t *testing.T, f garageFixture, sc Context, name string) Context {
	t.Helper()
	g, err := f.repos.Groups.GroupCreate(sc, name, uuid.Nil)
	require.NoError(t, err)
	owner, err := f.repos.Users.Create(sc, repo.UserCreate{
		Name: "Destination owner", Email: uuid.NewString() + "@example.test", DefaultGroupID: g.ID, IsOwner: true,
	})
	require.NoError(t, err)
	return Context{Context: sc.Context, GID: g.ID, UID: owner.ID, User: &owner}
}

func restoredHistory(t *testing.T, f garageFixture, dest Context) (*ent.Entity, []*ent.ItemHistory) {
	t.Helper()
	item, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dest.GID)), entity.Name("Generator")).Only(dest)
	require.NoError(t, err)
	rows, err := f.client.ItemHistory.Query().Where(itemhistory.GroupID(dest.GID)).Order(ent.Asc(itemhistory.FieldCreatedAt)).All(dest)
	require.NoError(t, err)
	return item, rows
}

func TestItemHistoryArchive_RoundTrip(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			require.NoError(t, f.repos.Entities.SetAIDescription(sc, sc.GID, item.ID, "Portable inverter generator, 2 kW."))
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{ID: item.ID, ProductBarcode: new(historyFixtureBarcode)}))
			tagOut, err := f.repos.Tags.Create(sc, sc.GID, repo.TagCreate{Name: "Outdoor power"})
			require.NoError(t, err)

			// The set-up above recorded history of its own. It is removed, and
			// rows are written directly, so the test covers the archive alone:
			// one plain field change by a user, one enrichment change tied to a
			// run, one tag change that names a tag in the archive, and one that
			// names a tag that no longer exists.
			_, err = f.client.ItemHistory.Delete().Where(itemhistory.GroupID(sc.GID)).Exec(sc)
			require.NoError(t, err)
			base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
			set, run, attempt, goneTag := uuid.New(), uuid.New(), uuid.New(), uuid.New()
			fixtures := []*ent.ItemHistoryCreate{
				f.client.ItemHistory.Create().SetActorKind(repo.ActorUser).SetActorOrigin(repo.OriginWeb).
					SetActorUserID(sc.UID).SetActorLabel(historyFixtureLabel).
					SetKind("field").SetField("manufacturer").SetOldValue(`""`).SetNewValue(`"Northwind Power"`),
				f.client.ItemHistory.Create().SetActorKind(repo.ActorEnrichment).SetActorOrigin(repo.OriginEnrichment).
					SetActorLabel("Enrichment").SetRunID(run).SetAttemptID(attempt).
					SetKind("field").SetField("modelNumber").SetOldValue(`""`).SetNewValue(`"NP-2000"`).
					SetBasis("fill_empty").SetSource(`{"kind":"photo"}`),
				f.client.ItemHistory.Create().SetActorKind(repo.ActorAPIKey).SetActorOrigin(repo.OriginMCP).
					SetActorUserID(sc.UID).SetActorLabel("Desk agent").
					SetKind("tag_added").SetRefID(tagOut.ID).SetRefLabel(tagOut.Name),
				f.client.ItemHistory.Create().SetActorKind(repo.ActorUser).SetActorOrigin(repo.OriginWeb).
					SetActorUserID(sc.UID).SetActorLabel(historyFixtureLabel).
					SetKind("tag_removed").SetRefID(goneTag).SetRefLabel("Retired tag"),
			}
			for i, create := range fixtures {
				_, err := create.SetGroupID(sc.GID).SetEntityID(item.ID).SetChangeSet(set).
					SetCreatedAt(base.Add(time.Duration(i) * time.Minute)).Save(sc)
				require.NoError(t, err)
			}

			raw := exportReminderFixture(t, f, sc)

			dest := historyArchiveDestination(t, f, sc, "History archive target")
			job := importReminderFixture(t, f, dest, raw)
			require.Equal(t, "completed", job.Status, job.Error)
			restored, rows := restoredHistory(t, f, dest)
			assert.Equal(t, "Portable inverter generator, 2 kW.", restored.AiDescription)
			assert.Equal(t, historyFixtureBarcode, restored.ProductBarcode)
			restoredTag, err := f.client.Tag.Query().Where(tagInGroup(dest.GID)).Only(dest)
			require.NoError(t, err)
			require.Len(t, rows, len(fixtures))
			sets := map[uuid.UUID]bool{}
			for i, row := range rows {
				assert.Equal(t, restored.ID, row.EntityID, "history follows its item")
				assert.NotEqual(t, item.ID, row.EntityID)
				assert.True(t, row.Imported, "restored rows are marked imported")
				assert.Nil(t, row.ActorUserID, "archives carry no user IDs, and the importer is not the actor")
				assert.Nil(t, row.RunID, "runs are not in the archive")
				assert.Nil(t, row.AttemptID)
				assert.True(t, base.Add(time.Duration(i)*time.Minute).Equal(row.CreatedAt), "the time of the change is kept")
				sets[row.ChangeSet] = true
			}
			assert.Len(t, sets, 1, "rows of one operation stay together")
			assert.Equal(t, historyFixtureLabel, rows[0].ActorLabel)
			assert.Equal(t, repo.ActorUser, rows[0].ActorKind)
			assert.JSONEq(t, `"Northwind Power"`, rows[0].NewValue)
			assert.Equal(t, repo.ActorEnrichment, rows[1].ActorKind)
			assert.Equal(t, "fill_empty", rows[1].Basis)
			assert.JSONEq(t, `{"kind":"photo"}`, rows[1].Source)
			assert.Equal(t, "Desk agent", rows[2].ActorLabel)
			assert.Equal(t, repo.OriginMCP, rows[2].ActorOrigin)
			require.NotNil(t, rows[2].RefID, "a reference to a restored tag follows it")
			assert.Equal(t, restoredTag.ID, *rows[2].RefID)
			assert.Nil(t, rows[3].RefID, "a reference to a row outside the archive is cleared, never kept")
			assert.Equal(t, "Retired tag", rows[3].RefLabel)

			// The restored history pages like any other.
			page, err := f.repos.ItemHistory.List(dest, dest.GID, restored.ID, "", 3)
			require.NoError(t, err)
			require.Len(t, page.Changes, 3)
			assert.Equal(t, rows[3].ID, page.Changes[0].ID)
			next, err := f.repos.ItemHistory.List(dest, dest.GID, restored.ID, page.NextCursor, 3)
			require.NoError(t, err)
			require.Len(t, next.Changes, 1)
			assert.Equal(t, rows[0].ID, next.Changes[0].ID)

			// An archive written before version 25 has no history file and no
			// AI description or barcode columns, and still restores.
			oldRaw := garageArchiveForVersion(t, raw, itemHistoryArchiveVersion-1)
			oldDest := historyArchiveDestination(t, f, sc, "Pre-history archive target")
			job = importReminderFixture(t, f, oldDest, oldRaw)
			require.Equal(t, "completed", job.Status, job.Error)
			oldItem, oldRows := restoredHistory(t, f, oldDest)
			assert.Empty(t, oldRows)
			assert.Empty(t, oldItem.AiDescription)
			assert.Empty(t, oldItem.ProductBarcode)
		})
	}
}

// A version-25 archive must carry its history file: dropping it is refused,
// as for every other table an archive of its version has to contain.
func TestItemHistoryArchive_TableIsRequiredFromVersion25(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	sc, _ := usageFixture(t, f)
	raw := exportReminderFixture(t, f, sc)
	broken := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		if name == itemHistoryTable+".json" {
			return nil
		}
		return data
	})
	dest := historyArchiveDestination(t, f, sc, "Missing history file target")
	job := importReminderFixture(t, f, dest, broken)
	assert.Equal(t, "failed", job.Status)
}
