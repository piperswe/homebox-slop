package enrich_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const manufacturerField = "manufacturer"

type gate struct {
	*fixture
	svc      *services.EnrichService
	provider *aitest.Provider
}

const decisionScript = "record.decision"

func resultStep(raw string) aitest.Step {
	return aitest.Step{Tool: "submit_result", Arguments: raw, Input: 40, Output: 10}
}

func acceptance(t *testing.T) *gate { return newGate(t, "responses", false) }

func newGate(t *testing.T, op string, retry bool) *gate {
	db, p, publish := enrich.AcceptanceRuntime(t, op, retry)
	f := setupInventory(t, db)
	f.owner()
	rt := publish(ai.Scope{Group: f.gid, Actor: f.who.UserID})
	p.Stages = map[string][]aitest.Step{"identify": {resultStep(identified)}, decisionScript: {resultStep(recorded)}}
	f.deps = enrich.Deps{Repos: f.r, Runtime: rt}
	return &gate{f, services.NewEnrichService(f.r, rt, config.BarcodeAPIConf{}, nil), p}
}

func (g *gate) begin() repo.EnrichBatch {
	b, err := g.svc.Start(g.ctx, g.caller(), services.StartInput{ItemIDs: g.in.ItemIDs, DryRun: g.in.DryRun, Silent: g.in.Silent})
	require.NoError(g.t, err)
	return b
}

func (g *gate) run() repo.EnrichRun {
	g.begin()
	return g.execute(g.claim())
}

func TestAcceptance_BothFormats(t *testing.T) {
	for _, op := range []string{"chat/completions", "responses"} {
		t.Run(op, func(t *testing.T) {
			g := newGate(t, op, false)
			r := g.run()
			require.Equal(t, "done", r.State, "%+v", r.Stages)
			require.Len(t, r.Stages, 10)
			for _, def := range enrich.Definitions() {
				stage := row(r, string(def.Stage))
				require.NotEmpty(t, stage.State, "missing state for %s", def.Stage)
				require.NotEmpty(t, stage.Reason, "missing reason for %s (%s)", def.Stage, stage.State)
			}
			require.Equal(t, "verified", row(r, "verify").State)
			require.Equal(t, "Fictum", g.item().Manufacturer)
			require.Equal(t, "A reading lamp", g.item().AIDescription)
			require.Equal(t, "finished", g.batch(r.BatchID).State)
		})
	}
}

func (g *gate) edit(change func(*repo.EntityUpdate)) {
	u, err := g.item().AsUpdate()
	require.NoError(g.t, err)
	change(&u)
	_, err = g.r.Entities.UpdateByGroup(g.member(), g.gid, u)
	require.NoError(g.t, err)
}

func (g *gate) member() context.Context {
	return repo.WithActor(g.ctx, repo.Actor{Kind: repo.ActorUser, Origin: repo.OriginWeb, UserID: g.who.UserID})
}

func (g *gate) questions() []repo.EnrichQuestion {
	q, err := g.svc.Questions(g.ctx, g.caller(), repo.EnrichQuestionFilter{State: "open"})
	require.NoError(g.t, err)
	return q
}

func TestAcceptance_Coverage(t *testing.T) {
	g := acceptance(t)
	for range 49 {
		g.add()
	}
	original := append([]uuid.UUID(nil), g.in.ItemIDs...)
	b := g.begin()
	require.False(t, b.Explicit)
	added := g.add()
	require.NoError(t, g.r.Entities.DeleteByGroup(g.member(), g.gid, g.id))
	for range 49 {
		completed := g.execute(g.claim())
		require.Equal(t, "done", completed.State, "%+v", completed.Stages)
	}
	b, err := g.svc.Batch(g.ctx, g.caller(), b.ID)
	require.NoError(t, err)
	require.Equal(t, "finished", b.State)
	require.Equal(t, 50, b.Total)
	require.Equal(t, 49, b.Counts["done"])
	require.Equal(t, 1, b.Counts["removed"])
	page, err := g.svc.Runs(g.ctx, g.caller(), b.ID, 1, 100)
	require.NoError(t, err)
	require.Len(t, page.Items, 50)
	var live []uuid.UUID
	for _, r := range page.Items {
		require.NotEmpty(t, r.Outcome)
		if r.EntityID != nil {
			live = append(live, *r.EntityID)
		}
	}
	require.NotContains(t, live, added)
	require.ElementsMatch(t, original[1:], live)
}

// Intervene after Record's request has reached the provider and before its
// first reply, without running assertions on an HTTP handler goroutine.
func (g *gate) interruptRecord(cancelRun bool) {
	hold := make(chan struct{})
	step := resultStep(recorded)
	step.Hold = hold
	g.provider.Stages[decisionScript] = []aitest.Step{step, resultStep(strings.Replace(recorded, "A reading lamp", "Recomputed", 1))}
	before := g.provider.Count()
	c := g.claim()
	ctx, cancel := context.WithCancel(g.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- enrich.NewRunner(g.deps).Execute(ctx, c) }()
	require.Eventually(g.t, func() bool { return strings.Contains(g.recordRequest(before), "Item record") }, 10*time.Second, time.Millisecond)
	if cancelRun {
		cancel()
	} else {
		g.edit(func(u *repo.EntityUpdate) { u.Description = "Edited while reading" })
	}
	close(hold)
	err := <-done
	if cancelRun {
		require.ErrorIs(g.t, err, context.Canceled)
	} else {
		require.NoError(g.t, err)
	}
}

func TestAcceptance_Restart(t *testing.T) {
	g := acceptance(t)
	g.add()
	b := g.begin()
	g.interruptRecord(true)
	require.Equal(t, "Fictum", g.item().Manufacturer)
	_, err := g.r.Enrich.ReapRuns(g.ctx, time.Now().Add(time.Hour))
	require.NoError(t, err)
	for range 2 {
		r := g.execute(g.claim())
		require.Equal(t, "done", r.State)
		require.NotEmpty(t, r.Outcome)
		h, err := g.r.ItemHistory.ByRun(g.ctx, g.gid, r.ID)
		require.NoError(t, err)
		var fields []string
		for _, v := range h {
			fields = append(fields, v.Field)
		}
		require.ElementsMatch(t, []string{manufacturerField, "aiDescription"}, fields)
	}
	require.Equal(t, 2, g.batch(b.ID).Counts["done"])
}

func (g *gate) label(identify string) {
	g.photo()
	id := g.db.Attachment.Query().OnlyIDX(g.ctx)
	g.provider.Sequence = []aitest.Step{resultStep(`{"brand":"Fictum","model":"","barcode":"","serial":"","labels":["Fictum"]}`)}
	g.provider.Stages["identify"] = []aitest.Step{resultStep(strings.Replace(identify, `"field":"name"`, `"attachmentId":"`+id.String()+`"`, 1))}
}

func TestAcceptance_NoOverwrite(t *testing.T) {
	g := acceptance(t)
	g.edit(func(u *repo.EntityUpdate) { u.Manufacturer = "Owner Brand" })
	g.label(identified)
	r := g.run()
	require.Equal(t, "Owner Brand", g.item().Manufacturer)
	require.Equal(t, "waiting", r.State)
	require.Equal(t, "waiting", row(r, "identify").State)
	require.Equal(t, "blocked", row(r, "record").State)
	require.Equal(t, "verified", row(r, "verify").State)
	require.Equal(t, "finished", g.batch(r.BatchID).State)
	qs := g.questions()
	require.Len(t, qs, 1)
	q := qs[0]
	require.Equal(t, manufacturerField, q.Subject)
	require.JSONEq(t, `"Owner Brand"`, string(q.Current))
	require.JSONEq(t, `"Fictum"`, string(q.Proposed))
	require.Contains(t, string(q.Evidence), g.db.Attachment.Query().OnlyIDX(g.ctx).String())
	_, err := g.svc.Answer(g.ctx, g.caller(), q.ID, repo.AnswerInput{Choice: "apply"})
	require.NoError(t, err)
	require.Equal(t, "running", g.batch(r.BatchID).State)
	completed := g.execute(g.claim())
	require.Equal(t, "done", completed.State, "%+v", completed.Stages)
	require.Equal(t, "Fictum", g.item().Manufacturer)
	require.Equal(t, "A reading lamp", g.item().AIDescription)
}

func TestAcceptance_FamilyOnly(t *testing.T) {
	g := acceptance(t)
	g.label(strings.Replace(identified, `"exact"`, `"family","settlingMarking":"suffix"`, 1))
	// The model omits the qualifier. Record must add it from the identity.
	r := g.run()
	var id spec.Identity
	require.NoError(t, json.Unmarshal(r.Identity, &id))
	require.Equal(t, "family", id.Level)
	require.Empty(t, id.Variant)
	require.Equal(t, "verified", row(r, "record").State)
	require.Equal(t, "Family level. A reading lamp", g.item().AIDescription)
	require.Contains(t, g.recordRequest(0), "suffix")
}

func TestAcceptance_EditedMidRun(t *testing.T) {
	g := acceptance(t)
	b := g.begin()
	g.interruptRecord(false)
	require.Equal(t, "Edited while reading", g.item().Description)
	require.Equal(t, "Recomputed", g.item().AIDescription)
	require.Contains(t, g.recordRequest(0), "Edited while reading")
	require.Equal(t, "finished", g.batch(b.ID).State)
}

func (g *gate) settings(update func(*repo.EnrichSettings)) {
	s, err := g.r.Enrich.Settings(g.ctx, g.gid)
	require.NoError(g.t, err)
	update(&s)
	_, err = g.svc.SaveSettings(g.ctx, g.caller(), s.Version, s)
	require.NoError(g.t, err)
}

func TestAcceptance_Budget(t *testing.T) {
	for _, which := range []string{"batch", "item"} {
		t.Run(which, func(t *testing.T) {
			g := acceptance(t)
			g.add()
			if which == "batch" {
				// Two ten-microdollar turns fit, leaving no room for item two.
				g.settings(func(s *repo.EnrichSettings) { s.PerItemMicros, s.PerBatchMicros = 20, 20 })
			}
			b := g.begin()
			first := g.execute(g.claim())
			require.Equal(t, "done", first.State)
			require.EqualValues(t, 20, first.CostMicros)
			if which == "item" {
				g.settings(func(s *repo.EnrichSettings) { s.PerItemMicros = 1 })
			}
			before := g.provider.Count()
			second := g.execute(g.claim())
			require.Equal(t, "queued", second.State)
			require.Equal(t, before, g.provider.Count())
			paused := g.batch(b.ID)
			require.Equal(t, "paused", paused.State)
			require.Equal(t, "ceiling:"+which, paused.PauseReason)
			require.Equal(t, 1, paused.Counts["done"])
			g.settings(func(s *repo.EnrichSettings) { s.PerItemMicros, s.PerBatchMicros = 500_000, 10_000_000 })
			require.NoError(t, g.svc.Resume(g.ctx, g.caller(), b.ID))
			resumed := g.execute(g.claim())
			require.Equal(t, second.ID, resumed.ID)
			require.Equal(t, "done", resumed.State)
			require.Equal(t, 2, g.batch(b.ID).Counts["done"])
			prior, err := g.r.Enrich.Run(g.ctx, g.gid, first.ID)
			require.NoError(t, err)
			require.JSONEq(t, string(first.Outcome), string(prior.Outcome))
		})
	}
}

func TestAcceptance_DryRun(t *testing.T) {
	g := acceptance(t)
	before := g.item()
	g.in.DryRun = true
	r := g.run()
	require.Equal(t, "done", r.State)
	for stage, value := range map[string]string{"identify": "Fictum", "record": "A reading lamp"} {
		var d spec.Decision
		require.NoError(t, json.Unmarshal(row(r, stage).Decision, &d))
		require.True(t, d.Simulated)
		require.Len(t, d.Applied, 1)
		require.JSONEq(t, `"`+value+`"`, string(d.Applied[0].Value))
	}
	require.Equal(t, before, g.item())
	h, err := g.r.ItemHistory.ByRun(g.ctx, g.gid, r.ID)
	require.NoError(t, err)
	require.Empty(t, h)
}

func TestAcceptance_Undo(t *testing.T) {
	g := acceptance(t)
	r := g.run()
	require.Equal(t, "A reading lamp", g.item().AIDescription)
	require.Equal(t, "Fictum", g.item().Manufacturer)
	require.NoError(t, g.r.Entities.SetAIDescription(g.member(), g.gid, g.id, "Member edit"))
	report, err := g.svc.Undo(g.ctx, g.caller(), r.ID)
	require.NoError(t, err)
	require.Equal(t, []string{manufacturerField}, report.Restored)
	require.Equal(t, []enrich.UndoSkip{{Field: "aiDescription", Reason: "Edited since the run"}}, report.Skipped)
	require.Empty(t, g.item().Manufacturer)
	require.Equal(t, "Member edit", g.item().AIDescription)
	after := g.item()
	again, err := g.svc.Undo(g.ctx, g.caller(), r.ID)
	require.NoError(t, err)
	require.Empty(t, again.Restored)
	require.Equal(t, after, g.item())
}

func TestAcceptance_History(t *testing.T) {
	g := acceptance(t)
	g.edit(func(u *repo.EntityUpdate) { u.Description = "Handwritten" })
	r := g.run()
	h, err := g.r.ItemHistory.ListVisible(g.ctx, g.gid, g.id, "", 50, repo.ItemHistoryView{})
	require.NoError(t, err)
	var manual, automatic bool
	for _, change := range h.Changes {
		switch change.Field {
		case "description":
			require.Equal(t, repo.ActorUser, change.Actor.Kind)
			require.Equal(t, g.who.UserID, change.Actor.UserID)
			require.JSONEq(t, `"Handwritten"`, string(change.New))
			manual = true
		case manufacturerField:
			require.Equal(t, repo.ActorEnrichment, change.Actor.Kind)
			require.Equal(t, r.ID, change.Actor.RunID)
			require.Equal(t, "observed", change.Basis)
			require.JSONEq(t, `"Fictum"`, string(change.New))
			tr, err := g.svc.Transcript(g.ctx, g.caller(), change.Actor.AttemptID)
			require.NoError(t, err)
			require.NotEmpty(t, tr)
			automatic = true
		}
	}
	require.True(t, manual && automatic)
}

func TestAcceptance_AIResearchedMove(t *testing.T) {
	g := acceptance(t)
	const prefix = "My notes.  \n\n"
	const body = "First paragraph.\n\nSecond paragraph.  \n"
	original := prefix + "## AI Researched:\n" + body
	g.edit(func(u *repo.EntityUpdate) { u.Description = original })
	r := g.run()
	require.Equal(t, prefix, g.item().Description)
	require.Equal(t, "A reading lamp\n\n"+body, g.item().AIDescription)
	require.Empty(t, g.questions())
	_, err := g.svc.Undo(g.ctx, g.caller(), r.ID)
	require.NoError(t, err)
	require.Equal(t, original, g.item().Description)
	require.Empty(t, g.item().AIDescription)
}

func TestAcceptance_Escalation(t *testing.T) {
	g := newGate(t, "responses", true)
	g.provider.Stages["identify"] = []aitest.Step{resultStep(`{"state":"unresolved","reason":"unknown"}`), resultStep(identified)}
	r := g.run()
	require.Equal(t, "done", r.State)
	page, err := g.svc.Attempts(g.ctx, g.caller(), r.ID, 1, 20)
	require.NoError(t, err)
	var profiles []string
	for _, a := range page.Items {
		if a.Stage != "identify" {
			continue
		}
		profiles = append(profiles, a.Profile)
		require.Equal(t, a.Profile == "strong", a.Escalated)
		tr, err := g.svc.Transcript(g.ctx, g.caller(), a.ID)
		require.NoError(t, err)
		require.NotEmpty(t, tr)
	}
	require.ElementsMatch(t, []string{"fast", "strong"}, profiles)
	require.Equal(t, "Fictum", g.item().Manufacturer)
}

func TestAcceptance_SilentBatch(t *testing.T) {
	g := acceptance(t)
	g.notify()
	g.in.Silent = true
	g.provider.Stages[decisionScript] = []aitest.Step{resultStep(rename)}
	r := g.run()
	require.Equal(t, "waiting", r.State)
	require.Equal(t, "finished", g.batch(r.BatchID).State)
	require.Zero(t, g.db.EnrichNotification.Query().CountX(g.ctx))
	sent, err := g.svc.DeliverOne(g.ctx, time.Now())
	require.NoError(t, err)
	require.False(t, sent)
	entries, err := services.NewInboxService(g.r, g.svc, nil).List(g.ctx, g.caller(), time.Now())
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, &g.id, entries[0].ItemID)
	require.Contains(t, entries[0].Detail, "New lamp")
}

func (g *gate) recordRequest(start int) string {
	for i := g.provider.Count() - 1; i >= start; i-- {
		b := g.provider.Body(i)
		if aitest.Stage(b) == decisionScript {
			return string(b)
		}
	}
	return ""
}
