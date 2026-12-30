package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichproductcache"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const productCacheLifetime = 180 * 24 * time.Hour

// ProductPolicy fingerprints the stage's effective research and file settings.
func (s EnrichSettings) ProductPolicy(stage string) string {
	sorted := func(values []string) []string {
		result := append([]string{}, values...)
		slices.Sort(result)
		return slices.Compact(result)
	}
	var enabled []string
	for name, cfg := range s.Sources {
		if cfg.Enabled && slices.Contains(cfg.Stages, stage) {
			enabled = append(enabled, name)
		}
	}
	search := s.SearchBackend
	if search == "" {
		search = enrichDefaultSearch
	}
	data, _ := json.Marshal([]any{sorted(s.TrustedDomains), sorted(s.ApprovedArchives), sorted(enabled), search, s.MaxFileBytes, s.MaxItemBytes, s.Conventions})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cacheStage(stage string) bool {
	return stage == string(spec.StageDocuments) || stage == string(spec.StageDrivers)
}

// ProductCache returns fresh research only under the current collection policy.
func (r *EnrichRepository) ProductCache(ctx context.Context, gid uuid.UUID, key, stage string) (json.RawMessage, time.Time, bool, error) {
	if key == "" || !cacheStage(stage) {
		return nil, time.Time{}, false, nil
	}
	row, err := r.db.EnrichProductCache.Query().Where(enrichproductcache.GroupID(gid), enrichproductcache.IdentityKey(key), enrichproductcache.Stage(stage), enrichproductcache.UpdatedAtGTE(time.Now().Add(-productCacheLifetime))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	s, err := r.Settings(ctx, gid)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	var entry spec.ProductFindings
	if json.Unmarshal([]byte(row.Body), &entry) != nil || entry.Policy != s.ProductPolicy(stage) {
		return nil, time.Time{}, false, nil
	}
	return json.RawMessage(row.Body), row.UpdatedAt, true, nil
}

// SaveProductCache atomically replaces a stage's findings. A nil body
// invalidates earlier research when the new decision cannot be reused.
func (w *EnrichWrite) SaveProductCache(key, stage string, body json.RawMessage) error {
	if err := w.checkWrite(); err != nil {
		return err
	}
	if !cacheStage(stage) || key == "" || len(key) > 64 {
		return enrichInvalid("invalid product cache key or stage")
	}
	gid := w.run.GroupID
	if body == nil {
		_, err := w.tx.EnrichProductCache.Delete().Where(enrichproductcache.GroupID(gid), enrichproductcache.IdentityKey(key), enrichproductcache.Stage(stage)).Exec(w.ctx)
		return err
	}
	var entry spec.ProductFindings
	if json.Unmarshal(body, &entry) != nil || entry.Policy == "" || (entry.State != spec.StateVerified && entry.State != spec.StateSearchExhausted) || len(entry.Files) > spec.MaxFiles || len(entry.Platforms) > spec.MaxPlatforms {
		return enrichInvalid("invalid product findings")
	}
	for i, file := range entry.Files {
		u, ok := ParseExternalAttachmentURL(file.URL)
		if !ok {
			return enrichInvalid("invalid cached address")
		}
		u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
		entry.Files[i].URL = u.String()
	}
	for i, p := range entry.Platforms {
		if !slices.Contains(spec.Platforms(), p.Platform) || !slices.Contains(spec.Architectures(), p.Architecture) || !slices.Contains(spec.PlatformStatuses(), p.Status) {
			return enrichInvalid("invalid cached platform")
		}
		entry.Platforms[i] = spec.PlatformStatus{Platform: p.Platform, Architecture: p.Architecture, Status: p.Status, SHA256: p.SHA256}
	}
	clean, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return w.tx.Exec(w.ctx, `INSERT INTO enrich_product_cache(id,group_id,identity_key,stage,body,created_at,updated_at)
 VALUES ($1,$2,$3,$4,$5,$6,$6) ON CONFLICT(group_id,identity_key,stage)
 DO UPDATE SET body=excluded.body, updated_at=excluded.updated_at`, uuid.New(), gid, key, stage, string(clean), time.Now().UTC())
}

// ClearProductCache discards only this collection's research.
func (r *EnrichRepository) ClearProductCache(ctx context.Context, gid uuid.UUID) (int, error) {
	return r.db.EnrichProductCache.Delete().Where(enrichproductcache.GroupID(gid)).Exec(ctx)
}
