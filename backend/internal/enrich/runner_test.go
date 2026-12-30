package enrich_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/stages"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
)

func TestMain(m *testing.M) { enrich.RegisterTools(); stages.RegisterAll(); os.Exit(m.Run()) }

type fixture struct {
	query                         bool
	t                             *testing.T
	ctx                           context.Context
	db                            *ent.Client
	r                             *repo.AllRepos
	who                           repo.EnrichInitiator
	gid, id, parent, typ          uuid.UUID
	deps                          enrich.Deps
	in                            repo.EnrichBatchCreate
	identify, record, alternative string
	hook                          func(string) error
	afterRead                     func(string)
	messages                      []string
	deny                          string
}

const identifyStage = "identify"
const identified = `{"state":"verified","reason":"read label","identity":{"brand":"Fictum","level":"exact"},"changes":[{"field":"manufacturer","value":"Fictum","basis":"observed","source":{"kind":"held_item","field":"name"}}]}`
const recorded = `{"state":"verified","reason":"recorded","changes":[{"field":"aiDescription","value":"A reading lamp","basis":"inferred","source":{"kind":"held_item","field":"name"}}]}`

func setup(t *testing.T) *fixture {
	ctx := t.Context()
	var db *ent.Client
	if os.Getenv("TEST_POSTGRES_URL") != "" {
		db = enrich.PostgresRunnerDB(t)
	} else {
		var err error
		db, err = ent.Open("sqlite3", t.TempDir()+"/runner.db?_fk=1&_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_time_format=sqlite")
		require.NoError(t, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Schema.Create(ctx))
	return setupInventory(t, db)
}

func setupInventory(t *testing.T, db *ent.Client) *fixture {
	ctx := t.Context()
	bus := eventbus.New()
	go func() { _ = bus.Run(ctx) }()
	r := repo.New(db, bus, config.Storage{PrefixPath: "/", ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{Width: 32, Height: 32, MaxPixels: 10000}, nil)
	g, err := r.Groups.GroupCreate(ctx, "Workshop", uuid.Nil)
	require.NoError(t, err)
	u, err := r.Users.Create(ctx, repo.UserCreate{Name: "Rey", Email: "rey@example.test", DefaultGroupID: g.ID, Password: new("fictional-password")})
	require.NoError(t, err)
	shelf, err := r.EntityTypes.GetDefault(ctx, g.ID, true)
	require.NoError(t, err)
	typ, err := r.EntityTypes.GetDefault(ctx, g.ID, false)
	require.NoError(t, err)
	parent, err := r.Entities.Create(repo.WithoutHistory(ctx), g.ID, repo.EntityCreate{Name: "Shelf", EntityTypeID: shelf.ID})
	require.NoError(t, err)
	f := &fixture{ctx: ctx, t: t, db: db, r: r, gid: g.ID, parent: parent.ID, typ: typ.ID, who: repo.EnrichInitiator{UserID: u.ID, CredentialKind: "session"}, identify: identified, record: recorded}
	f.id = f.add()
	if strings.HasPrefix(t.Name(), "TestAcceptance_") {
		enrich.CheckAcceptanceHistory(t, db, g.ID)
	}
	f.deps = enrich.Deps{Repos: r, Models: f, Runtime: ai.Open(nil, &config.Config{}, nil, nil)}
	return f
}
func (f *fixture) add() uuid.UUID {
	item, err := f.r.Entities.Create(repo.WithoutHistory(f.ctx), f.gid, repo.EntityCreate{Name: "Lamp", ParentID: f.parent, EntityTypeID: f.typ})
	require.NoError(f.t, err)
	f.in.ItemIDs = append(f.in.ItemIDs, item.ID)
	return item.ID
}

type model struct {
	f               *fixture
	feature, answer string
}

func (m model) Allows(c string) bool {
	// Projection asks this after the runner has read the item.
	if f := m.f; f.afterRead != nil {
		hook := f.afterRead
		f.afterRead = nil
		hook(m.feature)
	}
	return c != m.f.deny
}
func (m model) Converse(_ context.Context, msg []ai.Message, _ []ai.ToolSpec, _ string) (ai.Turn, error) {
	f := m.f
	for _, v := range msg {
		f.messages = append(f.messages, v.Text)
	}
	if f.hook != nil {
		if err := f.hook(m.feature); err != nil {
			return ai.Turn{}, err
		}
	}
	if f.query && m.feature == ai.FeatureEnrichRecord {
		f.query = false
		return ai.Turn{Calls: []ai.ToolCall{{ID: uuid.NewString(), Name: "web_search", Arguments: json.RawMessage(`{"query":"PHOTO9988"}`)}}}, nil
	}
	answer := m.answer
	for _, v := range msg {
		if len(v.Images) > 0 {
			answer = `{"brand":"Fictum","model":"","serial":"PHOTO9988","barcode":"","labels":[]}`
		}
	}
	return ai.Turn{Calls: []ai.ToolCall{{ID: uuid.NewString(), Name: "submit_result", Arguments: json.RawMessage(answer)}}, CostKnown: true}, nil
}
func (f *fixture) For(_ context.Context, _, _ uuid.UUID, feature, override string, escalate bool) (enrich.Model, string, error) {
	if feature == ai.FeatureEnrichPurchase || feature == ai.FeatureEnrichWarranty {
		return nil, "", enrich.ErrNoModel
	}
	a := f.identify
	if feature == ai.FeatureEnrichRecord {
		a = f.record
	}
	if escalate {
		a = f.alternative
		override = "alternate"
	}
	if a == "" {
		return nil, "", enrich.ErrNoModel
	}
	if override == "" {
		override = "primary"
	}
	return model{f, feature, a}, override, nil
}
func (f *fixture) claim() repo.EnrichClaim {
	c, ok, err := f.r.Enrich.ClaimRun(f.ctx, time.Now(), time.Minute)
	require.NoError(f.t, err)
	require.True(f.t, ok)
	return c
}
func (f *fixture) start() repo.EnrichClaim {
	_, err := f.r.Enrich.CreateBatch(f.ctx, f.gid, f.who, f.in)
	require.NoError(f.t, err)
	return f.claim()
}
func (f *fixture) execute(c repo.EnrichClaim) repo.EnrichRun {
	require.NoError(f.t, enrich.NewRunner(f.deps).Execute(f.ctx, c))
	run, err := f.r.Enrich.Run(f.ctx, f.gid, c.Run.ID)
	require.NoError(f.t, err)
	return run
}
func (f *fixture) item() repo.EntityOut {
	item, err := f.r.Entities.GetOneByGroup(f.ctx, f.gid, f.id)
	require.NoError(f.t, err)
	return item
}
func (f *fixture) batch(id uuid.UUID) repo.EnrichBatch {
	b, err := f.r.Enrich.Batch(f.ctx, f.gid, id)
	require.NoError(f.t, err)
	return b
}
func row(run repo.EnrichRun, stage string) repo.EnrichStageRow {
	for _, s := range run.Stages {
		if s.Stage == stage {
			return s
		}
	}
	return repo.EnrichStageRow{}
}
func TestRunner_HappyPathAppliesFillsAndEndsDone(t *testing.T) {
	f := setup(t)
	run := f.execute(f.start())
	require.Equal(t, "done", run.State)
	require.Equal(t, "Fictum", f.item().Manufacturer)
	require.Equal(t, "A reading lamp", f.item().AIDescription)
}
func TestRunner_EveryRunGetsAnOutcome(t *testing.T) {
	f := setup(t)
	for range 9 {
		f.add()
	}
	c := f.start()
	for i := range 10 {
		if i > 0 {
			c = f.claim()
		}
		if i%2 == 1 {
			f.identify = `{"state":"unresolved","reason":"unknown"}`
		} else {
			f.identify = identified
		}
		require.NotEmpty(t, f.execute(c).Outcome)
	}
	n := 0
	for _, v := range f.batch(c.Batch.ID).Counts {
		n += v
	}
	require.Equal(t, 10, n)
}
func TestRunner_RestartResumesWithoutDoubleApply(t *testing.T) {
	f := setup(t)
	c := f.start()
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.hook = func(s string) error {
		if s == ai.FeatureEnrichRecord {
			cancel()
		}
		return nil
	}
	require.Error(t, enrich.NewRunner(f.deps).Execute(ctx, c))
	_, err := f.r.Enrich.ReapRuns(f.ctx, time.Now().Add(time.Hour))
	require.NoError(t, err)
	f.hook = nil
	run := f.execute(f.claim())
	require.Equal(t, "done", run.State)
	h, err := f.r.ItemHistory.ByRun(f.ctx, f.gid, run.ID)
	require.NoError(t, err)
	n := 0
	for _, v := range h {
		if v.Field == "manufacturer" {
			n++
		}
	}
	require.Equal(t, 1, n)
}
func TestRunner_ItemDeletedMidRun(t *testing.T) {
	f := setup(t)
	c := f.start()
	f.hook = func(s string) error {
		if s == ai.FeatureEnrichRecord {
			return f.r.Entities.Delete(f.ctx, f.id)
		}
		return nil
	}
	require.Equal(t, "removed", f.execute(c).State)
	require.Equal(t, 1, f.batch(c.Batch.ID).Counts["removed"])
	h, err := f.r.ItemHistory.ByRun(f.ctx, f.gid, c.Run.ID)
	require.NoError(t, err)
	require.Empty(t, h)
}
func TestRunner_EscalatesOnceOnUnresolved(t *testing.T) {
	f := setup(t)
	f.in.Stages = []string{identifyStage}
	f.identify = `{"state":"unresolved","reason":"unknown"}`
	f.alternative = identified
	run := f.execute(f.start())
	a, err := f.r.Enrich.Attempts(f.ctx, f.gid, run.ID)
	require.NoError(t, err)
	n := 0
	for _, v := range a {
		if v.Stage == identifyStage {
			events, e := f.r.Enrich.Transcript(f.ctx, f.gid, v.ID)
			require.NoError(t, e)
			require.NotEmpty(t, events)
			if v.Escalated {
				require.Equal(t, "alternate", v.Profile)
			}
			n++
		}
	}
	require.Equal(t, 2, n)
	require.Equal(t, "Fictum", f.item().Manufacturer)
}
func TestRunner_NoEscalationProfileKeepsUnresolved(t *testing.T) {
	f := setup(t)
	f.identify = `{"state":"unresolved","reason":"unknown"}`
	s := row(f.execute(f.start()), identifyStage)
	require.Equal(t, "unresolved", s.State)
	require.Equal(t, 1, s.Attempts)
}
func ceiling(t *testing.T, which string) {
	f := setup(t)
	f.add()
	first := f.execute(f.start())
	f.hook = func(string) error { return repo.ErrCeiling{Which: which} }
	run := f.execute(f.claim())
	require.Equal(t, "queued", run.State)
	require.Equal(t, "ceiling:"+which, f.batch(run.BatchID).PauseReason)
	require.NoError(t, f.r.Enrich.SetBatchState(f.ctx, f.gid, run.BatchID, "running", ""))
	f.hook = nil
	require.Equal(t, "done", f.execute(f.claim()).State)
	require.Equal(t, "finished", f.batch(first.BatchID).State)
}
func TestRunner_BatchCeilingPausesAndResumes(t *testing.T) { ceiling(t, "batch") }
func TestRunner_ItemCeilingStopsOnlyThatItem(t *testing.T) { ceiling(t, "item") }
func TestRunner_DailyLimitPausesBatch(t *testing.T)        { ceiling(t, "day") }
func TestRunner_DryRunLeavesItemUntouched(t *testing.T) {
	f := setup(t)
	f.in.DryRun = true
	before := f.item()
	f.execute(f.start())
	require.Equal(t, before.UpdatedAt, f.item().UpdatedAt)
	require.Empty(t, f.item().Manufacturer)
}
func TestRunner_IdentityChangeRequeuesDependents(t *testing.T) {
	f := setup(t)
	f.db.Entity.UpdateOneID(f.id).SetManufacturer("Original").ExecX(repo.WithoutHistory(f.ctx))
	run := f.execute(f.start())
	require.Equal(t, "waiting", row(run, identifyStage).State)
	require.Equal(t, "blocked", row(run, "record").State)
	require.Equal(t, "verified", row(run, "verify").State)
	require.Equal(t, "finished", f.batch(run.BatchID).State)
	qs, err := f.r.Enrich.Questions(f.ctx, f.gid, repo.EnrichQuestionFilter{State: "open"})
	require.NoError(t, err)
	require.Len(t, qs, 1)
	_, err = enrich.NewWriter(f.r).Answer(f.ctx, f.gid, f.who.UserID, qs[0].ID, repo.AnswerInput{Choice: "keep"})
	require.NoError(t, err)
	f.messages = nil
	require.Equal(t, "done", f.execute(f.claim()).State)
	require.Contains(t, strings.Join(f.messages, ""), `"Brand":"Original"`)
}
func TestRunner_SkipsVerifiedAndExhaustedByMemory(t *testing.T) {
	f := setup(t)
	f.record = `{"state":"search_exhausted","reason":"none"}`
	f.execute(f.start())
	run := f.execute(f.start())
	require.Zero(t, row(run, identifyStage).Attempts)
	require.Zero(t, row(run, "record").Attempts)
	require.Equal(t, "search_exhausted", row(run, "record").State)
	f.in.Force = true
	require.Equal(t, 1, row(f.execute(f.start()), "record").Attempts)
}

// A member's edit that lands after the runner read the item, but before a
// remembered result is restored, is evaluated afresh and not skipped.
func TestRunner_MemoryIsNotRestoredOverANewerEdit(t *testing.T) {
	f := setup(t)
	f.execute(f.start())
	require.Zero(t, row(f.execute(f.start()), identifyStage).Attempts)
	f.afterRead = func(feature string) {
		require.Equal(t, ai.FeatureEnrichIdentify, feature)
		f.db.Entity.UpdateOneID(f.id).SetModelNumber("Edited-9").ExecX(repo.WithoutHistory(f.ctx))
	}
	run := f.execute(f.start())
	require.Nil(t, f.afterRead)
	require.Equal(t, 1, row(run, identifyStage).Attempts)
	require.Contains(t, strings.Join(f.messages, ""), "Edited-9")
}
func TestRunner_OwnWritesDoNotReopenStage(t *testing.T) {
	f := setup(t)
	update, err := f.item().AsUpdate()
	require.NoError(t, err)
	update.Fields = []repo.EntityFieldData{{Name: "Tone", Type: "text"}}
	item, err := f.r.Entities.UpdateByGroup(repo.WithActor(f.ctx, repo.Actor{Kind: repo.ActorUser, UserID: f.who.UserID}), f.gid, update)
	require.NoError(t, err)
	f.record = strings.Replace(recorded, `}]}`, `},{"field":"custom:Tone","ref":"`+item.Fields[0].ID.String()+`","value":"Green","basis":"inferred","source":{"kind":"held_item","field":"name"}}]}`, 1)
	f.execute(f.start())
	require.Equal(t, "Green", f.item().Fields[0].TextValue)
	require.Equal(t, "A reading lamp", f.item().AIDescription)
	require.Zero(t, row(f.execute(f.start()), "record").Attempts)
}
func TestRunner_ProfileOverrideOnlyInDryRun(t *testing.T) {
	f := setup(t)
	f.in.Profiles = map[string]string{identifyStage: "compare"}
	_, err := f.r.Enrich.CreateBatch(f.ctx, f.gid, f.who, f.in)
	require.Error(t, err)
	f.in.DryRun = true
	run := f.execute(f.start())
	a, err := f.r.Enrich.Attempts(f.ctx, f.gid, run.ID)
	require.NoError(t, err)
	require.Equal(t, "compare", a[0].Profile)
}

// Comparing a profile runs it even when the stage's result is remembered.
func TestRunner_ProfileOverrideIgnoresMemory(t *testing.T) {
	f := setup(t)
	f.record = `{"state":"search_exhausted","reason":"none"}`
	f.execute(f.start())
	f.in.DryRun = true
	f.in.Profiles = map[string]string{"record": "compare"}
	run := f.execute(f.start())
	require.Equal(t, 1, row(run, "record").Attempts)
	require.Zero(t, row(run, identifyStage).Attempts)
}
func TestRunner_NoProfileIsNotApplicable(t *testing.T) {
	f := setup(t)
	f.record = ""
	require.Equal(t, "not_applicable", row(f.execute(f.start()), "record").State)
}
func TestRunner_LeaseLostStopsWrites(t *testing.T) {
	f := setup(t)
	c := f.start()
	f.hook = func(string) error { _, err := f.r.Enrich.ReapRuns(f.ctx, time.Now().Add(time.Hour)); return err }
	require.ErrorIs(t, enrich.NewRunner(f.deps).Execute(f.ctx, c), repo.ErrLeaseLost)
	require.Empty(t, f.item().Manufacturer)
}
func TestRunner_CancellationAndRevocation(t *testing.T) {
	for _, kind := range []string{"cancel", "member", "api_key"} {
		t.Run(kind, func(t *testing.T) {
			f := setup(t)
			if kind == "api_key" {
				key := f.db.APIKey.Create().SetUserID(f.who.UserID).SetName("runner").SetToken([]byte(uuid.NewString())).SaveX(f.ctx)
				f.who.CredentialID = &key.ID
				f.who.CredentialKind = kind
			}
			c := f.start()
			f.hook = func(string) error {
				switch kind {
				case "cancel":
					return f.r.Enrich.Cancel(f.ctx, f.gid, c.Batch.ID, "user")
				case "member":
					_, err := f.db.UserGroup.Delete().Exec(f.ctx)
					return err
				default:
					return f.db.APIKey.DeleteOneID(*f.who.CredentialID).Exec(f.ctx)
				}
			}
			err := enrich.NewRunner(f.deps).Execute(f.ctx, c)
			require.True(t, errors.Is(err, repo.ErrLeaseLost) || errors.Is(err, repo.ErrEnrichAccessRevoked))
			require.Empty(t, f.item().Manufacturer)
			b := f.batch(c.Batch.ID)
			require.Equal(t, "cancelled", b.State)
			if kind != "cancel" {
				require.Equal(t, "access_revoked", b.PauseReason)
			}
		})
	}
}
func (f *fixture) photo() {
	var b bytes.Buffer
	require.NoError(f.t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 16))))
	_, err := f.r.Attachments.Create(f.ctx, f.id, repo.ItemCreateAttachment{Title: "label.png", Content: &b}, attachment.TypePhoto, true)
	require.NoError(f.t, err)
}

func TestRunner_PhotoMemoryAfterRestart(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "guard restored", true: "missing secrets"}[missing], func(t *testing.T) {
			f := setup(t)
			f.photo()
			f.deny = "serials"
			settings := repo.DefaultEnrichSettings()
			settings.Sources["exa"] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"record"}}
			_, err := f.r.Enrich.SaveSettings(f.ctx, f.gid, 0, settings)
			require.NoError(t, err)
			f.in.Stages = []string{identifyStage}
			first := f.execute(f.start())
			require.Equal(t, "verified", row(first, identifyStage).State)
			require.Empty(t, f.item().SerialNumber)
			if missing {
				f.db.EnrichMemory.Update().ClearSecrets().ExecX(f.ctx)
			}
			f.in.Stages = nil
			f.messages = nil
			f.query = true
			next := f.execute(f.start())
			if missing {
				require.Equal(t, 1, row(next, identifyStage).Attempts)
				require.NotEmpty(t, next.Observations)
			} else {
				require.Zero(t, row(next, identifyStage).Attempts)
			}
			require.False(t, f.query)
			require.Contains(t, strings.Join(f.messages, ""), "private identifier")
		})
	}
}
func TestRunner_StaleInput(t *testing.T) {
	f := setup(t)
	f.hook = func(feature string) error {
		if feature == ai.FeatureEnrichRecord {
			f.hook = nil
			return f.db.Entity.UpdateOneID(f.id).SetDescription("edited").Exec(repo.WithoutHistory(f.ctx))
		}
		return nil
	}
	require.Equal(t, 2, row(f.execute(f.start()), "record").Attempts)
}

func TestRunner_StageInheritsEnrichmentDefault(t *testing.T) {
	for _, op := range []string{"chat/completions", "responses"} {
		for _, change := range []string{"", "serials", "connection"} {
			t.Run(op+"/"+change, func(t *testing.T) {
				f := setup(t)
				f.in.Stages = []string{identifyStage}
				f.db.Entity.UpdateOneID(f.id).SetSerialNumber("ZX123456").ExecX(repo.WithoutHistory(f.ctx))
				models, provider := enrich.WireModels(t, ai.Scope{Group: f.gid, Actor: f.who.UserID}, op, change)
				f.deps.Models = models
				before := provider.Count()
				run := f.execute(f.start())
				require.Equal(t, "verified", row(run, identifyStage).State)
				require.Positive(t, run.CostMicros)
				// The research conversation never holds the serial, whatever
				// the assignment allows.
				for i := before; i < provider.Count(); i++ {
					require.NotContains(t, string(provider.Body(i)), "ZX123456")
				}
				if change != "" {
					require.Equal(t, 2, row(run, identifyStage).Attempts)
				}
			})
		}
	}
}
func TestRunner_ParallelStagesOneWriter(t *testing.T) {
	f := setup(t)
	f.in.Stages = []string{"documents", "drivers"}
	f.identify = strings.Replace(identified, `"level":"exact"`, `"level":"exact","model":"X10"`, 1)
	both := make(chan struct{})
	ready := make(chan struct{}, 2)
	enrich.ParallelDefinitions(t, func(ctx context.Context, _ *enrich.RunContext) (enrich.Result, error) {
		ready <- struct{}{}
		select {
		case <-ctx.Done():
			return enrich.Result{}, ctx.Err()
		case <-time.After(time.Second):
			return enrich.Result{}, errors.New("branches did not overlap")
		case <-both:
			return enrich.Result{State: enrich.StateVerified}, nil
		}
	})
	go func() { <-ready; <-ready; close(both) }()
	run := f.execute(f.start())
	require.Equal(t, "verified", row(run, "documents").State)
	require.Equal(t, "verified", row(run, "drivers").State)
}

func TestRunner_WorkloadAndSecondBindingChange(t *testing.T) {
	f := setup(t)
	key := f.db.FederatedCredential.Create().SetUserID(f.who.UserID).SetName("batch").SetIssuer("issuer").SetAudience("audience").SetSubject(uuid.NewString()).SaveX(f.ctx)
	f.who.CredentialKind = "workload"
	f.who.CredentialID = &key.ID
	f.who.IdentifierAccess = true
	f.db.Entity.UpdateOneID(f.id).SetSerialNumber("WORK9988").ExecX(repo.WithoutHistory(f.ctx))
	f.hook = func(string) error { return ai.ErrConflict }
	run := f.execute(f.start())
	require.Equal(t, "failed", run.State)
	require.Equal(t, 2, row(run, identifyStage).Attempts)
	require.Equal(t, "retry", row(run, identifyStage).State)
	require.NotContains(t, strings.Join(f.messages, ""), "WORK9988")
}

func TestRunner_PauseInvalidatesClaimEvenAfterResume(t *testing.T) {
	f := setup(t)
	c := f.start()
	require.NoError(t, f.r.Enrich.SetBatchState(f.ctx, f.gid, c.Batch.ID, "paused", "user"))
	require.NoError(t, f.r.Enrich.SetBatchState(f.ctx, f.gid, c.Batch.ID, "running", ""))
	fresh := f.claim()
	require.ErrorIs(t, enrich.NewRunner(f.deps).Execute(f.ctx, c), repo.ErrLeaseLost)
	require.ErrorIs(t, f.r.Enrich.PauseClaim(f.ctx, c, "ceiling:item"), repo.ErrLeaseLost)
	require.Equal(t, "done", f.execute(fresh).State)
}
