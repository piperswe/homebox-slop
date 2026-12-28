package repo

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestAttachmentSizeBackfillPreservesLegacyTimestamps(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	db, err := ent.Open("sqlite3", "file:"+filepath.Join(root, "metadata.db")+"?_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Schema.Create(ctx))

	repos := New(db, nil, config.Storage{ConnString: "file://" + root}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	collection, err := repos.Groups.GroupCreate(ctx, "Attachment size fixtures", uuid.Nil)
	require.NoError(t, err)
	itemType, err := repos.EntityTypes.GetDefault(ctx, collection.ID, false)
	require.NoError(t, err)
	item, err := repos.Entities.Create(ctx, collection.ID, EntityCreate{Name: "Originals", EntityTypeID: itemType.ID})
	require.NoError(t, err)
	store := repos.Attachments

	original, _, err := store.Upload(ctx, collection.ID, item.ID,
		ItemCreateAttachment{Content: bytes.NewBufferString("fixture")}, attachment.TypeAttachment, false,
		AttachmentUploadOptions{Filename: "fixture.txt"})
	require.NoError(t, err)

	// A missing blob can coexist with readable rows and must remain unknown.
	missing, _, err := store.Upload(ctx, collection.ID, item.ID,
		ItemCreateAttachment{Content: bytes.NewBufferString("missing bytes")}, attachment.TypeAttachment, false,
		AttachmentUploadOptions{Filename: "missing.txt"})
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, store.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	require.NoError(t, bucket.Delete(ctx, store.fullPath(missing.Path)))
	_, err = db.Sql().ExecContext(ctx, "UPDATE attachments SET size = NULL WHERE id = ?", missing.ID)
	require.NoError(t, err)

	_, err = db.Sql().ExecContext(ctx, "UPDATE entities SET updated_at = ? WHERE id = ?", "unparseable", item.ID)
	require.NoError(t, err)
	for _, historic := range []any{"2025-04-05T05:05:21.123456Z", "2025-04-05 05:05:21.120000+00:00", original.UpdatedAt, "unparseable"} {
		_, err = db.Sql().ExecContext(ctx, "UPDATE attachments SET size = NULL, updated_at = ? WHERE id = ?", historic, original.ID)
		require.NoError(t, err)
		var before, after string
		require.NoError(t, db.Sql().QueryRowContext(ctx, "SELECT CAST(updated_at AS TEXT) FROM attachments WHERE id = ?", original.ID).Scan(&before))
		_, done, err := store.BackfillSizes(ctx, uuid.Nil)
		require.NoError(t, err)
		require.True(t, done)
		var size int64
		var revision int
		require.NoError(t, db.Sql().QueryRowContext(ctx,
			"SELECT size, revision, CAST(updated_at AS TEXT) FROM attachments WHERE id = ?", original.ID).Scan(&size, &revision, &after))
		require.EqualValues(t, 7, size)
		require.Equal(t, original.Revision, revision)
		require.Equal(t, before, after)
	}

	snapshot := attachmentSizeCandidate{id: missing.ID, owner: item.ID, path: missing.Path, mime: missing.MimeType, revision: missing.Revision}
	_, err = db.Sql().ExecContext(ctx, "UPDATE attachments SET revision = revision + 1 WHERE id = ?", missing.ID)
	require.NoError(t, err)
	require.NoError(t, store.recordAttachmentSize(ctx, snapshot, 77))
	row, err := db.Attachment.Get(ctx, missing.ID)
	require.NoError(t, err)
	require.Nil(t, row.Size)
	snapshot.revision++
	require.NoError(t, store.recordAttachmentSize(ctx, snapshot, 0))
	require.NoError(t, store.recordAttachmentSize(ctx, snapshot, 77))
	row, err = db.Attachment.Get(ctx, missing.ID)
	require.NoError(t, err)
	require.NotNil(t, row.Size)
	require.Zero(t, *row.Size)
}
