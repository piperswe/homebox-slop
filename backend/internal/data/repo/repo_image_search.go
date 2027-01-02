package repo

import (
	"context"
	"errors"
	"io"
	"sort"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentref"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"
)

var ErrImageSearchDisabled = errors.New("experimental image search is disabled")
var ErrImageSearchBusy = errors.New("visual search is busy; try again shortly")

const maxVisualCandidates = 4096

func (r *EntityRepository) scopedSearch(ctx context.Context, gid uuid.UUID) *EntityRepository {
	if e, ok := r.search.(*search.EmbeddingEngine); ok {
		child := e.ForGroup(ctx, gid)
		if e != child {
			scoped := *r
			scoped.search = child
			return &scoped
		}
	}
	return r
}

// GroupImageSearchEnabled resolves the member capability without inference.
func (r *EntityRepository) GroupImageSearchEnabled(ctx context.Context, gid uuid.UUID) bool {
	return r.scopedSearch(ctx, gid).ImageSearchEnabled()
}

func (r *EntityRepository) ImageSearchEnabled() bool {
	e, ok := r.search.(*search.EmbeddingEngine)
	return ok && e.ImageSearchEnabled()
}

// rankImages receives the already group- and filter-scoped query. No remote
// URLs are followed, only authenticated local attachment storage is read.
func (r *EntityRepository) rankImages(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, data []byte) ([]uuid.UUID, error) {
	r = r.scopedSearch(ctx, gid)
	if !r.ImageSearchEnabled() {
		return nil, ErrImageSearchDisabled
	}
	engine := r.search.(*search.EmbeddingEngine)
	release, ok := engine.TryBeginImageSearch(gid)
	if !ok {
		return nil, ErrImageSearchBusy
	}
	defer release()
	searchCtx, cancel := context.WithTimeout(ctx, engine.ImageQueryBudget())
	defer cancel()
	// Reserve part of the budget for ranking even if the query model stalls.
	queryCtx, queryCancel := context.WithTimeout(searchCtx, engine.ImageQueryBudget()/2)
	qvec, local, err := engine.ImageQueryVector(queryCtx, data)
	queryCancel()
	if !engine.Managed() && errors.Is(err, context.DeadlineExceeded) && searchCtx.Err() == nil {
		qvec, err = (embed.LocalImageProvider{}).EmbedImage(searchCtx, data)
		local = true
	}
	if err != nil {
		return nil, err
	}
	ids, err := r.rankPhotoVectors(searchCtx, gid, qb, qvec, local, .5, nil)
	if !engine.Managed() && !local && errors.Is(err, embed.ErrImageProvider) {
		// Recompute in fallback space, never mix incompatible scores.
		qvec, err = (embed.LocalImageProvider{}).EmbedImage(searchCtx, data)
		if err == nil {
			local = true
			ids, err = r.rankPhotoVectors(searchCtx, gid, qb, qvec, local, .5, nil)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && len(qvec) > 0 {
		// Retain only the query vector, never the uploaded photo, for the
		// single group-scoped bounded background cache fill.
		warmQB := qb.Clone()
		engine.WarmPhotoIndex(func(warmCtx context.Context) {
			_, _ = r.scanPhotoVectors(warmCtx, gid, warmQB, nil, local, .5, nil, true)
		})
		return ids, nil
	}
	return ids, err
}

// rankTextPhotos uses the learned encoder's text tower. A handcrafted or
// unavailable encoder cannot produce a compatible query; ordinary text search
// remains available. The repository passes the same filtered entity query as
// conventional search, so photos from other tenants or excluded items cannot
// consume the result cap.
func (r *EntityRepository) rankTextPhotos(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, text string, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
	r = r.scopedSearch(ctx, gid)
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok || !engine.CrossModalEnabled() {
		return search.PhotoRankings{}, nil
	}
	release, ok := engine.TryBeginImageSearch(gid)
	if !ok {
		return search.PhotoRankings{}, nil
	}
	defer release()
	qvec, err := engine.ImageTextQueryVector(ctx, gid, text)
	if err != nil {
		return search.PhotoRankings{}, err
	}
	if engine.Robust() {
		return r.rankGroundedTextPhotos(ctx, gid, qb, qvec, identities)
	}
	out := search.PhotoRankings{}
	if engine.IndependentPhotoEnabled() {
		out.Independent, err = r.rankPhotoVectors(ctx, gid, qb, qvec, false, engine.ImageTextMinScore(), nil)
		if errors.Is(err, context.DeadlineExceeded) {
			warmQB := qb.Clone()
			engine.WarmPhotoIndex(func(warmCtx context.Context) {
				_, _ = r.scanPhotoVectors(warmCtx, gid, warmQB, nil, false, engine.ImageTextMinScore(), nil, true)
			})
		}
	}
	if !engine.JointEnabled() || ctx.Err() != nil || err != nil {
		return out, err
	}
	out.Joint, err = r.rankPhotoVectors(ctx, gid, qb, qvec, false, engine.ImageTextMinScore(), identities)
	if errors.Is(err, context.DeadlineExceeded) {
		warmQB := qb.Clone()
		engine.WarmPhotoIndex(func(warmCtx context.Context) {
			_, _ = r.scanPhotoVectors(warmCtx, gid, warmQB, nil, false, engine.ImageTextMinScore(), identities, true)
		})
	}
	// Unsupported joint modality leaves independent photo ranking intact.
	return out, err
}

func (r *EntityRepository) rankPhotoVectors(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, local bool, minScore float32, identities map[uuid.UUID]string) ([]uuid.UUID, error) {
	return r.scanPhotoVectors(ctx, gid, qb, qvec, local, minScore, identities, false)
}

type photoVectorScan struct {
	engine     *search.EmbeddingEngine
	bucket     *blob.Bucket
	repo       *EntityRepository
	gid        uuid.UUID
	query      []float32
	local      bool
	identities map[uuid.UUID]string
}

type photoVectorJob struct {
	id     uuid.UUID
	paths  []attachmentref.PhotoPaths
	budget int
}

type photoVectorResult struct {
	id        uuid.UUID
	score     float32
	processed int
	err       error
}

func (r *EntityRepository) scanPhotoVectors(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, local bool, minScore float32, identities map[uuid.UUID]string, warm bool) ([]uuid.UUID, error) {
	engine := r.search.(*search.EmbeddingEngine)
	rows, err := qb.Clone().Where(entity.HasAttachmentsWith(attachment.TypeEQ(attachment.TypePhoto))).Order(ent.Asc("id")).Limit(maxVisualCandidates).WithAttachments(func(aq *ent.AttachmentQuery) {
		aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Asc("id")).Limit(maxVisualCandidates).WithThumbnail(WithThumbnailRelationships)
	}).All(ctx)
	if err != nil {
		return nil, err
	}
	bucket, err := blob.OpenBucket(ctx, r.attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()
	scan := photoVectorScan{engine: engine, bucket: bucket, repo: r, gid: gid, query: qvec, local: local, identities: identities}
	r.filterReceiptPhotos(ctx, gid, rows)
	scores, scanErr := scan.run(ctx, rows, minScore, warm)
	if errors.Is(scanErr, embed.ErrImageProvider) {
		return nil, scanErr
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score != scores[j].score {
			return scores[i].score > scores[j].score
		}
		return scores[i].id.String() < scores[j].id.String()
	})
	ids := make([]uuid.UUID, 0, min(len(scores), 1000))
	for _, result := range scores[:min(len(scores), 1000)] {
		ids = append(ids, result.id)
	}
	return ids, scanErr
}

func (s photoVectorScan) run(ctx context.Context, rows []*ent.Entity, minScore float32, warm bool) ([]photoVectorResult, error) {
	var scores []photoVectorResult
	var scanErr error
	concurrency, waveSize := 1, 1
	if warm {
		concurrency = s.engine.PhotoIndexConcurrency(s.local)
		waveSize = 4 * concurrency
	}
	remaining := maxVisualCandidates
	for len(rows) != 0 && remaining > 0 && scanErr == nil && ctx.Err() == nil {
		jobs, consumed := s.planJobs(rows, remaining, waveSize)
		rows = rows[consumed:]
		search.RunIndexJobs(ctx, concurrency, len(jobs), func(i int) photoVectorResult {
			return s.fillEntity(ctx, jobs[i], warm)
		}, func(result photoVectorResult) bool {
			remaining -= result.processed
			if result.err != nil {
				scanErr = result.err
				return false
			}
			if !warm && result.score >= minScore {
				scores = append(scores, result)
			}
			return true
		})
	}
	if scanErr == nil {
		scanErr = ctx.Err()
	}
	return scores, scanErr
}

// Let earlier jobs finish before assigning the last job its exact budget.
func (s photoVectorScan) planJobs(rows []*ent.Entity, budget, waveSize int) ([]photoVectorJob, int) {
	jobs := make([]photoVectorJob, 0, waveSize)
	consumed := 0
	for _, row := range rows {
		paths := photoVectorPaths(s.gid, row)
		cost := len(paths)
		if len(jobs) > 0 && cost > budget {
			break
		}
		consumed++
		if cost == 0 {
			continue
		}
		jobs = append(jobs, photoVectorJob{id: row.ID, paths: paths, budget: min(cost, budget)})
		budget -= cost
		if len(jobs) == waveSize || budget <= 0 {
			break
		}
	}
	return jobs, consumed
}

func photoVectorPaths(gid uuid.UUID, row *ent.Entity) []attachmentref.PhotoPaths {
	var paths []attachmentref.PhotoPaths
	for _, original := range row.Edges.Attachments {
		if pair, ok := attachmentref.PathsForPhoto(gid, original); ok {
			paths = append(paths, pair)
		}
	}
	return paths
}

// readSearchPhoto uses the original when its thumbnail cannot be read or decoded.
// The provider is called only after this storage decision.
func readSearchPhoto(ctx context.Context, paths attachmentref.PhotoPaths, read func(string) ([]byte, error)) ([]byte, error) {
	data, err := read(paths.Primary)
	if cancel := ctx.Err(); cancel != nil {
		return nil, cancel
	}
	if paths.Fallback == "" || (err != nil && gcerrors.Code(err) != gcerrors.NotFound) {
		return data, err
	}
	if err == nil && embed.CheckPhoto(data) == nil {
		return data, nil
	}
	return read(paths.Fallback)
}

func (s photoVectorScan) fillEntity(ctx context.Context, job photoVectorJob, warm bool) photoVectorResult {
	result := photoVectorResult{id: job.id, score: -1}
	for _, path := range job.paths[:min(len(job.paths), job.budget)] {
		result.processed++
		vectors, err := s.fillPhoto(ctx, job.id, path)
		if ctx.Err() != nil {
			result.err = ctx.Err()
			return result
		}
		if photoScanFailed(err, warm) {
			result.err = err
			return result
		}
		if err == nil && !warm {
			result.score = max(result.score, embed.BestRegionScore(s.query, vectors))
		}
	}
	return result
}

func photoScanFailed(err error, warm bool) bool {
	if warm && embed.IsRateLimited(err) {
		return true
	}
	if warm && (errors.Is(err, context.DeadlineExceeded) || embed.InferenceSuppressed(err)) {
		return false
	}
	return errors.Is(err, embed.ErrImageProvider)
}

func (s photoVectorScan) fillPhoto(ctx context.Context, id uuid.UUID, paths attachmentref.PhotoPaths) ([][]float32, error) {
	read := func(path string) ([]byte, error) {
		reader, err := s.bucket.NewReader(ctx, s.repo.attachments.GetFullPath(path), nil)
		if err != nil {
			return nil, err
		}
		defer func() { _ = reader.Close() }()
		return io.ReadAll(io.LimitReader(reader, embed.MaxImageBytes+1))
	}
	load := func() ([]byte, error) { return readSearchPhoto(ctx, paths, read) }
	if s.identities != nil {
		return s.engine.JointDocumentVectors(ctx, s.gid, paths.Primary, s.identities[id], load)
	}
	return s.engine.ImageDocumentVectors(ctx, s.gid, paths.Primary, s.local, load)
}
