package enrich

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestCableRule_EndpointsOnlyAtCreation(t *testing.T) {
	p := cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown}
	c := Change{Field: "cable:endpoints", Value: writerJSON([]string{"usb.c", "usb.a"})}
	require.Error(t, patchCable(&p, c, false))
	require.NoError(t, patchCable(&p, c, true))
	require.Len(t, p.Endpoints, 2)
	require.NoError(t, p.Validate(cables.Registry()))
	require.NotEqual(t, p.Endpoints[0].ID, p.Endpoints[1].ID)
	c.Value = writerJSON([]string{"usb.c", "local.secret"})
	require.Error(t, patchCable(&p, c, true))
}
func TestCableRule_ManufacturerLength(t *testing.T) {
	p := cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown}
	c := Change{Field: "cable:lengthMm", Basis: brandField, Value: writerJSON(1000)}
	require.NoError(t, patchCable(&p, c, false))
	require.Equal(t, int64(1000), *p.LengthMM)
	require.Equal(t, "manufacturer", p.LengthEvidence)
	for _, p.LengthEvidence = range []string{"marked", "measured"} {
		require.Error(t, patchCable(&p, c, false))
	}
}

func TestAcceptance_CableProfile(t *testing.T) {
	writerTest(t, StageCable, false, func(f *writerFixture) {
		CheckAcceptanceHistory(f.T, f.db, f.GroupID)
		require.NoError(t, f.db.Group.UpdateOneID(f.GroupID).SetCablesEnabled(true).Exec(f.Context))
		f.Context = repo.WithCableActor(f.Context, f.uid, repo.CableWrite)
		f.edit(func(x *repo.EntityUpdate) { x.Quantity = 1 })
		f.snapshot()
		f.Identity = &Identity{Category: "cable"}
		f.def.Owns = []string{cableKind, cableEnds}
		url := "https://maker.example.test/guide"
		f.Retrieved.Fetched(url)
		change := func(key string, value any) Change {
			return Change{Field: key, Value: wj(value), Basis: brandField, Note: "Maker specification", Source: Evidence{Kind: listingEvidence, URL: url}}
		}
		d := f.apply(change(cableKind, "cable"), change(cableEnds, []string{"usb.c", "usb.a"}))
		require.Len(t, d.Asked, 1, "%+v", d)
		qs := f.questions()
		require.Len(t, qs, 1)
		require.Equal(t, "cable:create", qs[0].Subject)
		_, err := f.Answer(f.Context, f.GroupID, f.uid, qs[0].ID, repo.AnswerInput{Choice: applyChoice})
		require.NoError(t, err)
		p, err := f.Repos.Entities.CableProfile(f.Context, f.GroupID, f.EntityID)
		require.NoError(t, err)
		require.Len(t, p.Profile.Endpoints, 2)
		require.EqualValues(t, 1, p.Revision)
	})
}

func TestCableRule_ExistingTestsUntouched(t *testing.T) {
	writerTest(t, StageCable, false, func(f *writerFixture) {
		CheckAcceptanceHistory(f.T, f.db, f.GroupID)
		require.NoError(t, f.db.Group.UpdateOneID(f.GroupID).SetCablesEnabled(true).Exec(f.Context))
		f.Context = repo.WithCableActor(f.Context, f.uid, repo.CableWrite)
		f.edit(func(x *repo.EntityUpdate) { x.Quantity = 1 })
		p := cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown, Colors: "red"}
		require.NoError(t, patchCable(&p, Change{Field: cableEnds, Value: wj([]string{"usb.c", "usb.a"})}, true))
		initial, err := f.Repos.Entities.SaveCable(f.Context, f.GroupID, f.EntityID, repo.CableSave{RequestKey: "initial", Profile: p}, false)
		require.NoError(t, err)
		f.snapshot()
		f.native.revision = initial.Revision
		f.def.Owns = []string{cableLength, "cable:colors"}
		url := "https://maker.example.test/spec"
		f.Retrieved.Fetched(url)
		change := func(key string, value any) Change {
			return Change{Field: key, Value: wj(value), Basis: brandField, Note: "Manufacturer data", Source: Evidence{Kind: listingEvidence, URL: url}}
		}
		d := f.apply(change(cableLength, 2000), change("cable:colors", "blue"))
		require.Len(t, d.Applied, 1)
		require.Len(t, d.Asked, 1)
		saved, err := f.Repos.Entities.CableProfile(f.Context, f.GroupID, f.EntityID)
		require.NoError(t, err)
		require.Equal(t, initial.Profile.Endpoints, saved.Profile.Endpoints)
		require.Equal(t, initial.Revision+1, saved.Revision)
		require.Equal(t, "red", saved.Profile.Colors)
		require.Nil(t, saved.Overview)
		require.NotEmpty(t, f.undo().Restored)
		restored, err := f.Repos.Entities.CableProfile(f.Context, f.GroupID, f.EntityID)
		require.NoError(t, err)
		require.Nil(t, restored.Profile.LengthMM)
		require.Equal(t, cables.Unknown, restored.Profile.LengthEvidence)
		require.Empty(t, f.undo().Restored)
	})
}

func TestProfileApprovalMatchesReviewedFields(t *testing.T) {
	proof := Evidence{Kind: listingEvidence, URL: "https://maker.example.test/spec"}
	change := Change{Field: "cable:colors", Value: wj("blue"), Source: proof, Basis: brandField}
	q := repo.EnrichQuestion{Evidence: wj([]Evidence{proof}), Proposed: wj(map[string]string{change.Field: "blue"})}
	require.True(t, reviewedProfile(q, []Change{change}))
	require.False(t, reviewedProfile(q, []Change{change, change}))
	change.Value = wj("green")
	require.False(t, reviewedProfile(q, []Change{change}))
	change.Value = wj("blue")
	change.Source.URL = "https://other.example.test/spec"
	require.False(t, reviewedProfile(q, []Change{change}))
}
