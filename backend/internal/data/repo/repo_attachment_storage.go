package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcleanupjob"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentexportpin"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/export"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receipt"
)

const (
	// Serialize attachment key operations across processes using the same DB.
	// SQLite reserves its writer without touching rows, also under WAL.
	sqliteStorageLock = "UPDATE groups SET garage_enabled = garage_enabled WHERE 0"
	pgStorageLockKey  = "71222805234171"
)

func storageLockStatement(dbDialect string) string {
	if dbDialect == dialect.Postgres {
		return "SELECT pg_advisory_xact_lock(" + pgStorageLockKey + ")"
	}
	return sqliteStorageLock
}

// LockAttachmentStorage is called before reading any rows in a raw mutation transaction.
func LockAttachmentStorage(ctx context.Context, tx *sql.Tx, dbDialect string) error {
	_, err := tx.ExecContext(ctx, storageLockStatement(dbDialect))
	return err
}

func beginStorageMutation(ctx context.Context, db *ent.Client) (*ent.Tx, error) {
	ctx = withChangeSet(ctx)
	tx, err := db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	if err := tx.Exec(ctx, storageLockStatement(db.Dialect())); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// PinExportAttachments prevents cleanup for this collection while a caller
// reads a database snapshot and streams the immutable keys from that snapshot.
// The database write locks are released before either operation starts.
func (r *AttachmentRepo) PinExportAttachments(ctx context.Context, gid uuid.UUID, expiresAt time.Time) (func(), error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	pin, err := tx.AttachmentExportPin.Create().SetGroupID(gid).SetExpiresAt(expiresAt).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := r.db.AttachmentExportPin.DeleteOneID(pin.ID).Exec(releaseCtx); err != nil && !ent.IsNotFound(err) {
			log.Err(err).Stringer("pin_id", pin.ID).Msg("could not release attachment export pin")
		}
	}, nil
}

// DeleteAttachmentRows removes owned rows and queues their keys in the caller's
// transaction. Document relationships must use restrictive FKs to the
// original or thumbnail. Wipe callers remove their owned links first.
func deleteAttachmentRows(ctx context.Context, tx *ent.Tx, gid uuid.UUID, originals []*ent.Attachment) error {
	if len(originals) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(originals))
	thumbIDs := make([]uuid.UUID, 0, len(originals))
	paths := make(map[string]struct{}, len(originals))
	addPath := func(a *ent.Attachment) {
		if !isExternalLink(a.MimeType) && strings.HasPrefix(normalizePath(a.Path), gid.String()+"/documents/") {
			paths[normalizePath(a.Path)] = struct{}{}
		}
	}

	for _, a := range originals {
		ids = append(ids, a.ID)
		addPath(a)
		if a.Edges.Thumbnail != nil {
			thumbIDs = append(thumbIDs, a.Edges.Thumbnail.ID)
		}
	}

	if err := checkReceiptProof(ctx, tx.Client(), gid, ids); err != nil {
		return err
	}
	// Determine which thumbnails have no surviving original before mutating.
	// Never follow a corrupt link into another collection.
	thumbs, err := tx.Attachment.Query().Where(
		attachment.IDIn(thumbIDs...),
		attachment.PathHasPrefix(gid.String()+"/"),
		attachment.Not(attachment.HasEntity()),
	).All(ctx)
	if err != nil {
		return err
	}
	for _, a := range thumbs {
		shared, err := tx.Attachment.Query().Where(attachment.IDNotIn(ids...), func(s *entsql.Selector) {
			s.Where(entsql.EQ(s.C(attachment.ThumbnailColumn), a.ID))
		}).Exist(ctx)
		if err != nil {
			return err
		}
		if !shared {
			ids = append(ids, a.ID)
			addPath(a)
		}
	}

	if _, err := tx.Attachment.Delete().Where(attachment.IDIn(ids...)).Exec(ctx); err != nil {
		if ent.IsConstraintError(err) {
			return errors.Join(ErrAttachmentReferenced, err)
		}
		return err
	}
	for path := range paths {
		if err := queueAttachmentCleanup(ctx, tx, path); err != nil {
			return err
		}
	}
	return nil
}

func queueAttachmentCleanup(ctx context.Context, tx *ent.Tx, path string) error {
	exists, err := tx.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.Path(path)).Exist(ctx)
	if err != nil || exists {
		return err
	}
	return tx.AttachmentCleanupJob.Create().SetPath(path).SetRunAfter(time.Now()).Exec(ctx)
}

// CleanupFiles tries each ready job once. Jobs survive collection deletion,
// process restarts and a failed blob delete. A reused key keeps its blob.
func (r *AttachmentRepo) CleanupFiles(ctx context.Context, now time.Time) error {
	if _, err := r.db.AttachmentExportPin.Delete().Where(attachmentexportpin.ExpiresAtLTE(now)).Exec(ctx); err != nil {
		return err
	}
	jobs, err := r.db.AttachmentCleanupJob.Query().Where(attachmentcleanupjob.RunAfterLTE(now)).
		Order(ent.Asc(attachmentcleanupjob.FieldRunAfter)).Limit(100).IDs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range jobs {
		if err := r.cleanupFile(ctx, id, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// cleanupFile claims a single key under the same gate as publishers, then
// releases the database transaction before opening or deleting from storage.
func (r *AttachmentRepo) cleanupFile(ctx context.Context, id uuid.UUID, now time.Time) error {
	deleteCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	deadline, _ := deleteCtx.Deadline()
	job, claim, err := r.claimCleanup(deleteCtx, id, now, deadline.Add(blobClaimGrace))
	if err != nil || claim == uuid.Nil {
		return err
	}

	bucket, err := blob.OpenBucket(deleteCtx, r.GetConnString())
	if err != nil {
		// Opening failed before a delete could be sent. Retry on the next pass.
		return errors.Join(err, r.releaseBlobClaim(ctx, job.Path, claim, now.Add(time.Minute)))
	}
	defer func() { _ = bucket.Close() }()
	err = bucket.Delete(deleteCtx, r.fullPath(job.Path))
	if err != nil && gcerrors.Code(err) != gcerrors.NotFound {
		// Keep the claim until its lease expires if the delete outcome is
		// unknown. Reuploads must wait for the storage operation to drain.
		return fmt.Errorf("remove attachment blob: %w", err)
	}

	finishCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	_, err = r.db.AttachmentCleanupJob.Delete().Where(attachmentcleanupjob.ID(id), attachmentcleanupjob.ClaimTokenEQ(claim)).Exec(finishCtx)
	return err
}

func (r *AttachmentRepo) claimCleanup(ctx context.Context, id uuid.UUID, now, expires time.Time) (*ent.AttachmentCleanupJob, uuid.UUID, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, uuid.Nil, err
	}
	defer func() { _ = tx.Rollback() }()

	job, err := tx.AttachmentCleanupJob.Get(ctx, id)
	if ent.IsNotFound(err) || (err == nil && job.RunAfter.After(now)) {
		return nil, uuid.Nil, nil
	}
	if err != nil {
		return nil, uuid.Nil, err
	}

	// Jobs from older builds may use a legacy Windows key. Move the job
	// into the canonical namespace before taking a claim for remote I/O.
	key := normalizePath(job.Path)
	if job.Path != key {
		if key != "" {
			if err := queueAttachmentCleanup(ctx, tx, key); err != nil {
				return nil, uuid.Nil, err
			}
		}
		err := tx.AttachmentCleanupJob.DeleteOneID(id).Exec(ctx)
		if err == nil {
			err = tx.Commit()
		}
		return nil, uuid.Nil, err
	}

	// Downloads resolve legacy path spellings via normalizePath, including
	// mixed separators and boundary slashes. Match the same canonical key
	// here before claiming a delete; matching just the two uniform separator
	// spellings could collect bytes still referenced by a live attachment.
	// The job key has already passed normalizePath's traversal validation.
	referenced, err := tx.Attachment.Query().Where(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("TRIM(REPLACE(").Ident(s.C(attachment.FieldPath)).
				WriteString(", ").Arg("\\").WriteString(", ").Arg("/").
				WriteString("), ").Arg("/").WriteString(") = ").Arg(key)
		}))
	}).Exist(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if !referenced {
		referenced, err = tx.Receipt.Query().Where(receipt.StoragePath(key)).Exist(ctx)
		if err != nil {
			return nil, uuid.Nil, err
		}
	}
	if referenced {
		if err := tx.AttachmentCleanupJob.DeleteOneID(id).Exec(ctx); err != nil {
			return nil, uuid.Nil, err
		}
		return nil, uuid.Nil, tx.Commit()
	}

	// A collection import can own a reserved upload key before the worker
	// claims it. Never collect its bytes while the job is pending/running.
	activeImport, err := tx.Export.Query().Where(export.KindEQ(export.KindImport), export.ArtifactPath(key),
		export.StatusIn(export.StatusPending, export.StatusRunning)).Exist(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if activeImport {
		if err := tx.AttachmentCleanupJob.UpdateOneID(id).ClearClaimToken().SetRunAfter(now.Add(time.Minute)).Exec(ctx); err != nil {
			return nil, uuid.Nil, err
		}
		return nil, uuid.Nil, tx.Commit()
	}

	owner, _, _ := strings.Cut(key, "/")
	if gid, err := uuid.Parse(owner); err == nil {
		pinned, err := tx.AttachmentExportPin.Query().Where(
			attachmentexportpin.GroupID(gid), attachmentexportpin.ExpiresAtGT(now)).Exist(ctx)
		if err != nil {
			return nil, uuid.Nil, err
		}
		if pinned {
			if err := tx.AttachmentCleanupJob.UpdateOneID(id).ClearClaimToken().SetRunAfter(now.Add(time.Minute)).Exec(ctx); err != nil {
				return nil, uuid.Nil, err
			}
			return nil, uuid.Nil, tx.Commit()
		}
	}

	claim := uuid.New()
	if err := tx.AttachmentCleanupJob.UpdateOneID(id).SetClaimToken(claim).SetRunAfter(expires).Exec(ctx); err != nil {
		return nil, uuid.Nil, err
	}
	return job, claim, tx.Commit()
}

// ScheduleFileCleanup records keys staged by a mutation whose database
// transaction did not commit. The worker always checks for live references.
func (r *AttachmentRepo) ScheduleFileCleanup(ctx context.Context, paths []string) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, path := range paths {
		if err := queueAttachmentCleanup(ctx, tx, path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var ErrAttachmentReferenced = errors.New("the attachment or its thumbnail is referenced by history")

// CheckItemAttachmentsRemovable checks every original and thumbnail before a
// composite operation copies any files. The transaction rolls back all probe
// changes. The final delete also checks the same restrictive foreign keys.
func (r *AttachmentRepo) CheckItemAttachmentsRemovable(ctx context.Context, gid, entityID uuid.UUID) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	files, err := tx.Entity.Query().Where(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))).
		QueryAttachments().WithThumbnail().All(ctx)
	if err != nil {
		return err
	}
	return deleteAttachmentRows(ctx, tx, gid, files)
}

// ReserveStagedFiles records cleanup before an import can upload anything.
// Staging keys are unique to the attempt. After expiration an abandoned
// upload is reclaimed even if its collection or job was deleted.
func (r *AttachmentRepo) ReserveStagedFiles(ctx context.Context, paths []string, runAfter time.Time) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for batch := range slices.Chunk(paths, 128) {
		jobs := make([]*ent.AttachmentCleanupJobCreate, 0, len(batch))
		for _, path := range batch {
			jobs = append(jobs, tx.AttachmentCleanupJob.Create().SetPath(path).SetRunAfter(runAfter))
		}
		if err := tx.AttachmentCleanupJob.CreateBulk(jobs...).Exec(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FinishStagedFiles makes cleanup eligible immediately. If the import
// committed, the cleanup worker sees the live references and keeps the bytes.
func (r *AttachmentRepo) FinishStagedFiles(ctx context.Context, paths []string) error {
	now := time.Now()
	for batch := range slices.Chunk(paths, 128) {
		if _, err := r.db.AttachmentCleanupJob.Update().Where(attachmentcleanupjob.PathIn(batch...), attachmentcleanupjob.ClaimTokenIsNil()).
			SetRunAfter(now).Save(ctx); err != nil {
			return err
		}
	}
	return nil
}
