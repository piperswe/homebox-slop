package repo

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/itemhistory"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// EnrichBlob is a collection-bound upload claim, pending publication.
type EnrichBlob struct {
	gid    uuid.UUID
	staged stagedAttachment
}

// SHA256 returns the digest of the uploaded bytes.
func (b EnrichBlob) SHA256() string { return b.staged.sha256 }

// Size returns the uploaded byte count.
func (b EnrichBlob) Size() int64 { return b.staged.size }

// StageEnrichFile stores and claims bytes before opening the run transaction.
func (r *AttachmentRepo) StageEnrichFile(ctx context.Context, gid uuid.UUID, content io.Reader) (EnrichBlob, error) {
	b, err := r.stageAttachment(ctx, gid, content)
	if err != nil {
		return EnrichBlob{}, err
	}
	return EnrichBlob{gid, b}, nil
}

// AbandonEnrichFile releases an unpublished claim even after cancellation.
func (r *AttachmentRepo) AbandonEnrichFile(ctx context.Context, b EnrichBlob) {
	if b.staged.token != uuid.Nil {
		r.abandonStagedAttachment(ctx, b.staged)
	}
}

// EnrichDigests holds hashes computed outside the storage transaction.
type EnrichDigests struct {
	gid, itemID uuid.UUID
	size        int64
	hashes      map[uuid.UUID]originalDigest
}

// SHA256 returns a computed digest or an empty string for an unmatched row.
func (d EnrichDigests) SHA256(id uuid.UUID) string { return d.hashes[id].digest }

// EnrichDigests reads legacy originals of a candidate file size.
func (r *AttachmentRepo) EnrichDigests(ctx context.Context, gid, itemID uuid.UUID, size int64) (EnrichDigests, error) {
	hashes, err := r.digestOriginals(ctx, gid, itemID, size)
	if err != nil {
		return EnrichDigests{}, err
	}
	return EnrichDigests{gid, itemID, size, hashes}, nil
}

// SaveEnrichDigests rechecks the originals under lock before backfilling.
func (w *EnrichWrite) SaveEnrichDigests(d EnrichDigests) error {
	if err := w.checkFiles(); err != nil {
		return err
	}
	if d.gid != w.run.GroupID || d.itemID != *w.run.EntityID {
		return ErrAttachmentRetry
	}
	return saveOriginalDigests(w.ctx, w.tx, d.gid, d.itemID, d.size, d.hashes, false)
}

// EnrichFile contains validated attachment presentation and metadata inputs.
type EnrichFile struct {
	Category, Title, Filename, Version, Description, MIME string
	Metadata                                              map[string]any
	Targets                                               []attachmentcatalog.Target
}

// EnrichAttachment projects an original and its most recent addition.
type EnrichAttachment struct {
	ID                                                                         uuid.UUID
	Category, Title, Filename, Version, Description, Path, MIME, SHA256, Basis string
	Size                                                                       int64
	Revision                                                                   int
	Link, ByEnrichment                                                         bool
}

// ApplyFiles acquires the storage lock before fencing the worker's run.
func (r *EnrichRepository) ApplyFiles(ctx context.Context, gid, id, token uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.apply(ctx, gid, id, token, false, true, false, fn)
}

// ApplyUserFiles serializes a member's undo with uploads and item deletion.
func (r *EnrichRepository) ApplyUserFiles(ctx context.Context, gid, id uuid.UUID, fn func(*EnrichWrite) error) error {
	return r.apply(ctx, gid, id, uuid.Nil, true, true, false, fn)
}

func (w *EnrichWrite) lockFiles() error {
	if err := w.tx.Exec(w.ctx, storageLockStatement(w.tx.Client().Dialect())); err != nil {
		return err
	}
	w.files = true
	return nil
}

func (w *EnrichWrite) lockFileItem() error {
	if w.tx.Client().Dialect() == dialect.Postgres {
		if err := w.tx.Exec(w.ctx, "SELECT id FROM enrich_questions WHERE group_id=$1 AND run_id=$2 ORDER BY id FOR UPDATE", w.run.GroupID, w.run.ID); err != nil {
			return err
		}
		return w.tx.Exec(w.ctx, "SELECT id FROM entities WHERE group_entities=$1 AND id=$2 FOR UPDATE", w.run.GroupID, *w.run.EntityID)
	}
	return nil
}

func (w *EnrichWrite) checkFiles() error {
	if !w.files {
		return errors.New("attachment mutation requires ApplyFiles or ApplyUserFiles")
	}
	return w.checkWrite()
}

// Attachments returns originals newest first. Reads are also valid in Apply.
func (w *EnrichWrite) Attachments() ([]EnrichAttachment, error) {
	return NewEnrichRepository(w.tx.Client()).Attachments(w.ctx, w.run.GroupID, *w.run.EntityID)
}

// Attachments returns the same projection for planning outside a transaction.
func (r *EnrichRepository) Attachments(ctx context.Context, gid, itemID uuid.UUID) ([]EnrichAttachment, error) {
	rows, err := r.db.Attachment.Query().Where(attachment.TypeNEQ(attachment.TypeThumbnail), attachment.HasEntityWith(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)))).Order(ent.Desc(attachment.FieldCreatedAt, attachment.FieldID)).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	history, err := r.db.ItemHistory.Query().Where(itemhistory.GroupID(gid), itemhistory.EntityID(itemID), itemhistory.Kind(HistoryAttachmentAdded)).Order(ent.Desc(itemhistory.FieldCreatedAt, itemhistory.FieldID)).Select(itemhistory.FieldRefID, itemhistory.FieldImported, itemhistory.FieldActorKind, itemhistory.FieldBasis).All(ctx)
	if err != nil {
		return nil, err
	}
	adds := make(map[uuid.UUID]*ent.ItemHistory)
	for _, h := range history {
		if h.RefID != nil && adds[*h.RefID] == nil {
			adds[*h.RefID] = h
		}
	}
	result := make([]EnrichAttachment, 0, len(rows))
	for _, a := range rows {
		out := EnrichAttachment{ID: a.ID, Category: string(a.Type), Title: a.Title, Version: a.Version, Description: a.Description, Path: a.Path, MIME: a.MimeType, Revision: a.Revision, Link: IsExternalAttachment(a.MimeType)}
		if a.Filename != nil {
			out.Filename = *a.Filename
		}
		if a.Size != nil {
			out.Size = *a.Size
		}
		if a.Sha256 != nil {
			out.SHA256 = *a.Sha256
		}
		if h := adds[a.ID]; h != nil {
			out.Basis = h.Basis
			out.ByEnrichment = !h.Imported && h.ActorKind == ActorEnrichment
		}
		result = append(result, out)
	}
	return result, nil
}

// AttachmentRemoval finds the newest removal even after recategorization.
func (w *EnrichWrite) AttachmentRemoval(id uuid.UUID) (ItemChange, bool, error) {
	h, err := w.tx.ItemHistory.Query().Where(itemhistory.GroupID(w.run.GroupID), itemhistory.EntityID(*w.run.EntityID), itemhistory.Kind(HistoryAttachmentRemoved), itemhistory.RefID(id)).Order(ent.Desc(itemhistory.FieldCreatedAt, itemhistory.FieldID)).First(w.ctx)
	if ent.IsNotFound(err) {
		return ItemChange{}, false, nil
	}
	if err != nil {
		return ItemChange{}, false, err
	}
	return mapItemChange(h), true, nil
}

// AddFile publishes an upload and the corresponding attachment together.
func (w *EnrichWrite) AddFile(b EnrichBlob, f EnrichFile) (uuid.UUID, error) {
	if err := w.checkFiles(); err != nil {
		return uuid.Nil, err
	}
	if b.gid != w.run.GroupID || b.staged.token == uuid.Nil {
		return uuid.Nil, ErrInvalidAttachmentReference
	}
	mime := b.staged.ContentType
	note, _ := w.ctx.Value(historyNoteCtxKey{}).(historyNote)
	if note.basis == "manifest" {
		if f.Category != "technical_reference" || b.Size() > spec.MaxManifestBytes {
			return uuid.Nil, ErrInvalidAttachmentReference
		}
		mime = "text/markdown"
	}
	filename, err := attachmentcatalog.Filename(f.Filename)
	if err != nil {
		return uuid.Nil, err
	}
	create := w.tx.Attachment.Create().SetPath(b.staged.Path).SetMimeType(mime).SetSize(b.Size()).SetSha256(b.SHA256()).SetFilename(filename)
	id, err := w.insertAttachment(create, f)
	if err != nil {
		return uuid.Nil, err
	}
	return id, b.staged.publish(w.ctx, w.tx)
}

var neutralExtension = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)

// CopyFile shares a live local path without reading storage or copying bytes.
func (w *EnrichWrite) CopyFile(sha256 string, f EnrichFile) (uuid.UUID, bool, error) {
	if err := w.checkFiles(); err != nil {
		return uuid.Nil, false, err
	}
	gid := w.run.GroupID
	rows, err := w.tx.Attachment.Query().Where(attachment.Sha256EQ(sha256), attachment.TypeNEQ(attachment.TypeThumbnail), attachment.PathHasPrefix(gid.String()+"/documents/"), attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).All(w.ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	for _, a := range rows {
		if _, err := LocalAttachmentPath(gid, a.Path, a.MimeType); err != nil {
			continue
		}
		category, ok := attachmentcatalog.Get(f.Category)
		if !ok {
			return uuid.Nil, false, ErrInvalidAttachmentType
		}
		f.Title, f.Version = category.Label, ""
		create := w.tx.Attachment.Create().SetPath(a.Path).SetMimeType(a.MimeType).SetNillableSize(a.Size).SetSha256(sha256).SetTitleIsDefault(true)
		// The source's own name may describe another item, so only its
		// extension is kept: a download still opens as the right kind of file.
		if a.Filename != nil {
			if ext := strings.ToLower(path.Ext(*a.Filename)); neutralExtension.MatchString(ext) {
				create.SetFilename(f.Category + ext)
			}
		}
		id, err := w.insertAttachment(create, f)
		return id, err == nil, err
	}
	return uuid.Nil, false, nil
}

// AddLink records an external address without accessing it.
func (w *EnrichWrite) AddLink(rawURL string, f EnrichFile) (uuid.UUID, error) {
	if err := w.checkFiles(); err != nil {
		return uuid.Nil, err
	}
	u, ok := ParseExternalAttachmentURL(rawURL)
	if !ok {
		return uuid.Nil, ErrInvalidAttachmentReference
	}
	return w.insertAttachment(w.tx.Attachment.Create().SetPath(u.String()).SetMimeType(MimeTypeLinkURL), f)
}

func (w *EnrichWrite) insertAttachment(create *ent.AttachmentCreate, f EnrichFile) (uuid.UUID, error) {
	typ := attachment.Type(f.Category)
	if err := validateAttachmentType(typ); err != nil {
		return uuid.Nil, err
	}
	f.Title = strings.TrimSpace(f.Title)
	if f.Title == "" || !attachmentcatalog.ValidText(f.Title, 255) {
		return uuid.Nil, enrichInvalid("invalid attachment title")
	}
	if !utf8.ValidString(f.Description) {
		return uuid.Nil, enrichInvalid("invalid attachment description")
	}
	if len(f.Description) > 4000 {
		f.Description = f.Description[:4000]
		for !utf8.ValidString(f.Description) {
			f.Description = f.Description[:len(f.Description)-1]
		}
	}
	if err := attachmentcatalog.ValidateCommon(f.Description, "", "", f.Version); err != nil {
		return uuid.Nil, err
	}
	metadata, err := attachmentcatalog.ValidateMetadata(f.Metadata)
	if err != nil {
		return uuid.Nil, err
	}
	itemID := *w.run.EntityID
	saved, err := create.SetEntityID(itemID).SetType(typ).SetTitle(f.Title).SetDescription(f.Description).SetVersion(f.Version).SetMetadata(metadata).Save(w.ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if len(f.Targets) > 0 {
		if err := setAttachmentTargets(w.ctx, w.tx, saved.ID, f.Targets); err != nil {
			return uuid.Nil, err
		}
	}
	if err := touchAttachmentOwner(w.ctx, w.tx, itemID); err != nil {
		return uuid.Nil, err
	}
	w.filesDirty = true
	if !IsExternalAttachment(saved.MimeType) {
		w.thumbnails = append(w.thumbnails, saved)
	}
	return saved.ID, nil
}

// RemoveAttachment isolates a restrictive foreign key failure, including
// the history hook's pre-delete row, so undo can continue in this transaction.
func (w *EnrichWrite) RemoveAttachment(id uuid.UUID) error {
	if err := w.checkFiles(); err != nil {
		return err
	}
	gid, itemID := w.run.GroupID, *w.run.EntityID
	a, err := w.tx.Attachment.Query().Where(attachment.ID(id), attachment.TypeNEQ(attachment.TypeThumbnail), attachment.HasEntityWith(entity.ID(itemID), entity.HasGroupWith(group.ID(gid)))).WithThumbnail().Only(w.ctx)
	if err != nil {
		return err
	}
	if err := w.tx.Exec(w.ctx, "SAVEPOINT enrich_remove"); err != nil {
		return err
	}
	err = deleteAttachmentRows(w.ctx, w.tx, gid, []*ent.Attachment{a})
	if err != nil {
		if !errors.Is(err, ErrAttachmentReferenced) {
			return err
		}
		if rollbackErr := w.tx.Exec(w.ctx, "ROLLBACK TO SAVEPOINT enrich_remove"); rollbackErr != nil {
			return rollbackErr
		}
	}
	if releaseErr := w.tx.Exec(w.ctx, "RELEASE SAVEPOINT enrich_remove"); releaseErr != nil {
		return releaseErr
	}
	if err != nil {
		return err
	}
	if a.Type == attachment.TypePhoto {
		if _, err := ensurePrimaryPhoto(w.ctx, w.tx, itemID, uuid.Nil, uuid.Nil, uuid.Nil); err != nil {
			return err
		}
	}
	w.filesDirty = true
	return touchAttachmentOwner(w.ctx, w.tx, itemID)
}

func (r *EnrichRepository) publishFiles(w *EnrichWrite) {
	if !w.filesDirty || r.attachments == nil {
		return
	}
	gid := w.run.GroupID
	r.attachments.publishAttachmentMutation(gid)
	if r.attachments.thumbnail.Enabled {
		for _, a := range w.thumbnails {
			if err := r.attachments.enqueueThumbnail(w.ctx, gid, a); err != nil {
				log.Warn().Err(err).Stringer("attachment_id", a.ID).Msg("failed to enqueue thumbnail")
			}
		}
	}
}

// HasEnrichFile checks whether a cache hit can reuse a collection original.
// CopyFile repeats this under the storage lock before publishing a copy.
func (r *EnrichRepository) HasEnrichFile(ctx context.Context, gid uuid.UUID, hash string) (bool, error) {
	rows, err := r.db.Attachment.Query().Where(attachment.Sha256EQ(hash), attachment.TypeNEQ(attachment.TypeThumbnail), attachment.PathHasPrefix(gid.String()+"/documents/"), attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Select(attachment.FieldPath, attachment.FieldMimeType).All(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range rows {
		if _, err := LocalAttachmentPath(gid, a.Path, a.MimeType); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// DefaultEnrichCollectionCeiling bounds the bytes enrichment may archive in one
// collection when the operator sets no other limit.
const DefaultEnrichCollectionCeiling int64 = 50 << 30

var enrichCollectionCeiling atomic.Int64

// SetEnrichCollectionCeiling sets the operator's limit on the bytes enrichment
// may archive in one collection. A collection cannot raise or remove it.
func SetEnrichCollectionCeiling(n int64) {
	if n < 1 {
		n = DefaultEnrichCollectionCeiling
	}
	enrichCollectionCeiling.Store(n)
}

// EnrichCollectionCeiling returns the limit in force.
func EnrichCollectionCeiling() int64 {
	if n := enrichCollectionCeiling.Load(); n > 0 {
		return n
	}
	return DefaultEnrichCollectionCeiling
}

// DefaultEnrichInstanceCeiling bounds the bytes enrichment may archive across
// every collection when the operator sets no other limit.
const DefaultEnrichInstanceCeiling int64 = 200 << 30

var enrichInstanceCeiling atomic.Int64

// SetEnrichInstanceCeiling sets the operator's limit on the bytes enrichment
// may archive across every collection. Creating collections cannot raise it.
func SetEnrichInstanceCeiling(n int64) {
	if n < 1 {
		n = DefaultEnrichInstanceCeiling
	}
	enrichInstanceCeiling.Store(n)
}

// EnrichInstanceCeiling returns the limit in force.
func EnrichInstanceCeiling() int64 {
	if n := enrichInstanceCeiling.Load(); n > 0 {
		return n
	}
	return DefaultEnrichInstanceCeiling
}

// archived sums the files enrichment added that are still attached, in one
// collection or, with no collection, in all of them.
func (r *EnrichRepository) archived(ctx context.Context, gid *uuid.UUID) (int64, error) {
	var rows []struct {
		Sum sql.NullInt64 `json:"sum"`
	}
	q := r.db.Attachment.Query().Where(func(s *entsql.Selector) {
		h := entsql.Table(itemhistory.Table)
		added := []*entsql.Predicate{
			entsql.EQ(h.C(itemhistory.FieldKind), HistoryAttachmentAdded),
			entsql.EQ(h.C(itemhistory.FieldActorKind), ActorEnrichment),
			entsql.EQ(h.C(itemhistory.FieldImported), false),
		}
		if gid != nil {
			added = append(added, entsql.EQ(h.C(itemhistory.FieldGroupID), *gid))
		}
		s.Where(entsql.In(s.C(attachment.FieldID), entsql.Select(h.C(itemhistory.FieldRefID)).From(h).Where(entsql.And(added...))))
	})
	if gid != nil {
		q = q.Where(attachment.HasEntityWith(entity.HasGroupWith(group.ID(*gid))))
	}
	if err := q.Aggregate(ent.Sum(attachment.FieldSize)).Scan(ctx, &rows); err != nil {
		return 0, err
	}
	if len(rows) > 0 && rows[0].Sum.Valid {
		return rows[0].Sum.Int64, nil
	}
	return 0, nil
}

// ArchivedLeft returns how many more bytes enrichment may archive in the
// collection: the smaller of what its own ceiling and the instance's leave.
func (r *EnrichRepository) ArchivedLeft(ctx context.Context, gid uuid.UUID) (int64, error) {
	own, err := r.archived(ctx, &gid)
	if err != nil {
		return 0, err
	}
	all, err := r.archived(ctx, nil)
	if err != nil {
		return 0, err
	}
	return max(min(EnrichCollectionCeiling()-own, EnrichInstanceCeiling()-all), 0), nil
}

// ArchivedLeft is ArchivedLeft inside the write transaction.
func (w *EnrichWrite) ArchivedLeft() (int64, error) {
	return NewEnrichRepository(w.tx.Client()).ArchivedLeft(w.ctx, w.run.GroupID)
}
