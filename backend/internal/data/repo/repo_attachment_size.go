package repo

import (
	"context"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
)

const attachmentSizeBatch = 64

type attachmentSizeCandidate struct {
	id, owner, collection uuid.UUID
	path, mime            string
	revision              int
}

// BackfillSizes records storage sizes for one batch of older originals. The
// cursor advances over missing blobs so the rest of the collection can proceed.
func (r *AttachmentRepo) BackfillSizes(ctx context.Context, after uuid.UUID) (next uuid.UUID, done bool, err error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	candidates, err := r.attachmentsWithoutSize(lookupCtx, after)
	if err != nil || len(candidates) == 0 {
		return after, err == nil, err
	}

	bucket, err := blob.OpenBucket(lookupCtx, r.GetConnString())
	if err != nil {
		return after, false, err
	}
	defer func() { _ = bucket.Close() }()

	next = after
	for _, candidate := range candidates {
		if err := lookupCtx.Err(); err != nil {
			return next, false, err
		}
		next = candidate.id
		key, err := r.AttachmentBlobKey(candidate.collection, candidate.path, candidate.mime)
		if err != nil {
			continue
		}
		attrs, err := bucket.Attributes(lookupCtx, key)
		if err == nil && attrs.Size >= 0 {
			err = r.recordAttachmentSize(lookupCtx, candidate, attrs.Size)
		}
		if err != nil && gcerrors.Code(err) != gcerrors.NotFound {
			log.Debug().Err(err).Stringer("attachment_id", candidate.id).Msg("deferred attachment size")
		}
	}
	return next, len(candidates) < attachmentSizeBatch, nil
}

func (r *AttachmentRepo) attachmentsWithoutSize(ctx context.Context, after uuid.UUID) ([]attachmentSizeCandidate, error) {
	d := entsql.Dialect(r.db.Dialect())
	a, e := d.Table(attachment.Table).As("a"), d.Table(entity.Table).As("e")
	query, args := d.Select(a.C(attachment.FieldID), e.C(entity.FieldID), e.C(entity.GroupColumn),
		a.C(attachment.FieldPath), a.C(attachment.FieldMimeType), a.C(attachment.FieldRevision)).
		From(a).Join(e).On(a.C(attachment.EntityColumn), e.C(entity.FieldID)).
		Where(entsql.And(
			entsql.GT(a.C(attachment.FieldID), after),
			entsql.IsNull(a.C(attachment.FieldSize)),
			entsql.NotNull(e.C(entity.GroupColumn)),
			entsql.NEQ(a.C(attachment.FieldType), attachment.TypeThumbnail),
			entsql.NEQ(a.C(attachment.FieldMimeType), MimeTypeLinkURL),
		)).OrderBy(a.C(attachment.FieldID)).Limit(attachmentSizeBatch).Query()
	rows, err := r.db.Sql().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var candidates []attachmentSizeCandidate
	for rows.Next() {
		var entry attachmentSizeCandidate
		if err := rows.Scan(&entry.id, &entry.owner, &entry.collection, &entry.path, &entry.mime, &entry.revision); err != nil {
			return nil, err
		}
		candidates = append(candidates, entry)
	}
	return candidates, rows.Err()
}

func (r *AttachmentRepo) recordAttachmentSize(ctx context.Context, row attachmentSizeCandidate, size int64) error {
	// The generated update sets updated_at. Target the size column directly so
	// historic timestamp encodings and concurrent metadata edits are preserved.
	query, args := entsql.Dialect(r.db.Dialect()).Update(attachment.Table).Set(attachment.FieldSize, size).
		Where(entsql.And(
			entsql.EQ(attachment.FieldID, row.id),
			entsql.EQ(attachment.EntityColumn, row.owner),
			entsql.EQ(attachment.FieldPath, row.path),
			entsql.EQ(attachment.FieldMimeType, row.mime),
			entsql.EQ(attachment.FieldRevision, row.revision),
			entsql.NEQ(attachment.FieldType, attachment.TypeThumbnail),
			entsql.IsNull(attachment.FieldSize),
		)).Query()
	result, err := r.db.Sql().ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		log.Debug().Stringer("attachment_id", row.id).Msg("attachment changed during size lookup")
	}
	return err
}
