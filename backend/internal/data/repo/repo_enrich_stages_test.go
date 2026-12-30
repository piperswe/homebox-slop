package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/enrichquestion"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

func attemptFor(t *testing.T, e testEnv, c EnrichClaim) uuid.UUID {
	t.Helper()
	a, err := e.repos.Enrich.StartAttempt(t.Context(), e.group.ID, c.Run.ID, c.Token, stIdentify, "profile", false, time.Now())
	require.NoError(t, err)
	return a
}

func askRename(t *testing.T, e testEnv, c EnrichClaim, name string) EnrichQuestion {
	t.Helper()
	data, err := json.Marshal(name)
	require.NoError(t, err)
	q, err := e.repos.Enrich.AskQuestion(t.Context(), e.group.ID, c.Run.ID, c.Token, EnrichQuestion{
		AttemptID: attemptFor(t, e, c),
		Stage:     stIdentify,
		Kind:      spec.QuestionRename,
		Subject:   "name",
		Current:   json.RawMessage(`"camera"`),
		Proposed:  data,
	})
	require.NoError(t, err)
	return q
}

func TestAskQuestion_ReplacesOpenQuestionWithSameKey(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		for _, name := range []string{"Camera", "New camera"} {
			ctx := t.Context()
			r := e.repos.Enrich
			in := selected(e.item(t, "camera").ID)
			startEnrich(t, e, in)
			c := mustClaim(t, e)
			q := askRename(t, e, c, "Camera")
			settleStages(t, e, c, runWaiting)
			in.DryRun = true
			startEnrich(t, e, in)
			dry := mustClaim(t, e)
			settleStages(t, e, dry, "done")
			in.DryRun = false
			startEnrich(t, e, in)
			require.Equal(t, "open", e.client.EnrichQuestion.GetX(ctx, q.ID).State)
			next := mustClaim(t, e)
			require.Equal(t, "superseded", e.client.EnrichQuestion.GetX(ctx, q.ID).State)
			q2 := askRename(t, e, next, name)
			require.NotEqual(t, q.ID, q2.ID)
			qs, err := r.Questions(ctx, e.group.ID, EnrichQuestionFilter{State: "open", EntityID: c.Run.EntityID})
			require.NoError(t, err)
			require.Len(t, qs, 1)
			settleStages(t, e, next, runWaiting)
		}
	})
}

// A subject too long for the key column, such as a custom field with a long
// name, is still stored whole and still unique within the run.
func TestAskQuestion_LongSubjectKeepsBoundedKey(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		startEnrich(t, e, selected(e.item(t, "camera").ID))
		c := mustClaim(t, e)
		long := "custom:" + strings.Repeat("n", 255) + ":" + uuid.NewString()
		ask := func(subject string) EnrichQuestion {
			q, err := e.repos.Enrich.AskQuestion(ctx, e.group.ID, c.Run.ID, c.Token, EnrichQuestion{
				AttemptID: attemptFor(t, e, c), Stage: stIdentify, Kind: spec.QuestionOverwrite, Subject: subject,
			})
			require.NoError(t, err)
			return q
		}
		q := ask(long)
		require.Equal(t, long, q.Subject)
		require.LessOrEqual(t, len(q.Key), 160)
		require.Equal(t, q.ID, ask(long).ID)
		require.NotEqual(t, q.ID, ask(long+"x").ID)
		require.Equal(t, "overwrite:name", ask("name").Key)
	})
}

func TestCloseQuestion_OnlyOnce(t *testing.T) {
	e := sqliteEnv()
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	q := askRename(t, e, c, "Camera")
	ctx := t.Context()
	for _, answer := range []string{"keep", "replace"} {
		got, err := e.repos.Enrich.CloseQuestion(ctx, e.group.ID, q.ID, e.user.ID, answer, time.Now())
		require.NoError(t, err)
		require.Equal(t, "keep", got.Answer)
	}
}

func TestTranscript_ScopedToGroup(t *testing.T) {
	e := sqliteEnv()
	ctx := t.Context()
	r := e.repos.Enrich
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	a := attemptFor(t, e, c)
	require.NoError(t, r.AppendTranscript(ctx, e.group.ID, c.Run.ID, c.Token, a, EnrichTranscriptEvent{
		Kind:       "message",
		Restricted: true,
		Payload:    json.RawMessage(`"secret"`),
	}))
	events, err := r.Transcript(ctx, e.group.ID, a)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.True(t, events[0].Restricted)
	_, err = r.Transcript(ctx, uuid.New(), a)
	require.Error(t, err)
	require.NoError(t, r.FinishAttempt(ctx, e.group.ID, c.Run.ID, c.Token, a, EnrichAttemptFinish{State: "verified", Turns: 1}, time.Now()))
	attempts, err := r.Attempts(ctx, e.group.ID, c.Run.ID)
	require.NoError(t, err)
	require.Len(t, attempts, 1)
	require.Equal(t, 1, attempts[0].Turns)
}

func TestRemember_UpsertsPerEntityAndStage(t *testing.T) {
	e := sqliteEnv()
	r := e.repos.Enrich
	ctx := t.Context()
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	a := attemptFor(t, e, c)
	for _, fp := range []string{"first", "second"} {
		require.NoError(t, r.Remember(ctx, e.group.ID, c.Run.ID, c.Token, EnrichMemory{
			Stage:       stIdentify,
			State:       "verified",
			Fingerprint: fp,
			AttemptID:   &a,
			Secrets:     []byte("hidden"),
			Output:      json.RawMessage("{}"),
		}))
	}
	m, err := r.Memory(ctx, e.group.ID, *c.Run.EntityID)
	require.NoError(t, err)
	require.Len(t, m, 1)
	require.Equal(t, "second", m[stIdentify].Fingerprint)
	data, err := json.Marshal(m)
	require.NoError(t, err)
	require.NotContains(t, string(data), "hidden")
	other, err := r.Memory(ctx, uuid.New(), *c.Run.EntityID)
	require.NoError(t, err)
	require.Empty(t, other)
}

func TestReserve_Concurrent(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		a := attemptFor(t, e, c)
		var admitted atomic.Int32
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				_, err := r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, a, "model", 150000, true)
				if err == nil {
					admitted.Add(1)
					return
				}
				var ceiling ErrCeiling
				if !errors.As(err, &ceiling) || ceiling.Which != "item" {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		require.EqualValues(t, 3, admitted.Load())
	})
}

func TestSettle_AccumulatesOnRunAndBatch(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		b := claimBatch(t, e, 1)
		c := mustClaim(t, e)
		a := attemptFor(t, e, c)
		_, err := r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, a, "model", 0, false)
		require.ErrorIs(t, err, ErrUnpriced)
		id, err := r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, a, "model", 15, true)
		require.NoError(t, err)
		id2, err := r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, a, "model", 20, true)
		require.NoError(t, err)
		require.NoError(t, r.Settle(ctx, id2, 0, false))
		require.NoError(t, r.Cancel(ctx, e.group.ID, b.ID, "manual"))
		_, err = r.ReapRuns(ctx, time.Now().Add(time.Hour))
		require.NoError(t, err)
		require.True(t, e.client.EnrichReservation.GetX(ctx, id).Reaped)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		require.NoError(t, r.Settle(cancelled, id, 7, true))
		run, err := r.Run(ctx, e.group.ID, c.Run.ID)
		require.NoError(t, err)
		require.EqualValues(t, 27, run.CostMicros)
		require.Equal(t, 1, run.UnknownCosts)
		got, err := r.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.Equal(t, run.CostMicros, got.CostMicros)
	})
}

func TestEnrichApply_RollbackAndLease(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		stop := errors.New("stop")
		err := r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			if err := w.SetAIDescription("test"); err != nil {
				return err
			}
			return stop
		})
		require.ErrorIs(t, err, stop)
		require.Empty(t, e.client.Entity.GetX(ctx, *c.Run.EntityID).AiDescription)
		_, err = r.ReapRuns(ctx, time.Now().Add(time.Hour))
		require.NoError(t, err)
		mustClaim(t, e)
		require.ErrorIs(t, r.SaveIdentity(ctx, e.group.ID, c.Run.ID, c.Token, json.RawMessage("{}")), ErrLeaseLost)
		require.ErrorIs(t, r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(_ *EnrichWrite) error { return stop }), ErrLeaseLost)
	})
}

func TestEnrichDelete_ScrubsAllStates(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		for _, state := range []string{"done", runWaiting, batchRunning} {
			ctx := t.Context()
			r := e.repos.Enrich
			b := claimBatch(t, e, 1)
			c := mustClaim(t, e)
			if state == runWaiting {
				askRename(t, e, c, "Camera")
			}
			require.NoError(t, r.SaveIdentity(ctx, e.group.ID, c.Run.ID, c.Token, json.RawMessage(`{"Brand":"secret"}`)))
			require.NoError(t, r.SaveObservations(ctx, e.group.ID, c.Run.ID, c.Token, []byte("secret")))
			require.NoError(t, r.SaveStage(ctx, e.group.ID, c.Run.ID, c.Token, stIdentify, EnrichStageUpdate{
				State:    "verified",
				Reason:   "secret",
				Decision: json.RawMessage(`{"applied":[{"field":"secret"}]}`),
				Result:   json.RawMessage(`"secret"`),
			}))
			if state != batchRunning {
				settleStages(t, e, c, state)
			}
			require.NoError(t, e.repos.Entities.DeleteByGroup(ctx, e.group.ID, *c.Run.EntityID))
			run, err := r.Run(ctx, e.group.ID, c.Run.ID)
			require.NoError(t, err)
			require.Empty(t, run.Observations)
			require.Empty(t, run.EntityName)
			require.Equal(t, runRemoved, run.State)
			require.Nil(t, run.EntityID)
			data, err := json.Marshal(run)
			require.NoError(t, err)
			require.NotContains(t, string(data), "secret")
			require.NotEqual(t, "null", string(run.Outcome))
			got, err := r.Batch(ctx, e.group.ID, b.ID)
			require.NoError(t, err)
			require.Equal(t, 1, got.Counts[runRemoved])
			require.Zero(t, e.client.EnrichQuestion.Query().Where(enrichquestion.RunID(c.Run.ID)).CountX(ctx))
		}
	})
}

func TestEnrichNotification_ReclaimAndReopen(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		dest := e.client.Notifier.Create().SetGroupID(e.group.ID).SetUserID(e.user.ID).SetName("active").SetURL("test").SetIsActive(true).SaveX(ctx)
		t.Cleanup(func() { require.NoError(t, e.client.Notifier.DeleteOne(dest).Exec(context.Background())) })
		b := claimBatch(t, e, 1)
		c := mustClaim(t, e)
		settleStages(t, e, c, runWaiting)
		now := time.Now()
		first, ok, err := r.ClaimNotification(ctx, now)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, b.ID, first.BatchID)
		_, ok, err = r.ClaimNotification(ctx, now)
		require.NoError(t, err)
		require.False(t, ok)
		second, ok, err := r.ClaimNotification(ctx, now.Add(16*time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, first.ID, second.ID)
		require.NoError(t, r.FinishNotification(ctx, second, "sent", now.Add(17*time.Minute)))
		require.NoError(t, r.RequeueRun(ctx, e.group.ID, c.Run.ID))
		settleStages(t, e, mustClaim(t, e), "done")
		_, ok, err = r.ClaimNotification(ctx, now.Add(time.Hour))
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestReserve_UnpricedKnownLater(t *testing.T) {
	e := sqliteEnv()
	ctx := t.Context()
	r := e.repos.Enrich
	claimBatch(t, e, 1)
	c := mustClaim(t, e)
	settings, err := r.Settings(ctx, e.group.ID)
	require.NoError(t, err)
	old := settings
	settings.PerItemMicros = 0
	settings.PerBatchMicros = 0
	settings.MonthlyMicros = 0
	settings.DailyMicros = 0
	v, err := r.SaveSettings(ctx, e.group.ID, settings.Version, settings)
	require.NoError(t, err)
	t.Cleanup(func() { _, err := r.SaveSettings(context.Background(), e.group.ID, v, old); require.NoError(t, err) })
	id, err := r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, uuid.Nil, "source", 0, false)
	require.NoError(t, err)
	require.NoError(t, r.Settle(ctx, id, 44, true))
	run, err := r.Run(ctx, e.group.ID, c.Run.ID)
	require.NoError(t, err)
	require.EqualValues(t, 44, run.CostMicros)
	require.Zero(t, run.UnknownCosts)
}

func TestEnrichDelete_ConcurrentCreate(t *testing.T) {
	e := postgresEnv(t)
	id := e.item(t, "hidden").ID
	ctx := t.Context()
	done := make(chan error, 1)
	go func() {
		_, err := e.repos.Enrich.CreateBatch(ctx, e.group.ID, EnrichInitiator{UserID: e.user.ID}, selected(id))
		done <- err
	}()
	require.NoError(t, e.repos.Entities.DeleteByGroup(ctx, e.group.ID, id))
	if err := <-done; err != nil {
		require.ErrorIs(t, err, ErrEnrichInvalid)
	}
	for _, row := range e.client.EnrichRun.Query().AllX(ctx) {
		require.Empty(t, row.EntityName)
		require.Nil(t, row.EntityID)
	}
}

func TestEnrichAccess_DeletedKey(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		key := e.client.APIKey.Create().SetUserID(e.user.ID).SetName("runner").SetToken([]byte(uuid.NewString())).SaveX(ctx)
		r := e.repos.Enrich
		b, err := r.CreateBatch(ctx, e.group.ID, EnrichInitiator{
			UserID:         e.user.ID,
			CredentialKind: "api_key",
			CredentialID:   &key.ID,
		}, selected(e.item(t, "camera").ID))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, e.client.EnrichBatch.DeleteOneID(b.ID).Exec(context.Background())) })
		c := mustClaim(t, e)
		require.NoError(t, e.client.APIKey.DeleteOne(key).Exec(ctx))
		err = r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error { return w.SetAIDescription("should not commit") })
		require.Error(t, err)
		got, err := r.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.Equal(t, batchCancelled, got.State)
		require.Equal(t, "access_revoked", got.PauseReason)
		require.Empty(t, e.client.Entity.GetX(ctx, *c.Run.EntityID).AiDescription)
	})
}

func TestEnrichAnswer_RequeueAfterWaiting(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		b := claimBatch(t, e, 1)
		c := mustClaim(t, e)
		a := attemptFor(t, e, c)
		q, err := r.AskQuestion(ctx, e.group.ID, c.Run.ID, c.Token, EnrichQuestion{AttemptID: a, Stage: stIdentify, Kind: spec.QuestionOverwrite, Subject: fieldManufacturer, Current: json.RawMessage(`"held"`), Proposed: json.RawMessage(`"suggestion"`)})
		require.NoError(t, err)
		for _, s := range spec.Stages() {
			u := EnrichStageUpdate{State: string(spec.StateVerified)}
			if s == spec.StageIdentify {
				u.State = runWaiting
			}
			if s == spec.StageRecord {
				u.State = string(spec.StateBlocked)
				u.Reason = "waiting:identify"
			}
			require.NoError(t, r.SaveStage(ctx, e.group.ID, c.Run.ID, c.Token, string(s), u))
		}
		require.NoError(t, r.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, runWaiting))
		got, err := r.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.Equal(t, batchFinished, got.State)
		require.Equal(t, 1, got.Counts[runWaiting])
		err = r.ApplyUser(WithActor(ctx, Actor{Kind: ActorUser, UserID: e.user.ID}), e.group.ID, c.Run.ID, func(w *EnrichWrite) error {
			if _, err := w.Answer(q.ID, e.user.ID, AnswerInput{Choice: "keep"}, time.Now()); err != nil {
				return err
			}
			if err := w.SaveIdentity(json.RawMessage(`{"Brand":"held"}`)); err != nil {
				return err
			}
			if err := w.SaveStage(stIdentify, EnrichStageUpdate{State: string(spec.StateVerified)}); err != nil {
				return err
			}
			return w.Requeue()
		})
		require.NoError(t, err)
		next := mustClaim(t, e)
		require.Equal(t, runQueued, next.Run.Stages[1].State)
		require.Equal(t, runQueued, next.Run.Stages[9].State)
		require.JSONEq(t, `{"Brand":"held"}`, string(next.Run.Identity))
		settleStages(t, e, next, "done")
		finished, err := r.Batch(ctx, e.group.ID, b.ID)
		require.NoError(t, err)
		require.Equal(t, 1, finished.Counts["done"])
		require.Equal(t, got.NotifiedAt, finished.NotifiedAt)
	})
}

func TestEnrichAccess_ConcurrentKeyDeletion(t *testing.T) {
	e := postgresEnv(t)
	ctx := t.Context()
	r := e.repos.Enrich
	key := e.client.APIKey.Create().SetUserID(e.user.ID).SetName("worker").SetToken([]byte(uuid.NewString())).SaveX(ctx)
	_, err := r.CreateBatch(ctx, e.group.ID, EnrichInitiator{UserID: e.user.ID, CredentialKind: "api_key", CredentialID: &key.ID}, selected(e.item(t, "camera").ID))
	require.NoError(t, err)
	c := mustClaim(t, e)
	deleted := make(chan error, 1)
	err = r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
		go func() { deleted <- e.client.APIKey.DeleteOne(key).Exec(ctx) }()
		select {
		case deleteErr := <-deleted:
			if deleteErr != nil {
				return deleteErr
			}
			return errors.New("key deletion passed the commit lock")
		case <-time.After(100 * time.Millisecond):
		}
		return w.SetAIDescription("committed")
	})
	require.NoError(t, err)
	require.NoError(t, <-deleted)
	require.Equal(t, "committed", e.client.Entity.GetX(ctx, *c.Run.EntityID).AiDescription)
	history, err := (&ItemHistoryRepository{db: e.client}).ByRun(ctx, e.group.ID, c.Run.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, ActorEnrichment, history[0].Actor.Kind)
}

func TestEnrichAccess_Workload(t *testing.T) {
	e := sqliteEnv()
	ctx := t.Context()
	r := e.repos.Enrich
	credential := e.client.FederatedCredential.Create().SetUserID(e.user.ID).SetName("test").SetIssuer("issuer").SetAudience("audience").SetSubject(uuid.NewString()).SaveX(ctx)
	b, err := r.CreateBatch(ctx, e.group.ID, EnrichInitiator{UserID: e.user.ID, CredentialKind: enrichWorkload, CredentialID: &credential.ID, IdentifierAccess: true}, selected(e.item(t, "camera").ID))
	require.NoError(t, err)
	require.False(t, b.Initiator.IdentifierAccess)
	t.Cleanup(func() {
		require.NoError(t, e.client.EnrichBatch.DeleteOneID(b.ID).Exec(context.Background()))
		require.NoError(t, e.client.FederatedCredential.DeleteOne(credential).Exec(context.Background()))
	})
	c := mustClaim(t, e)
	require.NoError(t, r.SaveIdentity(ctx, e.group.ID, c.Run.ID, c.Token, json.RawMessage("{}")))
}

func TestEnrichAccess_RemovedMember(t *testing.T) {
	e := postgresEnv(t)
	ctx := t.Context()
	r := e.repos.Enrich
	b := claimBatch(t, e, 1)
	c := mustClaim(t, e)
	_, err := e.client.UserGroup.Delete().Exec(ctx)
	require.NoError(t, err)
	err = r.SaveIdentity(ctx, e.group.ID, c.Run.ID, c.Token, json.RawMessage("{}"))
	require.ErrorIs(t, err, ErrEnrichAccessRevoked)
	got, err := r.Batch(ctx, e.group.ID, b.ID)
	require.NoError(t, err)
	require.Equal(t, batchCancelled, got.State)
}

func TestReserve_CeilingScopeAndLease(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		s, err := r.Settings(ctx, e.group.ID)
		require.NoError(t, err)
		original := s
		t.Cleanup(func() {
			_, err := r.SaveSettings(context.Background(), e.group.ID, s.Version, original)
			require.NoError(t, err)
		})
		_, err = r.Reserve(ctx, e.group.ID, c.Run.ID, uuid.New(), uuid.Nil, "model", 1, true)
		require.ErrorIs(t, err, ErrLeaseLost)
		for _, which := range []string{"item", "batch", "day", "month"} {
			s.PerItemMicros = 0
			s.PerBatchMicros = 0
			s.DailyMicros = 0
			s.MonthlyMicros = 0
			switch which {
			case "item":
				s.PerItemMicros = 1
			case "batch":
				s.PerBatchMicros = 1
			case "day":
				s.DailyMicros = 1
			case "month":
				s.MonthlyMicros = 1
			}
			s.Version, err = r.SaveSettings(ctx, e.group.ID, s.Version, s)
			require.NoError(t, err)
			_, err = r.Reserve(ctx, e.group.ID, c.Run.ID, c.Token, uuid.Nil, "source", 2, true)
			require.ErrorIs(t, err, ErrCeiling{Which: which})
		}
	})
}
func TestRemember_DryRun(t *testing.T) {
	e := sqliteEnv()
	ctx := t.Context()
	in := selected(e.item(t, "camera").ID)
	in.DryRun = true
	startEnrich(t, e, in)
	c := mustClaim(t, e)
	a := attemptFor(t, e, c)
	err := e.repos.Enrich.Remember(ctx, e.group.ID, c.Run.ID, c.Token, EnrichMemory{Stage: stIdentify, AttemptID: &a})
	require.Error(t, err)
	got, err := e.repos.Enrich.Memory(ctx, e.group.ID, *c.Run.EntityID)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestEnrichApply_ItemHistoryAndMarker(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		r := e.repos.Enrich
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		t.Cleanup(func() {
			require.NoError(t, e.repos.Entities.DeleteByGroup(context.Background(), e.group.ID, *c.Run.EntityID))
		})
		err := r.Apply(ctx, e.group.ID, c.Run.ID, c.Token, func(w *EnrichWrite) error {
			if _, err := w.Item(); err != nil {
				return err
			}
			w.HistoryBasis("observed", json.RawMessage(`{"kind":"held_item","field":"description"}`))
			if err := w.SetColumn(fieldManufacturer, "Example"); err != nil {
				return err
			}
			if err := w.SetField(EntityFieldData{Name: "Voltage", Type: "text", TextValue: "10"}); err != nil {
				return err
			}
			item, err := w.Item()
			if err != nil {
				return err
			}
			if len(item.Fields) != 1 {
				return errors.New("expected a new field")
			}
			field := item.Fields[0]
			field.TextValue = "12"
			if err := w.SetField(field); err != nil {
				return err
			}
			change, ok, err := w.NewestChange("custom:Voltage", field.ID)
			if err != nil {
				return err
			}
			if !ok || change.RefID == nil || *change.RefID != field.ID {
				return errors.New("missing custom field history")
			}
			return w.SaveStage(stIdentify, EnrichStageUpdate{State: string(spec.StateVerified), Applied: true, Decision: json.RawMessage(`{"applied":[{"field":"manufacturer"}]}`)})
		})
		require.NoError(t, err)
		run, err := r.Run(ctx, e.group.ID, c.Run.ID)
		require.NoError(t, err)
		require.True(t, run.Stages[0].Applied)
		history, err := (&ItemHistoryRepository{db: e.client}).ByRun(ctx, e.group.ID, c.Run.ID)
		require.NoError(t, err)
		require.NotEmpty(t, history)
		for _, change := range history {
			require.Equal(t, history[0].ChangeSet, change.ChangeSet)
			require.Equal(t, "observed", change.Basis)
		}
	})
}
