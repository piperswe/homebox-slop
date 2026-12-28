package repo

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"gocloud.dev/blob"
)

type failedSeekReader struct{ io.Reader }

func (failedSeekReader) Seek(int64, int) (int64, error) { return 0, os.ErrInvalid }

func TestStreamingAttachment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	ctx := context.Background()
	item := useEntities(t, 1)[0]
	store := tRepos.Attachments
	data := bytes.Repeat([]byte("binary\x00"), 1<<20)
	path, _ := store.ComputeContentPath(tGroup.ID, data)
	src := bytes.NewReader(append([]byte("skip"), data...))
	_, err := src.Seek(4, io.SeekStart)
	require.NoError(t, err)
	att, err := store.Create(ctx, item.ID, ItemCreateAttachment{Title: "test.bin", Content: src}, attachment.TypeManual, false)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Delete(ctx, tGroup.ID, att.ID) })
	require.Equal(t, path, att.Path)
	require.Equal(t, "application/octet-stream", att.MimeType)
	bucket, err := blob.OpenBucket(ctx, store.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	got, err := bucket.ReadAll(ctx, store.fullPath(path))
	require.NoError(t, err)
	require.True(t, bytes.Equal(data, got))
	// A non-seekable replacement must reuse the same key and remove its spool.
	replacement, err := store.Replace(ctx, tGroup.ID, item.ID, att.ID, ItemCreateAttachment{Title: "new.bin", Content: failedSeekReader{bytes.NewReader(data)}}, attachment.TypeManual, false)
	require.NoError(t, err)
	att = replacement
	require.Equal(t, path, att.Path)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
}

type interruptedUpload struct {
	*bytes.Reader
	cancel  context.CancelFunc
	writing bool
}

func (r *interruptedUpload) Seek(offset int64, whence int) (int64, error) {
	r.writing = whence == io.SeekStart
	return r.Reader.Seek(offset, whence)
}
func (r *interruptedUpload) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if r.writing {
		r.cancel()
	}
	return n, err
}

func TestCanceledAttachmentWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	item := useEntities(t, 1)[0]
	store := tRepos.Attachments
	data := bytes.Repeat([]byte(item.ID.String()), 4096)
	path, _ := store.ComputeContentPath(tGroup.ID, data)
	src := &interruptedUpload{Reader: bytes.NewReader(data), cancel: cancel}
	_, err := store.Create(ctx, item.ID, ItemCreateAttachment{Title: "test.bin", Content: src}, attachment.TypeManual, false)
	require.ErrorIs(t, err, context.Canceled)
	ctx = context.Background()
	exists, err := store.db.Attachment.Query().Where(attachment.Path(path)).Exist(ctx)
	require.NoError(t, err)
	require.False(t, exists)
	bucket, err := blob.OpenBucket(ctx, store.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	exists, err = bucket.Exists(ctx, store.fullPath(path))
	require.NoError(t, err)
	require.False(t, exists)
}

func TestThumbnailRejectsNonImageAfterHeader(t *testing.T) {
	src := bytes.NewReader(make([]byte, 1<<20))
	_, _, err := new(AttachmentRepo).decodeThumbnailSource("archive.zip", src, 96<<20)
	require.ErrorIs(t, err, ErrThumbnailNotSupported)
	require.Equal(t, (1<<20)-512, src.Len())
}
