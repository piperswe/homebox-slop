package repo

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/zeebo/blake3"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcleanupjob"
)

// The grace period outlasts the context used for storage calls. A process
// that exits or loses a response leaves the key quarantined until expiry.
const blobClaimGrace = 5 * time.Minute

type stagedAttachment struct {
	UploadResult
	token  uuid.UUID
	sha256 string
	size   int64
}

// Check cancellation between reads, including for local files whose writes
// only check the context on Close. Hide WriterTo and ReaderFrom fast paths.
type uploadReader struct {
	ctx context.Context
	src io.Reader
}

func (r uploadReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func (r *AttachmentRepo) stageAttachment(ctx context.Context, gid uuid.UUID, content io.Reader) (stagedAttachment, error) {
	return r.stageUntil(ctx, gid, content, time.Time{})
}

func (r *AttachmentRepo) stageUntil(ctx context.Context, gid uuid.UUID, content io.Reader, until time.Time) (stagedAttachment, error) {
	// The key must be known before claiming storage. Reuse multipart's
	// backing file for the second pass, spooling only one-shot streams.
	digest := blake3.NewDeriveKey(gid.String())
	checksum := md5.New()
	fileDigest := sha256.New()
	sink := io.MultiWriter(digest, checksum, fileDigest)
	source, ok := content.(io.ReadSeeker)
	var start int64
	var err error
	if ok {
		start, err = source.Seek(0, io.SeekCurrent)
	}
	if !ok || err != nil {
		tmp, err := os.CreateTemp("", "homebox-upload-*")
		if err != nil {
			return stagedAttachment{}, err
		}
		defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
		source, start = tmp, 0
		sink = io.MultiWriter(sink, tmp)
	}

	stream := io.TeeReader(uploadReader{ctx, content}, sink)
	head, err := io.ReadAll(io.LimitReader(stream, 512))
	if err != nil {
		return stagedAttachment{}, err
	}
	tailSize, err := io.Copy(io.Discard, stream)
	if err != nil {
		return stagedAttachment{}, err
	}
	if _, err := source.Seek(start, io.SeekStart); err != nil {
		return stagedAttachment{}, err
	}
	path := r.path(gid, hex.EncodeToString(digest.Sum(nil)))
	staged := stagedAttachment{UploadResult: UploadResult{Path: path, ContentType: detectContentType(head)}, token: uuid.New(), sha256: hex.EncodeToString(fileDigest.Sum(nil)), size: int64(len(head)) + tailSize}

	// Even a caller with no deadline cannot hold a claim indefinitely.
	uploadCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	bucket, err := blob.OpenBucket(uploadCtx, r.GetConnString())
	if err != nil {
		return stagedAttachment{}, err
	}
	defer func() { _ = bucket.Close() }()
	if err := r.claimUpload(uploadCtx, staged, until); err != nil {
		return stagedAttachment{}, err
	}

	key := r.fullPath(path)
	exists, err := bucket.Exists(uploadCtx, key)
	if err != nil {
		r.abandonStagedAttachment(ctx, staged)
		return stagedAttachment{}, err
	}
	if !exists {
		// A failed write may have reached storage. Leave the claim in
		// quarantine until expiry rather than racing a delayed completion.
		writer, err := bucket.NewWriter(uploadCtx, key, &blob.WriterOptions{
			ContentType: staged.ContentType, ContentMD5: checksum.Sum(nil),
		})
		if err != nil {
			return stagedAttachment{}, err
		}
		writtenDigest := sha256.New()
		written, err := io.Copy(io.MultiWriter(struct{ io.Writer }{writer}, writtenDigest), uploadReader{uploadCtx, source})
		if err != nil || written != staged.size || staged.sha256 != hex.EncodeToString(writtenDigest.Sum(nil)) {
			cancel()
			_ = writer.Close()
			if err != nil {
				return stagedAttachment{}, err
			}
			return stagedAttachment{}, errors.New("attachment contents changed during upload")
		}
		if err := writer.Close(); err != nil {
			return stagedAttachment{}, err
		}
	}
	return staged, nil
}

func (r *AttachmentRepo) claimUpload(ctx context.Context, staged stagedAttachment, until time.Time) error {
	deadline, _ := ctx.Deadline()
	if until.IsZero() {
		until = deadline.Add(blobClaimGrace)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Wait on a read while another process owns this key. The short
		// acquisition transaction still rechecks under the storage gate.
		busy, err := r.db.AttachmentCleanupJob.Query().Where(
			attachmentcleanupjob.Path(staged.Path), attachmentcleanupjob.ClaimTokenNotNil(),
			attachmentcleanupjob.RunAfterGT(time.Now()),
		).Exist(ctx)
		if err != nil {
			return err
		}
		if !busy {
			acquired, err := r.tryClaimUpload(ctx, staged, until)
			if err != nil || acquired {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *AttachmentRepo) tryClaimUpload(ctx context.Context, staged stagedAttachment, expires time.Time) (bool, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	job, err := tx.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.Path(staged.Path)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
		err = tx.AttachmentCleanupJob.Create().SetPath(staged.Path).SetClaimToken(staged.token).SetRunAfter(expires).Exec(ctx)
	case err != nil:
		return false, err
	case job.ClaimToken != nil && job.RunAfter.After(time.Now()):
		return false, nil
	default:
		err = tx.AttachmentCleanupJob.UpdateOneID(job.ID).SetClaimToken(staged.token).SetRunAfter(expires).Exec(ctx)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// publish deletes the cleanup claim atomically with the live attachment row.
func (staged stagedAttachment) publish(ctx context.Context, tx *ent.Tx) error {
	n, err := tx.AttachmentCleanupJob.Delete().Where(
		attachmentcleanupjob.Path(staged.Path), attachmentcleanupjob.ClaimTokenEQ(staged.token),
		attachmentcleanupjob.RunAfterGT(time.Now()),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("attachment upload claim expired before publication")
	}
	return nil
}

func (r *AttachmentRepo) abandonStagedAttachment(ctx context.Context, staged stagedAttachment) {
	if err := r.releaseBlobClaim(ctx, staged.Path, staged.token, time.Now()); err != nil {
		log.Err(err).Msg("could not schedule cleanup for staged attachment")
	}
}

func (r *AttachmentRepo) releaseBlobClaim(ctx context.Context, path string, token uuid.UUID, runAfter time.Time) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := r.db.AttachmentCleanupJob.Update().Where(
		attachmentcleanupjob.Path(path), attachmentcleanupjob.ClaimTokenEQ(token),
	).ClearClaimToken().SetRunAfter(runAfter).Save(cleanupCtx)
	return err
}
