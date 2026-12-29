package services

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"
	"gocloud.dev/blob/driver"
	"gocloud.dev/gcerrors"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcleanupjob"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const claimsBucketScheme = "homebox-claims-test"

var (
	claimBucketsOnce sync.Once
	claimBuckets     sync.Map
)

type claimBucketOpener struct{}

func (claimBucketOpener) OpenBucketURL(_ context.Context, u *url.URL) (*blob.Bucket, error) {
	f, ok := claimBuckets.Load(u.Host)
	if !ok {
		return nil, os.ErrNotExist
	}
	return blob.NewBucket(f.(*claimBucket)), nil
}

// Wrap the file driver at the storage boundary so tests pause after a claim
// commits, during the actual byte write or delete.
type claimBucket struct {
	driver.Bucket
	store   *blob.Bucket
	inspect func(context.Context, string) error
	write   func(context.Context, string) error
	remove  func(context.Context, string) error
}

func newClaimBucket(t *testing.T, f garageFixture, paused claimBucket) *repo.AllRepos {
	t.Helper()
	claimBucketsOnce.Do(func() { blob.DefaultURLMux().RegisterBucket(claimsBucketScheme, claimBucketOpener{}) })
	bucket, err := blob.OpenBucket(context.Background(), f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	id := uuid.NewString()
	paused.store = bucket
	claimBuckets.Store(id, &paused)
	t.Cleanup(func() {
		claimBuckets.Delete(id)
		_ = bucket.Close()
	})
	storage := config.Storage{ConnString: claimsBucketScheme + "://" + id}
	return repo.New(f.client, nil, storage, "", config.Thumbnail{}, nil)
}

func (*claimBucket) ErrorCode(err error) gcerrors.ErrorCode { return gcerrors.Code(err) }
func (*claimBucket) ErrorAs(error, any) bool                { return false }
func (*claimBucket) Close() error                           { return nil }

func (b *claimBucket) Attributes(ctx context.Context, key string) (*driver.Attributes, error) {
	if b.inspect != nil {
		if err := b.inspect(ctx, key); err != nil {
			return nil, err
		}
	}
	a, err := b.store.Attributes(ctx, key)
	if err != nil {
		return nil, err
	}
	return &driver.Attributes{Size: a.Size, ModTime: a.ModTime, ContentType: a.ContentType}, nil
}

type claimBucketReader struct{ *blob.Reader }

func (r claimBucketReader) Attributes() *driver.ReaderAttributes {
	return &driver.ReaderAttributes{Size: r.Size(), ModTime: r.ModTime(), ContentType: r.ContentType()}
}

func (b *claimBucket) NewRangeReader(ctx context.Context, key string, offset, length int64, opts *driver.ReaderOptions) (driver.Reader, error) {
	r, err := b.store.NewRangeReader(ctx, key, offset, length, &blob.ReaderOptions{BeforeRead: opts.BeforeRead})
	return claimBucketReader{r}, err
}

func (b *claimBucket) NewTypedWriter(ctx context.Context, key, mime string, opts *driver.WriterOptions) (driver.Writer, error) {
	if b.write != nil {
		if err := b.write(ctx, key); err != nil {
			return nil, err
		}
	}
	return b.store.NewWriter(ctx, key, &blob.WriterOptions{ContentType: mime, ContentMD5: opts.ContentMD5, BeforeWrite: opts.BeforeWrite})
}

func (b *claimBucket) Delete(ctx context.Context, key string, opts *driver.DeleteOptions) error {
	if b.remove != nil {
		if err := b.remove(ctx, key); err != nil {
			return err
		}
	}
	return b.store.DeleteWithOptions(ctx, key, &blob.DeleteOptions{BeforeDelete: opts.BeforeDelete})
}

func TestGarageAttachmentStorageClaims(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			t.Run("upgrade existing cleanup row", func(t *testing.T) { checkClaimMigration(t, dialect, f) })
			t.Run("upload and delete serialize by key", func(t *testing.T) { checkScopedBlobClaims(t, f) })
			t.Run("storage error preserves replacement target", func(t *testing.T) { checkFailedReplacement(t, f) })
			t.Run("abandoned upload expires", func(t *testing.T) { checkCanceledAttachmentStorage(t, f) })
			t.Run("merge evidence lookup outside writer", func(t *testing.T) { checkMergeEvidenceLookup(t, f) })
			t.Run("merge preview checks attachment evidence", func(t *testing.T) { checkMergePreviewEvidence(t, f) })
			t.Run("replacement target deleted during upload", func(t *testing.T) { checkStaleAttachmentTarget(t, f, false) })
			t.Run("original deleted during thumbnail upload", func(t *testing.T) { checkStaleAttachmentTarget(t, f, true) })
		})
	}
}

func checkClaimMigration(t *testing.T, dialect string, f garageFixture) {
	ctx := context.Background()
	db := f.client.Sql()
	fsys, err := migrations.Migrations(dialect)
	require.NoError(t, err)
	goose.SetBaseFS(fsys)
	require.NoError(t, goose.SetDialect(dialect))
	require.NoError(t, goose.DownTo(db, dialect, 20261231000001))
	jobID := uuid.New()
	now := time.Now()
	q := rebindPlaceholders("INSERT INTO attachment_cleanup_jobs (id, created_at, updated_at, path, run_after) VALUES (?, ?, ?, ?, ?)", dialect)
	_, err = db.ExecContext(ctx, q, jobID.String(), now, now, uuid.NewString()+"/documents/existing", now)
	require.NoError(t, err)
	require.NoError(t, goose.Up(db, dialect))
	job, err := f.client.AttachmentCleanupJob.Get(ctx, jobID)
	require.NoError(t, err)
	assert.Nil(t, job.ClaimToken)
	require.NoError(t, f.repos.Attachments.CleanupFiles(ctx, now.Add(time.Second)))
	_, err = f.client.AttachmentCleanupJob.Get(ctx, jobID)
	require.True(t, ent.IsNotFound(err))
}

func claimTestItems(t *testing.T, ctx context.Context, f garageFixture) (uuid.UUID, uuid.UUID) {
	t.Helper()
	g, err := f.repos.Groups.GroupCreate(ctx, "Claim files", uuid.Nil)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Tool", Quantity: 1})
	require.NoError(t, err)
	return g.ID, item.ID
}

func checkScopedBlobClaims(t *testing.T, f garageFixture) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gid, item := claimTestItems(t, ctx, f)
	writeGate, deleteGate := newArchiveStreamGate(), newArchiveStreamGate()
	const content = "identical fixture bytes"
	path, _ := f.repos.Attachments.ComputeContentPath(gid, []byte(content))
	var writes atomic.Int32
	store := newClaimBucket(t, f, claimBucket{write: func(ctx context.Context, key string) error {
		if key == path {
			writes.Add(1)
			return writeGate.wait(ctx)
		}
		return nil
	}, remove: func(ctx context.Context, key string) error {
		if key == path {
			return deleteGate.wait(ctx)
		}
		return nil
	}}).Attachments

	add := func(ctx context.Context, repo *repo.AttachmentRepo, title string) (*ent.Attachment, error) {
		return repo.Create(ctx, item, uploadDocument(title, content), attachment.TypeManual, false)
	}
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := add(ctx, store, "first"); first <- err }()
	awaitArchiveStream(t, ctx, writeGate)
	job, err := f.client.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.Path(path)).Only(ctx)
	require.NoError(t, err)
	require.NotNil(t, job.ClaimToken)
	assert.True(t, job.RunAfter.After(time.Now()))
	go func() { _, err := add(ctx, store, "second"); second <- err }()
	checkOtherCollectionAttachmentWrite(t, ctx, f, store)
	require.NoError(t, store.CleanupFiles(ctx, time.Now()))
	close(writeGate.release)
	require.NoError(t, <-first)
	require.NoError(t, <-second)
	require.EqualValues(t, 1, writes.Load())

	ids, err := f.client.Attachment.Query().Where(attachment.Path(path)).IDs(ctx)
	require.NoError(t, err)
	require.Len(t, ids, 2)
	for _, id := range ids {
		require.NoError(t, store.Delete(ctx, gid, id))
	}
	cleaned := make(chan error, 1)
	go func() { cleaned <- store.CleanupFiles(ctx, time.Now()) }()
	awaitArchiveStream(t, ctx, deleteGate)
	checkOtherCollectionAttachmentWrite(t, ctx, f, store)

	waitCtx, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	defer stop()
	_, err = add(waitCtx, store, "blocked by deletion")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	reused := make(chan error, 1)
	go func() { _, err := add(ctx, store, "reuploaded"); reused <- err }()
	close(deleteGate.release)
	require.NoError(t, <-cleaned)
	require.NoError(t, <-reused)
	require.EqualValues(t, 2, writes.Load())
	require.NoError(t, store.CleanupFiles(ctx, time.Now()))
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	actual, err := bucket.ReadAll(ctx, path)
	require.NoError(t, err)
	require.Equal(t, content, string(actual))
}

func uploadDocument(title, content string) repo.ItemCreateAttachment {
	return repo.ItemCreateAttachment{Title: title, Content: strings.NewReader(content)}
}

func awaitArchiveStream(t *testing.T, ctx context.Context, gate *archiveStreamGate) {
	t.Helper()
	select {
	case <-gate.started:
	case <-ctx.Done():
		t.Fatal("storage operation did not reach the stream")
	}
}

func checkOtherCollectionAttachmentWrite(t *testing.T, ctx context.Context, f garageFixture, store *repo.AttachmentRepo) {
	t.Helper()
	writerCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, item := claimTestItems(t, writerCtx, f)
	_, err := store.Create(writerCtx, item, uploadDocument("independent", "other bytes"), attachment.TypeManual, false)
	require.NoError(t, err)
}

func checkStaleAttachmentTarget(t *testing.T, f garageFixture, thumbnail bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gid, item := claimTestItems(t, ctx, f)
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	original, err := f.repos.Attachments.Create(ctx, item, repo.ItemCreateAttachment{
		Title: "original.png", Content: &picture,
	}, attachment.TypePhoto, true)
	require.NoError(t, err)

	gate := newArchiveStreamGate()
	var stagedKey string
	store := newClaimBucket(t, f, claimBucket{write: func(ctx context.Context, key string) error {
		if strings.HasPrefix(key, gid.String()+"/") {
			stagedKey = key
			return gate.wait(ctx)
		}
		return nil
	}}).Attachments
	changed := make(chan error, 1)
	go func() {
		if thumbnail {
			changed <- store.CreateThumbnail(ctx, gid, original.ID, original.Title, original.Path)
		} else {
			_, err := store.Replace(ctx, gid, item, original.ID, uploadDocument("replacement", "replacement bytes"), attachment.TypeManual, false)
			changed <- err
		}
	}()
	awaitArchiveStream(t, ctx, gate)
	checkOtherCollectionAttachmentWrite(t, ctx, f, store)
	require.NoError(t, store.Delete(ctx, gid, original.ID))
	require.NoError(t, store.CleanupFiles(ctx, time.Now()))
	close(gate.release)
	require.True(t, ent.IsNotFound(<-changed))
	require.NoError(t, store.CleanupFiles(ctx, time.Now()))
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	exists, err := bucket.Exists(ctx, stagedKey)
	require.NoError(t, err)
	require.False(t, exists)
}

func checkCanceledAttachmentStorage(t *testing.T, f garageFixture) {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	buffered, cancelUpload := context.WithCancel(context.Background()) // No caller deadline.
	defer cancelUpload()
	gid, item := claimTestItems(t, ctx, f)
	path, _ := f.repos.Attachments.ComputeContentPath(gid, []byte("canceled bytes"))
	gate := newArchiveStreamGate()
	store := newClaimBucket(t, f, claimBucket{write: func(ctx context.Context, _ string) error {
		return gate.wait(ctx)
	}}).Attachments
	result := make(chan error, 1)
	go func() {
		_, err := store.Create(buffered, item, uploadDocument("abandoned", "canceled bytes"), attachment.TypeManual, false)
		result <- err
	}()
	awaitArchiveStream(t, ctx, gate)
	cancelUpload()
	require.ErrorIs(t, <-result, context.Canceled)
	job, err := f.client.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.Path(path)).Only(ctx)
	require.NoError(t, err)
	require.NotNil(t, job.ClaimToken)
	assert.WithinDuration(t, time.Now().Add(20*time.Minute), job.RunAfter, 5*time.Second)

	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	// Simulate bytes already accepted by storage before the connection died.
	require.NoError(t, bucket.WriteAll(ctx, path, []byte("canceled bytes"), nil))
	require.NoError(t, store.CleanupFiles(ctx, job.RunAfter.Add(-time.Second)))
	exists, err := bucket.Exists(ctx, path)
	require.NoError(t, err)
	require.True(t, exists)
	require.NoError(t, store.CleanupFiles(ctx, job.RunAfter.Add(time.Second)))
	exists, err = bucket.Exists(ctx, path)
	require.NoError(t, err)
	require.False(t, exists)
}

func checkMergeEvidenceLookup(t *testing.T, f garageFixture) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gid, source := claimTestItems(t, ctx, f)
	target, err := f.repos.Entities.Create(ctx, gid, repo.EntityCreate{Name: "Target", Quantity: 1})
	require.NoError(t, err)
	original, err := f.repos.Attachments.Create(ctx, source, uploadDocument("source", "merge bytes"), attachment.TypeManual, false)
	require.NoError(t, err)
	gate := newArchiveStreamGate()
	repos := newClaimBucket(t, f, claimBucket{inspect: func(ctx context.Context, key string) error {
		if key == original.Path {
			return gate.wait(ctx)
		}
		return nil
	}})
	done := make(chan error, 1)
	go func() {
		_, err := repos.Entities.Merge(ctx, gid, repo.EntityMerge{
			SourceID: source, TargetID: target.ID, AttachmentMode: "copy", SourceDisposition: "keep", FieldMode: "keep",
		})
		done <- err
	}()
	awaitArchiveStream(t, ctx, gate)
	checkOtherCollectionAttachmentWrite(t, ctx, f, repos.Attachments)
	added, err := f.repos.Attachments.Create(ctx, source, uploadDocument("new", "new evidence"), attachment.TypeManual, false)
	require.NoError(t, err)
	close(gate.release)
	require.ErrorContains(t, <-done, "attachment evidence changed")
	n, err := f.client.Entity.GetX(ctx, target.ID).QueryAttachments().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	_, err = f.client.Attachment.Get(ctx, added.ID)
	require.NoError(t, err)
}

func checkMergePreviewEvidence(t *testing.T, f garageFixture) {
	t.Helper()
	ctx := t.Context()
	gid, source := claimTestItems(t, ctx, f)
	target, err := f.repos.Entities.Create(ctx, gid, repo.EntityCreate{Name: "Preview target", Quantity: 1})
	require.NoError(t, err)
	original, err := f.repos.Attachments.Create(ctx, source, uploadDocument("source", "data"), attachment.TypeManual, false)
	require.NoError(t, err)
	thumb, err := f.client.Attachment.Create().SetType(attachment.TypeThumbnail).SetTitle("Preview thumbnail").
		SetPath(gid.String() + "/documents/" + uuid.NewString() + ".png").SetMimeType("image/png").Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	require.NoError(t, f.client.Attachment.UpdateOneID(original.ID).SetThumbnailID(thumb.ID).Exec(repo.FixtureCtx(ctx)))
	bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	originalKey, thumbKey := f.repos.Attachments.GetFullPath(original.Path), f.repos.Attachments.GetFullPath(thumb.Path)
	jobs := f.client.AttachmentCleanupJob.Query().CountX(ctx)
	for _, mode := range []string{"copy", "move"} {
		input := repo.EntityMerge{SourceID: source, TargetID: target.ID, AttachmentMode: mode,
			SourceDisposition: "keep", FieldMode: "keep", DryRun: true, MaxAttachmentBytes: 6}
		require.NoError(t, bucket.WriteAll(ctx, originalKey, []byte("data"), nil))
		_, err = f.repos.Entities.Merge(ctx, gid, input)
		require.ErrorContains(t, err, "read attachment")
		require.NoError(t, bucket.WriteAll(ctx, thumbKey, []byte("long thumbnail"), nil))
		_, err = f.repos.Entities.Merge(ctx, gid, input)
		require.ErrorContains(t, err, "exceeds the merge upload limit")
		require.NoError(t, bucket.WriteAll(ctx, thumbKey, []byte("thumb"), nil))
		require.NoError(t, bucket.Delete(ctx, originalKey))
		_, err = f.repos.Entities.Merge(ctx, gid, input)
		require.ErrorContains(t, err, "read attachment")
		require.NoError(t, bucket.WriteAll(ctx, originalKey, []byte("long original"), nil))
		_, err = f.repos.Entities.Merge(ctx, gid, input)
		require.ErrorContains(t, err, "exceeds the merge upload limit")
		require.NoError(t, bucket.WriteAll(ctx, originalKey, []byte("data"), nil))
		preview, err := f.repos.Entities.Merge(ctx, gid, input)
		require.NoError(t, err)
		require.True(t, preview.Preview.DryRun)
		require.Equal(t, 1, f.client.Entity.GetX(ctx, source).QueryAttachments().CountX(ctx))
		require.Zero(t, f.client.Entity.GetX(ctx, target.ID).QueryAttachments().CountX(ctx))
		require.Equal(t, jobs, f.client.AttachmentCleanupJob.Query().CountX(ctx))
		got, err := bucket.ReadAll(ctx, originalKey)
		require.NoError(t, err)
		require.Equal(t, "data", string(got))
		got, err = bucket.ReadAll(ctx, thumbKey)
		require.NoError(t, err)
		require.Equal(t, "thumb", string(got))
		require.NoError(t, bucket.Delete(ctx, thumbKey))
	}
}

func checkFailedReplacement(t *testing.T, f garageFixture) {
	ctx := context.Background()
	gid, item := claimTestItems(t, ctx, f)
	original, err := f.repos.Attachments.Create(ctx, item, uploadDocument("original", "keep me"), attachment.TypeManual, false)
	require.NoError(t, err)
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	store := newClaimBucket(t, f, claimBucket{write: func(context.Context, string) error { return os.ErrPermission }}).Attachments
	doc := repo.ItemCreateAttachment{Title: "replacement", Content: bytes.NewBufferString("unwritable")}
	_, err = store.Replace(ctx, gid, item, original.ID, doc, attachment.TypeManual, false)
	require.ErrorIs(t, err, os.ErrPermission)
	saved, err := f.client.Attachment.Query().Where(attachment.HasEntityWith(entity.ID(item))).Only(ctx)
	require.NoError(t, err)
	require.Equal(t, original.ID, saved.ID)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
}
