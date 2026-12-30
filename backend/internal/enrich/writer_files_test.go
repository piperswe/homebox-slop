package enrich

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

const fileTestRetrieved = "retrieved"
const fileTestManual = "manual"
const (
	fileTestArchived = "archived"
	fileTestBuiltIn  = "built_in"
)
const fileTestLinux = "linux"
const testDriverCategory = "driver"
const exactLevel = "exact"

func driverFixture(t *testing.T, name string) (Definition, *RunContext, Result) {
	t.Helper()
	d, ok := Lookup(StageDrivers)
	require.True(t, ok)
	_, rc := fileToolsFixture(t)
	rc.Settings.TrustedDomains = []string{fileTestHost}
	out, err := download(fileContext(t, name), rc, []byte(downloadArgs))
	require.NoError(t, err)
	h := out.Value.(map[string]any)["handle"].(string)
	return d, rc, Result{State: StateVerified, Files: []FileProposal{{Category: testDriverCategory, Handle: h, Title: "Driver", Source: Evidence{Kind: fileTestRetrieved, URL: testFileURL}}}}
}

func TestWriterFiles_RejectsUnownedOrUnknownCategory(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	for _, c := range []string{fileTestManual, "missing"} {
		r.Files[0].Category = c
		require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
	}
}

func TestWriterFiles_RejectsHandleFromAnotherAttempt(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files[0].Handle = "unknown"
	require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
}

func TestProductCache_ModelCannotUseCacheHandle(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files[0].Handle = "cache:abc"
	require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
}

func TestWriterFiles_SkipsDuplicateBySHA(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	a := repo.EnrichAttachment{ID: uuid.New(), Title: "Driver", Filename: "X10.exe", Size: 8, Category: testDriverCategory}
	f := PlanFiles(rc, d, r, []repo.EnrichAttachment{a}).Outcomes[0]
	require.Empty(t, f.Skipped)
	require.NotEmpty(t, f.SHA256)
	a.SHA256 = f.SHA256
	f = PlanFiles(rc, d, r, []repo.EnrichAttachment{a}).Outcomes[0]
	require.Equal(t, "Already attached", f.Skipped)
	require.Equal(t, &a.ID, f.AttachmentID)
}

func TestWriterFiles_ItemCapBecomesLabeledLink(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	rc.Settings.MaxItemBytes = 10
	current := []repo.EnrichAttachment{{ByEnrichment: true, Size: 6}}
	f := PlanFiles(rc, d, r, current).Outcomes[0]
	require.True(t, f.Link)
	require.Equal(t, "Item size cap reached", f.Blocker)
	current = append(current, repo.EnrichAttachment{Link: true, Path: testFileURL})
	require.NotEmpty(t, PlanFiles(rc, d, r, current).Outcomes[0].Skipped)
	rc.Settings.MaxItemBytes = 0
	require.False(t, PlanFiles(rc, d, r, current).Outcomes[0].Link)
}

func TestWriterFiles_LinkNeedsRetrievedURL(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files[0].Handle = ""
	for _, u := range []string{"https://example.com/new", "http://127.0.0.1/a.pdf", "http://printer.lan/a.pdf", testFileURL} {
		rc.Retrieved.Attempted(u)
		rc.Retrieved.Deny(testFileURL)
		r.Files[0].Source.URL = u
		require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
	}
}

func TestWriterFiles_BlockedDownloadBecomesLabeledLink(t *testing.T) {
	d, rc := fileToolsFixture(t)
	_, err := download(t.Context(), rc, []byte(downloadArgs))
	require.NoError(t, err)
	r := Result{State: StateNotApplicable, Files: []FileProposal{{Category: testDriverCategory, Source: Evidence{URL: testFileURL}, Blocker: "invented"}}}
	p := PlanFiles(rc, d, r, nil)
	require.Len(t, p.Outcomes, 2)
	require.Contains(t, string(wj(p.Outcomes)), "not one of")
	require.NotContains(t, string(wj(p.Outcomes)), "invented")
	rc.Retrieved.Deny(testFileURL)
	r.Files = nil
	require.Empty(t, PlanFiles(rc, d, r, nil).Outcomes)
}

func TestWriterFiles_OfficialOnlyFromManufacturerDomain(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files[0].Title = "Official package"
	rc.Settings.TrustedDomains = nil
	rc.Settings.ApprovedArchives = []string{fileTestHost}
	require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
}

func TestWriterFiles_ContextualProof(t *testing.T) {
	d, rc, r := driverFixture(t, "X100.exe")
	for _, page := range []string{"https://other.org/page", "https://example.com/page"} {
		r.Files[0].Page = page
		rc.Retrieved.Fetched(page)
		rc.Retrieved.Linked(page, testFileURL, false)
		rc.Retrieved.Linked(page, "https://example.com/other", true)
		require.Equal(t, "No page tied this file to the exact model", PlanFiles(rc, d, r, nil).Outcomes[0].Blocker)
		rc.Retrieved.Linked(page, testFileURL, true)
		require.Equal(t, strings.Contains(page, "other"), PlanFiles(rc, d, r, nil).Outcomes[0].Link)
	}
	r.Files[0].Category = "release_notes"
	require.NotEmpty(t, PlanFiles(rc, d, r, nil).Outcomes[0].Skipped)
}

func TestWriterFiles_Bounds(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files = nil
	for i := range 30 {
		u := fmt.Sprintf("https://example.com/%d", i)
		rc.Retrieved.Linkable(u)
		r.Files = append(r.Files, FileProposal{Title: "link", Category: testDriverCategory, Source: Evidence{URL: u}})
	}
	p := PlanFiles(rc, d, r, nil)
	require.Len(t, p.Outcomes, 30)
	require.Equal(t, "Too many links", p.Outcomes[24].Skipped)
	r.Platforms = make([]spec.PlatformStatus, 33)
	require.Equal(t, StateRetry, PlanFiles(rc, d, r, nil).State)
	r.Platforms = []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestBuiltIn, URL: "https://invented.org"}}
	for i := range r.Files {
		r.Files[i].Source.URL += strings.Repeat("x", 3000)
		rc.Retrieved.Linkable(r.Files[i].Source.URL)
	}
	p = PlanFiles(rc, d, r, nil)
	require.Empty(t, p.Platforms[0].URL)
	require.Equal(t, StateRetry, p.State)
	require.Empty(t, p.Manifest)
}

func withDriver(t *testing.T, dry bool, fn func(*writerFixture, Result)) {
	t.Helper()
	writerTest(t, StageDrivers, dry, func(f *writerFixture) {
		d, rc, r := driverFixture(f.T, "X10.exe")
		f.def = d
		f.Stager = rc.Stager
		f.Retrieved = rc.Retrieved
		f.Settings = rc.Settings
		f.Identity = rc.Identity
		fn(f, r)
	})
}

func TestWriterFiles_UploadsIntoOwnedCategory(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		o := f.result(r).Files[0]
		require.NotNil(f.T, o.AttachmentID)
		h := f.history()
		require.Len(f.T, h, 1)
		require.Equal(f.T, repo.ActorEnrichment, h[0].Actor.Kind)
		require.Equal(f.T, "manufacturer", h[0].Basis)
	})
}

func TestWriterFiles_DryRunStagesNothing(t *testing.T) {
	withDriver(t, true, func(f *writerFixture, r Result) {
		d := f.result(r)
		require.True(f.T, d.Simulated)
		require.Nil(f.T, d.Files[0].AttachmentID)
		require.Empty(f.T, f.history())
		require.Empty(f.T, f.item().Attachments)
	})
}

func TestWriterFiles_ArchiveCopyIsLabeled(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		f.Settings.TrustedDomains = nil
		f.Settings.ApprovedArchives = []string{fileTestHost}
		f.result(r)
		items, err := f.Repos.Enrich.Attachments(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.Contains(f.T, items[0].Description, "Archived copy from example.com")
		require.Equal(f.T, "archive", items[0].Basis)
	})
}

func TestUndo_RemovesAttachmentsAndLinksOfRun(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		u := "https://example.org/link"
		f.Retrieved.Linkable(u)
		r.Files = append(r.Files, FileProposal{Category: testDriverCategory, Title: "Link", Source: Evidence{URL: u}})
		f.result(r)
		require.Equal(f.T, 2, f.undo().Removed)
		require.Zero(f.T, f.undo().Removed)
		require.Empty(f.T, f.item().Attachments)
	})
}

func TestDrivers_SameBinaryForTwoPlatformsStoredOnce(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		for _, os := range []string{fileTestLinux, "windows"} {
			r.Platforms = append(r.Platforms, spec.PlatformStatus{Platform: os, Architecture: "any", Status: fileTestArchived, Handle: r.Files[0].Handle})
		}
		r.Files = append(r.Files, r.Files[0])
		d := f.result(r)
		require.Len(f.T, f.item().Attachments, 2)
		require.Equal(f.T, d.Files[0].AttachmentID, d.Files[1].AttachmentID)
		for _, p := range d.Platforms {
			require.Equal(f.T, d.Files[0].SHA256, p.SHA256)
			require.Empty(f.T, p.Handle)
		}
	})
}

func TestBuildManifest_ListsEveryPlatformAndFile(t *testing.T) {
	ps := []spec.PlatformStatus{{Platform: "windows", Architecture: "any", Version: "2", Status: fileTestArchived, SHA256: "abc", URL: testFileURL}, {Platform: fileTestLinux, Architecture: "arm64", Status: fileTestBuiltIn}}
	fs := []spec.FileOutcome{{Filename: "file.exe", SHA256: "abc", URL: testFileURL}, {Link: true, URL: "https://example.org/x"}}
	b := BuildManifest(Identity{}, ps, fs)
	for _, s := range []string{"windows", fileTestLinux, "arm64", "abc", "file.exe", "example.org"} {
		require.Contains(t, string(b), s)
	}
	ps[0], ps[1] = ps[1], ps[0]
	require.Equal(t, b, BuildManifest(Identity{}, ps, fs))
}

func TestDocuments_LinkBlockerComesFromTheStager(t *testing.T) {
	d, rc := fileToolsFixture(t)
	d.Stage = StageDocuments
	d.Owns = []string{"link:manual", "attachment:manual"}
	_, err := download(t.Context(), rc, []byte(strings.ReplaceAll(downloadArgs, testDriverCategory, fileTestManual)))
	require.NoError(t, err)
	p := PlanFiles(rc, d, Result{State: StateVerified, Files: []FileProposal{{Category: fileTestManual, Title: "Guide", Blocker: "invented", Source: Evidence{URL: testFileURL}}}}, nil)
	require.Len(t, p.Outcomes, 1)
	require.Equal(t, "example.com is not one of the collection's trusted download sites", p.Outcomes[0].Blocker)
}

func TestDocuments_UnverifiedDomainDownloadsOnlyFromArchives(t *testing.T) {
	_, rc := fileToolsFixture(t)
	rc.Identity.ManufacturerDomain = fileTestHost
	rc.Settings.ApprovedArchives = []string{"example.org"}
	require.Equal(t, []string{"example.org"}, allowedHosts(rc))
}

func TestProductCache_FullItemDoesNotPoisonEmptyItem(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		f.Settings.MaxItemBytes = 10
		f.Identity = &Identity{Brand: "Brand", Level: exactLevel, Model: "X10"}
		f.result(Result{State: StateSearchExhausted})
		require.Equal(f.T, 1, f.db.EnrichProductCache.Query().CountX(f.Context))
		f.Settings.MaxItemBytes = 1
		require.True(f.T, f.result(r).Files[0].Link)
		require.Zero(f.T, f.db.EnrichProductCache.Query().CountX(f.Context))
		mem, err := f.Repos.Enrich.Memory(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.NotContains(f.T, mem, "drivers")
	})
}

func TestWriterFiles_ReplansWhenAttachmentsChange(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		calls := 0
		f.def.Settle = func(_ *RunContext, _ Result, _ *FilePlan) {
			calls++
			if calls == 1 {
				d := f.def
				d.Settle = nil
				_, err := f.Apply(f.Context, f.RunContext, d, f.in, r)
				require.NoError(f.T, err)
			}
		}
		d := f.result(r)
		require.Equal(f.T, "Already attached", d.Files[0].Skipped)
		require.Len(f.T, f.item().Attachments, 1)
		require.GreaterOrEqual(f.T, calls, 4)
	})
}

func TestUndo_ReferencedFileIsKept(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		id := *f.result(r).Files[0].AttachmentID
		f.db.GarageDocument.Create().SetEntityID(f.EntityID).SetAttachmentID(id).SetTitle("Driver").SetCategory("other").SaveX(f.Context)
		report := f.undo()
		require.Len(f.T, report.Skipped, 1)
		require.Equal(f.T, "Used elsewhere", report.Skipped[0].Reason)
		require.Len(f.T, f.item().Attachments, 1)
	})
}

func TestWriterFiles_LegacyOriginalBackfilled(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		a := f.result(r).Files[0]
		f.db.Attachment.UpdateOneID(*a.AttachmentID).ClearSha256().ExecX(f.Context)
		duplicate := f.result(r).Files[0]
		require.Equal(f.T, "Already attached", duplicate.Skipped)
		require.Equal(f.T, a.AttachmentID, duplicate.AttachmentID)
		require.Equal(f.T, a.SHA256, *f.db.Attachment.GetX(f.Context, *a.AttachmentID).Sha256)
	})
}

func TestWriterFiles_SecondSettlementMismatchRetries(t *testing.T) {
	writerTest(t, StageDocuments, false, func(f *writerFixture) {
		d, ok := Lookup(StageDocuments)
		require.True(f.T, ok)
		f.def = d
		f.settlement = &fileSettlement{StateVerified, "found"}
		res := Result{State: StateVerified, Reason: "found"}
		_, err := f.Apply(f.Context, f.RunContext, d, f.in, res)
		require.ErrorIs(f.T, err, ErrStaleInput)
		f.result(res)
		run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		for _, v := range run.Stages {
			if v.Stage == "documents" {
				require.Equal(f.T, "retry", v.State)
				require.Equal(f.T, "The item's attachments changed during the run", v.Reason)
				return
			}
		}
		f.Fatal("missing stage")
	})
}

func TestWriterFiles_DryRunRebuildsInventoryAfterReap(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(fmt.Sprint(duplicate), func(t *testing.T) {
			writerTest(t, StageDrivers, true, func(f *writerFixture) {
				d, rc, r := driverFixture(f.T, "X10.exe")
				f.def = d
				f.Settings = rc.Settings
				f.Stager = rc.Stager
				f.Identity = rc.Identity
				f.Retrieved = rc.Retrieved
				f.Settings.MaxItemBytes = 10
				hash := "other"
				if duplicate {
					hash = PlanFiles(rc, d, r, nil).Outcomes[0].SHA256
				}
				earlier := Decision{Simulated: true, Files: []spec.FileOutcome{{FileProposal: FileProposal{Category: fileTestManual}, SHA256: hash, Size: 6}}}
				require.NoError(f.T, f.Repos.Enrich.SaveStage(f.Context, f.GroupID, f.RunID, f.Token, "documents", repo.EnrichStageUpdate{State: "verified", Applied: true, Decision: wj(earlier)}))
				_, err := f.Repos.Enrich.ReapRuns(f.Context, time.Now().Add(time.Hour))
				require.NoError(f.T, err)
				c, ok, err := f.Repos.Enrich.ClaimRun(f.Context, time.Now(), time.Minute)
				require.NoError(f.T, err)
				require.True(f.T, ok)
				f.Token = c.Token
				o := f.result(r).Files[0]
				if duplicate {
					require.Equal(f.T, "Already attached", o.Skipped)
				} else {
					require.Equal(f.T, "Item size cap reached", o.Blocker)
				}
				require.Empty(f.T, f.item().Attachments)
			})
		})
	}
}

func TestDrivers_ManifestRefusesLicenseKey(t *testing.T) {
	d, ok := Lookup(StageDrivers)
	require.True(t, ok)
	rc := &RunContext{Identity: &Identity{Brand: "Lamp", Model: "SECRET9988"}, Guard: NewGuard("", "", "", "", []string{"SECRET9988"}, nil)}
	p := PlanFiles(rc, d, Result{State: StateVerified, Platforms: []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestBuiltIn}}}, nil)
	require.Equal(t, StateRetry, p.State)
	require.Empty(t, p.Manifest)
}

func TestWriterFiles_MissingCachedCopyRollsBack(t *testing.T) {
	writerTest(t, StageDrivers, false, func(f *writerFixture) {
		f.def, _ = Lookup(StageDrivers)
		f.Identity = &Identity{Level: exactLevel, Brand: "Fixture", Model: "X10"}
		f.Settings.TrustedDomains = []string{fileTestHost}
		f.FromCache = &ProductFindings{State: StateVerified, Files: []CachedFile{{Category: testDriverCategory, URL: testFileURL, SHA256: strings.Repeat("a", 64), Size: 8}}, Platforms: []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestBuiltIn}}}
		d := f.result(Result{State: StateVerified})
		require.Empty(f.T, d.Files)
		require.Empty(f.T, f.item().Attachments)
		require.Empty(f.T, f.history())
		for _, job := range f.db.AttachmentCleanupJob.Query().AllX(f.Context) {
			require.Nil(f.T, job.ClaimToken)
		}
	})
}

func TestVerify_RecategorizedThenDeleted(t *testing.T) {
	verify, ok := Lookup(StageVerify)
	require.True(t, ok)
	withDriver(t, false, func(f *writerFixture, r Result) {
		id := *f.result(r).Files[0].AttachmentID
		f.db.Attachment.UpdateOneID(id).SetType(fileTestManual).ExecX(f.Context)
		result, err := verify.Run(f.Context, f.RunContext)
		require.NoError(f.T, err)
		require.Equal(f.T, StateRetry, result.State)
		require.NoError(f.T, f.Repos.Enrich.ApplyUserFiles(memberContext(f.Context, f.uid), f.GroupID, f.RunID, func(tx *repo.EnrichWrite) error { return tx.RemoveAttachment(id) }))
		result, err = verify.Run(f.Context, f.RunContext)
		require.NoError(f.T, err)
		require.Equal(f.T, StateVerified, result.State)
	})
}

func TestWriterFiles_CollectionCapBecomesLabeledLink(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	size := PlanFiles(rc, d, r, nil).Outcomes[0].Size
	require.Positive(t, size)
	left := size - 1
	rc.collectionLeft = &left
	f := PlanFiles(rc, d, r, nil).Outcomes[0]
	require.True(t, f.Link)
	require.Equal(t, "The collection's storage limit for archived files is reached", f.Blocker)
	left = size
	require.False(t, PlanFiles(rc, d, r, nil).Outcomes[0].Link)
}

func TestWriterFiles_CollectionCapCountsEveryItem(t *testing.T) {
	t.Cleanup(func() { repo.SetEnrichCollectionCeiling(0); repo.SetEnrichInstanceCeiling(0) })
	withDriver(t, false, func(f *writerFixture, r Result) {
		// The fixture runs once per database; start each from the defaults.
		repo.SetEnrichInstanceCeiling(0)
		repo.SetEnrichCollectionCeiling(1 << 20)
		o := f.result(r).Files[0]
		require.NotNil(f.T, o.AttachmentID)
		left, err := f.Repos.Enrich.ArchivedLeft(f.Context, f.GroupID)
		require.NoError(f.T, err)
		require.Equal(f.T, int64(1<<20)-o.Size, left)
		// Another collection has its own allowance, but never more than the
		// instance has left.
		other, err := f.Repos.Enrich.ArchivedLeft(f.Context, uuid.New())
		require.NoError(f.T, err)
		require.Equal(f.T, int64(1<<20), other)
		repo.SetEnrichInstanceCeiling(o.Size + 5)
		other, err = f.Repos.Enrich.ArchivedLeft(f.Context, uuid.New())
		require.NoError(f.T, err)
		require.Equal(f.T, int64(5), other)
	})
}

func TestWriterFiles_FullCollectionArchivesNothing(t *testing.T) {
	t.Cleanup(func() { repo.SetEnrichCollectionCeiling(0) })
	withDriver(t, false, func(f *writerFixture, r Result) {
		repo.SetEnrichCollectionCeiling(1)
		o := f.result(r).Files[0]
		require.True(f.T, o.Link)
		require.Equal(f.T, "The collection's storage limit for archived files is reached", o.Blocker)
	})
}

func TestProductCache_FullCollectionIsNotRemembered(t *testing.T) {
	t.Cleanup(func() { repo.SetEnrichCollectionCeiling(0) })
	withDriver(t, false, func(f *writerFixture, r Result) {
		f.Identity = &Identity{Brand: "Brand", Level: exactLevel, Model: "X10"}
		f.result(Result{State: StateSearchExhausted})
		require.Equal(f.T, 1, f.db.EnrichProductCache.Query().CountX(f.Context))
		repo.SetEnrichCollectionCeiling(1)
		require.True(f.T, f.result(r).Files[0].Link)
		require.Zero(f.T, f.db.EnrichProductCache.Query().CountX(f.Context))
		mem, err := f.Repos.Enrich.Memory(f.Context, f.GroupID, f.EntityID)
		require.NoError(f.T, err)
		require.NotContains(f.T, mem, "drivers")
	})
}

func TestDrivers_ManifestCountsAgainstTheCollection(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	r.Files = nil
	r.Platforms = []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestBuiltIn}}
	p := PlanFiles(rc, d, r, nil)
	require.NotEmpty(t, p.Manifest)
	left := int64(len(p.Manifest)) - 1
	rc.collectionLeft = &left
	p = PlanFiles(rc, d, r, nil)
	require.Empty(t, p.Manifest)
	require.Equal(t, StateRetry, p.State)
	require.Equal(t, "The collection's storage limit for archived files is reached", p.Reason)
}
