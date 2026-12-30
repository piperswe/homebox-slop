package repo

import (
	"context"
	"errors"
	"io"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentref"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"
)

// The robust strategy scores a complete, filter-scoped grounded index or uses
// no visual modality at all. It never exposes a UUID-order-dependent prefix
// of an incomplete scan. Index construction remains bounded/background.
func (r *EntityRepository) rankGroundedTextPhotos(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
	engine := r.search.(*search.EmbeddingEngine)
	eligible := make([]uuid.UUID, 0, len(identities))
	for id := range identities {
		eligible = append(eligible, id)
	}
	if len(eligible) == 0 {
		return search.PhotoRankings{}, nil
	}
	qb = qb.Clone().Where(entity.IDIn(eligible...))
	scores, err := r.groundedPhotoScores(ctx, gid, qb, qvec, identities, false)
	if err != nil {
		if errors.Is(err, search.ErrGroundedIndexIncomplete) || errors.Is(err, context.DeadlineExceeded) {
			warmQB := qb.Clone()
			engine.WarmPhotoIndex(func(warmCtx context.Context) {
				_, warmErr := r.groundedPhotoScores(warmCtx, gid, warmQB, qvec, identities, true)
				if warmErr != nil {
					log.Debug().Err(warmErr).Msg("grounded photo index warmup incomplete")
				} else {
					log.Debug().Msg("grounded photo index warmup complete")
				}
			})
		}
		log.Debug().Err(err).Msg("grounded photo search degraded to text")
		return search.PhotoRankings{}, err
	}
	ids := make([]uuid.UUID, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if scores[ids[i]] != scores[ids[j]] {
			return scores[ids[i]] > scores[ids[j]]
		}
		return ids[i].String() < ids[j].String()
	})
	if engine.JointEnabled() {
		return search.PhotoRankings{Joint: ids, JointScores: scores}, nil
	}
	return search.PhotoRankings{Independent: ids, IndependentScores: scores}, nil
}

const maxConsecutivePhotoFailures = 5

// IndexGroupPhotos populates grounded_photo_vectors for all active,
// non-location entities in gid, matching the population reported by Progress.
// The caller (EmbeddingEngine's photo worker) owns imageSlots and supplies a
// background inference context.
func (r *EntityRepository) IndexGroupPhotos(ctx context.Context, gid uuid.UUID) error {
	r = r.scopedSearch(ctx, gid)
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok || !engine.Robust() || !engine.CrossModalEnabled() {
		return nil
	}
	identities, err := engine.GroundedIdentities(ctx, gid)
	if err != nil {
		return err
	}
	if len(identities) == 0 {
		return nil
	}
	qb := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Archived(false),
			entity.Not(entity.HasEntityTypeWith(entitytype.IsLocation(true))),
		)
	_, err = r.groundedPhotoScores(ctx, gid, qb, nil, identities, true)
	return err
}

func (r *EntityRepository) groundedPhotoScores(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, identities map[uuid.UUID]string, prepare bool) (map[uuid.UUID]float64, error) {
	engine := r.search.(*search.EmbeddingEngine)
	// The limit is explicit: if a very large group exceeds it, fail the visual
	// stage rather than silently treating one UUID-sorted prefix as the index.
	rows, err := qb.Clone().Where(entity.HasAttachmentsWith(attachment.TypeEQ(attachment.TypePhoto))).Order(ent.Asc("id")).Limit(maxVisualCandidates + 1).WithAttachments(func(aq *ent.AttachmentQuery) {
		aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc("primary"), ent.Asc("id")).WithThumbnail(WithThumbnailRelationships)
	}).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > maxVisualCandidates {
		return nil, fmtIndexTooLarge()
	}
	var bucket *blob.Bucket
	if prepare {
		bucket, err = blob.OpenBucket(ctx, r.attachments.GetConnString())
		if err != nil {
			return nil, err
		}
		defer func() { _ = bucket.Close() }()
	}
	r.filterReceiptPhotos(ctx, gid, rows)
	jobs, err := groundedPhotoJobs(gid, rows)
	if err != nil {
		return nil, err
	}
	if prepare {
		// Skip entities created between GroundedIdentities and the query above
		// so we do not persist empty no-signal rows for missing identities.
		filtered := jobs[:0]
		for _, job := range jobs {
			if identities[job.entity] != "" {
				filtered = append(filtered, job)
			}
		}
		jobs = filtered
	}
	concurrency := 1
	if prepare {
		concurrency = engine.PhotoIndexConcurrency(false)
	}
	scores := make(map[uuid.UUID]float64)
	var scanErr error
	consecutiveFailures := 0
	processed := 0
	engine.ReportIndexBatch(ctx, true, 0, len(jobs))
	search.RunIndexJobs(ctx, concurrency, len(jobs), func(i int) groundedPhotoResult {
		job := jobs[i]
		read := func(path string) ([]byte, error) {
			if !prepare {
				return nil, search.ErrGroundedIndexIncomplete
			}
			reader, err := bucket.NewReader(ctx, r.attachments.GetFullPath(path), nil)
			if err != nil {
				if gcerrors.Code(err) == gcerrors.NotFound {
					return nil, nil
				}
				return nil, err
			}
			defer func() { _ = reader.Close() }()
			return io.ReadAll(io.LimitReader(reader, embed.MaxImageBytes+1))
		}
		load := func() ([]byte, error) { return readSearchPhoto(ctx, job.paths, read) }
		v, err := engine.GroundedPhotoVector(ctx, gid, job.entity, job.attachment, job.paths.Primary, identities[job.entity], prepare, load)
		return groundedPhotoResult{entity: job.entity, vector: v, err: err}
	}, func(result groundedPhotoResult) bool {
		if result.err != nil {
			if scanErr == nil || embed.RetryAt(result.err).After(embed.RetryAt(scanErr)) {
				scanErr = result.err
			}
			if !prepare {
				return false
			}
			if embed.IsRateLimited(result.err) && embed.RetryAt(result.err).After(time.Now()) {
				return false
			}
			consecutiveFailures++
			return consecutiveFailures < maxConsecutivePhotoFailures
		}
		consecutiveFailures = 0
		processed++
		engine.ReportIndexBatch(ctx, true, processed, len(jobs))
		if qvec != nil && len(result.vector) != 0 {
			if score, err := embed.Dot(qvec, result.vector); err == nil && score >= engine.ImageTextMinScore() {
				if old, ok := scores[result.entity]; !ok || float64(score) > old {
					scores[result.entity] = float64(score)
				}
			}
		}
		return true
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scanErr != nil {
		return nil, scanErr
	}
	return scores, nil
}

type groundedPhotoJob struct {
	entity, attachment uuid.UUID
	paths              attachmentref.PhotoPaths
}

type groundedPhotoResult struct {
	entity uuid.UUID
	vector []float32
	err    error
}

func groundedPhotoJobs(gid uuid.UUID, rows []*ent.Entity) ([]groundedPhotoJob, error) {
	var jobs []groundedPhotoJob
	for _, row := range rows {
		// Use primary plus at most two identity-grounded alternate views.
		collected := 0
		for _, original := range row.Edges.Attachments {
			paths, ok := attachmentref.PathsForPhoto(gid, original)
			if !ok {
				continue
			}
			if len(jobs) == maxVisualCandidates {
				return nil, fmtIndexTooLarge()
			}
			jobs = append(jobs, groundedPhotoJob{row.ID, original.ID, paths})
			collected++
			if collected == 3 {
				break
			}
		}
	}
	return jobs, nil
}

func fmtIndexTooLarge() error {
	return search.ErrGroundedIndexTooLarge
}

// DecisionPhotos checks item ownership even for text-only requests. For vision
// it uses the same eligible attachments, ordering and fallback as grounded search.
func (r *EntityRepository) DecisionPhotos(ctx context.Context, gid, id uuid.UUID, vision bool) ([][]byte, error) {
	q := r.db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)))
	if vision {
		q.WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc("primary"), ent.Asc("id")).WithThumbnail(WithThumbnailRelationships)
		})
	}
	row, err := q.Only(ctx)
	if err != nil || !vision {
		return nil, err
	}
	r.filterReceiptPhotos(ctx, gid, []*ent.Entity{row})
	jobs, err := groundedPhotoJobs(gid, []*ent.Entity{row})
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	bucket, err := blob.OpenBucket(ctx, r.attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()
	var photos [][]byte
	for _, job := range jobs {
		raw, err := readSearchPhoto(ctx, job.paths, func(path string) ([]byte, error) {
			reader, err := bucket.NewReader(ctx, r.attachments.GetFullPath(path), nil)
			if err != nil {
				return nil, err
			}
			defer func() { _ = reader.Close() }()
			return io.ReadAll(io.LimitReader(reader, embed.MaxImageBytes+1))
		})
		if err != nil {
			return nil, err
		}
		photo, err := embed.DecisionPhoto(raw)
		if err != nil {
			return nil, err
		}
		photos = append(photos, photo)
	}
	return photos, nil
}
