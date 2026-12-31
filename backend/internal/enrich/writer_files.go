package enrich

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const (
	duplicateFile   = "Already attached"
	manifestBasis   = "manifest"
	driverManifest  = "manifest:drivers"
	collectionCap   = "collection_cap"
	outsideCategory = "Outside this stage's categories"
	invalidFile     = "Invalid file proposal"
)

var fileVersion = regexp.MustCompile(spec.VersionPattern)

type fileSettlement struct {
	state  State
	reason string
}

// FilePlan is an attempt's classification against one inventory snapshot.
type FilePlan struct {
	Outcomes  []spec.FileOutcome
	Platforms []spec.PlatformStatus
	Manifest  []byte
	State     State
	Reason    string
	Current   []repo.EnrichAttachment
}

func fileStage(d Definition) bool {
	if d.Stage == StagePurchase {
		return false
	}
	for _, k := range d.Owns {
		if strings.HasPrefix(k, "attachment:") || strings.HasPrefix(k, "link:") || strings.HasPrefix(k, "manifest:") {
			return true
		}
	}
	return false
}

func validVersion(v string) bool { return v == "" || fileVersion.MatchString(v) }

func binaryCategory(c string) bool { return c == "driver" || c == "software" || c == "firmware" }

func matchesKind(category, kind string) bool {
	if binaryCategory(category) {
		return kind == "installer" || kind == "archive" || category == "firmware" && kind == "firmware"
	}
	return kind == "pdf" || kind == "image" || kind == "text"
}

func fileBound(rc *RunContext, f sources.Staged, page string) bool {
	if rc.Identity != nil && (modelMatch(rc.Identity.Model, f.Preview) || f.ServerFilename && modelMatch(rc.Identity.Model, f.Filename)) {
		return true
	}
	u, ok := repo.ParseExternalAttachmentURL(page)
	return ok && sources.HostAllowed(u.Hostname(), allowedHosts(rc)) && rc.Retrieved != nil && rc.Retrieved.HasURL(page) && !rc.Retrieved.deniedURL(page) && (rc.Retrieved.HasLink(page, f.URL) || rc.Retrieved.HasLink(page, f.FinalURL))
}

func accepted(f spec.FileOutcome) bool { return f.Skipped == "" || f.Skipped == duplicateFile }

func validTitle(rc *RunContext, title, host string) bool {
	return title != "" && attachmentcatalog.ValidText(title, 255) && rc.Guard.Check(title) == nil && (!strings.Contains(strings.ToLower(title), "official") || sources.HostAllowed(host, rc.Settings.TrustedDomains))
}

func linkOutcome(o spec.FileOutcome, code sources.Refusal, host string) spec.FileOutcome {
	o.Link = true
	o.Blocker = code.Sentence(host)
	o.Size = 0
	o.Filename = ""
	o.SHA256 = ""
	return o
}

func rejectedFile(why string) spec.FileOutcome { return spec.FileOutcome{Skipped: why} }

func classifyFile(rc *RunContext, d Definition, f FileProposal, cached *CachedFile) spec.FileOutcome {
	f.Title = strings.TrimSpace(f.Title)
	f.Blocker = ""
	if cached == nil && strings.HasPrefix(f.Handle, "cache:") {
		return rejectedFile(invalidFile)
	}
	prefix := "attachment:"
	if f.Handle == "" && cached == nil {
		prefix = "link:"
	}
	if _, ok := attachmentcatalog.Get(f.Category); !ok || !slices.Contains(d.Owns, prefix+f.Category) {
		return rejectedFile(outsideCategory)
	}
	if !validVersion(f.Version) || f.Platform != "" && !slices.Contains(spec.Platforms(), f.Platform) || rc.Guard.Check(f.Version) != nil || rc.Guard.Check(f.Platform) != nil {
		return rejectedFile(invalidFile)
	}
	return classifySource(rc, f, cached)
}

func classifySource(rc *RunContext, f FileProposal, cached *CachedFile) spec.FileOutcome {
	raw := f.Source.URL
	if rc.Guard.Check(raw) != nil || rc.Retrieved.deniedURL(raw) {
		return rejectedFile(invalidFile)
	}
	var staged sources.Staged
	if cached == nil && f.Handle != "" {
		if rc.Stager == nil {
			return rejectedFile(invalidFile)
		}
		var ok bool
		staged, ok = rc.Stager.Lookup(f.Handle)
		if !ok || raw != staged.URL && raw != staged.FinalURL || rc.Retrieved.deniedURL(staged.URL) {
			return rejectedFile(invalidFile)
		}
		raw = staged.FinalURL
	}
	u, ok := repo.ParseExternalAttachmentURL(raw)
	if !ok || !sources.PublicHost(u.Hostname()) || rc.Retrieved.deniedURL(raw) || rc.Guard.Check(raw) != nil || !validTitle(rc, f.Title, u.Hostname()) {
		return rejectedFile(invalidFile)
	}
	f.Source = Evidence{Kind: "retrieved", URL: raw}
	page := f.Page
	f.Page = ""
	o := spec.FileOutcome{FileProposal: f, URL: raw}
	if cached == nil && f.Handle == "" {
		if rc.Retrieved == nil || !rc.Retrieved.CanLink(raw) {
			return rejectedFile(invalidFile)
		}
		code := sources.Refusal("not_downloaded")
		host := u.Hostname()
		if rc.Stager != nil {
			for _, v := range rc.Stager.Refusals() {
				if v.URL == raw {
					code, host = v.Code, v.Host
				}
			}
		}
		return linkOutcome(o, code, host)
	}
	if !sources.HostAllowed(u.Hostname(), allowedHosts(rc)) {
		return rejectedFile(invalidFile)
	}
	if cached != nil {
		o.SHA256, o.Size = cached.SHA256, cached.Size
	} else {
		if !matchesKind(f.Category, staged.Kind) {
			return rejectedFile("Not the kind of file this category holds")
		}
		if !fileBound(rc, staged, page) {
			return linkOutcome(o, "no_model_match", u.Hostname())
		}
		o.SHA256, o.Size, o.Filename = staged.SHA256, staged.Size, staged.Filename
	}
	if rc.Settings.MaxFileBytes > 0 && o.Size > rc.Settings.MaxFileBytes {
		return linkOutcome(o, "too_large", u.Hostname())
	}
	return o
}

type fileInventory struct {
	hashes, links map[string]*uuid.UUID
	bytes         int64
	count         int
	// planned is what this plan adds, counted against the collection's ceiling.
	planned int64
}

func inventory(current []repo.EnrichAttachment) fileInventory {
	v := fileInventory{hashes: map[string]*uuid.UUID{}, links: map[string]*uuid.UUID{}}
	for _, a := range current {
		if a.Link {
			v.links[a.Path] = &a.ID
			continue
		}
		if a.SHA256 != "" {
			v.hashes[a.SHA256] = &a.ID
		}
		if a.ByEnrichment && a.Basis != manifestBasis {
			v.bytes += a.Size
		}
	}
	return v
}

func (v *fileInventory) checkFile(rc *RunContext, o spec.FileOutcome) spec.FileOutcome {
	if o.Skipped != "" || o.Link {
		return o
	}
	id, dup := v.hashes[o.SHA256]
	capBytes := rc.Settings.MaxItemBytes
	switch {
	case dup:
		o.Skipped, o.AttachmentID = duplicateFile, id
	case capBytes > 0 && o.Size > capBytes-v.bytes:
		return linkOutcome(o, "item_cap", "")
	case rc.collectionLeft != nil && o.Size > *rc.collectionLeft-v.planned:
		return linkOutcome(o, collectionCap, "")
	case v.count >= spec.MaxFiles:
		return rejectedFile("Too many files")
	default:
		v.count++
		v.bytes += o.Size
		v.planned += o.Size
		v.hashes[o.SHA256] = nil
	}
	v.links[o.URL] = o.AttachmentID
	return o
}

func proposals(rc *RunContext, d Definition, res Result) []spec.FileOutcome {
	var out []spec.FileOutcome
	if rc.FromCache != nil {
		for _, c := range rc.FromCache.Files {
			cat, _ := attachmentcatalog.Get(c.Category)
			out = append(out, classifyFile(rc, d, FileProposal{Category: c.Category, Title: cat.Label, Source: Evidence{URL: c.URL}}, &c))
		}
	} else {
		for _, f := range res.Files {
			out = append(out, classifyFile(rc, d, f, nil))
		}
	}
	return out
}

func (p *FilePlan) planLinks(rc *RunContext, d Definition, v fileInventory) {
	// Reserve the first slots for refusals, including those explicitly proposed.
	var priority, regular []int
	reserved := map[int]bool{}
	if rc.Stager != nil {
		for _, ref := range rc.Stager.Refusals() {
			if rc.Retrieved.deniedURL(ref.URL) {
				continue
			}
			idx := slices.IndexFunc(p.Outcomes, func(o spec.FileOutcome) bool {
				if !accepted(o) {
					return false
				}
				if o.URL == ref.URL {
					return true
				}
				if o.Handle != "" {
					f, ok := rc.Stager.Lookup(o.Handle)
					return ok && f.URL == ref.URL
				}
				return false
			})
			if idx < 0 {
				u, ok := repo.ParseExternalAttachmentURL(ref.URL)
				if !ok {
					continue
				}
				title := strings.TrimSpace(ref.Title)
				if !validTitle(rc, title, u.Hostname()) {
					title = path.Base(u.Path)
					if title == "." || title == "/" || !validTitle(rc, title, u.Hostname()) {
						title = u.Hostname()
					}
				}
				o := classifyFile(rc, d, FileProposal{Category: ref.Category, Title: title, Source: Evidence{URL: ref.URL}}, nil)
				if o.Skipped != "" {
					continue
				}
				idx = len(p.Outcomes)
				p.Outcomes = append(p.Outcomes, o)
			}
			if p.Outcomes[idx].Link && !reserved[idx] {
				priority = append(priority, idx)
				reserved[idx] = true
			}
		}
	}
	for i, o := range p.Outcomes {
		if o.Link && !reserved[i] {
			regular = append(regular, i)
		}
	}
	count := 0
	for _, i := range append(priority, regular...) {
		o := &p.Outcomes[i]
		u, _ := repo.ParseExternalAttachmentURL(o.URL)
		key := u.String()
		o.URL, o.Source.URL = key, key
		if !slices.Contains(d.Owns, "link:"+o.Category) || rc.Guard.Check(o.Blocker) != nil {
			*o = rejectedFile(invalidFile)
			continue
		}
		if id, ok := v.links[key]; ok {
			o.Skipped, o.AttachmentID = duplicateFile, id
			continue
		}
		if count >= spec.MaxLinks {
			o.Skipped = "Too many links"
			continue
		}
		count++
		v.links[key] = nil
	}
}

// PlanFiles performs no database or storage operations. The writer repeats
// this classification against the originals protected by the storage lock.
func PlanFiles(rc *RunContext, d Definition, res Result, current []repo.EnrichAttachment) FilePlan {
	p := FilePlan{Current: current, State: res.State, Reason: res.Reason}
	if p.State == "" {
		p.State = StateVerified
	}
	if p.State == StateRetry {
		return p
	}
	if rc.FromCache != nil {
		res.Platforms = rc.FromCache.Platforms
	}
	if len(res.Platforms) > spec.MaxPlatforms {
		p.State, p.Reason = StateRetry, "Too many platforms"
		return p
	}
	v := inventory(current)
	for _, o := range proposals(rc, d, res) {
		p.Outcomes = append(p.Outcomes, v.checkFile(rc, o))
	}
	p.planLinks(rc, d, v)
	if slices.Contains(d.Owns, driverManifest) {
		p.normalizePlatforms(rc, res.Platforms)
	}
	if d.Settle != nil {
		d.Settle(rc, res, &p)
	}
	if len(p.Platforms) > 0 && (p.State == StateVerified || p.State == StateSearchExhausted) && rc.Identity != nil {
		b := BuildManifest(*rc.Identity, p.Platforms, p.Outcomes)
		if len(b) > spec.MaxManifestBytes || rc.Guard.Check(string(b)) != nil || !attachmentcatalog.ValidText(manifestTitle(*rc.Identity, "2006-01-02"), 255) {
			p.State, p.Reason = StateRetry, "The manifest could not be saved"
		} else {
			p.Manifest = b
			for _, a := range current {
				if a.Basis == manifestBasis {
					if a.SHA256 == fileHash(b) {
						p.Manifest = nil
					}
					break
				}
			}
			if rc.collectionLeft != nil && int64(len(p.Manifest)) > *rc.collectionLeft-v.planned {
				p.Manifest, p.State, p.Reason = nil, StateRetry, sources.Refusal(collectionCap).Sentence("")
			}
		}
	}
	return p
}

func (p *FilePlan) normalizePlatforms(rc *RunContext, rows []spec.PlatformStatus) {
	for _, row := range rows {
		if !slices.Contains(spec.Platforms(), row.Platform) || !slices.Contains(spec.Architectures(), row.Architecture) || !slices.Contains(spec.PlatformStatuses(), row.Status) || !validVersion(row.Version) || rc.Guard.Check(row.Version) != nil {
			continue
		}
		handle, hash := row.Handle, row.SHA256
		row.Handle, row.SHA256 = "", ""
		if row.Status == "archived" {
			row.Status, row.URL = "unavailable", ""
			for _, o := range p.Outcomes {
				if !accepted(o) || o.Link || !binaryCategory(o.Category) {
					continue
				}
				if rc.FromCache != nil && hash != "" && hash == o.SHA256 || rc.FromCache == nil && handle != "" && handle == o.Handle {
					row.Status, row.SHA256, row.URL = "archived", o.SHA256, o.URL
					break
				}
			}
		} else if rc.Retrieved == nil || !rc.Retrieved.HasURL(row.URL) || rc.Retrieved.deniedURL(row.URL) || rc.Guard.Check(row.URL) != nil {
			row.URL = ""
		}
		if rc.Guard.Check(string(writerJSON(row))) == nil {
			p.Platforms = append(p.Platforms, row)
		}
	}
}
