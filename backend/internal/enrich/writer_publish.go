package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

var errReplan = errors.New("attachment plan changed")
var errMissingCopy = errors.New("cached original is missing")

// Rebuild projections from durable decisions, including after a lease reap.
func simulatedFiles(run repo.EnrichRun, stage Stage) ([]repo.EnrichAttachment, error) {
	var out []repo.EnrichAttachment
	for _, name := range spec.Stages() {
		if name == stage {
			break
		}
		for _, row := range run.Stages {
			if row.Stage != string(name) || len(row.Decision) == 0 {
				continue
			}
			var d Decision
			if err := json.Unmarshal(row.Decision, &d); err != nil {
				return nil, err
			}
			if !d.Simulated {
				continue
			}
			for _, o := range d.Files {
				if o.Skipped == "" {
					out = append(out, repo.EnrichAttachment{Category: o.Category, ByEnrichment: true, Size: o.Size, SHA256: o.SHA256, Link: o.Link, Path: o.URL})
				}
			}
		}
	}
	return out, nil
}

// lockedFiles reads the item's attachments and what the collection may still
// archive, both under the publication lock.
func lockedFiles(rc *RunContext, tx *repo.EnrichWrite) ([]repo.EnrichAttachment, error) {
	left, err := tx.ArchivedLeft()
	if err != nil {
		return nil, err
	}
	rc.collectionLeft = &left
	return tx.Attachments()
}

func readFiles(ctx context.Context, rc *RunContext, d Definition) ([]repo.EnrichAttachment, error) {
	left, err := rc.Repos.Enrich.ArchivedLeft(ctx, rc.GroupID)
	if err != nil {
		return nil, err
	}
	rc.collectionLeft = &left
	items, err := rc.Repos.Enrich.Attachments(ctx, rc.GroupID, rc.EntityID)
	if err != nil || !rc.DryRun {
		return items, err
	}
	run, err := rc.Repos.Enrich.Run(ctx, rc.GroupID, rc.RunID)
	if err != nil {
		return nil, err
	}
	extra, err := simulatedFiles(run, d.Stage)
	return append(items, extra...), err
}

func (s *stageWrite) digests(ctx context.Context, res Result) ([]repo.EnrichDigests, error) {
	sizes := map[int64]bool{}
	if res.State != StateRetry {
		for _, o := range proposals(s.rc, s.def, res) {
			if o.SHA256 != "" {
				sizes[o.Size] = true
			}
		}
	}
	var out []repo.EnrichDigests
	for _, size := range slices.Sorted(maps.Keys(sizes)) {
		d, err := s.rc.Repos.Attachments.EnrichDigests(ctx, s.rc.GroupID, s.rc.EntityID, size)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func fillDigests(items []repo.EnrichAttachment, digests []repo.EnrichDigests) {
	for i, a := range items {
		if !a.Link && a.SHA256 == "" {
			for _, d := range digests {
				if hash := d.SHA256(a.ID); hash != "" {
					items[i].SHA256 = hash
					break
				}
			}
		}
	}
}

func (s *stageWrite) claim(ctx context.Context, p FilePlan, blobs map[string]repo.EnrichBlob) error {
	if s.rc.DryRun || p.State == StateRetry {
		return nil
	}
	paths := map[string]string{}
	if s.rc.FromCache == nil {
		for _, o := range p.Outcomes {
			if o.Link || o.Skipped != "" {
				continue
			}
			f, ok := s.rc.Stager.Lookup(o.Handle)
			if !ok {
				return repo.ErrAttachmentRetry
			}
			paths[o.SHA256] = f.Path
		}
	}
	if p.Manifest != nil {
		paths[fileHash(p.Manifest)] = ""
	}
	claimCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		var b repo.EnrichBlob
		var err error
		if paths[key] == "" {
			b, err = s.rc.Repos.Attachments.StageEnrichFile(claimCtx, s.rc.GroupID, bytes.NewReader(p.Manifest))
		} else {
			f, openErr := os.Open(paths[key])
			if openErr != nil {
				return openErr
			}
			b, err = s.rc.Repos.Attachments.StageEnrichFile(claimCtx, s.rc.GroupID, f)
			_ = f.Close()
		}
		if err != nil {
			return err
		}
		blobs[key] = b
		if b.SHA256() != key {
			return repo.ErrAttachmentRetry
		}
	}
	return nil
}

func (w *Writer) applyFiles(ctx context.Context, s *stageWrite, res Result) (Decision, error) {
	if s.def.Stage == StageGarage && res.State == StateNotApplicable {
		res.Files = nil
		res.Changes = nil
	}
	err := w.filePass(ctx, s, res)
	if errors.Is(err, errReplan) {
		err = w.filePass(ctx, s, res)
	}
	if err == nil {
		return s.decision, nil
	}
	if !errors.Is(err, errReplan) && !errors.Is(err, repo.ErrAttachmentRetry) && !errors.Is(err, errMissingCopy) {
		return Decision{}, err
	}
	reason := "The item's attachments changed during the run"
	if errors.Is(err, errMissingCopy) {
		reason = "The cached copy is no longer available"
	}
	rc := s.rc
	queued := false
	replan := errors.Is(err, errReplan)
	s.decision = Decision{Simulated: rc.DryRun}
	err = w.store.ApplyFiles(ctx, rc.GroupID, rc.RunID, rc.Token, func(tx *repo.EnrichWrite) error {
		s.tx = tx
		run, err := tx.Run()
		if err != nil {
			return err
		}
		if replan && !retried(run, s.def.Stage) {
			queued = true
			return s.queueInputRetry()
		}
		return s.finish(run, retry(reason))
	})
	if err == nil && queued {
		return Decision{}, ErrStaleInput
	}
	return s.decision, err
}

func (w *Writer) filePass(ctx context.Context, s *stageWrite, res Result) error {
	rc, d := s.rc, s.def
	digests, err := s.digests(ctx, res)
	if err != nil {
		return err
	}
	items, err := readFiles(ctx, rc, d)
	if err != nil {
		return err
	}
	fillDigests(items, digests)
	plan := PlanFiles(rc, d, res, items)
	blobs := map[string]repo.EnrichBlob{}
	defer func() {
		for _, b := range blobs {
			rc.Repos.Attachments.AbandonEnrichFile(ctx, b)
		}
	}()
	if err := s.claim(ctx, plan, blobs); err != nil {
		return err
	}
	queued, published := false, false
	err = w.store.ApplyFiles(ctx, rc.GroupID, rc.RunID, rc.Token, func(tx *repo.EnrichWrite) error {
		s.tx = tx
		run, err := tx.Run()
		if err != nil {
			return err
		}
		if run.EntityID == nil || *run.EntityID != rc.EntityID {
			return repo.ErrLeaseLost
		}
		s.item, err = tx.Item()
		if err != nil {
			return err
		}
		// An owner may have removed a trusted site or lowered a limit since
		// the files were researched. Both plans would agree under the old policy.
		if proceed, err := s.checkFileInputs(run, res, &queued); !proceed {
			return err
		}
		if !rc.DryRun && plan.State != StateRetry {
			if err := saveDigests(tx, digests); err != nil {
				return err
			}
		}
		current, err := lockedFiles(rc, tx)
		if err != nil {
			return err
		}
		if rc.DryRun {
			extra, err := simulatedFiles(run, d.Stage)
			if err != nil {
				return err
			}
			current = append(current, extra...)
			fillDigests(current, digests)
		}
		locked := PlanFiles(rc, d, res, current)
		locked.Current, plan.Current = nil, nil
		if !reflect.DeepEqual(locked, plan) || rc.settlement != nil && *rc.settlement != (fileSettlement{locked.State, locked.Reason}) {
			return errReplan
		}
		res.State, res.Reason = locked.State, locked.Reason
		res.Platforms = locked.Platforms
		s.decision.Platforms = locked.Platforms
		if proceed, err := w.applyMixed(s, &res, run); !proceed {
			return err
		}
		if locked.State != StateRetry {
			s.decision.Files = locked.Outcomes
			if !rc.DryRun {
				if err := s.publish(blobs, locked.Manifest); err != nil {
					return err
				}
				published = true
			}
			for i := range s.decision.Files {
				s.decision.Files[i].Handle = ""
			}
		}
		return s.finish(run, res)
	})
	if err == nil && queued {
		return ErrStaleInput
	}
	if err == nil && published {
		clear(blobs)
	}
	return err
}

func (s *stageWrite) publish(blobs map[string]repo.EnrichBlob, manifest []byte) error {
	ids := map[string]uuid.UUID{}
	day := time.Now().UTC().Format(time.DateOnly)
	for i := range s.decision.Files {
		o := &s.decision.Files[i]
		if o.Skipped != "" {
			continue
		}
		basis, f := s.presentation(*o, day)
		s.tx.HistoryBasis(basis, writerJSON(o.Source))
		var id uuid.UUID
		var err error
		switch {
		case o.Link:
			id, err = s.tx.AddLink(o.URL, f)
		case s.rc.FromCache != nil:
			var ok bool
			id, ok, err = s.tx.CopyFile(o.SHA256, f)
			if err == nil && !ok {
				return errMissingCopy
			}
		default:
			id, err = s.tx.AddFile(blobs[o.SHA256], f)
		}
		if err != nil {
			return err
		}
		o.AttachmentID = &id
		ids[o.URL] = id
		if !o.Link {
			ids[o.SHA256] = id
		}
	}
	for i := range s.decision.Files {
		o := &s.decision.Files[i]
		if o.Skipped == duplicateFile && o.AttachmentID == nil {
			key := o.SHA256
			if o.Link {
				key = o.URL
			}
			if id, ok := ids[key]; ok {
				o.AttachmentID = &id
			}
		}
	}
	if manifest == nil {
		return nil
	}
	id := s.rc.Identity
	title := manifestTitle(*id, day)
	s.tx.HistoryBasis(manifestBasis, nil)
	_, err := s.tx.AddFile(blobs[fileHash(manifest)], repo.EnrichFile{Title: title, Category: "technical_reference", Filename: "driver-manifest.md", MIME: "text/markdown"})
	return err
}

func (s *stageWrite) presentation(o spec.FileOutcome, day string) (string, repo.EnrichFile) {
	u, _ := repo.ParseExternalAttachmentURL(o.URL)
	basis := "link"
	if sources.HostAllowed(u.Hostname(), s.rc.Settings.TrustedDomains) {
		basis = "manufacturer"
	} else if sources.HostAllowed(u.Hostname(), s.rc.Settings.ApprovedArchives) {
		basis = "archive"
	}
	f := repo.EnrichFile{Category: o.Category, Title: o.Title, Filename: o.Filename, Version: o.Version, Description: o.Blocker}
	if o.Link {
		return basis, f
	}
	f.Metadata = map[string]any{"checksum": o.SHA256, "checksumAlgorithm": "SHA-256"}
	if len(o.URL) <= 2048 {
		f.Metadata["sourceUrl"] = o.URL
	}
	f.Description = "Source: " + o.URL + ". Retrieved " + day + "."
	if basis == "archive" {
		f.Description = "Archived copy from " + strings.ToLower(u.Hostname()) + ". " + f.Description
	}
	if o.Platform != "" {
		f.Description += " Platform: " + o.Platform + "."
	}
	if s.rc.FromCache != nil {
		f.Description = "Source: " + o.URL + ". Copied from this collection's earlier research."
	}
	return basis, f
}

// outdated gives the reason a file result may not be published: the stored
// download policy differs from the one the attempt researched under, or the
// item changed again after its one retry. Replanning attachments cannot
// refresh the identity the files were researched for.
func outdated(rc *RunContext, tx *repo.EnrichWrite, stage Stage, itemChanged bool) (string, error) {
	if rc.filePolicy != "" {
		settings, err := tx.Settings()
		if err != nil {
			return "", err
		}
		if settings.ProductPolicy(string(stage)) != rc.filePolicy {
			return "The download settings changed while files were researched", nil
		}
	}
	if itemChanged {
		return "The item changed while its files were researched", nil
	}
	return "", nil
}

func saveDigests(tx *repo.EnrichWrite, digests []repo.EnrichDigests) error {
	for _, v := range digests {
		if err := tx.SaveEnrichDigests(v); err != nil {
			return err
		}
	}
	return nil
}

func (s *stageWrite) checkFileInputs(run repo.EnrichRun, res Result, queued *bool) (bool, error) {
	if s.def.Stage == StageGarage && res.State == StateNotApplicable {
		return false, s.finish(run, res)
	}
	changed := s.inputChanged(res)
	if s.def.Stage == StageWarranty {
		now := warrantySnapshot(s.item)
		if s.rc.DryRun {
			var err error
			now, err = now.simulated(run)
			if err != nil {
				return false, err
			}
		}
		changed = changed || now != s.rc.warranty
		if changed && retried(run, s.def.Stage) {
			return false, s.finish(run, Result{State: StateUnresolved, Reason: "Warranty inputs changed again"})
		}
	}
	// A changed item is not evaluated again for a product file stage: the
	// run's product identity was settled from the old fields, and a second
	// evaluation would research or reuse cached files for that old product.
	// The same holds when the item changed between Identify and this stage's
	// snapshot. Warranty may try once more when its own inputs changed, but
	// it researches the same identified product, so a moved identity stops it too.
	moved := identityMoved(s.rc.Identity, s.item)
	stale := changed || moved
	if s.def.Stage == StageWarranty {
		stale = moved || changed && retried(run, s.def.Stage)
	}
	reason, err := outdated(s.rc, s.tx, s.def.Stage, stale)
	if err != nil {
		return false, err
	}
	if reason != "" {
		return false, s.finish(run, retry(reason))
	}
	if changed {
		*queued = true
		return false, s.queueInputRetry()
	}
	return true, nil
}

func (w *Writer) applyMixed(s *stageWrite, res *Result, run repo.EnrichRun) (bool, error) {
	switch s.def.Stage {
	case StageIdentify, StageRecord, StageDocuments, StageDrivers, StagePurchase, StageValue, StageCable, StageVerify:
		return true, nil
	case StageGarage:
		err := s.writeGarage(res, w.stop)
		if errors.Is(err, errVehicleMoved) {
			return false, s.finish(run, retry("The vehicle changed while it was researched"))
		}
		if err != nil {
			return false, err
		}
	case StageWarranty:
		if err := s.applyWarranty(res); err != nil {
			return false, err
		}
		if res.State != StateVerified {
			return false, s.finish(run, *res)
		}
	}
	return true, nil
}
