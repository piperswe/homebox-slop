package repo

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func TestInboxDismissalsScoped(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		id := "enrichment:" + uuid.NewString()
		r := e.repos.Inbox
		now := time.Now().UTC().Truncate(time.Second)
		until := now.Add(time.Hour)
		require.NoError(t, r.Hide(ctx, e.group.ID, e.user.ID, id, &until, now, nil))
		hidden, err := r.Dismissed(ctx, e.group.ID, now)
		require.NoError(t, err)
		require.Contains(t, hidden, id)
		hidden, err = r.Dismissed(ctx, e.group.ID, until)
		require.NoError(t, err)
		require.Empty(t, hidden)
		second := uuid.New()
		later := until.Add(time.Hour)
		require.NoError(t, r.Hide(ctx, e.group.ID, second, id, &later, until, nil))
		row, err := r.db.InboxDismissal.Query().Only(ctx)
		require.NoError(t, err)
		require.Equal(t, second, row.DismissedBy)
		require.NoError(t, r.Hide(ctx, e.group.ID, second, id, nil, later, nil))
		require.ErrorIs(t, r.Hide(ctx, e.group.ID, e.user.ID, id, &later, now, nil), ErrInboxStale)
		hidden, err = r.Dismissed(ctx, e.group.ID, later)
		require.NoError(t, err)
		require.Contains(t, hidden, id)
		hidden, err = r.Dismissed(ctx, uuid.New(), now)
		require.NoError(t, err)
		require.NotContains(t, hidden, id)
	})
}

func TestInboxFailedRunsScoped(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx := t.Context()
		claimBatch(t, e, 1)
		c := mustClaim(t, e)
		update := EnrichStageUpdate{State: "retry", Reason: "Source unavailable"}
		require.NoError(t, e.repos.Enrich.SaveStage(ctx, e.group.ID, c.Run.ID, c.Token, stIdentify, update))
		require.NoError(t, e.repos.Enrich.ReleaseRun(ctx, e.group.ID, c.Run.ID, c.Token, "failed"))
		runs, err := e.repos.Inbox.FailedRuns(ctx, e.group.ID)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Equal(t, c.Run.ID, runs[0].ID)
		require.Len(t, runs[0].Stages, 1)
		require.Equal(t, update.Reason, runs[0].Stages[0].Reason)
		runs, err = e.repos.Inbox.FailedRuns(ctx, uuid.New())
		require.NoError(t, err)
		require.Empty(t, runs)
	})
}

func TestInbox_SerialTwinsCrossPage(t *testing.T) {
	ctx := FixtureCtx(t.Context())
	tx, err := sqliteEnv().client.Tx(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	g := tx.Group.Create().SetName("Paging test").SaveX(ctx)
	typ := tx.EntityType.Create().SetGroupID(g.ID).SetName("Item").SetIsLocation(false).SaveX(ctx)
	// Fixed UUID order puts the only matching pair across the page boundary.
	const total = 5001
	for start := 0; start < total; start += 100 {
		var batch []*ent.EntityCreate
		for i := start; i < min(total, start+100); i++ {
			id := uuid.MustParse(fmt.Sprintf("01234567-0000-0000-0000-%012d", i))
			serial := fmt.Sprintf("fictional-%d", i)
			if i == 0 || i == total-1 {
				serial = "fictional pair"
			}
			batch = append(batch, tx.Entity.Create().SetID(id).SetName("Sensor").SetGroupID(g.ID).SetEntityTypeID(typ.ID).SetSerialNumber(serial))
		}
		require.NoError(t, tx.Entity.CreateBulk(batch...).Exec(ctx))
	}
	var pairs []SerialTwin
	for pair, err := range (&EntityRepository{db: tx.Client()}).SerialTwins(ctx, g.ID) {
		require.NoError(t, err)
		pairs = append(pairs, pair)
	}
	require.Len(t, pairs, 1)
	require.Equal(t, "01234567-0000-0000-0000-000000005000", pairs[0].HighID.String())
}

func TestInboxGroupedReminderVisibility(t *testing.T) {
	booking := reminders.Source{Key: reminders.Key{BookingID: uuid.New(), Stage: reminders.Due}}
	schedule := reminders.Source{Key: reminders.Key{Stage: reminders.CheckReading}}
	renewal := reminders.Source{Key: reminders.Key{RenewalID: uuid.New(), Stage: reminders.Approaching}}
	warranty := reminders.Source{Key: reminders.Key{CoverageID: uuid.New(), Stage: reminders.Due}}
	quiet := map[string]reminders.Stage{reminderSourceIdentity(schedule.Key): reminders.Approaching}
	notice := reminders.Notice{Sources: []reminders.Source{booking, schedule}}
	var visible []reminders.Source
	for _, src := range notice.Sources {
		if visibleReminder(src, quiet[reminderSourceIdentity(src.Key)]) {
			visible = append(visible, src)
		}
	}
	require.Equal(t, []reminders.Source{booking}, visible)
	require.True(t, visibleReminder(renewal, ""))
	require.False(t, visibleReminder(renewal, reminders.Approaching))
	require.False(t, visibleReminder(warranty, ""))
}
