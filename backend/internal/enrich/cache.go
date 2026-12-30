package enrich

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// CachedFile is the reusable part of a file finding.
type CachedFile = spec.CachedFile

// ProductFindings records the reusable results of one file stage.
type ProductFindings = spec.ProductFindings

// IdentityKey returns a cache key only for an exact product.
func IdentityKey(id Identity) (string, bool) { return spec.IdentityKey(id) }

// itemCap reports whether a size cap, the item's or the collection's, kept a
// file out. Such a result must not be remembered: it changes when space frees.
func (s *stageWrite) itemCap() bool {
	item, all := sources.Refusal("item_cap").Sentence(""), sources.Refusal(collectionCap).Sentence("")
	return slices.ContainsFunc(s.decision.Files, func(o spec.FileOutcome) bool { return o.Blocker == item || o.Blocker == all })
}

func (s *stageWrite) saveFindings(state State) error {
	if s.def.Stage != StageDocuments && s.def.Stage != StageDrivers || s.rc.Identity == nil {
		return nil
	}
	key, ok := IdentityKey(*s.rc.Identity)
	if !ok {
		return nil
	}
	stage := string(s.def.Stage)
	if s.rc.FromCache != nil && state != StateRetry {
		return nil
	}
	if s.itemCap() || state != StateVerified && state != StateSearchExhausted {
		return s.tx.SaveProductCache(key, stage, nil)
	}
	entry := ProductFindings{State: state, Policy: s.rc.Settings.ProductPolicy(stage)}
	seen := map[string]bool{}
	for _, o := range s.decision.Files {
		if !accepted(o) || o.Link || o.SHA256 == "" || seen[o.SHA256] {
			continue
		}
		seen[o.SHA256] = true
		u, _ := repo.ParseExternalAttachmentURL(o.URL)
		u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
		entry.Files = append(entry.Files, CachedFile{Category: o.Category, URL: u.String(), SHA256: o.SHA256, Size: o.Size})
	}
	for _, v := range s.decision.Platforms {
		entry.Platforms = append(entry.Platforms, spec.PlatformStatus{Platform: v.Platform, Architecture: v.Architecture, Status: v.Status, SHA256: v.SHA256})
	}
	body := writerJSON(entry)
	if s.rc.Guard.Check(string(body)) != nil || state == StateVerified && len(entry.Files) == 0 && len(entry.Platforms) == 0 {
		body = nil
	}
	return s.tx.SaveProductCache(key, stage, body)
}

func (e *evaluation) reuseFiles(ctx context.Context) error {
	rc := e.rc
	if e.def.Stage != StageDocuments && e.def.Stage != StageDrivers || rc.Identity == nil {
		return nil
	}
	key, ok := IdentityKey(*rc.Identity)
	if !ok {
		return nil
	}
	stage := string(e.def.Stage)
	data, _, found, err := rc.Repos.Enrich.ProductCache(ctx, rc.GroupID, key, stage)
	if err != nil || !found {
		return err
	}
	var entry ProductFindings
	if json.Unmarshal(data, &entry) != nil || entry.Policy != rc.Settings.ProductPolicy(stage) || rc.Guard.Check(string(data)) != nil {
		return nil
	}
	for _, f := range entry.Files {
		u, ok := repo.ParseExternalAttachmentURL(f.URL)
		if !ok || !sources.PublicHost(u.Hostname()) || !sources.HostAllowed(u.Hostname(), allowedHosts(rc)) || !slices.Contains(e.def.Owns, "attachment:"+f.Category) || rc.Settings.MaxFileBytes > 0 && f.Size > rc.Settings.MaxFileBytes {
			return nil
		}
		live, err := rc.Repos.Enrich.HasEnrichFile(ctx, rc.GroupID, f.SHA256)
		if err != nil || !live {
			return err
		}
	}
	rc.FromCache = &entry
	return nil
}
