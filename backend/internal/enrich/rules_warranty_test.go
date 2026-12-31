package enrich

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func warrantyFixture(f *writerFixture, lifetime bool) Result {
	f.def, _ = Lookup(StageWarranty)
	require.NotNil(f.T, f.def.Settle)
	f.snapshot()
	f.warranty = warrantySnapshot(f.item())
	p := WarrantyProposal{Source: Evidence{Kind: fileTestRetrieved, URL: "https://example.com/warranty"}, Terms: strings.Repeat("Parts covered. ", 22) + "Service included.", Lifetime: lifetime}
	if !lifetime {
		p.TermMonths = new(12)
	}
	f.Retrieved.Fetched(p.Source.URL)
	return Result{State: StateVerified, Warranty: &p}
}

func TestWarrantyRule_Coverage(t *testing.T) {
	for _, life := range []bool{true, false} {
		writerTest(t, StageWarranty, false, func(f *writerFixture) {
			f.edit(func(x *repo.EntityUpdate) { x.PurchaseDate = types.DateFromString("2024-02-29") })
			r := warrantyFixture(f, life)
			d := f.result(r)
			require.Len(f.T, d.Applied, 2)
			x := f.item()
			require.Equal(f.T, life, x.LifetimeWarranty)
			require.Equal(f.T, r.Warranty.Terms+"\nSource: "+r.Warranty.Source.URL, x.WarrantyDetails)
			if life {
				require.Empty(f.T, x.WarrantyExpires.String())
			} else {
				require.Equal(f.T, "2025-02-28", x.WarrantyExpires.String())
			}
			for _, h := range f.history() {
				require.True(f.T, MatchesHistory(x, h), h.Field)
			}
			require.Len(f.T, f.undo().Restored, 2)
			require.Empty(f.T, f.item().WarrantyDetails)
		})
	}
}

func TestWarrantyRule_Overwrite(t *testing.T) {
	for _, life := range []bool{true, false} {
		for _, stale := range []bool{true, false} {
			writerTest(t, StageWarranty, false, func(f *writerFixture) {
				f.edit(func(x *repo.EntityUpdate) {
					x.PurchaseDate = types.DateFromString("2024-02-29")
					x.LifetimeWarranty = !life
					if life {
						x.WarrantyExpires = types.DateFromString("2026-01-01")
					}
				})
				d := f.result(warrantyFixture(f, life))
				require.Len(f.T, d.Asked, 1)
				require.Empty(f.T, d.Applied)
				q := f.questions()[0]
				require.Equal(f.T, "warranty", q.Subject)
				if stale {
					f.edit(func(x *repo.EntityUpdate) { x.PurchaseDate = types.DateFromString("2024-03-01") })
				}
				_, err := f.Answer(f.Context, f.GroupID, f.uid, q.ID, repo.AnswerInput{Choice: applyChoice})
				if stale {
					require.ErrorIs(f.T, err, ErrProposalChanged)
					require.Empty(f.T, f.item().WarrantyDetails)
					return
				}
				require.NoError(f.T, err)
				x := f.item()
				require.Equal(f.T, life, x.LifetimeWarranty)
				require.Equal(f.T, life, x.WarrantyExpires.String() == "")
			})
		}
	}
}

func TestWarrantyRule_NoPurchaseDateIsUnresolved(t *testing.T) {
	writerTest(t, StageWarranty, false, func(f *writerFixture) {
		r := warrantyFixture(f, false)
		p := PlanFiles(f.RunContext, f.def, r, nil)
		require.Equal(f.T, StateUnresolved, p.State)
		require.Equal(f.T, "Needed: the purchase date", p.Reason)
		r.Warranty.TermMonths = nil
		r.Warranty.Lifetime = true
		r.Warranty.Source.URL += "?invented"
		require.Empty(f.T, f.result(r).Applied)
	})
}

func TestWarrantyRule_MixedAndRetired(t *testing.T) {
	for _, retired := range []bool{false, true} {
		writerTest(t, StageWarranty, false, func(f *writerFixture) {
			r := warrantyFixture(f, true)
			f.Retrieved.Linkable(r.Warranty.Source.URL)
			r.Files = []FileProposal{{Title: "Coverage", Category: warrantyKey, Source: r.Warranty.Source}}
			if retired {
				f.Settings.RetiredFields = []string{warrantyDetails}
			}
			d := f.result(r)
			if retired {
				require.Empty(f.T, d.Applied)
				require.Empty(f.T, f.item().Attachments)
				require.NotEmpty(f.T, d.Rejected)
				return
			}
			require.Len(f.T, d.Files, 1)
			require.Len(f.T, f.item().Attachments, 1)
			require.True(f.T, f.item().LifetimeWarranty)
			require.Equal(f.T, 1, f.undo().Removed)
		})
	}
}

func TestWarrantyRule_StaleDate(t *testing.T) {
	writerTest(t, StageWarranty, false, func(f *writerFixture) {
		r := warrantyFixture(f, false)
		f.edit(func(x *repo.EntityUpdate) { x.PurchaseDate = types.DateFromString("2024-03-01") })
		_, err := f.Apply(f.Context, f.RunContext, f.def, f.in, r)
		require.ErrorIs(f.T, err, ErrStaleInput)
		require.Empty(f.T, f.history())
	})
}

func TestWarrantyRule_ModelChangedBeforeTheAnswer(t *testing.T) {
	writerTest(t, StageWarranty, false, func(f *writerFixture) {
		f.edit(func(x *repo.EntityUpdate) {
			x.PurchaseDate = types.DateFromString("2024-02-29")
			x.WarrantyExpires = types.DateFromString("2026-01-01")
		})
		require.Len(f.T, f.result(warrantyFixture(f, true)).Asked, 1)
		// The coverage was researched for the old model.
		f.db.Entity.UpdateOneID(f.EntityID).SetModelNumber("X20").ExecX(repo.WithoutHistory(f.Context))
		_, err := f.Answer(f.Context, f.GroupID, f.uid, f.questions()[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.ErrorIs(f.T, err, ErrProposalChanged)
		require.False(f.T, f.item().LifetimeWarranty)
	})
}

func TestWarrantyRule_ModelChangedAfterIdentify(t *testing.T) {
	writerTest(t, StageWarranty, false, func(f *writerFixture) {
		f.edit(func(x *repo.EntityUpdate) { x.PurchaseDate = types.DateFromString("2024-02-29") })
		f.Identity = &Identity{Brand: "Maker", Model: "X10", Basis: identityBasis(f.item())}
		// The owner renames the model after Identify settled; Warranty then
		// snapshots the new item, so its own inputs never change.
		f.db.Entity.UpdateOneID(f.EntityID).SetModelNumber("X20").ExecX(repo.WithoutHistory(f.Context))
		d := f.result(warrantyFixture(f, false))
		require.Empty(f.T, d.Applied)
		require.Empty(f.T, f.item().WarrantyDetails)
		require.Empty(f.T, f.history())
	})
}

func TestWarrantyRule_Calendar(t *testing.T) {
	p := warrantyOffer{WarrantyProposal: WarrantyProposal{Terms: "Parts", TermMonths: new(24), Source: Evidence{Kind: fileTestRetrieved, URL: "https://example.com/terms"}}}
	p.PurchaseDate = "2025-03-14"
	c, why := p.derive(nil)
	require.Empty(t, why)
	require.Equal(t, "2027-03-14", c.Expires)
	for _, n := range []int{0, -1, 999999} {
		p.TermMonths = &n
		_, why = p.derive(nil)
		require.NotEmpty(t, why)
	}
}
