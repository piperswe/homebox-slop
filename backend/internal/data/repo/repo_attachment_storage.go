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
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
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
			paths[a.Path] = struct{}{}
		}
	}

	for _, a := range originals {
		ids = append(ids, a.ID)
		addPath(a)
		if a.Edges.Thumbnail != nil {
			thumbIDs = append(thumbIDs, a.Edges.Thumbnail.ID)
		}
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

func (r *AttachmentRepo) cleanupFile(ctx context.Context, id uuid.UUID, now time.Time) error {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	job, err := tx.AttachmentCleanupJob.Get(ctx, id)
	if ent.IsNotFound(err) || (err == nil && job.RunAfter.After(now)) {
		return nil
	}
	if err != nil {
		return err
	}

	// The lock spans the final reference and pin checks, external deletion,
	// and commit. Publishers register their protection under the same lock.
	referenced, err := tx.Attachment.Query().Where(attachment.Path(job.Path)).Exist(ctx)
	if err != nil {
		return err
	}
	if !referenced {
		owner, _, _ := strings.Cut(normalizePath(job.Path), "/")
		if gid, err := uuid.Parse(owner); err == nil {
			pinned, err := tx.AttachmentExportPin.Query().Where(
				attachmentexportpin.GroupID(gid), attachmentexportpin.ExpiresAtGT(now)).Exist(ctx)
			if err != nil {
				return err
			}
			if pinned {
				if err := tx.AttachmentCleanupJob.UpdateOneID(id).SetRunAfter(now.Add(time.Minute)).Exec(ctx); err != nil {
					return err
				}
				return tx.Commit()
			}
		}
	}

	if !referenced {
		bucket, deleteErr := blob.OpenBucket(ctx, r.GetConnString())
		if deleteErr == nil {
			deleteErr = bucket.Delete(ctx, r.fullPath(job.Path))
			_ = bucket.Close()
		}
		if deleteErr != nil && gcerrors.Code(deleteErr) != gcerrors.NotFound {
			retryErr := tx.AttachmentCleanupJob.UpdateOneID(id).SetRunAfter(now.Add(time.Minute)).Exec(ctx)
			if retryErr == nil {
				retryErr = tx.Commit()
			}
			return errors.Join(fmt.Errorf("remove attachment blob: %w", deleteErr), retryErr)
		}
	}
	if err := tx.AttachmentCleanupJob.DeleteOneID(id).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *AttachmentRepo) deleteOrReplaceTarget(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID) (*ent.Attachment, error) {
	return tx.Attachment.Query().Where(attachment.ID(id),
		attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).WithThumbnail().Only(ctx)
}

// ScheduleFileCleanup records keys staged by a mutation whose database
// transaction did not commit. The worker always checks for live references.
func (r *AttachmentRepo) ScheduleFileCleanup(ctx context.Context, paths []string) error {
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

func (r *AttachmentRepo) closeAttachmentWrite(ctx context.Context, tx *ent.Tx, stagedPath string) {
	_ = tx.Rollback()
	if stagedPath == "" {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := r.ScheduleFileCleanup(cleanupCtx, []string{stagedPath}); err != nil {
		log.Err(err).Msg("could not queue uncommitted attachment for cleanup")
	}
}

// ReserveStagedFiles records cleanup before an import can upload anything.
// Staging keys are unique to the attempt. After expiration an abandoned
// upload is reclaimed even if its collection or job was deleted.
func (r *AttachmentRepo) ReserveStagedFiles(ctx context.Context, paths []string, runAfter time.Time) error {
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
		if _, err := r.db.AttachmentCleanupJob.Update().Where(attachmentcleanupjob.PathIn(batch...)).
			SetRunAfter(now).Save(ctx); err != nil {
			return err
		}
	}
	return nil
}
