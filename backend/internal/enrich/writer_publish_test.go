package enrich

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/hook"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func TestWriterFiles_RollbackReleasesEveryClaim(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		// The driver and manifest have both been published inside the transaction
		// when the stage is saved. Neither claim may survive rollback.
		injected := errors.New("abort after publishing")
		f.db.EnrichStageRow.Use(func(ent.Mutator) ent.Mutator {
			return hook.EnrichStageRowFunc(func(context.Context, *ent.EnrichStageRowMutation) (ent.Value, error) { return nil, injected })
		})
		r.Platforms = []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestArchived, Handle: r.Files[0].Handle}}
		_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, r)
		require.ErrorIs(f.T, err, injected)
		require.Empty(f.T, f.item().Attachments)
		require.Empty(f.T, f.history())
		jobs := f.db.AttachmentCleanupJob.Query().AllX(f.Context)
		require.Len(f.T, jobs, 2)
		for _, job := range jobs {
			require.Nil(f.T, job.ClaimToken)
		}
	})
}

func TestWriterFiles_SecondClaimFailureReleasesFirst(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		// Only the larger digest is unavailable. Sorting must claim the smaller
		// manifest first even though the binary was proposed first.
		staged, ok := f.Stager.Lookup(r.Files[0].Handle)
		require.True(f.T, ok)
		for _, version := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16"} {
			r.Platforms = []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestArchived, Handle: r.Files[0].Handle, Version: version}}
			if fileHash(PlanFiles(f.RunContext, f.def, r, nil).Manifest) < staged.SHA256 {
				break
			}
		}
		require.Less(f.T, fileHash(PlanFiles(f.RunContext, f.def, r, nil).Manifest), staged.SHA256)
		require.NoError(f.T, os.Remove(staged.Path))
		_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, r)
		require.ErrorIs(f.T, err, os.ErrNotExist)
		require.Empty(f.T, f.item().Attachments)
		job := f.db.AttachmentCleanupJob.Query().OnlyX(f.Context)
		require.Nil(f.T, job.ClaimToken)
	})
}

func TestWriterFiles_CapAndDigestMatchSimulatedInventory(t *testing.T) {
	d, rc, r := driverFixture(t, "X10.exe")
	rc.Settings.MaxItemBytes = 10
	for _, hash := range []string{"different", PlanFiles(rc, d, r, nil).Outcomes[0].SHA256} {
		original := repo.EnrichAttachment{Category: fileTestManual, ByEnrichment: true, Size: 6, SHA256: hash}
		decision := Decision{Simulated: true, Files: []spec.FileOutcome{{FileProposal: FileProposal{Category: original.Category}, Size: original.Size, SHA256: original.SHA256}}}
		run := repo.EnrichRun{Stages: []repo.EnrichStageRow{{Stage: string(StageDocuments), Decision: wj(decision)}}}
		simulated, err := simulatedFiles(run, StageDrivers)
		require.NoError(t, err)
		require.Equal(t, PlanFiles(rc, d, r, []repo.EnrichAttachment{original}).Outcomes, PlanFiles(rc, d, r, simulated).Outcomes)
	}
}

func TestWriterFiles_OppositeOrdersFinish(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Disposition", "attachment; filename=X10.exe")
			_, _ = io.WriteString(w, "MZanother")
		}))
		defer server.Close()
		ctx := context.WithValue(f.Context, sources.TestTransportKey{}, filesTransport{server})
		file, err := f.Stager.Download(ctx, "https://example.com/second.exe", "installer", allowedHosts(f.RunContext))
		require.NoError(f.T, err)
		r.Files = append(r.Files, FileProposal{Handle: file.Handle, Category: testDriverCategory, Title: "Other", Source: Evidence{Kind: fileTestRetrieved, URL: file.URL}})
		p := PlanFiles(f.RunContext, f.def, r, nil)
		require.Len(f.T, p.Outcomes, 2)
		require.NotEqual(f.T, p.Outcomes[0].SHA256, p.Outcomes[1].SHA256)
		active, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		errs := make(chan error, 2)
		for _, outcomes := range [][]spec.FileOutcome{p.Outcomes, {p.Outcomes[1], p.Outcomes[0]}} {
			go func() {
				pass := stageWrite{rc: f.RunContext}
				claims := map[string]repo.EnrichBlob{}
				err := pass.claim(active, FilePlan{Outcomes: outcomes}, claims)
				for _, b := range claims {
					f.Repos.Attachments.AbandonEnrichFile(active, b)
				}
				errs <- err
			}()
		}
		first, second := <-errs, <-errs
		require.NoError(f.T, first)
		require.NoError(f.T, second)
		require.Equal(f.T, 2, f.db.AttachmentCleanupJob.Query().CountX(ctx))
	})
}

func TestWriterFiles_ModelChangesDuringResearch(t *testing.T) {
	for _, tc := range []struct {
		name string
		dry  bool
	}{
		{"live", false}, {"dry", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withDriver(t, tc.dry, func(f *writerFixture, r Result) {
				f.Identity = &Identity{Brand: "Brand", Level: exactLevel, Model: "X10"}
				r.Platforms = []spec.PlatformStatus{{Platform: fileTestLinux, Architecture: "any", Status: fileTestArchived, Handle: r.Files[0].Handle}}
				const support = "https://example.com/support"
				f.Retrieved.Linkable(support)
				r.Files = append(r.Files, FileProposal{Category: testDriverCategory, Title: "Support", Source: Evidence{URL: support}})
				edit := func(model string) {
					f.db.Entity.UpdateOneID(f.EntityID).SetModelNumber(model).ExecX(repo.WithoutHistory(f.Context))
				}
				stage := func() repo.EnrichStageRow {
					run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
					require.NoError(f.T, err)
					for _, row := range run.Stages {
						if row.Stage == string(StageDrivers) {
							return row
						}
					}
					f.Fatal("missing drivers stage")
					return repo.EnrichStageRow{}
				}
				// The run's product identity was settled from the old model, so
				// the stage is not evaluated again with it.
				edit("X20")
				d := f.result(r)
				require.Equal(f.T, "retry", stage().State)
				require.Equal(f.T, "The item changed while its files were researched", stage().Reason)
				require.Empty(f.T, d.Files)
				require.Empty(f.T, d.Platforms)
				require.Empty(f.T, f.item().Attachments)
				require.Zero(f.T, f.db.EnrichProductCache.Query().CountX(f.Context))
				jobs := f.db.AttachmentCleanupJob.Query().AllX(f.Context)
				if tc.dry {
					require.Empty(f.T, jobs)
				} else {
					require.NotEmpty(f.T, jobs)
				}
				for _, job := range jobs {
					require.Nil(f.T, job.ClaimToken)
				}
				require.NoError(f.T, f.Repos.Attachments.CleanupFiles(f.Context, time.Now()))
				require.Zero(f.T, f.db.AttachmentCleanupJob.Query().CountX(f.Context))
			})
		})
	}
}

func TestWriterFiles_PolicyChangesDuringResearch(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		// The attempt researched while the host was trusted; the owner has
		// since removed it.
		f.filePolicy = f.Settings.ProductPolicy(string(StageDrivers))
		stored, err := f.Repos.Enrich.Settings(f.Context, f.GroupID)
		require.NoError(f.T, err)
		stored.TrustedDomains = []string{"other.example.com"}
		_, err = f.Repos.Enrich.SaveSettings(f.Context, f.GroupID, stored.Version, stored)
		require.NoError(f.T, err)
		d := f.result(r)
		require.Empty(f.T, d.Files)
		require.Empty(f.T, f.item().Attachments)
		run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		for _, row := range run.Stages {
			if row.Stage == string(StageDrivers) {
				require.Equal(f.T, "retry", row.State)
				require.Equal(f.T, "The download settings changed while files were researched", row.Reason)
			}
		}
		require.Zero(f.T, f.db.EnrichProductCache.Query().CountX(f.Context))
	})
}

func TestWriterFiles_ModelChangedAfterIdentify(t *testing.T) {
	withDriver(t, false, func(f *writerFixture, r Result) {
		f.Identity = &Identity{Brand: "Brand", Level: exactLevel, Model: "X10", Basis: identityBasis(f.item())}
		// The owner renames the model after Identify settled; the file stage
		// then snapshots the new item, so its own inputs never change.
		f.db.Entity.UpdateOneID(f.EntityID).SetModelNumber("X20").ExecX(repo.WithoutHistory(f.Context))
		f.snapshot()
		d := f.result(r)
		require.Empty(f.T, d.Files)
		require.Empty(f.T, f.item().Attachments)
		run, err := f.Repos.Enrich.Run(f.Context, f.GroupID, f.RunID)
		require.NoError(f.T, err)
		for _, row := range run.Stages {
			if row.Stage == string(StageDrivers) {
				require.Equal(f.T, "retry", row.State)
				require.Equal(f.T, "The item changed while its files were researched", row.Reason)
			}
		}
		require.False(f.T, identityMoved(&Identity{Basis: identityBasis(f.item())}, f.item()))
	})
}
