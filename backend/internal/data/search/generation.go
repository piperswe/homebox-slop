package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

type vectorStamp struct {
	rows   int64
	latest sql.NullString
}

type engineKey struct {
	group, actor                uuid.UUID
	revision                    int64
	text, photo, region, rerank bool
}
type scopedEngine struct {
	key   engineKey
	child *EmbeddingEngine
}

type managedEngine struct {
	snapshot                    ai.Snapshot
	text, photo, region, rerank *ai.Binding
	parent                      *EmbeddingEngine
	build                       *buildProgress
}
type buildProgress struct {
	text, photos ai.JobProgress
	reported     time.Time
}

// ReportIndexBatch publishes approximate work counts from the serialized
// batch consumer. Only the final reconciliation can activate a generation.
func (e *EmbeddingEngine) ReportIndexBatch(ctx context.Context, photos bool, done, total int) {
	if e.managed == nil || e.managed.build == nil {
		return
	}
	p := e.managed.build
	counts := &p.text
	if photos {
		counts = &p.photos
	}
	*counts = ai.JobProgress{Processed: done, Remaining: total - done}
	if done > 0 && done < total && time.Since(p.reported) < time.Second {
		return
	}
	p.reported = time.Now()
	e.managed.snapshot.Report(ctx, ai.JobProgress{Processed: p.text.Processed + p.photos.Processed, Remaining: p.text.Remaining + p.photos.Remaining})
}

type buildEngineKey struct{}
type actorKey struct{}

// WithPrincipal carries the verified actor into repository search operations.
func WithPrincipal(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, actorKey{}, id)
}

// ForGroup resolves one immutable set of encoders and cache namespaces.
// A failed lookup cannot inherit any deployment encoder or reranker.
func (e *EmbeddingEngine) ForGroup(ctx context.Context, gid uuid.UUID) *EmbeddingEngine {
	if e.runtime == nil {
		return e
	}
	if child, ok := ctx.Value(buildEngineKey{}).(*EmbeddingEngine); ok && child.managed != nil && child.managed.snapshot.Group() == gid {
		return child
	}
	actor, _ := ctx.Value(actorKey{}).(uuid.UUID)
	s, err := e.runtime.Resolve(ctx, ai.Scope{Group: gid, Actor: actor})
	// Until the first publication, keep every deployment feature, including
	// local visual search on instances without a text API key.
	if err == nil && !s.Managed {
		return e
	}
	return e.scoped(ctx, s, actor, err == nil)
}

func (e *EmbeddingEngine) scoped(ctx context.Context, s ai.Snapshot, actor uuid.UUID, reuse bool) *EmbeddingEngine {
	m := &managedEngine{snapshot: s, parent: e}
	cfg := e.settings
	cfg.ImageSearch = false
	cfg.RobustRerankEndpoint = ""
	provider := embed.Unavailable()
	for f, dst := range map[string]**ai.Binding{ai.FeatureSearch: &m.text, ai.FeaturePhotos: &m.photo, ai.FeatureRegions: &m.region, ai.FeatureRerank: &m.rerank} {
		if b, err := s.Lookup(ctx, f, ""); err == nil {
			*dst = &b
		}
	}
	// Recheck connections and probe evidence before a cache hit. A revision
	// identifies immutable spaces, but revocation can change availability
	// independently. A build always gets its own worker and lease.
	key := engineKey{s.Group(), actor, s.Revision, m.text != nil, m.photo != nil, m.region != nil, m.rerank != nil}
	if reuse {
		e.scopedMu.Lock()
		defer e.scopedMu.Unlock()
		for i, entry := range e.scopedEngines {
			if entry.key == key {
				copy(e.scopedEngines[1:i+1], e.scopedEngines[:i])
				e.scopedEngines[0] = entry
				return entry.child
			}
		}
	}
	if m.text != nil {
		provider = m.text.Text()
	}
	child := newEmbeddingEngineWithProvider(provider, cfg, e.db, nil, false)
	child.cancel()
	child.ctx = e.ctx
	child.managed = m
	child.inference = e.inference
	child.collections = e.collections
	child.indexWrites, child.textIndexPass = e.indexWrites, e.textIndexPass
	child.textWorker, child.photoWorker = e.textWorker, e.photoWorker
	child.robustReranker = nil
	if m.text == nil {
		child.semanticWeight = 0
	} else {
		child.invalidateAndMarkReady(s.Group())
	}
	if m.rerank != nil {
		child.robustReranker = &rerankClient{managed: m.rerank, minScore: m.rerank.Profile().Threshold}
	}
	if m.photo != nil {
		p := m.photo.Profile()
		child.imageSearch = true
		child.imageCrossModal, child.imageJoint = p.CrossModal, p.Joint
		child.imageProvider = m.photo.Images()
		child.imageSlots = e.imageSlots
		child.imageGroupRates = map[uuid.UUID]imageTokenBucket{}
		child.imageCache = map[string][][]float32{}
		child.imageFlights = map[string]*imageFlight{}
		child.imageRegions = m.region != nil && m.photo.Allows("crops")
		if child.imageRegions {
			child.regionProvider = m.region.Detector()
			child.imageMaxRegions = m.region.Profile().Regions
		}
		child.groundedFingerprint = fmt.Sprint(s.Group(), s.Settings.Spaces[ai.FeaturePhotos], s.Settings.Spaces[ai.FeatureRegions])
	}
	if reuse {
		const maxEngines = 16
		if len(e.scopedEngines) < maxEngines {
			e.scopedEngines = append(e.scopedEngines, scopedEngine{})
		}
		copy(e.scopedEngines[1:], e.scopedEngines)
		e.scopedEngines[0] = scopedEngine{key, child}
	}
	return child
}

func (e *EmbeddingEngine) textTable() string {
	if e.managed != nil {
		return "ai_text_vectors"
	}
	return embeddingTable
}
func (e *EmbeddingEngine) photoTable() string {
	if e.managed != nil {
		return "ai_photo_vectors"
	}
	return groundedTable
}
func (e *EmbeddingEngine) generation() int64 {
	return e.managed.snapshot.Settings.Spaces[ai.FeatureSearch].Generation
}
func (e *EmbeddingEngine) photoGeneration() int64 {
	return ai.PhotoGeneration(e.managed.snapshot.Settings)
}

func (e *EmbeddingEngine) storeManaged(ctx context.Context, id, gid uuid.UUID, hash string, encoded []byte) error {
	tx, err := e.db.Sql().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if e.dialect == "postgres" {
		// Take FK locks before the settings lock, in the same order as
		// deletion followed by the mutation-epoch trigger.
		var ok int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM entities WHERE id=$1 AND group_entities=$2 FOR KEY SHARE", id, gid).Scan(&ok)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if err = e.managed.snapshot.Fence(ctx, ai.SQLFenceTx{Tx: tx}, ai.FeatureSearch); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_text_vectors(generation,entity_id,group_id,provider,model,dimensions,content_hash,vector,updated_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9 WHERE EXISTS(SELECT 1 FROM entities WHERE id=$2 AND group_entities=$3)
 ON CONFLICT(group_id,generation,entity_id) DO UPDATE SET content_hash=excluded.content_hash,vector=excluded.vector,updated_at=excluded.updated_at`,
		e.generation(), id, gid, e.provider.Name(), e.storageModel(), e.storageDimensions(), hash, encoded, time.Now().UTC())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (e *EmbeddingEngine) storeManagedPhoto(ctx context.Context, gid, id, attachment uuid.UUID, key string, encoded []byte) error {
	tx, err := e.db.Sql().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if e.dialect == "postgres" {
		var ok int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM entities e JOIN attachments a ON a.entity_attachments=e.id
 WHERE e.id=$1 AND e.group_entities=$2 AND a.id=$3 FOR KEY SHARE OF e,a`, id, gid, attachment).Scan(&ok)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if err = e.managed.snapshot.Fence(ctx, ai.SQLFenceTx{Tx: tx}, ai.FeaturePhotos, ai.FeatureRegions); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_photo_vectors(generation,group_id,entity_id,attachment_id,cache_key,vector,updated_at)
 SELECT $1,$2,$3,$4,$5,$6,$7 WHERE EXISTS(SELECT 1 FROM entities WHERE id=$3 AND group_entities=$2)
 AND EXISTS(SELECT 1 FROM attachments WHERE id=$4 AND entity_attachments=$3)
 ON CONFLICT(group_id,generation,cache_key) DO UPDATE SET vector=excluded.vector,updated_at=excluded.updated_at`,
		e.photoGeneration(), gid, id, attachment, key, encoded, time.Now().UTC())
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM ai_photo_vectors WHERE group_id=$1 AND generation=$2 AND cache_key IN
 (SELECT cache_key FROM ai_photo_vectors WHERE group_id=$1 AND generation=$2 ORDER BY updated_at DESC,cache_key LIMIT 4096 OFFSET $3)`, gid, e.photoGeneration(), maxGroundedEntries)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (e *EmbeddingEngine) buildGeneration(ctx context.Context, s ai.Snapshot) (ai.JobProgress, error) {
	gid := s.Group()
	child := e.scoped(ctx, s, uuid.Nil, false)
	child.managed.build = &buildProgress{}
	ctx = context.WithValue(ctx, buildEngineKey{}, child)
	var progress ai.JobProgress
	for f, b := range map[string]*ai.Binding{ai.FeatureSearch: child.managed.text, ai.FeaturePhotos: child.managed.photo, ai.FeatureRegions: child.managed.region} {
		if s.Settings.Spaces[f].Generation != 0 && b == nil {
			return progress, ai.ErrPolicy
		}
	}
	var workErr error
	if child.managed.text != nil {
		workErr = child.ReindexGroup(ctx, gid)
	}
	if child.managed.photo != nil && workErr == nil {
		e.imageWarmMu.Lock()
		fn := e.photoIndexer
		e.imageWarmMu.Unlock()
		if fn == nil {
			return progress, ai.ErrConflict
		}
		workErr = fn(e.inference.Context(ctx, true), gid)
	}
	report, err := child.Progress(ctx, gid)
	if err != nil {
		// The failure of the work says what to do next. A count that could
		// not be read does not.
		if workErr != nil {
			return progress, workErr
		}
		return progress, err
	}
	for _, c := range []IndexCounts{report.Text, report.Photos} {
		if !c.Enabled {
			continue
		}
		progress.Processed += c.Indexed + c.NoSignal
		progress.Remaining += c.Total - c.Indexed - c.NoSignal
		if !c.Ready && workErr == nil {
			workErr = ai.ErrConflict
		}
	}
	return progress, workErr
}

// projectedDoc is computed independently for each outgoing feature before
// hashing, caching, rendering a caption or invoking the reranker.
func projectedDoc(b *ai.Binding, row *ent.Entity, byID map[uuid.UUID]*ent.Entity) experimentalDoc {
	if b == nil {
		return experimentalDoc{}
	}
	return projectFields(b.Allows, row, byID)
}

// projectFields renders the item fields whose data class is granted.
func projectFields(allows func(class string) bool, row *ent.Entity, byID map[uuid.UUID]*ent.Entity) experimentalDoc {
	var identity, detail []string
	add := func(dst *[]string, field, label, value string) {
		if !allows(field) {
			return
		}
		v := semanticText(value, row.PurchaseFrom)
		if field == "serials" {
			v = strings.TrimSpace(value)
		} else if !allows("serials") {
			v = semanticText(v, row.SerialNumber)
		}
		if v != "" {
			*dst = append(*dst, label+": "+v)
		}
	}
	add(&identity, "name", "Name", row.Name)
	if row.Edges.EntityType != nil {
		add(&identity, "entityType", "Type", row.Edges.EntityType.Name)
	}
	add(&identity, "manufacturer", "Manufacturer", row.Manufacturer)
	add(&identity, "modelNumber", "Model", row.ModelNumber)
	add(&detail, "description", "Description", row.Description)
	// AI Description goes wherever the description is granted, and nowhere else.
	add(&detail, "description", "AI Description", row.AiDescription)
	add(&detail, "notes", "Notes", row.Notes)
	add(&detail, "serials", "Serial", row.SerialNumber)
	if allows("paths") {
		add(&detail, "paths", "Location", buildLocationPath(row, byID, false, semanticLocation))
	}
	start := len(detail)
	for _, t := range row.Edges.Tag {
		add(&detail, "tags", "Tag", t.Name)
	}
	for _, f := range row.Edges.Fields {
		add(&detail, "customFields", "Field", f.Name+" "+f.TextValue)
	}
	// The barcode was a custom field before it had its own column, so the same
	// class governs it and published grants keep their meaning.
	if row.ProductBarcode != "" {
		add(&detail, "customFields", "Field", repoProductBarcodeLabel+" "+row.ProductBarcode)
	}
	slices.Sort(detail[start:])
	if len(identity) == 0 {
		identity = append(identity, "Inventory item")
	}
	if len(detail) == 0 {
		detail = append(detail, identity...)
	}
	return experimentalDoc{identity: boundedText(strings.Join(identity, "\n"), 4096), detail: boundedText(strings.Join(detail, "\n"), 4096)}
}

func projectedDocs(b *ai.Binding, rows []*ent.Entity) map[uuid.UUID]experimentalDoc {
	byID := map[uuid.UUID]*ent.Entity{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	docs := map[uuid.UUID]experimentalDoc{}
	for _, row := range rows {
		docs[row.ID] = projectedDoc(b, row, byID)
	}
	return docs
}

// IndexCapacity rejects a second copy that exceeds measured local headroom
// or the operator's database allocation for externally hosted PostgreSQL.
func IndexCapacity(dialect string, budget int64) ai.IndexCheck {
	return func(ctx context.Context, tx *sql.Tx, gid uuid.UUID, s ai.Settings) error {
		var entities, photos int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM entities WHERE group_entities=$1", gid).Scan(&entities); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM attachments JOIN entities ON entities.id=attachments.entity_attachments WHERE group_entities=$1", gid).Scan(&photos); err != nil {
			return err
		}
		var need int64
		for _, p := range s.Profiles {
			switch p.ID {
			case s.Assignments[ai.FeatureSearch].Profile:
				need += entities * int64(p.Dimensions*8+1024)
			case s.Assignments[ai.FeaturePhotos].Profile:
				need += photos * int64(p.Dimensions*4+1024)
			}
		}
		if dialect == "sqlite3" || dialect == "sqlite" {
			var n int
			var name, file string
			if err := tx.QueryRowContext(ctx, "PRAGMA database_list").Scan(&n, &name, &file); err != nil {
				return err
			}
			if file != "" {
				space, err := disk.UsageWithContext(ctx, filepath.Dir(file))
				if err != nil || space.Free < uint64(need)+64<<20 {
					return ai.ErrCapacity
				}
			}
		} else if budget <= 0 {
			return ai.ErrCapacity
		}
		if need < 0 || budget > 0 && need > budget {
			return errors.New("insufficient index headroom")
		}
		return nil
	}
}

// Managed reports whether the engine is bound to a managed collection.
func (e *EmbeddingEngine) Managed() bool { return e.managed != nil }
