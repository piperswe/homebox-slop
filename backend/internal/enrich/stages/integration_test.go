package stages

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

// Exercise the real fenced observation, memory and read-back paths. The
// scripted model alone supplies the serial, which this profile cannot write.
func TestVerify_IdentifyMemoryAndOpenRename(t *testing.T) {
	ctx := t.Context()
	db, err := ent.Open("sqlite3", "file:"+uuid.NewString()+"?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Schema.Create(ctx))
	bus := eventbus.New()
	go func() { _ = bus.Run(ctx) }()
	repos := repo.New(db, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	g, err := repos.Groups.GroupCreate(ctx, "Workshop", uuid.Nil)
	require.NoError(t, err)
	u, err := repos.Users.Create(ctx, repo.UserCreate{Name: "Rey", Email: "rey@example.test", DefaultGroupID: g.ID, Password: new("fictional-password")})
	require.NoError(t, err)
	shelf, err := repos.EntityTypes.GetDefault(ctx, g.ID, true)
	require.NoError(t, err)
	typ, err := repos.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	parent, err := repos.Entities.Create(repo.WithoutHistory(ctx), g.ID, repo.EntityCreate{Name: "Shelf", EntityTypeID: shelf.ID})
	require.NoError(t, err)
	item, err := repos.Entities.Create(repo.WithoutHistory(ctx), g.ID, repo.EntityCreate{Name: "Lamp", ParentID: parent.ID, EntityTypeID: typ.ID})
	require.NoError(t, err)
	caller := repo.EnrichInitiator{UserID: u.ID, CredentialKind: "session"}
	b, err := repos.Enrich.CreateBatch(ctx, g.ID, caller, repo.EnrichBatchCreate{ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	claim, ok, err := repos.Enrich.ClaimRun(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	rc := &enrich.RunContext{Caller: caller, Repos: repos, RunID: claim.Run.ID, GroupID: g.ID, EntityID: item.ID, BatchID: b.ID, Token: claim.Token, Runtime: ai.Open(nil, &config.Config{}, nil, nil)}
	photo := uuid.New()
	m := &script{t: t, deny: "serials", calls: []ai.ToolCall{submit(photoAnswer), submit(`{"state":"verified","reason":"read SECRET99","identity":{"brand":"Fictum","level":"exact"},"changes":[{"field":"manufacturer","value":"Fictum","basis":"observed","source":{"kind":"held_item","attachmentId":"` + photo.String() + `"}}]}`), submit(`{"state":"verified","reason":"better name","changes":[{"field":"name","value":"Fictum Lamp","basis":"inferred","source":{"kind":"held_item","field":"name"}}]}`)}}
	for _, stage := range []spec.Stage{spec.StageIdentify, spec.StageRecord} {
		d, registered := enrich.Lookup(stage)
		require.True(t, registered)
		rc.AttemptID, err = repos.Enrich.StartAttempt(ctx, g.ID, rc.RunID, rc.Token, string(stage), "demo", false, time.Now())
		require.NoError(t, err)
		current, e := repos.Entities.GetOneByGroup(ctx, g.ID, item.ID)
		require.NoError(t, e)
		rc.Item, err = enrich.Project(current, enrich.Projection{Stage: stage, Model: m, Guard: rc.Guard})
		require.NoError(t, err)
		rc.Model = m
		in, e := d.Inputs(ctx, rc)
		require.NoError(t, e)
		if stage == spec.StageIdentify {
			in.Images = [][]byte{{1}}
			in.ImageIDs = []uuid.UUID{photo}
		}
		result, _, _, e := enrich.RunStage(ctx, m, d, rc, in)
		require.NoError(t, e)
		decision, e := enrich.NewWriter(repos).Apply(ctx, rc, d, in, result)
		require.NoError(t, e)
		if stage == spec.StageIdentify {
			require.Len(t, decision.Applied, 1)
			rc.Identity = result.Identity
		} else {
			require.Len(t, decision.Asked, 1)
		}
	}
	mem, err := repos.Enrich.Memory(ctx, g.ID, item.ID)
	require.NoError(t, err)
	saved := mem["identify"]
	require.NotEmpty(t, saved.Secrets)
	require.NotContains(t, string(saved.Output), "SECRET99")
	require.NotContains(t, saved.Reason, "SECRET99")
	next := &enrich.RunContext{GroupID: g.ID, EntityID: item.ID}
	require.NoError(t, RestoreObservations(next, saved.Secrets))
	require.ErrorIs(t, next.Guard.Check("SECRET99"), enrich.ErrPrivateOutbound)
	d, _ := enrich.Lookup(spec.StageVerify)
	v, err := d.Run(ctx, rc)
	require.NoError(t, err)
	require.Equal(t, spec.StateVerified, v.State)
	require.Equal(t, "1", v.Notes["openQuestions"])
}
