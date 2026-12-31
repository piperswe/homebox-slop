package services

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/core/inbox"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func inboxFixture(t *testing.T, dialect string) (garageFixture, Context, repo.EntityOut, EnrichCaller) {
	t.Helper()
	f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx, item := usageFixture(t, f)
	return f, ctx, item, EnrichCaller{GroupID: ctx.GID, Initiator: repo.EnrichInitiator{UserID: ctx.UID, CredentialKind: "session"}}
}

func TestInbox_AllFiveSourcesInOneList(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f, ctx, item, c := inboxFixture(t, dialect)
			now := usageTestNow
			f.client.Group.UpdateOneID(ctx.GID).SetGarageEffectsPaused(false).ExecX(repo.FixtureCtx(ctx))
			s := f.svc.Inbox
			_, err := f.svc.Garage.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: catalogAutomobile, RequestKey: "inbox-profile"}, now)
			require.NoError(t, err)
			const renewalKind = "registration"
			_, err = f.svc.Garage.SaveGarageRenewal(ctx, item.ID, uuid.Nil, repo.GarageRenewalUpdate{ServiceCommand: repo.ServiceCommand{RequestKey: "inbox-renewal"}, GarageRenewalFields: repo.GarageRenewalFields{Kind: renewalKind, Jurisdiction: "TX", EffectiveOn: "2026-01-01", ExpiresOn: "2026-12-31", Remind: true}}, now)
			require.NoError(t, err)
			src := captureAttachmentFixture(t, f, ctx, item, "history.csv", []byte("kind,date,value,unit,title,source_id\nhistory,2024-01-02,,,Rebuilt fork,c\n"))
			draft, err := f.svc.Garage.PrepareCaptureCSV(ctx, item.ID, CaptureCSVInput{AttachmentID: src}, now)
			require.NoError(t, err)
			sc := repo.FixtureCtx(ctx)
			today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
			entry := f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Inspect").SetScheduledDate(today).SaveX(sc)
			f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Tomorrow").SetScheduledDate(today.AddDate(0, 0, 1)).ExecX(sc)
			f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Undated").ExecX(sc)
			f.client.Entity.UpdateOneID(item.ID).SetWarrantyExpires(today.AddDate(0, 0, 30)).SetSerialNumber("AB-1234").ExecX(sc)
			twin := inboxItem(t, f, ctx, "Spare", "ab 1234")
			failed := inboxItem(t, f, ctx, "Router", "")
			c.Initiator.IdentifierAccess = true
			r := f.repos.Enrich
			for _, id := range []uuid.UUID{twin, failed} {
				_, err = r.CreateBatch(ctx, ctx.GID, c.Initiator, repo.EnrichBatchCreate{ItemIDs: []uuid.UUID{id}})
				require.NoError(t, err)
				run, ok, err := r.ClaimRun(ctx, time.Now(), time.Minute)
				require.NoError(t, err)
				require.True(t, ok)
				aid, err := r.StartAttempt(ctx, ctx.GID, run.Run.ID, run.Token, "identify", "test", false, time.Now())
				require.NoError(t, err)
				if id == twin {
					_, err = r.AskQuestion(ctx, ctx.GID, run.Run.ID, run.Token, repo.EnrichQuestion{Stage: "identify", AttemptID: aid, Kind: spec.QuestionPackaging, Subject: "item", Prompt: "Packaging?", Choices: json.RawMessage(`[{"ID":"yes","Label":"Yes"},{"ID":"no","Label":"No"}]`)})
				} else {
					err = r.ReleaseRun(ctx, ctx.GID, run.Run.ID, run.Token, "failed")
				}
				require.NoError(t, err)
			}
			rows, err := s.List(ctx, c, now)
			require.NoError(t, err)
			by := map[string]inbox.Entry{}
			for i, e := range rows {
				prefix, _, _ := strings.Cut(e.ID, ":")
				by[prefix] = e
				require.NotNil(t, e.Evidence)
				require.NotEmpty(t, e.Actions)
				if i > 0 {
					a := rows[i-1]
					require.True(t, a.At.After(e.At) || a.At.Equal(e.At) && a.ID < e.ID)
				}
			}
			require.Len(t, rows, 7, "%v", by)
			n, err := s.Count(ctx, c, now)
			require.NoError(t, err)
			require.Equal(t, len(rows), n)
			require.Zero(t, f.client.GarageDeadline.Query().CountX(ctx))
			require.Zero(t, f.client.GarageDelivery.Query().CountX(ctx))
			require.Contains(t, by["garage"].Actions[0].Href, "tab=ownership")
			require.Contains(t, by["capture"].Actions[0].Href, draft.ID.String())
			limited := c
			limited.Initiator.IdentifierAccess = false
			require.ErrorIs(t, s.Dismiss(ctx, limited, by["duplicate"].ID, now), ErrInboxStale)
			limited.Initiator.CredentialKind = "workload"
			n, err = s.Count(ctx, limited, now)
			require.NoError(t, err)
			require.Equal(t, 4, n)
			require.ErrorIs(t, s.Act(ctx, c, by["warranty"].ID, "complete", now), ErrInboxStale)
			require.ErrorIs(t, s.Dismiss(ctx, c, by["enrichment"].ID, now), ErrInboxStale)
			require.NoError(t, s.Act(ctx, c, by["maintenance"].ID, "complete", now))
			require.True(t, today.Equal(f.client.MaintenanceEntry.GetX(ctx, entry.ID).Date))
			require.ErrorIs(t, s.Act(ctx, c, by["maintenance"].ID, "complete", now), ErrInboxStale)
			require.NoError(t, s.Snooze(ctx, c, by["garage"].ID, now.Add(24*time.Hour), now))
			require.ErrorIs(t, f.repos.Garage.DiscardReviewableDraft(ctx, c.GroupID, item.ID, draft.ID, draft.ExpiresAt), ErrInboxStale)
			require.NoError(t, s.Act(ctx, c, by["capture"].ID, "discard", now))
			require.ErrorIs(t, f.repos.Garage.DiscardReviewableDraft(ctx, c.GroupID, item.ID, draft.ID, now), ErrInboxStale)
			require.Zero(t, f.client.CaptureDraft.Query().CountX(ctx))
			require.NotNil(t, f.client.Attachment.GetX(ctx, src))
			for _, key := range []string{"duplicate", "warranty", "enrichment_failed"} {
				require.NoError(t, s.Dismiss(ctx, c, by[key].ID, now))
			}
			n, err = s.Count(ctx, c, now)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			questionID, err := uuid.Parse(strings.TrimPrefix(by["enrichment"].ID, "enrichment:"))
			require.NoError(t, err)
			_, err = f.svc.Enrich.Answer(ctx, c, questionID, repo.AnswerInput{Choice: "no"})
			require.NoError(t, err)
			n, err = s.Count(ctx, c, now)
			require.NoError(t, err)
			require.Zero(t, n)
		})
	}
}

func inboxItem(t *testing.T, f garageFixture, ctx Context, name, serial string) uuid.UUID {
	t.Helper()
	typ, err := f.repos.EntityTypes.GetDefault(ctx, ctx.GID, false)
	require.NoError(t, err)
	item, err := f.repos.Entities.Create(ctx, ctx.GID, repo.EntityCreate{Name: name, EntityTypeID: typ.ID, Quantity: 1})
	require.NoError(t, err)
	f.client.Entity.UpdateOneID(item.ID).SetSerialNumber(serial).ExecX(repo.FixtureCtx(ctx))
	return item.ID
}

func TestAcceptance_DuplicateBySerial(t *testing.T) {
	f, ctx, item, c := inboxFixture(t, config.DriverSqlite3)
	s := f.svc.Inbox
	sc := repo.FixtureCtx(ctx)
	other := inboxItem(t, f, ctx, "Generator", "abc-123")
	f.client.Entity.UpdateOneID(item.ID).SetSerialNumber("ABC 124").ExecX(sc)
	check := func(n int) []inbox.Entry {
		t.Helper()
		entries, err := s.List(ctx, c, usageTestNow)
		require.NoError(t, err)
		require.Len(t, entries, n)
		return entries
	}
	check(0)
	f.client.Entity.UpdateOneID(item.ID).SetSerialNumber("ABC 123").ExecX(sc)
	first := check(1)[0]
	c.Initiator.CredentialKind = "workload"
	check(0)
	require.ErrorIs(t, s.Dismiss(ctx, c, first.ID, usageTestNow), ErrInboxStale)
	c.Initiator.CredentialKind = "session"
	f.client.Entity.UpdateOneID(other).SetArchived(true).ExecX(sc)
	check(0)
	f.client.Entity.UpdateOneID(other).SetArchived(false).ExecX(sc)
	require.NoError(t, s.Dismiss(ctx, c, first.ID, usageTestNow))
	check(0)
	for _, id := range []uuid.UUID{other, item.ID} {
		f.client.Entity.UpdateOneID(id).SetSerialNumber("ABC124").ExecX(sc)
	}
	require.NotEqual(t, first.ID, check(1)[0].ID)
	foreign, _, _, caller := inboxFixture(t, config.DriverSqlite3)
	require.ErrorIs(t, foreign.svc.Inbox.Dismiss(ctx, caller, first.ID, usageTestNow), ErrInboxStale)
}

func TestInbox_DuplicatesLimitAfterDismissals(t *testing.T) {
	f, ctx, _, c := inboxFixture(t, config.DriverSqlite3)
	sc := repo.FixtureCtx(ctx)
	// 21 items generate 210 pairs. Hiding the first page must reveal the last ten.
	for range 21 {
		inboxItem(t, f, ctx, "Camera", "AB 1234")
	}
	first, err := f.svc.Inbox.List(ctx, c, usageTestNow)
	require.NoError(t, err)
	require.Len(t, first, 200)
	for _, e := range first {
		f.client.InboxDismissal.Create().SetGroupID(ctx.GID).SetDismissedBy(ctx.UID).SetEntryID(e.ID).ExecX(sc)
	}
	remaining, err := f.svc.Inbox.List(ctx, c, usageTestNow)
	require.NoError(t, err)
	require.Len(t, remaining, 10)
}

func TestInbox_WarrantyLead(t *testing.T) {
	f, ctx, item, c := inboxFixture(t, config.DriverSqlite3)
	sc := repo.FixtureCtx(ctx)
	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	check := func(n int) {
		t.Helper()
		count, err := f.svc.Inbox.Count(ctx, c, usageTestNow)
		require.NoError(t, err)
		require.Equal(t, n, count)
	}
	set := func(days int) {
		settings, err := f.repos.Enrich.Settings(ctx, c.GroupID)
		require.NoError(t, err)
		settings.WarrantyLeadDays = days
		_, err = f.repos.Enrich.SaveSettings(ctx, c.GroupID, settings.Version, settings)
		require.NoError(t, err)
	}
	f.client.Entity.UpdateOneID(item.ID).SetWarrantyExpires(today.AddDate(0, 0, 31)).ExecX(sc)
	check(0)
	set(60)
	check(1)
	f.client.Entity.UpdateOneID(item.ID).SetLifetimeWarranty(true).ExecX(sc)
	check(0)
	f.client.Entity.UpdateOneID(item.ID).SetLifetimeWarranty(false).SetWarrantyExpires(today.AddDate(0, 0, 1)).ExecX(sc)
	set(0)
	check(0)
	f.client.Entity.UpdateOneID(item.ID).SetWarrantyExpires(today).ExecX(sc)
	check(1)
	f.client.Entity.UpdateOneID(item.ID).SetArchived(true).ExecX(sc)
	check(0)
}

func TestInbox_MaintenanceRescheduled(t *testing.T) {
	f, ctx, item, c := inboxFixture(t, config.DriverSqlite3)
	sc := repo.FixtureCtx(ctx)
	now := usageTestNow
	row := f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Inspect").SetScheduledDate(now.AddDate(0, 0, -2)).SaveX(sc)
	id := "maintenance:" + row.ID.String()
	s := f.svc.Inbox
	require.ErrorIs(t, s.Act(ctx, c, id, "discard", now), ErrInboxStale)
	require.NoError(t, s.Snooze(ctx, c, id, now.Add(time.Hour), now))
	require.ErrorIs(t, s.Act(ctx, c, id, "complete", now), ErrInboxStale)
	now = now.Add(time.Hour)
	count, err := s.Count(ctx, c, now)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	f.client.MaintenanceEntry.UpdateOneID(row.ID).SetScheduledDate(now.AddDate(0, 0, 2)).ExecX(sc)
	require.ErrorIs(t, f.repos.MaintEntry.CompleteDue(ctx, c.GroupID, row.ID, now), ErrInboxStale)
	require.ErrorIs(t, s.Act(ctx, c, id, "complete", now), ErrInboxStale)
	require.True(t, f.client.MaintenanceEntry.GetX(ctx, row.ID).Date.IsZero())
}

func TestInbox_IssueReminderDeliveryAndGates(t *testing.T) {
	f, ctx, item, c := inboxFixture(t, config.DriverSqlite3)
	now := usageTestNow
	issue, _ := seedFailedIssueInspection(t, f, ctx, item.ID)
	followup, err := f.svc.Garage.SaveIssueFollowup(ctx, item.ID, issue, uuid.Nil, repo.IssueFollowupInput{IssueRequest: repo.IssueRequest{RequestKey: "inbox-followup"}, Title: "Inspect bearings", DueDate: issueDay}, now)
	require.NoError(t, err)
	list := func(n int) []inbox.Entry {
		t.Helper()
		rows, err := f.svc.Inbox.List(ctx, c, now)
		require.NoError(t, err)
		require.Len(t, rows, n)
		return rows
	}
	list(0)
	sc := repo.FixtureCtx(ctx)
	f.client.Group.UpdateOneID(ctx.GID).SetGarageEffectsPaused(false).ExecX(sc)
	row := list(1)[0]
	require.Contains(t, row.Actions[0].Href, "tab=issues")
	require.Zero(t, f.client.GarageDeadline.Query().CountX(ctx))
	dest, err := f.repos.Notifiers.Create(ctx, ctx.GID, ctx.UID, repo.NotifierCreate{Name: "Fixture", URL: "fixture-delivery", IsActive: true})
	require.NoError(t, err)
	store := f.repos.Garage.ReminderStore(false)
	scope := reminders.Scope{GroupID: ctx.GID, ItemID: item.ID, DestinationID: dest.ID}
	dispatch, err := store.Claim(ctx, scope, reminders.Selector{IssueFollowupID: followup.ID}, now)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, dispatch.Token)
	require.NoError(t, store.Resolve(ctx, scope, dispatch, reminders.Accepted, now))
	require.Equal(t, row.ID, list(1)[0].ID)
	f.svc.Garage.emergencyStop = true
	list(0)
	f.svc.Garage.emergencyStop = false
	f.client.Group.UpdateOneID(ctx.GID).SetGarageEnabled(false).ExecX(sc)
	list(0)
}

func TestInbox_MaintenanceWithoutACollectionCalendar(t *testing.T) {
	f, ctx, item, c := inboxFixture(t, config.DriverSqlite3)
	sc := repo.FixtureCtx(ctx)
	now := usageTestNow
	f.client.Group.UpdateOneID(ctx.GID).SetGarageEnabled(false).SetGarageTimeZone("UTC").ExecX(sc)
	due := f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Overdue").SetScheduledDate(now.AddDate(0, 0, -2)).SaveX(sc)
	f.client.MaintenanceEntry.Create().SetEntityID(item.ID).SetName("Later").SetScheduledDate(now.AddDate(0, 0, 2)).ExecX(sc)
	rows, err := f.svc.Inbox.List(ctx, c, now)
	require.NoError(t, err)
	var ids []string
	for _, r := range rows {
		if r.Source == "maintenance" {
			ids = append(ids, r.ID)
		}
	}
	require.Equal(t, []string{"maintenance:" + due.ID.String()}, ids)
}
