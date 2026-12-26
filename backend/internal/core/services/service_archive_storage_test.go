package services

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageArchiveStorageDoesNotBlockOtherCollections(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), false)
			t.Run("export pin survives deletion", func(t *testing.T) { checkExportStorageLease(t, f) })
			t.Run("restore staging and rollback", func(t *testing.T) { checkRestoreStorageStaging(t, f) })
			t.Run("abandoned keys expire", func(t *testing.T) { checkAbandonedStorageExpires(t, f) })
		})
	}
}

type archiveStreamGate struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newArchiveStreamGate() *archiveStreamGate {
	return &archiveStreamGate{started: make(chan struct{}), release: make(chan struct{})}
}

func (g *archiveStreamGate) wait(ctx context.Context) error {
	g.once.Do(func() { close(g.started) })
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type pausedEvidenceWriter struct {
	ctx context.Context
	bytes.Buffer
	gate *archiveStreamGate
	tail []byte
}

func (w *pausedEvidenceWriter) Write(p []byte) (int, error) {
	// ZIP headers carry the literal entry name. Only stall when an evidence
	// entry begins, even if a buffering boundary split that path prefix.
	combined := append(bytes.Clone(w.tail), p...)
	if bytes.Contains(combined, []byte(attachmentsDir)) {
		if err := w.gate.wait(w.ctx); err != nil {
			return 0, err
		}
	}
	w.tail = append([]byte(nil), combined[max(0, len(combined)-len(attachmentsDir)+1):]...)
	return w.Buffer.Write(p)
}

func checkExportStorageLease(t *testing.T, f garageFixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	g, err := f.repos.Groups.GroupCreate(ctx, "Pinned source", uuid.Nil)
	require.NoError(t, err)
	other, err := f.repos.Groups.GroupCreate(ctx, "Unrelated export household", uuid.Nil)
	require.NoError(t, err)
	unrelated, err := f.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Other item", Quantity: 1})
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Evidence owner", Quantity: 1})
	require.NoError(t, err)

	// Use enough incompressible fixture bytes to flush the evidence header
	// through the ZIP writer while the blob stream is still open.
	const size = 64 << 10
	data := make([]byte, size)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range data {
		data[i] = byte(rng.Uint32())
	}
	file, err := f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{
		Title: "Evidence", Content: bytes.NewReader(data),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	gate := newArchiveStreamGate()
	w := &pausedEvidenceWriter{ctx: ctx, gate: gate}
	zw := zip.NewWriter(w)
	done := make(chan error, 1)
	go func() {
		_, err := f.svc.Exports.writeArchiveSnapshot(ctx, zw, g.ID)
		done <- err
	}()
	waitForArchiveStream(t, ctx, gate, done)

	// Neither the one-connection SQLite pool nor PostgreSQL's advisory gate
	// is held by the paused stream.
	require.NoError(t, f.repos.Entities.Patch(ctx, other.ID, unrelated.ID, repo.EntityPatch{Quantity: new(2.0)}))
	_, err = f.repos.Groups.GroupDelete(ctx, g.ID)
	require.NoError(t, err)
	pinned, err := f.client.AttachmentExportPin.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, pinned)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, time.Now().Add(time.Second)))
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	key := f.repos.Attachments.GetFullPath(file.Path)
	retained, err := bucket.Exists(ctx, key)
	require.NoError(t, err)
	require.True(t, retained)

	close(gate.release)
	require.NoError(t, <-done)
	require.NoError(t, zw.Close())
	zr, err := zip.NewReader(bytes.NewReader(w.Bytes()), int64(w.Len()))
	require.NoError(t, err)
	zipped, err := zr.Open(attachmentsDir + file.ID.String())
	require.NoError(t, err)
	copied, err := io.ReadAll(zipped)
	require.NoError(t, err)
	require.NoError(t, zipped.Close())
	assert.Equal(t, data, copied)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, time.Now().Add(2*time.Minute)))
	retained, err = bucket.Exists(ctx, key)
	require.NoError(t, err)
	assert.False(t, retained)
}

type pausedZipReader struct {
	io.ReadCloser
	ctx  context.Context
	gate *archiveStreamGate
}

func (r pausedZipReader) Read(p []byte) (int, error) {
	if err := r.gate.wait(r.ctx); err != nil {
		return 0, err
	}
	return r.ReadCloser.Read(p)
}

func checkRestoreStorageStaging(t *testing.T, f garageFixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	src, err := f.repos.Groups.GroupCreate(ctx, "Source", uuid.Nil)
	require.NoError(t, err)
	dst, err := f.repos.Groups.GroupCreate(ctx, "Destination", uuid.Nil)
	require.NoError(t, err)
	other, err := f.repos.Groups.GroupCreate(ctx, "Unrelated restore household", uuid.Nil)
	require.NoError(t, err)
	unrelated, err := f.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Other item", Quantity: 1})
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Archive item", Quantity: 1})
	require.NoError(t, err)
	_, err = f.repos.Attachments.Create(ctx, item.ID, repo.ItemCreateAttachment{
		Title: "Evidence", Content: strings.NewReader("restore evidence"),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	ex, err := f.repos.Exports.Create(ctx, src.ID)
	require.NoError(t, err)
	key, _, err := f.svc.Exports.buildArtifact(ctx, ex.ID, src.ID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	raw, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(key))
	require.NoError(t, err)

	// Use Deflate only for evidence so the blocking decompressor cannot
	// accidentally stop the table or manifest validation.
	zr := fixtureArchiveStoreTables(t, raw)
	budget := newImportReadBudget(maxImportUncompressedBytes)
	manifest, err := readManifest(zr, budget)
	require.NoError(t, err)
	gate := newArchiveStreamGate()
	zr.RegisterDecompressor(zip.Deflate, func(r io.Reader) io.ReadCloser {
		return pausedZipReader{ReadCloser: flate.NewReader(r), ctx: ctx, gate: gate}
	})
	job, err := f.repos.Exports.CreateImport(ctx, dst.ID, "staged.zip", int64(len(raw)), "")
	require.NoError(t, err)
	require.NoError(t, f.repos.Exports.SetRunning(ctx, dst.ID, job.ID))
	done := make(chan error, 1)
	go func() {
		done <- f.svc.Exports.restoreArchive(ctx, bucket, zr, budget, dst.ID, uuid.Nil, job.ID, manifest)
	}()
	waitForArchiveStream(t, ctx, gate, done)

	staged, err := f.client.AttachmentCleanupJob.Query().Only(ctx)
	require.NoError(t, err, "cleanup must be durable before the upload starts")
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, time.Now()))
	_, err = f.client.AttachmentCleanupJob.Get(ctx, staged.ID)
	require.NoError(t, err, "cleanup must leave the active staging key in place")
	require.NoError(t, f.repos.Entities.Patch(ctx, other.ID, unrelated.ID, repo.EntityPatch{Quantity: new(2.0)}))
	added, err := f.repos.Entities.Create(ctx, dst.ID, repo.EntityCreate{Name: "Created while staging", Quantity: 1})
	require.NoError(t, err)

	close(gate.release)
	require.ErrorContains(t, <-done, "import requires a collection with no user-created inventory")
	_, err = f.repos.Entities.GetOneByGroup(ctx, dst.ID, added.ID)
	require.NoError(t, err)
	stagedKey := f.repos.Attachments.GetFullPath(staged.Path)
	uploaded, err := bucket.Exists(ctx, stagedKey)
	require.NoError(t, err)
	require.True(t, uploaded)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, time.Now().Add(time.Second)))
	uploaded, err = bucket.Exists(ctx, stagedKey)
	require.NoError(t, err)
	assert.False(t, uploaded)
}

func fixtureArchiveStoreTables(t *testing.T, raw []byte) *zip.Reader {
	t.Helper()
	original, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	require.NoError(t, err)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, file := range original.File {
		method := zip.Store
		if strings.HasPrefix(file.Name, attachmentsDir) {
			method = zip.Deflate
		}
		dst, err := w.CreateHeader(&zip.FileHeader{Name: file.Name, Method: method})
		require.NoError(t, err)
		src, err := file.Open()
		require.NoError(t, err)
		_, err = io.Copy(dst, src)
		require.NoError(t, err)
		require.NoError(t, src.Close())
	}
	require.NoError(t, w.Close())
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	require.NoError(t, err)
	return zr
}

func waitForArchiveStream(t *testing.T, ctx context.Context, gate *archiveStreamGate, done <-chan error) {
	t.Helper()
	select {
	case <-gate.started:
	case err := <-done:
		t.Fatalf("archive ended before the stream was paused: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func checkAbandonedStorageExpires(t *testing.T, f garageFixture) {
	t.Helper()
	ctx := context.Background()
	gid := uuid.New() // Cleanup protection must not depend on a surviving collection.
	now := time.Now()
	path := gid.String() + "/documents/restore-" + uuid.NewString()
	require.NoError(t, f.repos.Attachments.ReserveStagedFiles(ctx, []string{path}, now.Add(time.Minute)))
	release, err := f.repos.Attachments.PinExportAttachments(ctx, gid, now.Add(3*time.Minute))
	require.NoError(t, err)
	t.Cleanup(release)

	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	key := f.repos.Attachments.GetFullPath(path)
	require.NoError(t, bucket.WriteAll(ctx, key, []byte("abandoned fixture"), nil))
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(2*time.Minute)))
	exists, err := bucket.Exists(ctx, key)
	require.NoError(t, err)
	assert.True(t, exists)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(4*time.Minute)))
	exists, err = bucket.Exists(ctx, key)
	require.NoError(t, err)
	assert.False(t, exists)
}
