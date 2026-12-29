package search

import (
	"context"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentref"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// IndexProgress reports only the requesting collection's current index, not
// provider credentials, documents, queries, or other collections' activity.
type IndexProgress struct {
	Build        *ai.JobProgress `json:"build,omitempty"`
	Enabled      bool            `json:"enabled"`
	Experimental bool            `json:"experimental"`
	Text         IndexCounts     `json:"text"`
	Photos       IndexCounts     `json:"photos"`
}

type IndexCounts struct {
	Enabled  bool                 `json:"enabled"`
	Total    int                  `json:"total"`
	Indexed  int                  `json:"indexed"`
	Stale    int                  `json:"stale"`
	NoSignal int                  `json:"noSignal"`
	Ready    bool                 `json:"ready"`
	Worker   *IndexWorkerProgress `json:"worker,omitempty"`
}

type indexDocument struct {
	id       uuid.UUID
	text     string
	identity string
	hash     string
}

// Share the exact fingerprint with ReindexGroup so edits, model switches and
// profile changes cannot be counted as completed work for the current index.
func (e *EmbeddingEngine) indexDocument(row *ent.Entity, byID map[uuid.UUID]*ent.Entity, docs map[uuid.UUID]experimentalDoc) indexDocument {
	if e.managed != nil && !e.managed.snapshot.Settings.Spaces[ai.FeatureSearch].LegacyText {
		doc := projectedDoc(e.managed.text, row, byID)
		text, identity := doc.rich(), ""
		if e.experimental && !e.recommended {
			identity, text = doc.identity, doc.detail
		}
		return indexDocument{id: row.ID, text: text, identity: identity, hash: hashEmbeddingText(identity + "\x00" + text)}
	}
	text := buildEmbeddingText(row, buildLocationPath(row, byID, false, nil))
	identity := ""
	if e.experimental {
		doc := docs[row.ID]
		identity, text = doc.identity, doc.detail
		if e.recommended {
			text, identity = doc.rich(), ""
		}
	}
	hash := hashEmbeddingText(identity + "\x00" + text)
	if !e.experimental {
		hash = hashEmbeddingText(text)
	}
	return indexDocument{id: row.ID, text: text, identity: identity, hash: hash}
}

// Progress performs local DB reads only. It does not warm the index or call
// any embedding provider, so polling does not incur inference cost.
func (e *EmbeddingEngine) Progress(ctx context.Context, gid uuid.UUID) (IndexProgress, error) {
	if e.runtime != nil {
		child := e.ForGroup(ctx, gid)
		if child != e {
			report, err := child.Progress(ctx, gid)
			if job, jerr := e.runtime.Job(ctx, gid); jerr == nil && job.Revision > 0 {
				report.Build = &job
			}
			return report, err
		}
	}
	out := IndexProgress{Enabled: true, Experimental: e.experimental, Text: IndexCounts{Enabled: true}, Photos: IndexCounts{Enabled: e.robust && e.CrossModalEnabled()}}
	query := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).Order(ent.Asc(entity.FieldID)).WithTag().WithFields().WithParent().WithEntityType().WithLocation()
	if out.Photos.Enabled {
		query.WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc("primary"), ent.Asc("id")).WithThumbnail(attachmentref.WithThumbnailRelationships)
		})
	}
	rows, err := query.All(ctx)
	if err != nil {
		return out, err
	}
	byID := make(map[uuid.UUID]*ent.Entity, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	hashes, err := e.loadExistingHashes(ctx, gid)
	if err != nil {
		return out, err
	}
	var docs map[uuid.UUID]experimentalDoc
	if e.experimental {
		docs, err = e.experimentalDocs(ctx, gid, rows)
		if err != nil {
			return out, err
		}
	}
	out.Text.Total = len(rows)
	for _, row := range rows {
		if hash, ok := hashes[row.ID]; ok {
			if e.indexDocument(row, byID, docs).hash == hash {
				out.Text.Indexed++
			} else {
				out.Text.Stale++
			}
		}
	}
	e.cacheMu.RLock()
	cached := e.cache[gid]
	out.Text.Ready = out.Text.Indexed == out.Text.Total && cached != nil && cached.ready
	e.cacheMu.RUnlock()
	out.Text.Worker = e.textWorker.progress(gid, !out.Text.Ready)
	if e.managed != nil && e.managed.text == nil {
		out.Text = IndexCounts{}
	}
	if out.Photos.Enabled {
		if e.managed != nil {
			docs = projectedDocs(e.managed.photo, rows)
		}
		out.Photos, err = e.photoProgress(ctx, gid, rows, docs)
		out.Photos.Worker = e.photoWorker.progress(gid, !out.Photos.Ready)
	}
	return out, err
}

func (e *EmbeddingEngine) photoProgress(ctx context.Context, gid uuid.UUID, rows []*ent.Entity, docs map[uuid.UUID]experimentalDoc) (IndexCounts, error) {
	out := IndexCounts{Enabled: true}
	// Bound the bytes read even when inspecting corrupt stored vector values.
	sel := entsql.Dialect(e.dialect).Select("cache_key", "vector").From(entsql.Table(e.photoTable())).
		Where(entsql.And(entsql.EQ("group_id", gid), entsql.P(func(b *entsql.Builder) {
			b.WriteString("LENGTH(vector) <= ").Arg(maxGroundedVectorBytes)
		})))
	if e.managed != nil {
		sel.Where(entsql.EQ("generation", e.photoGeneration()))
	}
	q, args := sel.Query()
	cached, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer func() { _ = cached.Close() }()
	sizes := map[string]int{}
	for cached.Next() {
		var key string
		var encoded []byte
		if err := cached.Scan(&key, &encoded); err != nil {
			return out, err
		}
		if len(encoded) == 0 {
			sizes[key] = 0
		} else if _, valid := decodeGroundedVector(encoded); valid {
			sizes[key] = len(encoded)
		}
	}
	if err := cached.Err(); err != nil {
		return out, err
	}
	for _, row := range rows {
		// Match the ordinary active item search candidate population.
		if row.Archived || (row.Edges.EntityType != nil && row.Edges.EntityType.IsLocation) {
			continue
		}
		identity := docs[row.ID].rich()
		collected := 0
		for _, original := range row.Edges.Attachments {
			pair, ok := attachmentref.PathsForPhoto(gid, original)
			if !ok {
				continue
			}
			out.Total++
			collected++
			if size, ok := sizes[e.groundedKey(row.ID, original.ID, pair.Primary, identity)]; ok {
				if size == 0 {
					out.NoSignal++
				} else {
					out.Indexed++
				}
			}
			if collected == 3 {
				break
			}
		}
	}
	out.Ready = out.Indexed+out.NoSignal == out.Total && out.Total <= maxGroundedEntries
	return out, nil
}

// GroundedIdentities returns the sanitized rich-text identity string for each
// active, non-location entity in gid. It builds documents from all rows in the
// group (with the same eager loads as Progress) before filtering so location
// paths match foreground search and Progress cache keys exactly.
func (e *EmbeddingEngine) GroundedIdentities(ctx context.Context, gid uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := e.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		Order(ent.Asc(entity.FieldID)).
		WithTag().WithFields().WithParent().WithEntityType().WithLocation().
		All(ctx)
	if err != nil {
		return nil, err
	}
	docs, err := e.experimentalDocs(ctx, gid, rows)
	if err != nil {
		return nil, err
	}
	if e.managed != nil {
		docs = projectedDocs(e.managed.photo, rows)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		if row.Archived || (row.Edges.EntityType != nil && row.Edges.EntityType.IsLocation) {
			continue
		}
		if id := docs[row.ID].rich(); id != "" {
			out[row.ID] = id
		}
	}
	return out, nil
}
