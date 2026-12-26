package repo

import (
	"context"
	"crypto/md5"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcleanupjob"
)

// The grace period outlasts the context used for storage calls. A process
// that exits or loses a response leaves the key quarantined until expiry.
const blobClaimGrace = 5 * time.Minute

type stagedAttachment struct {
	UploadResult
	token uuid.UUID
}

func (r *AttachmentRepo) stageAttachment(ctx context.Context, gid uuid.UUID, content io.Reader) (stagedAttachment, error) {
	data, err := io.ReadAll(content)
	if err != nil {
		return stagedAttachment{}, err
	}
	path, _ := r.ComputeContentPath(gid, data)
	staged := stagedAttachment{UploadResult{Path: path, ContentType: detectContentType(data)}, uuid.New()}

	// Even a caller with no deadline cannot hold a claim indefinitely.
	uploadCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	bucket, err := blob.OpenBucket(uploadCtx, r.GetConnString())
	if err != nil {
		return stagedAttachment{}, err
	}
	defer func() { _ = bucket.Close() }()
	if err := r.claimUpload(uploadCtx, staged); err != nil {
		return stagedAttachment{}, err
	}

	key := r.fullPath(path)
	exists, err := bucket.Exists(uploadCtx, key)
	if err != nil {
		r.abandonStagedAttachment(ctx, staged)
		return stagedAttachment{}, err
	}
	if !exists {
		sum := md5.Sum(data)
		if err := bucket.WriteAll(uploadCtx, key, data, &blob.WriterOptions{
			ContentType: staged.ContentType, ContentMD5: sum[:],
		}); err != nil {
			// The result may be ambiguous. Expiry makes the key eligible
			// for cleanup after the request has had time to drain.
			return stagedAttachment{}, err
		}
	}
	return staged, nil
}

func (r *AttachmentRepo) claimUpload(ctx context.Context, staged stagedAttachment) error {
	deadline, _ := ctx.Deadline()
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
			acquired, err := r.tryClaimUpload(ctx, staged, deadline.Add(blobClaimGrace))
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
