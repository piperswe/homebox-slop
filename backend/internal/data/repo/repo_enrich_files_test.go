package repo

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcleanupjob"
)

func fileClaim(t *testing.T, e testEnv) EnrichClaim {
	t.Helper()
	claimBatch(t, e, 1)
	return mustClaim(t, e)
}

func TestEnrichFiles_Rollback(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		c := fileClaim(t, e)
		ctx, gid := t.Context(), e.group.ID
		b, err := e.repos.Attachments.StageEnrichFile(ctx, gid, strings.NewReader(uuid.NewString()))
		require.NoError(t, err)
		require.Len(t, b.SHA256(), 64)
		require.EqualValues(t, 36, b.Size())
		fail := errors.New("fail before commit")
		err = e.repos.Enrich.ApplyFiles(ctx, gid, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			w.HistoryBasis("manufacturer", nil)
			_, err := w.AddFile(b, EnrichFile{Category: string(attachment.TypeManual), Title: "Manual", Filename: "guide.txt"})
			if err != nil {
				return err
			}
			return fail
		})
		require.ErrorIs(t, err, fail)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		e.repos.Attachments.AbandonEnrichFile(cancelled, b)
		require.Empty(t, e.history(t, *c.Run.EntityID))
		require.Empty(t, e.reload(t, *c.Run.EntityID).Attachments)
		job := e.client.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.Path(b.staged.Path)).OnlyX(ctx)
		require.Nil(t, job.ClaimToken)
	})
}

func TestEnrichFiles_RequiresStorageLock(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		c := fileClaim(t, e)
		require.NoError(t, e.repos.Enrich.Apply(t.Context(), e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			_, err := w.Attachments()
			require.NoError(t, err)
			_, err = w.AddLink("https://example.org", EnrichFile{Category: string(attachment.TypeManual), Title: "Manual"})
			require.Error(t, err)
			_, _, err = w.CopyFile(strings.Repeat("a", 64), EnrichFile{})
			require.Error(t, err)
			require.Error(t, w.RemoveAttachment(uuid.New()))
			return nil
		}))
	})
}

func TestEnrichFiles_ReferencedAttachment(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		c := fileClaim(t, e)
		ctx, gid := t.Context(), e.group.ID
		var keep, remove uuid.UUID
		require.NoError(t, e.repos.Enrich.ApplyFiles(ctx, gid, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			w.HistoryBasis("link", nil)
			var err error
			keep, err = w.AddLink("https://example.org/guide", EnrichFile{Category: string(attachment.TypeManual), Title: "Guide"})
			if err != nil {
				return err
			}
			remove, err = w.AddLink("https://example.org/other", EnrichFile{Category: string(attachment.TypeManual), Title: "Other"})
			return err
		}))
		e.client.GarageDocument.Create().SetEntityID(*c.Run.EntityID).SetAttachmentID(keep).SetTitle("Guide").SetCategory("other").SaveX(ctx)
		e.client.Attachment.UpdateOneID(remove).SetType(attachment.TypeDatasheet).ExecX(ctx)
		require.NoError(t, e.repos.Enrich.ApplyUserFiles(ctx, gid, c.Run.ID, func(w *EnrichWrite) error {
			w.HistoryBasis("enrich_undo", nil)
			require.ErrorIs(t, w.RemoveAttachment(keep), ErrAttachmentReferenced)
			require.NoError(t, w.RemoveAttachment(remove))
			_, ok, err := w.AttachmentRemoval(keep)
			require.NoError(t, err)
			require.False(t, ok)
			row, ok, err := w.AttachmentRemoval(remove)
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, "datasheet", row.Field)
			a, err := w.Attachments()
			require.NoError(t, err)
			require.Len(t, a, 1)
			require.Equal(t, keep, a[0].ID)
			require.True(t, a[0].Link && a[0].ByEnrichment)
			require.Equal(t, "link", a[0].Basis)
			return nil
		}))
		require.Len(t, e.history(t, *c.Run.EntityID), 3)
	})
}

func TestEnrichFiles_CopyAndDigest(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		c := fileClaim(t, e)
		ctx, gid := t.Context(), e.group.ID
		r := e.repos.Attachments
		b, err := r.StageEnrichFile(ctx, gid, strings.NewReader(uuid.NewString()))
		require.NoError(t, err)
		defer r.AbandonEnrichFile(ctx, b)
		f := EnrichFile{Category: "technical_reference", Title: "Manifest", Filename: "driver-manifest.md", MIME: "text/markdown"}
		var id uuid.UUID
		require.NoError(t, e.repos.Enrich.ApplyFiles(ctx, gid, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			w.HistoryBasis("manifest", nil)
			id, err = w.AddFile(b, f)
			return err
		}))
		e.client.Attachment.UpdateOneID(id).ClearSha256().ExecX(ctx)
		digests, err := r.EnrichDigests(ctx, gid, *c.Run.EntityID, b.Size())
		require.NoError(t, err)
		require.Equal(t, b.SHA256(), digests.SHA256(id))
		require.NoError(t, e.repos.Enrich.ApplyFiles(ctx, gid, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			require.NoError(t, w.SaveEnrichDigests(digests))
			rows, err := w.Attachments()
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Equal(t, b.SHA256(), rows[0].SHA256)
			require.Equal(t, "text/markdown", rows[0].MIME)
			require.Equal(t, "manifest", rows[0].Basis)
			return nil
		}))
		other, err := e.repos.Groups.GroupCreate(ctx, "another group", e.user.ID)
		require.NoError(t, err)
		otherEnv := e
		otherEnv.group = other
		for _, env := range []testEnv{otherEnv, e} {
			next := fileClaim(t, env)
			require.NoError(t, e.repos.Enrich.ApplyFiles(ctx, env.group.ID, next.Run.ID, next.Token, func(w *EnrichWrite) error {
				w.HistoryBasis("archive", nil)
				_, found, err := w.CopyFile(b.SHA256(), EnrichFile{Category: string(attachment.TypeManual), Title: "Manual"})
				require.NoError(t, err)
				require.Equal(t, gid == env.group.ID, found)
				if found {
					rows, err := w.Attachments()
					require.NoError(t, err)
					require.Len(t, rows, 1)
					require.Equal(t, b.staged.Path, rows[0].Path)
					require.Equal(t, "archive", rows[0].Basis)
					require.Equal(t, "manual.md", rows[0].Filename, "the source name is dropped but its extension kept")
				}
				return nil
			}))
		}
	})
}

// Queue the two callers behind a held storage lock in both orders. An
// apply taking the run first deadlocks when deletion is ahead of it.
func TestApplyFiles_PostgresDeletionLockOrder(t *testing.T) {
	e := postgresEnv(t)
	for _, deleteFirst := range []bool{true, false} {
		c := fileClaim(t, e)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		db := e.client.Sql()
		gate, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = gate.Rollback() }()
		require.NoError(t, LockAttachmentStorage(ctx, gate, e.client.Dialect()))
		apply := func() error {
			return e.repos.Enrich.ApplyFiles(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
				w.HistoryBasis("link", nil)
				_, err := w.AddLink("https://example.org/manual", EnrichFile{Title: "Guide", Category: string(attachment.TypeManual)})
				return err
			})
		}
		del := func() error { return e.repos.Entities.DeleteByGroup(ctx, e.group.ID, *c.Run.EntityID) }
		ops := []func() error{apply, del}
		if deleteFirst {
			ops[0], ops[1] = del, apply
		}
		done := make(chan error, 2)
		for i, op := range ops {
			go func() { done <- op() }()
			require.Eventually(t, func() bool {
				var n int
				err := db.QueryRowContext(ctx, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND NOT granted").Scan(&n)
				return err == nil && n == i+1
			}, 4*time.Second, 10*time.Millisecond)
		}
		require.NoError(t, gate.Commit())
		for range 2 {
			select {
			case err := <-done:
				if !errors.Is(err, ErrLeaseLost) && !ent.IsNotFound(err) {
					require.NoError(t, err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		require.Nil(t, e.client.EnrichRun.GetX(ctx, c.Run.ID).EntityID)
		require.False(t, e.client.Attachment.Query().Where(attachment.Path("https://example.org/manual")).ExistX(ctx))
	}
}

func TestEnrichFiles_InterruptedSecondUpload(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r, gid := e.repos.Attachments, e.group.ID
		first, err := r.StageEnrichFile(ctx, gid, strings.NewReader(uuid.NewString()))
		require.NoError(t, err)
		data := bytes.Repeat([]byte(uuid.NewString()), 4096)
		path, _ := r.ComputeContentPath(gid, data)
		second, err := r.StageEnrichFile(ctx, gid, &interruptedUpload{Reader: bytes.NewReader(data), cancel: cancel})
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, second)
		r.AbandonEnrichFile(ctx, first)
		jobs := e.client.AttachmentCleanupJob
		require.Nil(t, jobs.Query().Where(attachmentcleanupjob.Path(first.staged.Path)).OnlyX(t.Context()).ClaimToken)
		job := jobs.Query().Where(attachmentcleanupjob.Path(path)).OnlyX(t.Context())
		require.NotNil(t, job.ClaimToken)
		require.True(t, job.RunAfter.After(time.Now()))
	})
}

func TestEnrichFiles_DescriptionAndValidation(t *testing.T) {
	e := sqliteEnv()
	c := fileClaim(t, e)
	ctx, gid := t.Context(), e.group.ID
	b, err := e.repos.Attachments.StageEnrichFile(ctx, gid, strings.NewReader(uuid.NewString()))
	require.NoError(t, err)
	defer e.repos.Attachments.AbandonEnrichFile(ctx, b)
	require.NoError(t, e.repos.Enrich.ApplyFiles(ctx, gid, c.Run.ID, c.Token, func(w *EnrichWrite) error {
		w.HistoryBasis("manufacturer", nil)
		f := EnrichFile{Category: string(attachment.TypeManual), Title: "Guide", Filename: "../guide.txt", MIME: "text/markdown", Description: "Source: https://example.com/" + strings.Repeat("語", 1600), Metadata: map[string]any{"invalid": true}}
		_, err := w.AddFile(b, f)
		require.Error(t, err)
		f.Metadata = map[string]any{"sourceUrl": "https://example.com/guide", "checksum": b.SHA256(), "checksumAlgorithm": "SHA-256"}
		_, err = w.AddFile(b, f)
		require.NoError(t, err)
		rows, err := w.Attachments()
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, "guide.txt", rows[0].Filename)
		require.NotEqual(t, "text/markdown", rows[0].MIME)
		require.Equal(t, "manufacturer", rows[0].Basis)
		require.LessOrEqual(t, len(rows[0].Description), 4000)
		require.Greater(t, len(rows[0].Description), 3997)
		require.True(t, strings.HasPrefix(f.Description, rows[0].Description))
		return nil
	}))
}
