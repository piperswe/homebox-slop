package enrich_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func inboxRename(t *testing.T) (*fixture, *services.InboxService) {
	t.Helper()
	f := setup(t)
	f.record = rename
	f.execute(f.start())
	return f, services.NewInboxService(f.r, f.service(), nil)
}

func TestInbox_QuestionBecomesEntryWithChoices(t *testing.T) {
	f, s := inboxRename(t)
	rows, err := s.List(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	e := rows[0]
	require.Equal(t, "enrichment", e.Source)
	require.Equal(t, "Lamp", e.ItemName)
	require.Equal(t, &f.id, e.ItemID)
	require.Equal(t, "Rename this item?", e.Statement)
	require.Contains(t, e.Detail, "Lamp")
	require.Contains(t, e.Detail, "New lamp")
	require.NotEmpty(t, e.Evidence)
	require.Len(t, e.Actions, 2)
	require.Equal(t, "answer", e.Actions[0].Kind)
	require.Equal(t, "apply", e.Actions[0].ID)
	require.Equal(t, "keep", e.Actions[1].ID)
	require.ErrorIs(t, s.Dismiss(f.ctx, f.caller(), e.ID, time.Now()), services.ErrInboxStale)
	n, err := s.Count(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Equal(t, 1, n)
}

func TestInbox_AnsweredQuestionDisappears(t *testing.T) {
	f, s := inboxRename(t)
	rows, err := s.List(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	id, err := uuid.Parse(rows[0].ID[len("enrichment:"):])
	require.NoError(t, err)
	_, err = f.service().Answer(f.ctx, f.caller(), id, repo.AnswerInput{Choice: "keep"})
	require.NoError(t, err)
	n, err := s.Count(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestInbox_SupersededQuestionDisappears(t *testing.T) {
	f, s := inboxRename(t)
	f.in.Force = true
	f.start()
	n, err := s.Count(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestInbox_DeletedItemLeavesNoEntry(t *testing.T) {
	f, s := inboxRename(t)
	require.NoError(t, f.r.Entities.DeleteByGroup(f.ctx, f.gid, f.id))
	rows, err := s.List(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestInbox_GuardedTextAndNewestFirst(t *testing.T) {
	f := setup(t)
	f.photo()
	f.record = strings.Replace(rename, `"basis":"inferred"`, `"basis":"inferred","note":"PHOTO9988"`, 1)
	f.execute(f.start())
	require.Equal(t, "PHOTO9988", f.item().SerialNumber)
	f.in.ItemIDs = nil
	f.add()
	c := f.start()
	require.NoError(t, f.r.Enrich.SaveStage(f.ctx, f.gid, c.Run.ID, c.Token, "identify", repo.EnrichStageUpdate{State: "retry", Reason: "Model unavailable"}))
	require.NoError(t, f.r.Enrich.ReleaseRun(f.ctx, f.gid, c.Run.ID, c.Token, "failed"))
	s := services.NewInboxService(f.r, f.service(), nil)
	rows, err := s.List(f.ctx, f.caller(), time.Now())
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "enrichment_failed", rows[0].Source)
	require.Contains(t, rows[0].Statement, "Model unavailable")
	require.Equal(t, "enrichment", rows[1].Source)
	b, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(b), "PHOTO9988")
}
