package services

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageArchiveAttachmentReferences(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			checkArchiveAttachmentReferences(t, f)
		})
	}
}

func checkArchiveAttachmentReferences(t *testing.T, f garageFixture) {
	t.Helper()
	ctx := context.Background()
	src, err := f.repos.Groups.GroupCreate(ctx, "Source", uuid.Nil)
	require.NoError(t, err)
	_, err = f.repos.Groups.GroupUpdate(ctx, src.ID, repo.GroupUpdate{
		Name: src.Name, Currency: "EUR", Garage: &repo.GarageSettingsUpdate{Enabled: new(true), TimeZone: new("Europe/Paris")},
	})
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Source item", Quantity: 1})
	require.NoError(t, err)
	const linkURL = "https://example.test/manual?edition=1#brakes"
	link, err := f.repos.Attachments.CreateExternalLink(ctx, item.ID, linkURL, "Manual link", repo.MimeTypeLinkURL, attachment.TypeManual)
	require.NoError(t, err)
	original, err := f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{
		Title: "Source evidence", Content: strings.NewReader("source evidence"),
	}, attachment.TypePhoto, true)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	thumbBytes := []byte("synthetic thumbnail")
	thumbPath, _ := f.repos.Attachments.ComputeContentPath(src.ID, thumbBytes)
	require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(thumbPath), thumbBytes, nil))
	thumb, err := f.client.Attachment.Create().SetType(attachment.TypeThumbnail).SetMimeType("image/webp").SetPath(thumbPath).Save(ctx)
	require.NoError(t, err)
	require.NoError(t, f.client.Attachment.UpdateOneID(original.ID).SetThumbnailID(thumb.ID).Exec(ctx))
	export, err := f.repos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	archivePath, _, err := f.svc.Exports.buildArtifact(ctx, export.ID, src.ID)
	require.NoError(t, err)
	raw, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(archivePath))
	require.NoError(t, err)

	dst, err := f.repos.Groups.GroupCreate(ctx, "Destination", uuid.Nil)
	require.NoError(t, err)
	locationType, err := f.repos.EntityTypes.GetDefault(ctx, dst.ID, true)
	require.NoError(t, err)
	location, err := f.repos.Entities.CreateContainer(ctx, dst.ID, repo.EntityCreate{Name: "Garage", EntityTypeID: locationType.ID})
	require.NoError(t, err)
	restore := func(gid uuid.UUID, archive []byte, currency string) repo.ExportOut {
		t.Helper()
		key := gid.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(key), archive, nil))
		job, err := f.repos.Exports.CreateImport(ctx, gid, key, int64(len(archive)), currency)
		require.NoError(t, err)
		f.svc.Exports.RunImport(ctx, gid, uuid.Nil, job.ID)
		result, err := f.repos.Exports.Get(ctx, gid, job.ID)
		require.NoError(t, err)
		return result
	}
	for _, tc := range []struct {
		name      string
		id        uuid.UUID
		fields    map[string]any
		errorText string
	}{
		{"relative link", link.ID, map[string]any{"path": "manual.pdf"}, "absolute HTTP(S) URL"},
		{"link with a port but no host", link.ID, map[string]any{"path": "https://:443/manual.pdf"}, "absolute HTTP(S) URL"},
		{"external parent", link.ID, map[string]any{"attachment_thumbnail": thumb.ID.String()}, "external attachment cannot have a thumbnail"},
		{"external thumbnail target", original.ID, map[string]any{"attachment_thumbnail": link.ID.String()}, "invalid attachment thumbnail relationship"},
		{"external thumbnail row", thumb.ID, map[string]any{"mime_type": "Link/URL; charset=utf-8", "path": linkURL}, "thumbnail must be a local file"},
		{"unrelated thumbnail back-link", thumb.ID, map[string]any{"attachment_thumbnail": link.ID.String()}, "invalid attachment thumbnail relationship"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
				if name != "attachments.json" {
					return data
				}
				var rows []map[string]any
				require.NoError(t, json.Unmarshal(data, &rows))
				for _, row := range rows {
					if row["id"] == tc.id.String() {
						for key, value := range tc.fields {
							row[key] = value
						}
					}
				}
				result, err := json.Marshal(rows)
				require.NoError(t, err)
				return result
			})
			result := restore(dst.ID, changed, "EUR")
			require.Equal(t, "failed", result.Status)
			require.Contains(t, result.Error, tc.errorText)
			after, err := f.repos.Groups.GroupByID(ctx, dst.ID)
			require.NoError(t, err)
			assert.Equal(t, dst.Currency, after.Currency)
			assert.Equal(t, dst.Garage, after.Garage)
			ids, err := f.client.Entity.Query().Where(entity.HasGroupWith(group.ID(dst.ID))).IDs(ctx)
			require.NoError(t, err)
			assert.Equal(t, []uuid.UUID{location.ID}, ids)
		})
	}

	current := restore(dst.ID, raw, "EUR")
	require.Equal(t, "completed", current.Status, current.Error)
	legacyDst, err := f.repos.Groups.GroupCreate(ctx, "Legacy destination", uuid.Nil)
	require.NoError(t, err)
	legacy := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
		for _, spec := range exportTables {
			if spec.firstVersion > 1 && name == spec.name+".json" {
				return nil
			}
		}
		if name == manifestFile {
			var mf Manifest
			require.NoError(t, json.Unmarshal(data, &mf))
			mf.SchemaVersion, mf.SourceCurrency, mf.Garage = 1, "", nil
			for _, spec := range exportTables {
				if spec.firstVersion > 1 {
					delete(mf.Counts, spec.name)
				}
			}
			out, err := json.Marshal(mf)
			require.NoError(t, err)
			return out
		}
		return data
	})
	missingLegacyFile := rewriteGarageArchive(t, legacy, func(name string, data []byte) []byte {
		if name == attachmentsDir+original.ID.String() {
			return nil
		}
		return data
	})
	refused := restore(legacyDst.ID, missingLegacyFile, "USD")
	require.Equal(t, "failed", refused.Status)
	require.Contains(t, refused.Error, "missing evidence for attachment")
	ready, err := f.svc.Exports.IsGroupReadyForImport(ctx, legacyDst.ID)
	require.NoError(t, err)
	require.True(t, ready)
	v1 := restore(legacyDst.ID, legacy, "USD")
	require.Equal(t, "completed", v1.Status, v1.Error)

	for _, gid := range []uuid.UUID{dst.ID, legacyDst.ID} {
		parent, err := f.client.Attachment.Query().Where(attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
			attachment.Title(original.Title)).WithThumbnail(repo.WithThumbnailRelationships).Only(ctx)
		require.NoError(t, err)
		got, err := repo.AttachmentThumbnail(gid, parent)
		require.NoError(t, err)
		key, err := f.repos.Attachments.AttachmentBlobKey(gid, got.Path, got.MimeType)
		require.NoError(t, err)
		actual, err := bucket.ReadAll(ctx, key)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(thumbBytes, actual))
		external, err := f.client.Attachment.Query().
			Where(attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))), attachment.Title(link.Title)).Only(ctx)
		require.NoError(t, err)
		assert.Equal(t, linkURL, external.Path)
		assert.Equal(t, repo.MimeTypeLinkURL, external.MimeType)
	}
}
