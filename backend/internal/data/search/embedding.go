package search

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/data/searchfold"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

const (
	embeddingTable       = "entity_embeddings"
	embeddingDocFormat   = "v1"
	embeddingQueryCache  = 256
	embeddingFallbackCap = 1000
)

// Backoff and debounce durations. Variables so tests can shorten them.
var (
	embeddingReindexDebounce = 2 * time.Second
	photoReindexDebounce     = 30 * time.Second
	embeddingMinBackoff      = 15 * time.Second
	embeddingMaxBackoff      = 5 * time.Minute
	photoMaxBackoff          = time.Hour
)

type cachedVector struct {
	id     uuid.UUID
	vector []float32
}

type cachedGroup struct {
	stamp   vectorStamp
	loaded  bool
	ready   bool
	gen     uint64
	vectors []cachedVector
	byID    map[uuid.UUID][]float32
}

// EmbeddingEngine implements Engine, Faceter, and Ranker using dense vector
// embeddings stored in entity_embeddings (SQLite BLOB / PostgreSQL BYTEA) with
// resilient DatabaseEngine fallback.
type EmbeddingEngine struct {
	scopedMu            sync.Mutex
	scopedEngines       []scopedEngine
	managed             *managedEngine
	runtime             *ai.Runtime
	settings            config.EmbeddingConf
	provider            embed.Provider
	inference           *embed.InferenceLimits
	indexConcurrency    int
	indexWrites         chan struct{}
	textIndexPass       chan struct{}
	db                  *ent.Client
	dialect             string
	fallback            *DatabaseEngine
	maxHits             int
	minScore            float64
	hybrid              bool
	experimental        bool
	recommended         bool
	robust              bool
	groundedFingerprint string
	robustReranker      *rerankClient
	lexicalWeight       float64
	semanticWeight      float64
	identityWeight      float64
	rerankWeight        float64
	imageSearch         bool
	imageJoint          bool
	imageJointWeight    float64
	imageCrossModal     bool
	imageSemanticWeight float64
	imageTextMinScore   float64
	imageProvider       embed.ImageProvider
	imageCacheMu        sync.Mutex
	imageFlights        map[string]*imageFlight
	imageSlots          chan struct{}
	imageRateMu         sync.Mutex
	imageGlobalRate     imageTokenBucket
	imageGroupRates     map[uuid.UUID]imageTokenBucket
	imageWarmMu         sync.Mutex
	imageWarmActive     bool
	imageWarmLast       time.Time
	closed              bool
	imageCacheBytes     int
	imageCache          map[string][][]float32
	imageRegions        bool
	imageMaxRegions     int
	regionProvider      embed.RegionProvider
	queryTimeout        time.Duration
	indexTimeout        time.Duration
	circuitCooldown     time.Duration

	// In-memory vector cache per group, guarded by cacheMu.
	cacheMu sync.RWMutex
	cache   map[uuid.UUID]*cachedGroup

	// Query embedding LRU cache, guarded by qcacheMu.
	qcacheMu      sync.Mutex
	qcache        *queryLRUCache
	visualQueries visualQueryCache
	collections   *collectionCache

	// Circuit breaker state, guarded by cbMu.
	cbMu         sync.Mutex
	cbOpenUntil  time.Time
	cbLoggedOpen bool
	cbGen        uint64

	// Serialized background index worker state.
	startWorker        bool
	textWorker         *indexWorkerState
	photoWorker        *indexWorkerState
	textInitialDone    chan struct{}
	textInitialOnce    sync.Once
	photoWorkerStarted bool
	photoIndexer       func(context.Context, uuid.UUID) error
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 sync.WaitGroup
}

type groupRetryState struct {
	backoff     time.Duration
	nextRetryAt time.Time
}

type indexWorkerState struct {
	debounce       time.Duration
	maxBackoff     time.Duration
	mu             sync.Mutex
	pendingAll     bool
	fullPass       bool
	claimedGroups  map[uuid.UUID]struct{}
	status         map[uuid.UUID]indexGroupStatus
	pendingGroups  map[uuid.UUID]struct{}
	groupRetries   map[uuid.UUID]groupRetryState
	tooLargeLogged map[uuid.UUID]struct{}
	globalRetryAt  time.Time
	globalBackoff  time.Duration
	wakeCh         chan struct{}
}

func newIndexWorkerState(debounce, maxBackoff time.Duration) *indexWorkerState {
	return &indexWorkerState{
		debounce:       debounce,
		maxBackoff:     maxBackoff,
		pendingGroups:  map[uuid.UUID]struct{}{},
		status:         map[uuid.UUID]indexGroupStatus{},
		claimedGroups:  map[uuid.UUID]struct{}{},
		groupRetries:   map[uuid.UUID]groupRetryState{},
		tooLargeLogged: map[uuid.UUID]struct{}{},
		globalBackoff:  embeddingMinBackoff,
		wakeCh:         make(chan struct{}, 1),
	}
}

func (w *indexWorkerState) signal() {
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

func (w *indexWorkerState) schedule(gid uuid.UUID) {
	now := time.Now()
	w.mu.Lock()
	delete(w.tooLargeLogged, gid)
	w.pendingGroups[gid] = struct{}{}
	// Pull a failing group's backoff forward on new mutations so later uploads
	// or edits are not delayed up to maxBackoff by an unrelated bad entry.
	if r, ok := w.groupRetries[gid]; ok {
		capAt := now.Add(embeddingMinBackoff)
		if r.nextRetryAt.After(capAt) {
			r.nextRetryAt = capAt
			w.groupRetries[gid] = r
		}
	}
	w.mu.Unlock()
	w.signal()
}

type indexAllResult struct {
	enumFailed  bool
	rateLimited bool
	err         error
	failed      []groupFailure
	unreached   []uuid.UUID
}

type groupFailure struct {
	gid uuid.UUID
	err error
}

// NewEmbeddingEngine constructs an EmbeddingEngine using cfg, starts a single
// serialized background index worker, and subscribes to entity/tag mutations.
// Initial indexing failures log a warning and fall back to DatabaseEngine with
// automatic backoff retry.
// InferenceLimits lets capture share provider quota and backoff with indexing.
func (e *EmbeddingEngine) InferenceLimits() *embed.InferenceLimits { return e.inference }

// NewEmbeddingEngine starts the shared search workers after installing admission limits.
func NewEmbeddingEngine(cfg config.EmbeddingConf, db *ent.Client, bus *eventbus.EventBus, managed ...*ai.Runtime) (*EmbeddingEngine, error) {
	prov, err := embed.NewProvider(cfg)
	if err != nil {
		return nil, err
	}
	return newEmbeddingEngineWithProvider(prov, cfg, db, bus, true, managed...), nil
}

func newEmbeddingEngineWithProvider(prov embed.Provider, cfg config.EmbeddingConf, db *ent.Client, bus *eventbus.EventBus, startWorker bool, managed ...*ai.Runtime) *EmbeddingEngine {
	minScore := cfg.MinScore
	if minScore < 0 {
		minScore = prov.DefaultMinScore()
	}
	maxHits := cfg.MaxHits
	if maxHits <= 0 {
		maxHits = embeddingFallbackCap
	}
	queryTimeout := cfg.QueryTimeout
	if queryTimeout <= 0 {
		queryTimeout = 2 * time.Second
	}
	indexTimeout := cfg.IndexTimeout
	if indexTimeout <= 0 {
		indexTimeout = 30 * time.Second
	}
	cooldown := cfg.CircuitCooldown
	if cooldown < 0 {
		cooldown = 0
	}

	concurrency := cfg.IndexConcurrency
	if concurrency <= 0 {
		concurrency = 4
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &EmbeddingEngine{
		provider:            prov,
		inference:           embed.NewInferenceLimits(concurrency),
		indexConcurrency:    concurrency,
		indexWrites:         make(chan struct{}, 1),
		textIndexPass:       make(chan struct{}, 1),
		db:                  db,
		dialect:             db.Dialect(),
		fallback:            NewDatabaseEngine(db),
		maxHits:             maxHits,
		minScore:            minScore,
		hybrid:              cfg.Hybrid,
		experimental:        cfg.Experimental,
		recommended:         cfg.RecommendedSearch(),
		robust:              cfg.RobustSearch(),
		groundedFingerprint: groundedConfigFingerprint(cfg),
		robustReranker:      newRerankClient(cfg),
		lexicalWeight:       cfg.LexicalWeight,
		semanticWeight:      cfg.SemanticWeight,
		identityWeight:      cfg.IdentityWeight,
		rerankWeight:        cfg.RerankWeight,
		imageSearch:         cfg.ImageSearch,
		imageCrossModal:     cfg.ImageCrossModal,
		imageJoint:          cfg.ImageJoint, imageJointWeight: cfg.ImageJointWeight,
		imageSemanticWeight: cfg.ImageSemanticWeight,
		imageTextMinScore:   cfg.ImageTextMinScore,
		queryTimeout:        queryTimeout,
		indexTimeout:        indexTimeout,
		circuitCooldown:     cooldown,
		cache:               map[uuid.UUID]*cachedGroup{},
		qcache:              newQueryLRUCache(embeddingQueryCache),
		collections:         &collectionCache{},
		startWorker:         startWorker,
		textWorker:          newIndexWorkerState(embeddingReindexDebounce, embeddingMaxBackoff),
		photoWorker:         newIndexWorkerState(photoReindexDebounce, photoMaxBackoff),
		textInitialDone:     make(chan struct{}),
		ctx:                 ctx,
		cancel:              cancel,
	}

	e.settings = cfg
	if len(managed) > 0 && managed[0] != nil {
		e.inference = managed[0].Limits()
		e.runtime = managed[0]
		if e.imageSlots == nil {
			e.imageSlots = make(chan struct{}, 4)
		}
		if e.imageGroupRates == nil {
			e.imageGroupRates = map[uuid.UUID]imageTokenBucket{}
		}
	}
	if cfg.ImageSearch {
		e.imageProvider = embed.LocalImageProvider{}
		switch {
		case cfg.ImageProvider == config.WorkersAIProvider:
			if provider := embed.NewWorkersAIImageProvider(cfg); provider != nil {
				e.imageProvider = provider
				e.imageJoint = cfg.ImageCrossModal
			}
		case cfg.ImageEndpoint != "":
			e.imageProvider = embed.NewHTTPImageProvider(cfg)
		case cfg.GeminiEnabled():
			e.imageProvider = embed.NewGeminiImageProvider(cfg)
			e.imageJoint = cfg.ImageCrossModal
			// The measured strategy uses the joint signal, not an extra independent photo vote.
			e.imageSemanticWeight = 0
		}
		e.imageCache = map[string][][]float32{}
		e.imageFlights = map[string]*imageFlight{}
		e.imageSlots = make(chan struct{}, 4)
		e.imageGroupRates = map[uuid.UUID]imageTokenBucket{}
		e.imageRegions = cfg.ImageRegions
		e.imageMaxRegions = cfg.ImageMaxRegions
		if cfg.ImageRegionProvider == config.WorkersAIProvider {
			if provider := embed.NewWorkersAIRegionProvider(cfg); provider != nil {
				e.regionProvider = provider
			}
		} else if cfg.ImageRegionEndpoint != "" {
			e.regionProvider = embed.NewHTTPRegionProvider(cfg)
		}
	}

	if bus != nil {
		onMutation := func(data any) {
			if event, ok := data.(eventbus.GroupMutationEvent); ok {
				e.scheduleGroup(event.GID)
			}
		}
		bus.Subscribe(eventbus.EventEntityMutation, onMutation)
		bus.Subscribe(eventbus.EventTagMutation, onMutation)
		bus.Subscribe(eventbus.EventAttachmentMutation, func(data any) {
			if event, ok := data.(eventbus.GroupMutationEvent); ok {
				e.schedulePhotoGroup(event.GID)
			}
		})
	}

	if startWorker {
		e.textWorker.pendingAll = true
		e.wg.Add(1)
		go e.runIndexLoop(
			e.textWorker,
			nil,
			func() { e.textInitialOnce.Do(func() { close(e.textInitialDone) }) },
			func(ctx context.Context) indexAllResult { return e.reindexAllDetailed(ctx, e.textWorker) },
			e.ReindexGroup,
			"embedding search",
		)
	} else {
		e.textInitialOnce.Do(func() { close(e.textInitialDone) })
	}

	return e
}

// SetPhotoIndexer registers the repository callback used by the continuous
// grounded photo indexing worker. Registration does not start the worker; call
// StartPhotoWorker after startup storage migrations complete.
func (e *EmbeddingEngine) SetPhotoIndexer(fn func(context.Context, uuid.UUID) error) {
	e.imageWarmMu.Lock()
	defer e.imageWarmMu.Unlock()
	e.photoIndexer = fn
}

// StartPhotoWorker starts the continuous grounded photo indexing worker once.
// It is a no-op if Close has been called, the worker is already running, no
// photo indexer is registered, or grounded visual search is disabled.
func (e *EmbeddingEngine) StartPhotoWorker() {
	e.imageWarmMu.Lock()
	defer e.imageWarmMu.Unlock()
	if e.closed || e.photoWorkerStarted || e.photoIndexer == nil || (!e.robust || !e.CrossModalEnabled()) && e.runtime == nil {
		return
	}
	if e.runtime != nil {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); e.runtime.RunBuilds(e.ctx, e.buildGeneration) }()
	}
	e.photoWorkerStarted = true
	e.photoWorker.mu.Lock()
	e.photoWorker.pendingAll = true
	e.photoWorker.mu.Unlock()
	e.wg.Add(1)
	go e.runIndexLoop(
		e.photoWorker,
		e.textInitialDone,
		nil,
		func(ctx context.Context) indexAllResult { return e.reindexAllPhotosDetailed(ctx, e.photoWorker) },
		e.reindexGroupPhotos,
		"grounded photo indexing",
	)
}

// Close stops the background indexing worker and waits for it to exit.
func (e *EmbeddingEngine) Close() error {
	e.imageWarmMu.Lock()
	e.closed = true
	e.cancel()
	e.imageWarmMu.Unlock()
	e.wg.Wait()
	return nil
}

// --- Faceter delegation ------------------------------------------------------

func (e *EmbeddingEngine) SearchTags(ctx context.Context, gid uuid.UUID, query string) ([]TagFacet, error) {
	return e.fallback.SearchTags(ctx, gid, query)
}

func (e *EmbeddingEngine) FieldFacets(ctx context.Context, gid uuid.UUID) (map[string][]FieldFacet, error) {
	return e.fallback.FieldFacets(ctx, gid)
}

func (e *EmbeddingEngine) SearchFieldValues(ctx context.Context, gid uuid.UUID, field, query string) ([]FieldFacet, error) {
	return e.fallback.SearchFieldValues(ctx, gid, field, query)
}

// --- Engine & Ranker ---------------------------------------------------------

// Predicate implements Engine.
func (e *EmbeddingEngine) Predicate(ctx context.Context, gid uuid.UUID, query string) (predicate.Entity, error) {
	pred, _, err := e.Rank(ctx, gid, query)
	return pred, err
}

// Rank implements Ranker with Option A tiered ordering:
//  1. Exact matches (case- and accent-insensitive) on name, model_number, or serial_number.
//  2. Semantic vector hits (score >= minScore), descending cosine similarity.
//  3. Remaining keyword-only hits scored by cached vectors (unindexed last).
func (e *EmbeddingEngine) Rank(ctx context.Context, gid uuid.UUID, query string) (predicate.Entity, []uuid.UUID, error) {
	e = e.ForGroup(ctx, gid)
	if e.managed != nil && e.managed.text == nil && !e.experimental {
		pred, err := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, err
	}
	if e.experimental {
		return e.RankEligible(ctx, gid, query, nil)
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(Tokenize(trimmed)) == 0 {
		return nil, nil, nil
	}

	// If the group isn't ready yet or the circuit breaker is open, fall back cleanly.
	if e.isCircuitOpen() {
		pred, err := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, err
	}

	groupCache, err := e.loadGroupCache(ctx, gid)
	if err != nil {
		log.Warn().Err(err).Str("group_id", gid.String()).Msg("embedding search: failed loading vectors, falling back to database search")
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}
	if !groupCache.ready {
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}

	// A query naming one of the collection's product barcodes is answered by
	// exact and text search only; it never reaches the embedding provider.
	if private, err := privateQuery(ctx, e.db, gid, query); err != nil {
		return nil, nil, err
	} else if private {
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}

	qvec, err := e.embedQueryCached(ctx, trimmed)
	if err != nil {
		// Do not trip the shared circuit breaker on caller cancellation or deadline.
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil, nil, err
		}
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}

	vecIDs := e.scoreGroupVectors(groupCache, qvec)
	vectorPred := entity.IDIn(vecIDs...)

	if !e.hybrid {
		return vectorPred, vecIDs, nil
	}

	dbPred, err := e.fallback.Predicate(ctx, gid, query)
	if err != nil || dbPred == nil {
		return vectorPred, vecIDs, nil
	}

	combinedPred := entity.Or(vectorPred, dbPred)
	var exactIDs []uuid.UUID
	if exactPred := e.exactMatchPredicate(ctx, gid, trimmed); exactPred != nil {
		combinedPred = entity.Or(exactPred, combinedPred)
		exact, err := e.db.Entity.Query().Where(exactPred).
			Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).Limit(e.maxHits).IDs(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("embedding search: exact match lookup failed")
		} else {
			exactIDs = exact
		}
	}
	ranked := e.buildTieredRanking(ctx, gid, groupCache, qvec, exactIDs, vecIDs, dbPred)
	return combinedPred, ranked, nil
}

func (e *EmbeddingEngine) scoreGroupVectors(groupCache *cachedGroup, qvec []float32) []uuid.UUID {
	type scored struct {
		id    uuid.UUID
		score float32
	}
	vecHits := make([]scored, 0)
	for _, entry := range groupCache.vectors {
		score, err := embed.Dot(qvec, entry.vector)
		if err != nil {
			continue
		}
		if float64(score) >= e.minScore {
			vecHits = append(vecHits, scored{id: entry.id, score: score})
		}
	}
	sort.Slice(vecHits, func(i, j int) bool {
		if vecHits[i].score != vecHits[j].score {
			return vecHits[i].score > vecHits[j].score
		}
		return vecHits[i].id.String() < vecHits[j].id.String()
	})
	if len(vecHits) > e.maxHits {
		vecHits = vecHits[:e.maxHits]
	}

	vecIDs := make([]uuid.UUID, len(vecHits))
	for i, h := range vecHits {
		vecIDs[i] = h.id
	}
	return vecIDs
}

// buildTieredRanking implements Option A tiered ordering:
//  1. Exact matches on name, model_number, or serial_number.
//  2. Semantic vector hits sorted by descending cosine similarity.
//  3. Remaining keyword-only hits scored by cached vector similarity.
func (e *EmbeddingEngine) buildTieredRanking(ctx context.Context, gid uuid.UUID, groupCache *cachedGroup, qvec []float32, exactIDs, vecIDs []uuid.UUID, dbPred predicate.Entity) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(vecIDs)+len(exactIDs)+32)
	ranked := make([]uuid.UUID, 0, len(vecIDs)+len(exactIDs)+32)

	// Tier 1: exact (case/accent-insensitive) matches on name, model_number, or serial_number.
	for _, id := range exactIDs {
		seen[id] = struct{}{}
		ranked = append(ranked, id)
	}

	// Tier 2: semantic vector hits sorted by descending cosine similarity.
	for _, id := range vecIDs {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ranked = append(ranked, id)
		}
	}

	if len(ranked) >= e.maxHits {
		return ranked[:e.maxHits]
	}

	// Tier 3: score all eligible keyword-only candidates before applying maxHits.
	kwIDs, kwErr := e.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), dbPred).
		IDs(ctx)
	if kwErr == nil && len(kwIDs) > 0 {
		type kwScored struct {
			id     uuid.UUID
			hasVec bool
			score  float32
		}
		tier3 := make([]kwScored, 0, len(kwIDs))
		for _, id := range kwIDs {
			if _, ok := seen[id]; ok {
				continue
			}
			ks := kwScored{id: id}
			if vec, ok := groupCache.byID[id]; ok {
				if sc, dErr := embed.Dot(qvec, vec); dErr == nil {
					ks.hasVec = true
					ks.score = sc
				}
			}
			tier3 = append(tier3, ks)
		}
		sort.Slice(tier3, func(i, j int) bool {
			if tier3[i].hasVec != tier3[j].hasVec {
				return tier3[i].hasVec
			}
			if tier3[i].hasVec && tier3[i].score != tier3[j].score {
				return tier3[i].score > tier3[j].score
			}
			return tier3[i].id.String() < tier3[j].id.String()
		})
		for _, ks := range tier3 {
			ranked = append(ranked, ks.id)
		}
	}

	if len(ranked) > e.maxHits {
		ranked = ranked[:e.maxHits]
	}
	return ranked
}

func (e *EmbeddingEngine) exactMatchPredicate(ctx context.Context, gid uuid.UUID, query string) predicate.Entity {
	query = strings.TrimSpace(query)
	if strings.HasPrefix(query, `"`) {
		if tokens := Tokenize(query); len(tokens) == 1 {
			query = strings.TrimSpace(tokens[0])
		}
	}
	folded := textutils.Fold(query)
	if folded == "" {
		return nil
	}

	storedFolds := e.fallback.usesStoredFolds(ctx)
	eqFold := func(col string) func(*entsql.Selector) {
		return func(s *entsql.Selector) {
			if storedFolds {
				s.Where(entsql.P(func(b *entsql.Builder) {
					postgresFoldedText(b, s.C(searchfold.Column(col)))
					b.WriteString(" = ").Arg(folded)
				}))
				return
			}
			if e.dialect == dialect.Postgres {
				unaccent := e.fallback.unaccentAvailable(ctx)
				s.Where(entsql.P(func(b *entsql.Builder) {
					if unaccent {
						b.WriteString("LOWER(unaccent(").WriteString(s.C(col)).WriteString(")) = LOWER(unaccent(").Arg(query).WriteString("))")
					} else {
						b.WriteString("LOWER(").WriteString(s.C(col)).WriteString(") = LOWER(").Arg(query).WriteString(")")
					}
				}))
				return
			}
			s.Where(entsql.P(func(b *entsql.Builder) {
				b.WriteString("hb_fold(").WriteString(s.C(col)).WriteString(") = ").Arg(folded)
			}))
		}
	}

	return entity.And(
		entity.HasGroupWith(group.ID(gid)),
		entity.Or(
			predicate.Entity(eqFold(entity.FieldName)),
			predicate.Entity(eqFold(entity.FieldModelNumber)),
			predicate.Entity(eqFold(entity.FieldSerialNumber)),
		),
	)
}

// --- Indexing worker ---------------------------------------------------------

func (e *EmbeddingEngine) hasPhotoIndexer() bool {
	e.imageWarmMu.Lock()
	defer e.imageWarmMu.Unlock()
	return e.photoIndexer != nil
}

func (e *EmbeddingEngine) scheduleGroup(gid uuid.UUID) {
	e.textWorker.schedule(gid)
	e.schedulePhotoGroup(gid)
}

func (e *EmbeddingEngine) schedulePhotoGroup(gid uuid.UUID) {
	if !e.hasPhotoIndexer() || (!e.robust || !e.CrossModalEnabled()) && e.runtime == nil {
		return
	}
	e.photoWorker.schedule(gid)
}

func (e *EmbeddingEngine) nextDueTimer(w *indexWorkerState) (*time.Timer, <-chan time.Time) {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	var earliest time.Time
	if !w.globalRetryAt.IsZero() && now.Before(w.globalRetryAt) {
		earliest = w.globalRetryAt
	} else {
		for gid := range w.pendingGroups {
			r, ok := w.groupRetries[gid]
			if !ok || r.nextRetryAt.IsZero() || !now.Before(r.nextRetryAt) {
				earliest = now
				break
			}
			if earliest.IsZero() || r.nextRetryAt.Before(earliest) {
				earliest = r.nextRetryAt
			}
		}
	}
	if earliest.IsZero() {
		return nil, nil
	}
	wait := time.Until(earliest)
	if wait < 0 {
		wait = 0
	}
	t := time.NewTimer(wait)
	return t, t.C
}

func (e *EmbeddingEngine) applyWorkerRateLimit(w *indexWorkerState, err error) time.Time {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	backoff := w.globalBackoff
	if backoff <= 0 {
		backoff = embeddingMinBackoff
	}
	retryAt := now.Add(backoff)
	if at := embed.RetryAt(err); at.After(retryAt) {
		retryAt = at
	}
	if retryAt.After(w.globalRetryAt) {
		w.globalRetryAt = retryAt
	}
	nextBackoff := backoff * 2
	if nextBackoff > w.maxBackoff {
		nextBackoff = w.maxBackoff
	}
	w.globalBackoff = nextBackoff
	return w.globalRetryAt
}

func (e *EmbeddingEngine) recordGroupFailure(w *indexWorkerState, gid uuid.UUID, err error, label string) {
	if errors.Is(err, ErrGroundedIndexTooLarge) {
		w.mu.Lock()
		_, logged := w.tooLargeLogged[gid]
		w.tooLargeLogged[gid] = struct{}{}
		w.mu.Unlock()
		if !logged {
			log.Warn().Err(err).Str("group_id", gid.String()).Msg(label + ": skipping oversized group until it changes")
		}
		return
	}
	if indexRateLimited(err) {
		retryAt := e.applyWorkerRateLimit(w, err)
		w.mu.Lock()
		w.pendingGroups[gid] = struct{}{}
		w.mu.Unlock()
		log.Info().Str("group_id", gid.String()).Time("retry_at", retryAt).Msg(label + ": rate limited, scheduled retry")
		return
	}
	now := time.Now()
	w.mu.Lock()
	r := w.groupRetries[gid]
	backoff := r.backoff
	if backoff <= 0 {
		backoff = embeddingMinBackoff
	}
	retryAt := now.Add(backoff)
	if at := embed.RetryAt(err); at.After(retryAt) {
		retryAt = at
	}
	nextBackoff := backoff * 2
	if nextBackoff > w.maxBackoff {
		nextBackoff = w.maxBackoff
	}
	w.groupRetries[gid] = groupRetryState{backoff: nextBackoff, nextRetryAt: retryAt}
	w.pendingGroups[gid] = struct{}{}
	w.mu.Unlock()
	log.Warn().Err(err).Str("group_id", gid.String()).Time("retry_at", retryAt).Msg(label + ": group indexing failed")
}

func (e *EmbeddingEngine) claimDueWork(w *indexWorkerState) (blocked, doAll bool, due []uuid.UUID) {
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.globalRetryAt.IsZero() && now.Before(w.globalRetryAt) {
		return true, false, nil
	}
	if w.pendingAll {
		w.pendingAll = false
		w.fullPass = true
		return false, true, nil
	}
	for gid := range w.pendingGroups {
		if r, ok := w.groupRetries[gid]; !ok || r.nextRetryAt.IsZero() || !now.Before(r.nextRetryAt) {
			due = append(due, gid)
			w.claimedGroups[gid] = struct{}{}
			delete(w.pendingGroups, gid)
		}
	}
	return false, false, due
}

func (e *EmbeddingEngine) handleIndexAllResult(w *indexWorkerState, res indexAllResult, label string) {
	defer func() {
		w.mu.Lock()
		w.fullPass = false
		w.mu.Unlock()
	}()
	if res.enumFailed {
		retryAt := e.applyWorkerRateLimit(w, res.err)
		w.mu.Lock()
		w.pendingAll = true
		w.mu.Unlock()
		log.Warn().Err(res.err).Time("retry_at", retryAt).Msg(label + ": initial group enumeration failed; retrying")
		return
	}
	if res.rateLimited {
		retryAt := e.applyWorkerRateLimit(w, res.err)
		log.Info().Time("retry_at", retryAt).Msg(label + ": rate limited during full pass; scheduled retry")
	} else if len(res.failed) == 0 {
		w.mu.Lock()
		w.globalRetryAt = time.Time{}
		w.globalBackoff = embeddingMinBackoff
		w.mu.Unlock()
	}
	if len(res.unreached) > 0 {
		w.mu.Lock()
		for _, gid := range res.unreached {
			w.pendingGroups[gid] = struct{}{}
		}
		w.mu.Unlock()
	}
	for _, gf := range res.failed {
		e.recordGroupFailure(w, gf.gid, gf.err, label)
	}
}

func (e *EmbeddingEngine) processDueGroups(w *indexWorkerState, due []uuid.UUID, indexGroup func(context.Context, uuid.UUID) error, label string) {
	anySucceeded := false
	rateLimited := false
	for _, gid := range due {
		if e.ctx.Err() != nil {
			return
		}
		if rateLimited {
			w.mu.Lock()
			delete(w.claimedGroups, gid)
			w.pendingGroups[gid] = struct{}{}
			w.mu.Unlock()
			continue
		}
		if err := w.runGroup(e.ctx, gid, indexGroup); err != nil {
			if e.ctx.Err() != nil {
				return
			}
			if indexRateLimited(err) {
				rateLimited = true
			}
			e.recordGroupFailure(w, gid, err, label)
			continue
		}
		anySucceeded = true
		w.mu.Lock()
		delete(w.groupRetries, gid)
		delete(w.tooLargeLogged, gid)
		w.mu.Unlock()
	}
	if anySucceeded && !rateLimited {
		w.mu.Lock()
		w.globalRetryAt = time.Time{}
		w.globalBackoff = embeddingMinBackoff
		w.mu.Unlock()
	}
}

func (e *EmbeddingEngine) runIndexLoop(
	w *indexWorkerState,
	startWait <-chan struct{},
	onInitialDone func(),
	indexAll func(context.Context) indexAllResult,
	indexGroup func(context.Context, uuid.UUID) error,
	label string,
) {
	defer e.wg.Done()

	if startWait != nil {
		select {
		case <-e.ctx.Done():
			return
		case <-startWait:
		}
	}

	var retryTimer *time.Timer
	var retryCh <-chan time.Time
	stopRetry := func() {
		if retryTimer != nil {
			if !retryTimer.Stop() {
				select {
				case <-retryTimer.C:
				default:
				}
			}
			retryTimer = nil
			retryCh = nil
		}
	}
	defer stopRetry()

	rearm := func() {
		stopRetry()
		retryTimer, retryCh = e.nextDueTimer(w)
	}

	// Kick off immediately for startup indexing.
	w.signal()

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-w.wakeCh:
			w.mu.Lock()
			doAll := w.pendingAll
			debounce := w.debounce
			globalWait := !w.globalRetryAt.IsZero() && time.Now().Before(w.globalRetryAt)
			w.mu.Unlock()
			if globalWait {
				rearm()
				continue
			}
			if !doAll && debounce > 0 {
				timer := time.NewTimer(debounce)
				select {
				case <-e.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		case <-retryCh:
			retryTimer = nil
			retryCh = nil
		}

		blocked, doAll, due := e.claimDueWork(w)
		if blocked {
			rearm()
			continue
		}
		if doAll {
			res := indexAll(e.ctx)
			if onInitialDone != nil {
				onInitialDone()
			}
			if e.ctx.Err() != nil {
				return
			}
			e.handleIndexAllResult(w, res, label)
			rearm()
			continue
		}
		e.processDueGroups(w, due, indexGroup, label)
		rearm()
	}
}

func (e *EmbeddingEngine) reindexAllDetailed(ctx context.Context, worker *indexWorkerState) indexAllResult {
	groups, err := e.db.Group.Query().Order(ent.Asc(group.FieldID)).IDs(ctx)
	if err != nil {
		return indexAllResult{enumFailed: true, err: fmt.Errorf("embedding reindex: loading groups: %w", err)}
	}
	var res indexAllResult
	for i, gid := range groups {
		if ctx.Err() != nil {
			res.unreached = append(res.unreached, groups[i:]...)
			return res
		}
		err := worker.runGroup(ctx, gid, e.ReindexGroup)
		if err != nil {
			res.err = PreferIndexError(res.err, err)
			res.failed = append(res.failed, groupFailure{gid: gid, err: err})
			if indexRateLimited(err) {
				res.rateLimited = true
				res.unreached = append(res.unreached, groups[i+1:]...)
				break
			}
		}
	}
	return res
}

func (e *EmbeddingEngine) reindexAllPhotosDetailed(ctx context.Context, worker *indexWorkerState) indexAllResult {
	groups, err := e.db.Group.Query().Order(ent.Asc(group.FieldID)).IDs(ctx)
	if err != nil {
		return indexAllResult{enumFailed: true, err: fmt.Errorf("photo indexing: loading groups: %w", err)}
	}
	var res indexAllResult
	for i, gid := range groups {
		if ctx.Err() != nil {
			res.unreached = append(res.unreached, groups[i:]...)
			return res
		}
		err := worker.runGroup(ctx, gid, e.reindexGroupPhotos)
		if err != nil {
			res.err = PreferIndexError(res.err, err)
			res.failed = append(res.failed, groupFailure{gid: gid, err: err})
			if indexRateLimited(err) {
				res.rateLimited = true
				res.unreached = append(res.unreached, groups[i+1:]...)
				break
			}
		}
	}
	return res
}

func (e *EmbeddingEngine) reindexGroupPhotos(ctx context.Context, gid uuid.UUID) error {
	e.imageWarmMu.Lock()
	fn := e.photoIndexer
	e.imageWarmMu.Unlock()
	e = e.ForGroup(ctx, gid)
	if e.managed != nil {
		ctx = context.WithValue(ctx, buildEngineKey{}, e)
	}
	if fn == nil || !e.robust || !e.CrossModalEnabled() {
		return nil
	}
	select {
	case e.imageSlots <- struct{}{}:
		defer func() { <-e.imageSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return fn(e.inference.Context(ctx, true), gid)
}

// ReindexAll embeds all changed/missing entities across every group.
func (e *EmbeddingEngine) ReindexAll(ctx context.Context) error {
	res := e.reindexAllDetailed(ctx, nil)
	return res.err
}

// ReindexGroup embeds changed/missing entities for a single group and refreshes
// its in-memory vector cache. Deleted entities are removed automatically by ON
// DELETE CASCADE.
//
//nolint:gocyclo // Existing filtering and validation branches remain explicit.
func (e *EmbeddingEngine) ReindexGroup(ctx context.Context, gid uuid.UUID) error {
	e = e.ForGroup(ctx, gid)
	if e.managed != nil && e.managed.text == nil {
		return nil
	}
	ctx = e.inference.Context(ctx, true)
	select {
	case e.textIndexPass <- struct{}{}:
		defer func() { <-e.textIndexPass }()
	case <-ctx.Done():
		return ctx.Err()
	}
	query := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).Order(ent.Asc(entity.FieldID)).WithTag().WithFields().WithParent().WithEntityType().WithLocation()
	entities, err := query.All(ctx)
	if err != nil {
		return fmt.Errorf("embedding reindex: loading entities: %w", err)
	}

	byID := make(map[uuid.UUID]*ent.Entity, len(entities))
	for _, row := range entities {
		byID[row.ID] = row
	}

	existingHashes, err := e.loadExistingHashes(ctx, gid)
	if err != nil {
		return fmt.Errorf("embedding reindex: loading existing hashes: %w", err)
	}

	var contextDocs map[uuid.UUID]experimentalDoc
	if e.experimental {
		contextDocs, err = e.experimentalDocs(ctx, gid, entities)
		if err != nil {
			return err
		}
	}
	toEmbed := make([]indexDocument, 0)
	for _, row := range entities {
		doc := e.indexDocument(row, byID, contextDocs)
		if prev, ok := existingHashes[row.ID]; ok && prev == doc.hash {
			continue
		}
		toEmbed = append(toEmbed, doc)
	}

	batchSize := e.provider.MaxBatchSize()
	if batchSize <= 0 {
		batchSize = 32
	}

	if e.experimental && !e.recommended && batchSize > 1 {
		batchSize /= 2
	}
	processed := len(entities) - len(toEmbed)
	e.ReportIndexBatch(ctx, false, processed, len(entities))
	batches := (len(toEmbed) + batchSize - 1) / batchSize
	var firstErr error
	DrainIndexJobs(ctx, e.indexConcurrency, batches, func(i int) indexBatch {
		start := i * batchSize
		chunk := toEmbed[start:min(start+batchSize, len(toEmbed))]
		vecs, err := e.embedIndexBatch(ctx, chunk)
		return indexBatch{chunk: chunk, vectors: vecs, start: start, err: err}
	}, func(batch indexBatch) bool {
		if batch.err != nil {
			log.Warn().Err(batch.err).Str("group_id", gid.String()).Int("batch_start", batch.start).Int("batch_size", len(batch.chunk)).Msg("embedding reindex: batch failed")
			firstErr = PreferIndexError(firstErr, batch.err)
			return !indexRateLimited(batch.err) && !embed.HaltsIndexing(batch.err)
		}
		if err := e.storeIndexBatch(ctx, gid, batch); err != nil {
			firstErr = PreferIndexError(firstErr, err)
		} else {
			processed += len(batch.chunk)
			e.ReportIndexBatch(ctx, false, processed, len(entities))
		}
		return true
	})
	if ctx.Err() != nil {
		e.invalidateCache(gid)
		return ctx.Err()
	}

	if firstErr == nil {
		e.invalidateAndMarkReady(gid)
		log.Info().Str("group_id", gid.String()).Int("entities", len(entities)).Int("embedded", len(toEmbed)).Msg("embedding reindex complete")
	} else {
		e.invalidateCache(gid)
	}
	return firstErr
}

type indexBatch struct {
	chunk   []indexDocument
	vectors [][]float32
	start   int
	err     error
}

func indexRateLimited(err error) bool {
	return embed.IsRateLimited(err) && embed.RetryAt(err).After(time.Now())
}

// PreferIndexError keeps the error that decides what happens to the run. One
// that halts indexing is never replaced, because retrying would repeat work
// that was paid for.
func PreferIndexError(current, next error) error {
	if embed.HaltsIndexing(current) {
		return current
	}
	if current == nil || embed.HaltsIndexing(next) || embed.RetryAt(next).After(embed.RetryAt(current)) {
		return next
	}
	return current
}

func (e *EmbeddingEngine) embedIndexBatch(ctx context.Context, chunk []indexDocument) ([][]float32, error) {
	dual := e.experimental && !e.recommended
	texts := make([]string, 0, len(chunk)*2)
	for _, doc := range chunk {
		if dual {
			texts = append(texts, doc.identity)
		}
		texts = append(texts, doc.text)
	}

	var vectors [][]float32
	step := len(texts)
	if e.provider.MaxBatchSize() == 1 {
		step = 1
	}
	for start := 0; start < len(texts); start += step {
		part, err := embed.IndexDocuments(ctx, e.provider, e.indexTimeout, texts[start:start+step])
		if err != nil {
			return nil, err
		}
		if len(part) != step {
			return nil, fmt.Errorf("embedding provider returned wrong vector count")
		}
		vectors = append(vectors, part...)
	}
	if e.experimental {
		dims := e.provider.Dimensions()
		if dims == 0 {
			dims = len(vectors[0])
		}
		for _, v := range vectors {
			if dims <= 0 || len(v) != dims {
				return nil, fmt.Errorf("embedding provider returned wrong vector length")
			}
		}
	}
	return vectors, nil
}

func (e *EmbeddingEngine) storeIndexBatch(ctx context.Context, gid uuid.UUID, batch indexBatch) error {
	var firstErr error
	for i, item := range batch.chunk {
		v := batch.vectors[i]
		if e.experimental && !e.recommended {
			v = append(append([]float32(nil), batch.vectors[i*2]...), batch.vectors[i*2+1]...)
		}
		if err := e.writeIndex(ctx, func() error {
			return e.upsertEmbedding(ctx, item.id, gid, item.hash, v)
		}); err != nil {
			log.Warn().Err(err).Str("entity_id", item.id.String()).Msg("embedding reindex: upsert failed")
			firstErr = PreferIndexError(firstErr, err)
		}
	}
	return firstErr
}

func (e *EmbeddingEngine) loadExistingHashes(ctx context.Context, gid uuid.UUID) (map[uuid.UUID]string, error) {
	sel := entsql.Dialect(e.dialect).
		Select("entity_id", "content_hash").
		From(entsql.Table(e.textTable())).
		Where(entsql.And(
			entsql.EQ("group_id", gid),
			entsql.EQ("provider", e.provider.Name()),
			entsql.EQ("model", e.storageModel()),
			entsql.EQ("dimensions", e.storageDimensions()),
		))
	if e.managed != nil {
		sel.Where(entsql.EQ("generation", e.generation()))
	}
	q, args := sel.Query()
	rows, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[uuid.UUID]string)
	for rows.Next() {
		var rawID string
		var hash string
		if err := rows.Scan(&rawID, &hash); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			continue
		}
		out[id] = hash
	}
	return out, rows.Err()
}

func (e *EmbeddingEngine) upsertEmbedding(ctx context.Context, entityID, gid uuid.UUID, hash string, vec []float32) error {
	encoded := embed.EncodeVector(vec)
	if e.managed != nil {
		return e.storeManaged(ctx, entityID, gid, hash, encoded)
	}
	now := time.Now().UTC()

	// Guard against entities deleted mid-embed using INSERT ... SELECT ... WHERE EXISTS
	// (avoids failing the batch with a foreign-key violation).
	var b entsql.Builder
	b.SetDialect(e.dialect)
	b.WriteString("INSERT INTO ").Ident(embeddingTable).
		WriteString(" (entity_id, group_id, provider, model, dimensions, content_hash, vector, updated_at) SELECT ").
		Arg(entityID).WriteString(", ").
		Arg(gid).WriteString(", ").
		Arg(e.provider.Name()).WriteString(", ").
		Arg(e.storageModel()).WriteString(", ").
		Arg(e.storageDimensions()).WriteString(", ").
		Arg(hash).WriteString(", ").
		Arg(encoded).WriteString(", ").
		Arg(now).
		WriteString(" WHERE EXISTS (SELECT 1 FROM ").Ident(entity.Table).
		WriteString(" WHERE ").Ident(entity.FieldID).WriteString(" = ").Arg(entityID).WriteString(")").
		WriteString(" ON CONFLICT (entity_id) DO UPDATE SET ").
		WriteString("group_id = excluded.group_id, ").
		WriteString("provider = excluded.provider, ").
		WriteString("model = excluded.model, ").
		WriteString("dimensions = excluded.dimensions, ").
		WriteString("content_hash = excluded.content_hash, ").
		WriteString("vector = excluded.vector, ").
		WriteString("updated_at = excluded.updated_at")

	q, args := b.Query()
	_, err := e.db.Sql().ExecContext(ctx, q, args...)
	return err
}

// --- Vector cache (immutable snapshots) --------------------------------------

func (e *EmbeddingEngine) invalidateCache(gid uuid.UUID) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	var nextGen uint64 = 1
	var ready bool
	if cg, ok := e.cache[gid]; ok {
		nextGen = cg.gen + 1
		ready = cg.ready
	}
	e.cache[gid] = &cachedGroup{ready: ready, gen: nextGen}
}

func (e *EmbeddingEngine) invalidateAndMarkReady(gid uuid.UUID) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	var nextGen uint64 = 1
	if cg, ok := e.cache[gid]; ok {
		nextGen = cg.gen + 1
	}
	e.cache[gid] = &cachedGroup{ready: true, gen: nextGen}
}

func (e *EmbeddingEngine) loadGroupCache(ctx context.Context, gid uuid.UUID) (*cachedGroup, error) {
	var stamp vectorStamp
	if e.managed != nil {
		// Each actor has its own admission identity. Other actors and other
		// replicas may update or delete vectors without a local event.
		if err := e.db.Sql().QueryRowContext(ctx, "SELECT COUNT(*), MAX(updated_at) FROM ai_text_vectors WHERE group_id=$1 AND generation=$2", gid, e.generation()).Scan(&stamp.rows, &stamp.latest); err != nil {
			return nil, err
		}
	}
	e.cacheMu.RLock()
	cg, exists := e.cache[gid]
	if exists && cg.loaded && cg.stamp == stamp {
		snapshot := cg
		e.cacheMu.RUnlock()
		return snapshot, nil
	}
	var startGen uint64
	if exists {
		startGen = cg.gen
	}
	e.cacheMu.RUnlock()

	sel := entsql.Dialect(e.dialect).
		Select("entity_id", "vector").
		From(entsql.Table(e.textTable())).
		Where(entsql.And(
			entsql.EQ("group_id", gid),
			entsql.EQ("provider", e.provider.Name()),
			entsql.EQ("model", e.storageModel()),
			entsql.EQ("dimensions", e.storageDimensions()),
		))
	if e.managed != nil {
		sel.Where(entsql.EQ("generation", e.generation()))
	}
	q, args := sel.Query()
	rows, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	vecs := make([]cachedVector, 0)
	byID := make(map[uuid.UUID][]float32)
	for rows.Next() {
		var rawID string
		var blob []byte
		if err := rows.Scan(&rawID, &blob); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			continue
		}
		vec, err := embed.DecodeVector(blob)
		if err != nil {
			continue
		}
		vecs = append(vecs, cachedVector{id: id, vector: vec})
		byID[id] = vec
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	cur, ok := e.cache[gid]
	if ok && cur.gen != startGen {
		// Cache generation changed while loading; return an unready snapshot so
		// the caller falls back to DatabaseEngine instead of pairing stale vectors
		// with a newer generation's readiness flag.
		return &cachedGroup{ready: false, gen: cur.gen}, nil
	}
	ready := false
	if ok {
		ready = cur.ready
	}
	fresh := &cachedGroup{
		stamp:   stamp,
		loaded:  true,
		ready:   ready,
		gen:     startGen,
		vectors: vecs,
		byID:    byID,
	}
	e.cache[gid] = fresh
	return fresh, nil
}

// --- Circuit breaker & LRU query cache ---------------------------------------

func (e *EmbeddingEngine) isCircuitOpen() bool {
	if e.circuitCooldown <= 0 {
		return false
	}
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	return time.Now().Before(e.cbOpenUntil)
}

func (e *EmbeddingEngine) recordProviderFailure(err error) {
	if e.circuitCooldown <= 0 {
		log.Warn().Err(err).Msg("embedding search: provider query failed, falling back to database search")
		return
	}
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	e.cbGen++
	if !e.cbLoggedOpen || time.Now().After(e.cbOpenUntil) {
		log.Warn().Err(err).Dur("cooldown", e.circuitCooldown).Msg("embedding search: provider failed, opening circuit breaker and falling back to database search")
		e.cbLoggedOpen = true
	}
	e.cbOpenUntil = time.Now().Add(e.circuitCooldown)
}

func (e *EmbeddingEngine) recordProviderSuccess(startGen uint64) {
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	if e.cbGen != startGen {
		return
	}
	e.cbLoggedOpen = false
	e.cbOpenUntil = time.Time{}
}

func (e *EmbeddingEngine) embedQueryCached(ctx context.Context, query string) ([]float32, error) {
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", e.provider.Name(), e.provider.Model(), e.provider.Dimensions(), textutils.Fold(query))

	e.qcacheMu.Lock()
	if vec, ok := e.qcache.get(key); ok {
		e.qcacheMu.Unlock()
		return vec, nil
	}
	e.qcacheMu.Unlock()

	e.cbMu.Lock()
	startGen := e.cbGen
	e.cbMu.Unlock()

	qCtx, cancel := context.WithTimeout(ctx, e.queryTimeout)
	defer cancel()

	vec, err := e.provider.EmbedQuery(e.inference.Context(qCtx, false), query)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) && !embed.InferenceSuppressed(err) {
			e.recordProviderFailure(err)
		}
		return nil, err
	}
	e.recordProviderSuccess(startGen)

	e.qcacheMu.Lock()
	e.qcache.put(key, vec)
	e.qcacheMu.Unlock()
	return vec, nil
}

type lruEntry struct {
	key string
	vec []float32
}

type queryLRUCache struct {
	cap   int
	items map[string]*list.Element
	order *list.List
}

func newQueryLRUCache(capacity int) *queryLRUCache {
	return &queryLRUCache{
		cap:   capacity,
		items: make(map[string]*list.Element, capacity),
		order: list.New(),
	}
}

func (c *queryLRUCache) get(key string) ([]float32, bool) {
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*lruEntry).vec, true
}

func (c *queryLRUCache) put(key string, vec []float32) {
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		el.Value.(*lruEntry).vec = vec
		return
	}
	if c.order.Len() >= c.cap {
		back := c.order.Back()
		if back != nil {
			c.order.Remove(back)
			delete(c.items, back.Value.(*lruEntry).key)
		}
	}
	el := c.order.PushFront(&lruEntry{key: key, vec: vec})
	c.items[key] = el
}

// --- Document rendering & hashing --------------------------------------------

// buildLocationPath walks an entity's location ancestors using byID and
// returns them joined root-to-leaf with " > ". If transform is non-nil, each
// location name is passed through it and empty results are skipped. When
// skipRoot is true, the root entity (Parent == nil) is omitted.
func buildLocationPath(row *ent.Entity, byID map[uuid.UUID]*ent.Entity, skipRoot bool, transform func(string) string) string {
	var parts []string
	seen := map[uuid.UUID]bool{}
	cur := row.Edges.Location
	if cur == nil {
		cur = row.Edges.Parent
	}
	for cur != nil && !seen[cur.ID] {
		seen[cur.ID] = true
		next := byID[cur.ID]
		if next == nil {
			break
		}
		if skipRoot && next.Edges.Parent == nil && next.Edges.Location == nil {
			break
		}
		if next.Edges.EntityType != nil && next.Edges.EntityType.IsLocation {
			name := strings.TrimSpace(next.Name)
			if transform != nil {
				name = strings.TrimSpace(transform(name))
			}
			if name != "" {
				parts = append(parts, name)
			}
		}
		if next.Edges.Location != nil {
			cur = next.Edges.Location
		} else {
			cur = next.Edges.Parent
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, " > ")
}

// buildEmbeddingText renders searchable entity fields into a deterministic
// labeled text block. Tags and custom fields are sorted so Ent edge order
// never invalidates content_hash. Serial numbers and purchase_from are omitted
// for privacy and remain searchable via keyword matching in hybrid mode.
func buildEmbeddingText(e *ent.Entity, locationPath string) string {
	var b strings.Builder
	write := func(label, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(label)
		b.WriteString(": ")
		b.WriteString(val)
	}

	write("Name", e.Name)
	write("Description", e.Description)
	write("AI Description", e.AiDescription)
	write("Manufacturer", e.Manufacturer)
	write("Model", e.ModelNumber)
	write("Notes", e.Notes)
	write("Location", locationPath)

	if len(e.Edges.Tag) > 0 {
		tags := make([]string, 0, len(e.Edges.Tag))
		for _, t := range e.Edges.Tag {
			if name := strings.TrimSpace(t.Name); name != "" {
				tags = append(tags, name)
			}
		}
		sort.Strings(tags)
		if len(tags) > 0 {
			write("Tags", strings.Join(tags, ", "))
		}
	}

	if len(e.Edges.Fields) > 0 {
		type kv struct{ k, v string }
		fields := make([]kv, 0, len(e.Edges.Fields))
		for _, f := range e.Edges.Fields {
			if v := strings.TrimSpace(f.TextValue); v != "" {
				fields = append(fields, kv{k: strings.TrimSpace(f.Name), v: v})
			}
		}
		sort.Slice(fields, func(i, j int) bool {
			if fields[i].k != fields[j].k {
				return fields[i].k < fields[j].k
			}
			return fields[i].v < fields[j].v
		})
		for _, f := range fields {
			if f.k != "" {
				write(f.k, f.v)
			} else {
				write("Field", f.v)
			}
		}
	}

	return b.String()
}

func hashEmbeddingText(text string) string {
	h := sha256.New()
	h.Write([]byte(embeddingDocFormat))
	h.Write([]byte{0})
	h.Write([]byte(text))
	return hex.EncodeToString(h.Sum(nil))
}
