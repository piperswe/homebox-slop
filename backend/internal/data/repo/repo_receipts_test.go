package repo

import (
	"bytes"
	"image"
	"image/png"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"gocloud.dev/blob"
)

func TestReceiptUpload_DeduplicatesBySHA(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, gid, r := t.Context(), e.group.ID, e.repos.Receipts
		data := []byte("From: A <a@example.org>\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\n" + uuid.NewString())
		var out [2]ReceiptOut
		var dup [2]bool
		var errs [2]error
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Go(func() { out[i], dup[i], errs[i] = r.Upload(ctx, gid, e.user.ID, "4111111111111111.eml", data) })
		}
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.NotEqual(t, dup[0], dup[1])
		require.Equal(t, out[0].ID, out[1].ID)
		id := out[0].ID
		b, o, err := r.Original(ctx, gid, id)
		require.NoError(t, err)
		require.Equal(t, data, b)
		require.Equal(t, "[removed].eml", o.Filename)
		require.Equal(t, "uploaded", o.State)
		_, err = r.Get(ctx, uuid.New(), id)
		require.Error(t, err)
		require.NoError(t, r.Reparse(ctx, gid, id))
		item := e.item(t, "Receipt test")
		line, err := e.client.ReceiptLine.Create().SetGroupID(gid).SetReceiptID(id).SetPosition(1).SetPage(1).SetDescription("part").Save(ctx)
		require.NoError(t, err)
		_, err = e.client.ReceiptClaim.Create().SetGroupID(gid).SetLineID(line.ID).SetEntityID(item.ID).SetQuantity(1).SetAmountMinor(1).SetExtra(0).Save(ctx)
		require.NoError(t, err)
		detail, err := r.Get(ctx, gid, id)
		require.NoError(t, err)
		require.Equal(t, 1, detail.ClaimedLines)
		require.Equal(t, item.ID, detail.Lines[0].Claims[0].EntityID)
		page, err := r.List(ctx, gid, "[removed]", 1, 10)
		require.NoError(t, err)
		require.Equal(t, 1, page.Items[0].ClaimedLines)
		require.Error(t, r.Reparse(ctx, gid, id))
		require.Error(t, r.Delete(ctx, gid, id))
		require.NoError(t, e.repos.Entities.DeleteByGroup(ctx, gid, item.ID))
		detail, err = r.Get(ctx, gid, id)
		require.NoError(t, err)
		require.Zero(t, detail.ClaimedLines)
		require.NoError(t, r.Delete(ctx, gid, id))
	})
}

func TestReceiptUpload_RejectsOtherTypesAndOversize(t *testing.T) {
	for _, b := range [][]byte{[]byte("MZ"), bytes.Repeat([]byte("a"), 25<<20+1)} {
		_, _, err := tRepos.Receipts.Upload(t.Context(), tGroup.ID, tUser.ID, "x.pdf", b)
		require.Error(t, err)
	}
}

func TestReceiptLegacyAttachmentAndPin(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, gid, r, a := t.Context(), e.group.ID, e.repos.Receipts, e.repos.Attachments
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
		b.WriteString(uuid.NewString())
		item := e.item(t, "Legacy photo")
		file, _, err := a.Upload(ctx, gid, item.ID, ItemCreateAttachment{Content: bytes.NewReader(b.Bytes())}, attachment.TypePhoto, false, AttachmentUploadOptions{Filename: "proof.png"})
		require.NoError(t, err)
		require.NoError(t, e.client.Attachment.UpdateOne(file).ClearSha256().ClearSize().Exec(ctx))
		out, _, err := r.Upload(ctx, gid, e.user.ID, "proof.png", b.Bytes())
		require.NoError(t, err)
		require.ErrorIs(t, r.change(ctx, gid, out.ID, true), ErrReceiptUnchecked)
		legacy, err := a.Get(ctx, gid, file.ID)
		require.NoError(t, err)
		require.False(t, a.ProductPhoto(ctx, gid, legacy))
		photos, err := e.repos.Entities.DecisionPhotos(ctx, gid, item.ID, true)
		require.NoError(t, err)
		require.Empty(t, photos)
		require.ErrorIs(t, r.Delete(ctx, gid, out.ID), ErrReceiptAttached)
		row, err := a.Get(ctx, gid, file.ID)
		require.NoError(t, err)
		require.NotNil(t, row.Sha256)
		ok, err := r.IsReceiptDigest(ctx, gid, *row.Sha256)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, a.Delete(ctx, gid, file.ID))
		require.NoError(t, a.CleanupFiles(ctx, time.Now()))
		data, _, err := r.Original(ctx, gid, out.ID)
		require.NoError(t, err)
		require.Equal(t, b.Bytes(), data)
		release, err := a.PinExportAttachments(ctx, gid, time.Now().Add(time.Hour))
		require.NoError(t, err)
		defer release()
		require.NoError(t, r.Delete(ctx, gid, out.ID))
		require.NoError(t, a.CleanupFiles(ctx, time.Now()))
		bucket, err := blob.OpenBucket(ctx, a.GetConnString())
		require.NoError(t, err)
		defer func() { _ = bucket.Close() }()
		exists, err := bucket.Exists(ctx, a.fullPath(file.Path))
		require.NoError(t, err)
		require.True(t, exists)
		release()
		require.NoError(t, a.CleanupFiles(ctx, time.Now().Add(2*time.Minute)))
		exists, err = bucket.Exists(ctx, a.fullPath(file.Path))
		require.NoError(t, err)
		require.False(t, exists)
	})
}

func TestReceiptRestoreClaim(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, gid, a := t.Context(), e.group.ID, e.repos.Attachments
		data := []byte(uuid.NewString())
		other, err := a.StageEnrichFile(ctx, gid, bytes.NewReader(data))
		require.NoError(t, err)
		go func() { time.Sleep(20 * time.Millisecond); a.AbandonEnrichFile(ctx, other) }()
		b, err := a.StageReceiptFile(ctx, gid, bytes.NewReader(data), time.Now().Add(time.Minute))
		require.NoError(t, err)
		defer a.AbandonEnrichFile(ctx, b)
		require.NoError(t, a.CleanupFiles(ctx, time.Now()))
		tx, err := e.client.Sql().BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		require.NoError(t, LockAttachmentStorage(ctx, tx, e.dialect))
		_, err = PublishRestoredBlob(ctx, tx, e.dialect, other)
		require.Error(t, err)
		_, err = PublishRestoredBlob(ctx, tx, e.dialect, b)
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
	})
}
