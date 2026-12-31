package enrich_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichmemory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func (f *fixture) caller() services.EnrichCaller {
	return services.EnrichCaller{GroupID: f.gid, Initiator: f.who}
}
func (f *fixture) service() *services.EnrichService {
	return services.NewEnrichService(f.r, nil, config.BarcodeAPIConf{}, nil)
}
func (f *fixture) owner() { f.db.UserGroup.Update().SetRole(usergroup.RoleOwner).ExecX(f.ctx) }
func (f *fixture) notify() uuid.UUID {
	n, err := f.r.Notifiers.Create(f.ctx, f.gid, f.who.UserID, repo.NotifierCreate{Name: uuid.NewString(), IsActive: true, URL: "https://notify.example.test"})
	require.NoError(f.t, err)
	return n.ID
}
func TestService_StartNeedsAnAssignedStage(t *testing.T) {
	f := setup(t)
	in := services.StartInput{ItemIDs: f.in.ItemIDs}
	_, err := f.service().Start(f.ctx, f.caller(), in)
	require.ErrorIs(t, err, enrich.ErrNoModel)
	e, err := f.service().Estimate(f.ctx, f.caller(), in)
	require.NoError(t, err)
	require.Equal(t, "no_model", e.Blocked)
}
func TestService_ProfilesNeedDryRun(t *testing.T) {
	f := setup(t)
	in := services.StartInput{ItemIDs: f.in.ItemIDs, Profiles: map[spec.Stage]string{spec.StageIdentify: "other"}}
	_, err := f.service().Start(f.ctx, f.caller(), in)
	require.ErrorIs(t, err, repo.ErrEnrichInvalid)
	in.DryRun = true
	_, err = f.service().Start(f.ctx, f.caller(), in)
	require.ErrorIs(t, err, services.ErrEnrichForbidden)
}
func TestService_EstimateUpperBound(t *testing.T) {
	f := setup(t)
	for range 49 {
		f.add()
	}
	settings := repo.DefaultEnrichSettings()
	settings.PerBatchMicros = 20_000_000
	settings.DailyMicros = 30_000_000
	_, err := f.r.Enrich.SaveSettings(f.ctx, f.gid, 0, settings)
	require.NoError(t, err)
	rt := enrich.PublishedRuntime(t, ai.Scope{Group: f.gid, Actor: f.who.UserID})
	svc := services.NewEnrichService(f.r, rt, config.BarcodeAPIConf{}, nil)
	in := services.StartInput{ItemIDs: append(f.in.ItemIDs, f.parent)}
	e, err := svc.Estimate(f.ctx, f.caller(), in)
	require.NoError(t, err)
	require.Equal(t, 51, e.Items)
	require.Equal(t, 1, e.Skipped)
	require.EqualValues(t, 20_000_000, e.CeilingMicros)
	require.Empty(t, e.Blocked)
	require.Equal(t, []spec.Stage{spec.StageIdentify, spec.StageRecord, spec.StageDocuments, spec.StageDrivers, spec.StagePurchase, spec.StageWarranty}, e.Stages)
	require.NoError(t, f.db.Group.UpdateOneID(f.gid).SetGarageEnabled(true).SetCablesEnabled(true).Exec(f.ctx))
	f.who.CableAccess = true
	enabled, err := svc.Estimate(f.ctx, f.caller(), in)
	require.NoError(t, err)
	require.Contains(t, enabled.Stages, spec.StageCable)
	require.Contains(t, enabled.Stages, spec.StageGarage)
	b, err := svc.Start(f.ctx, f.caller(), services.StartInput{ItemIDs: []uuid.UUID{f.id}})
	require.NoError(t, err)
	require.NoError(t, svc.Pause(f.ctx, f.caller(), b.ID))
	require.NoError(t, svc.Resume(f.ctx, f.caller(), b.ID))
	require.NoError(t, svc.Cancel(f.ctx, f.caller(), b.ID))
	require.Equal(t, "cancelled", f.batch(b.ID).State)
}
func TestService_DryRunCountsAgreement(t *testing.T) {
	f := setup(t)
	f.owner()
	f.in.DryRun = true
	f.db.Entity.UpdateOneID(f.id).SetManufacturer("Fictum").SetModelNumber("X1").ExecX(repo.WithoutHistory(f.ctx))
	f.identify = strings.Replace(identified, `}]}`, `},{"field":"modelNumber","value":"X1","basis":"observed","source":{"kind":"held_item","field":"name"}}]}`, 1)
	run := f.execute(f.start())
	var out spec.Outcome
	require.NoError(t, json.Unmarshal(run.Outcome, &out))
	require.Equal(t, 2, out.Agreed)
	require.Equal(t, 1, out.Different)
	b, err := f.service().Batch(f.ctx, f.caller(), run.BatchID)
	require.NoError(t, err)
	require.Equal(t, 2, b.Agreed)
	require.Equal(t, 1, b.Different)
}

const rename = `{"state":"verified","reason":"rename","changes":[{"field":"name","value":"New lamp","basis":"inferred","source":{"kind":"held_item","field":"name"}}]}`

func answerName(t *testing.T, choice, want string) {
	f := setup(t)
	f.record = rename
	f.execute(f.start())
	svc := f.service()
	qs, err := svc.Questions(f.ctx, f.caller(), repo.EnrichQuestionFilter{State: "open"})
	require.NoError(t, err)
	require.Len(t, qs, 1)
	q, err := svc.Answer(f.ctx, f.caller(), qs[0].ID, repo.AnswerInput{Choice: choice})
	require.NoError(t, err)
	require.NotEqual(t, "open", q.State)
	require.Equal(t, want, f.item().Name)
}
func TestService_AnswerApplyChangesItemAndClosesQuestion(t *testing.T) {
	answerName(t, "apply", "New lamp")
}
func TestService_AnswerKeepLeavesItem(t *testing.T) { answerName(t, "keep", "Lamp") }
func TestService_AnswerOnIdentifyRequeuesRun(t *testing.T) {
	f := setup(t)
	f.notify()
	f.db.Entity.UpdateOneID(f.id).SetManufacturer("Previous").ExecX(repo.WithoutHistory(f.ctx))
	run := f.execute(f.start())
	svc := f.service()
	status, err := svc.ItemStatus(f.ctx, f.caller(), f.id)
	require.NoError(t, err)
	require.Len(t, status.Questions, 1)
	_, err = svc.Answer(f.ctx, f.caller(), status.Questions[0].ID, repo.AnswerInput{Choice: "apply"})
	require.NoError(t, err)
	require.Equal(t, "running", f.batch(run.BatchID).State)
	f.notify()
	require.Equal(t, "done", f.execute(f.claim()).State)
	require.Equal(t, 1, f.db.EnrichNotification.Query().CountX(f.ctx))
}
func TestService_AnswerAllRenames(t *testing.T) {
	f := setup(t)
	f.add()
	f.record = rename
	run := f.execute(f.start())
	f.execute(f.claim())
	n, err := f.service().AnswerAll(f.ctx, f.caller(), run.BatchID, "record:name", "apply")
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, "New lamp", f.item().Name)
}
func TestService_UndoRestoresAndReportsEdited(t *testing.T) {
	f := setup(t)
	run := f.execute(f.start())
	require.NoError(t, f.r.Entities.SetAIDescription(repo.WithActor(f.ctx, repo.Actor{Kind: repo.ActorUser, UserID: f.who.UserID}), f.gid, f.id, "member edit"))
	report, err := f.service().Undo(f.ctx, f.caller(), run.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"manufacturer"}, report.Restored)
	require.Equal(t, []enrich.UndoSkip{{Field: "aiDescription", Reason: "Edited since the run"}}, report.Skipped)
}
func TestService_SecretRoundTripNeverInSettings(t *testing.T) {
	f := setup(t)
	f.owner()
	cfg := &config.Config{}
	cfg.AI.SealKey = base64.StdEncoding.EncodeToString(make([]byte, 32))
	rt := ai.Open(nil, cfg, nil, nil)
	svc := services.NewEnrichService(f.r, rt, cfg.Barcode, nil)
	require.NoError(t, svc.SetSourceSecret(f.ctx, f.caller(), "exa", "secret-test-value"))
	raw, ok, err := f.r.Enrich.Secret(f.ctx, f.gid, "exa")
	require.NoError(t, err)
	require.True(t, ok)
	plain, err := rt.Unseal([]byte(f.gid.String()+"/exa"), raw)
	require.NoError(t, err)
	require.Equal(t, "secret-test-value", string(plain))
	settings, err := svc.Settings(f.ctx, f.caller())
	require.NoError(t, err)
	data, err := json.Marshal(settings)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret-test-value")
	require.Contains(t, settings.SecretsSet, "exa")
	require.NoError(t, svc.DeleteSourceSecret(f.ctx, f.caller(), "exa"))
}
func TestService_FinishedBatchNotifiesOnce(t *testing.T) { delivery(t, false, false, false) }
func TestService_SilentBatchSendsNothing(t *testing.T)   { delivery(t, true, false, false) }
func TestService_CrashAfterSend(t *testing.T)            { delivery(t, false, true, false) }
func TestService_DeliveryFailures(t *testing.T)          { delivery(t, false, false, true) }
func delivery(t *testing.T, silent, crash, fail bool) {
	f := setup(t)
	f.in.Silent = silent
	f.notify()
	disabled := f.notify()
	run := f.execute(f.start())
	require.NoError(t, f.r.Notifiers.Delete(f.ctx, f.who.UserID, disabled))
	var calls []string
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	svc := services.NewEnrichService(f.r, nil, config.BarcodeAPIConf{}, func(_ context.Context, _, message string) error {
		calls = append(calls, message)
		if crash && len(calls) == 1 {
			cancel()
		}
		if fail {
			return errors.New("delivery failed")
		}
		return nil
	})
	now := time.Now()
	for range 8 {
		ok, err := svc.DeliverOne(ctx, now)
		if ctx.Err() != nil {
			ctx = f.ctx
			now = now.Add(time.Hour)
			continue
		}
		require.NoError(t, err)
		if !ok {
			break
		}
	}
	want := 1
	switch {
	case silent:
		want = 0
	case crash:
		want = 2
	case fail:
		want = 4
	}
	require.Len(t, calls, want)
	for _, msg := range calls {
		require.Contains(t, msg, run.BatchID.String())
	}
}
func TestService_RestrictedReads(t *testing.T) {
	f := setup(t)
	f.who.IdentifierAccess = true
	f.photo()
	f.db.VehicleProfile.Create().SetEntityID(f.id).SetKind("automobile").SetDefinitionVersion(1).SetRevision(1).SetIdentifierFormat("vin").SetWheelLayout("x").SetPropulsion("x").SetFinalDrive("x").SetSuspension("x").SetBattery("x").SetRegistration(true).SetDistanceUnit("km").SetRidingHours(false).SaveX(repo.WithoutHistory(f.ctx))
	f.identify = strings.Replace(identified, "read label", "read PHOTO9988", 1)
	run := f.execute(f.start())
	require.Equal(t, "PHOTO9988", f.item().SerialNumber)
	svc := f.service()
	for _, kind := range []string{"session", "workload"} {
		caller := f.caller()
		caller.Initiator.CredentialKind = kind
		caller.Initiator.IdentifierAccess = kind == "workload"
		status, err := svc.ItemStatus(f.ctx, caller, f.id)
		require.NoError(t, err)
		detail, err := svc.Run(f.ctx, caller, run.ID)
		require.NoError(t, err)
		history, err := f.r.ItemHistory.ListVisible(f.ctx, f.gid, f.id, "", 20, repo.ItemHistoryView{})
		require.NoError(t, err)
		events, err := svc.Transcript(f.ctx, caller, status.Attempts[0].ID)
		require.NoError(t, err)
		hidden := 0
		for _, v := range events {
			if v.Restricted {
				hidden++
				require.Empty(t, v.Payload)
				require.Positive(t, v.Size)
			}
		}
		require.Positive(t, hidden)
		raw, err := json.Marshal([]any{status, detail, history, events})
		require.NoError(t, err)
		require.NotContains(t, string(raw), "PHOTO9988")
	}
	f.messages = nil
	f.db.EnrichMemory.Delete().Where(enrichmemory.Stage("record")).ExecX(f.ctx)
	next := f.execute(f.start())
	require.Zero(t, row(next, identifyStage).Attempts)
	require.NotContains(t, strings.Join(f.messages, ""), "PHOTO9988")
}

func TestService_PagesAndOwnership(t *testing.T) {
	f := setup(t)
	f.owner()
	f.in.DryRun = true
	f.in.Profiles = map[string]string{identifyStage: "comparison"}
	run := f.execute(f.start())
	svc := f.service()
	c := f.caller()
	b, err := svc.Batches(f.ctx, c, 1, 10)
	require.NoError(t, err)
	require.Equal(t, 1, b.Total)
	require.Equal(t, "comparison", b.Items[0].Profiles[identifyStage])
	f.db.UserGroup.Update().SetRole(usergroup.RoleUser).ExecX(f.ctx)
	b, err = svc.Batches(f.ctx, c, 1, 10)
	require.NoError(t, err)
	require.Empty(t, b.Items[0].Profiles)
	require.Zero(t, b.Items[0].Different)
	runs, err := svc.Runs(f.ctx, c, run.BatchID, 1, 1)
	require.NoError(t, err)
	require.Equal(t, run.ID, runs.Items[0].ID)
	itemRuns, err := svc.ItemRuns(f.ctx, c, f.id, 1, 1)
	require.NoError(t, err)
	require.Equal(t, run.ID, itemRuns.Items[0].ID)
	attempts, err := svc.Attempts(f.ctx, c, run.ID, 2, 1)
	require.NoError(t, err)
	require.Len(t, attempts.Items, 1)
	require.Empty(t, attempts.Items[0].Profile)
	c.Initiator.UserID = uuid.New()
	_, err = svc.Run(f.ctx, c, run.ID)
	require.ErrorIs(t, err, services.ErrEnrichForbidden)
}
