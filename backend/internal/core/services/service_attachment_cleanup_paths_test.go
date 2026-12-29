package services

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestCleanupPreservesAllLiveAttachmentPathSpellings(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			g, err := f.repos.Groups.GroupCreate(ctx, "Synthetic attachment cleanup", uuid.Nil)
			require.NoError(t, err)
			item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Fixture", Quantity: 1})
			require.NoError(t, err)
			bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = bucket.Close() }()

			for _, tc := range []struct {
				name      string
				alias     func(string) string
				legacyJob bool
			}{
				{"canonical", func(p string) string { return p }, false},
				{"windows", func(p string) string { return strings.ReplaceAll(p, "/", `\`) }, false},
				{"mixed first separator", func(p string) string { return strings.Replace(p, "/", `\`, 1) }, false},
				{"mixed second separator", func(p string) string { return strings.Replace(p, "/documents/", `/documents\`, 1) }, true},
				{"mixed and trimmed boundaries", func(p string) string { return `\/` + strings.Replace(p, "/", `\`, 1) + `/\` }, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					content := []byte("live fixture " + tc.name)
					a, err := f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{Title: tc.name, Content: strings.NewReader(string(content))}, attachment.TypeManual, false)
					require.NoError(t, err)
					canonical, alias := a.Path, tc.alias(a.Path)
					require.NoError(t, f.client.Attachment.UpdateOneID(a.ID).SetPath(alias).Exec(repo.FixtureCtx(ctx)))
					live, err := f.repos.Attachments.Get(ctx, g.ID, a.ID)
					require.NoError(t, err)
					downloadKey, err := f.repos.Attachments.AttachmentBlobKey(g.ID, live.Path, live.MimeType)
					require.NoError(t, err)
					require.Equal(t, f.repos.Attachments.GetFullPath(canonical), downloadKey)
					got, err := bucket.ReadAll(ctx, downloadKey)
					require.NoError(t, err)
					require.Equal(t, content, got)

					// A similar but unreferenced key must still be collected.
					orphan := canonical + ".orphan"
					require.NoError(t, bucket.WriteAll(ctx, f.repos.Attachments.GetFullPath(orphan), []byte("unreferenced"), nil))
					jobKey := canonical
					if tc.legacyJob {
						jobKey = alias
					}
					require.NoError(t, f.repos.Attachments.ScheduleFileCleanup(ctx, []string{jobKey, orphan}))
					now := time.Now().Add(time.Second)
					require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now))
					require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(time.Second)))
					got, err = bucket.ReadAll(ctx, downloadKey)
					require.NoError(t, err, "cleanup must not delete a live alias's canonical bytes")
					require.Equal(t, content, got)
					exists, err := bucket.Exists(ctx, f.repos.Attachments.GetFullPath(orphan))
					require.NoError(t, err)
					require.False(t, exists)
					jobs, err := f.client.AttachmentCleanupJob.Query().Count(ctx)
					require.NoError(t, err)
					require.Zero(t, jobs)

					// Once the reference is removed, cleanup may delete the bytes.
					require.NoError(t, f.repos.Attachments.Delete(ctx, g.ID, a.ID))
					require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(2*time.Second)))
					exists, err = bucket.Exists(ctx, downloadKey)
					require.NoError(t, err)
					require.False(t, exists)
				})
			}
		})
	}
}
