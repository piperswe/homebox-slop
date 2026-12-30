package services

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/reminders"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedeadline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedelivery"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const issueDay = "2026-12-25"
const issueFirstRepairDay = "2026-12-23"
const issueSecret = "Private technician note"

func TestGarageIssuesLifecycleAndArchive(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000008)
			sc, item := usageFixture(t, f)
			issue, inspection := seedFailedIssueInspection(t, f, sc, item.ID)
			followup, visits := verifyRepeatedRepair(t, f, sc, item.ID, issue)
			project := verifyRestorationPlan(t, f, sc, item.ID, issue, visits[0])
			verifyIssueArchive(t, f, sc, item, issue, inspection, followup, project)
			verifyRetiredIssueHistory(t, f, sc, item.ID, issue, inspection, project)
			require.ErrorIs(t, f.repos.Entities.DeleteByGroup(sc, sc.GID, item.ID), repo.ErrGarageDelete)
			preview, err := f.repos.Entities.DeletionPreview(sc, sc.GID, item.ID)
			require.NoError(t, err)
			require.Equal(t, 2, preview.Issues)
			require.Equal(t, 1, preview.Inspections)
			require.Equal(t, 1, preview.RestorationProjects)
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
			_, err = f.client.GarageIssue.Get(sc, issue)
			require.True(t, ent.IsNotFound(err))
		})
	}
}

func seedFailedIssueInspection(t *testing.T, f garageFixture, sc Context, item uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	checklist := repo.IssueChecklistInput{IssueRequest: repo.IssueRequest{RequestKey: "inspection-checklist"}, Name: "Road test",
		Checks: []garage.InspectionCheck{{Name: "Wheel runout", Unit: "mm", Method: "Dial gauge"}, {Name: "Noise"}}}
	list, err := g.SaveIssueChecklist(sc, item, uuid.Nil, checklist, usageTestNow)
	require.NoError(t, err)
	report, err := g.RecordIssueInspection(sc, item, repo.IssueInspectionInput{
		IssueRequest: repo.IssueRequest{RequestKey: "first-inspection"}, ChecklistID: list.ID, ChecklistRevision: 1, Date: issueDay,
		Answers: []garage.InspectionAnswer{{Outcome: "fail", Value: "1.250"}, {Outcome: "pass"}},
	}, usageTestNow)
	require.NoError(t, err)
	pending, err := g.Issues(sc, item, "", 10, true)
	require.NoError(t, err)
	require.Zero(t, pending.OpenCount)
	index := 0
	input := repo.IssueEdit{IssueRequest: repo.IssueRequest{RequestKey: "issue-confirmed"}, InspectionID: &report.ID, InspectionCheck: &index,
		Title: "Intermittent vibration", Severity: "high", Symptoms: "Steering shakes at speed"}
	issue, err := g.SaveIssue(sc, item, uuid.Nil, input, usageTestNow)
	require.NoError(t, err)
	replay, err := g.SaveIssue(sc, item, uuid.Nil, input, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, issue, replay)
	input.RequestKey = "another-confirmation"
	_, err = g.SaveIssue(sc, item, uuid.Nil, input, usageTestNow)
	require.ErrorIs(t, err, repo.ErrIssueAlreadyConfirmed)
	checklist.RequestKey, checklist.ExpectedRevision, checklist.Checks[0].Unit = "inspection-checklist-edited", 1, "in"
	_, err = g.SaveIssueChecklist(sc, item, list.ID, checklist, usageTestNow)
	require.NoError(t, err)
	got, err := g.IssueInspections(sc, item, uuid.Nil, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, got.Inspections, 1)
	require.Equal(t, "mm", got.Inspections[0].Results[0].Unit)
	require.Equal(t, "1.250", got.Inspections[0].Results[0].Value)
	require.Equal(t, &issue.ID, got.Inspections[0].Results[0].IssueID)
	return issue.ID, report.ID
}

func verifyRepeatedRepair(t *testing.T, f garageFixture, sc Context, item, issue uuid.UUID) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	other, err := g.SaveIssue(sc, item, uuid.Nil, repo.IssueEdit{IssueRequest: repo.IssueRequest{RequestKey: "secondary-issue"},
		Title: "Clicking at low speed", Severity: "low"}, usageTestNow)
	require.NoError(t, err)
	followupInput := repo.IssueFollowupInput{IssueRequest: repo.IssueRequest{RequestKey: "schedule-check"}, Title: "Road-test again", DueDate: "2027-01-01"}
	followup, err := g.SaveIssueFollowup(sc, item, issue, uuid.Nil, followupInput, usageTestNow)
	require.NoError(t, err)
	followupInput.RequestKey, followupInput.ExpectedRevision, followupInput.DueDate = "reschedule-check", 1, "2027-01-10"
	moved, err := g.SaveIssueFollowup(sc, item, issue, followup.ID, followupInput, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, followup.ID, moved.ID)
	before, err := g.Issues(sc, item, "", 10, true)
	require.NoError(t, err)
	require.Equal(t, 2, before.OpenCount)

	visits := make([]uuid.UUID, 0, 2)
	for i, repair := range []struct {
		name, day string
		amount    int64
	}{
		{"Balanced wheels", issueFirstRepairDay, 10000}, {"Replaced worn bearing", issueDay, 19500},
	} {
		in := repo.IssueObservationInput{IssueRequest: repo.IssueRequest{RequestKey: "observed-" + repair.day}, Date: repair.day,
			Source: "Technician", Symptoms: "Vibration recurred", PrivateNotes: issueSecret, Codes: []string{"X-001"}}
		_, err := g.RecordIssueObservation(sc, item, issue, in, usageTestNow)
		require.NoError(t, err)
		visit, err := g.SaveServiceVisit(sc, item, uuid.Nil, repo.ServiceVisitInput{
			ServiceCommand: repo.ServiceCommand{RequestKey: "visit-" + repair.day}, Title: repair.name, Date: repair.day,
			ServiceCost: garage.ServiceCost{Payer: "current_owner", CostKind: testServiceActual, Currency: "USD", TotalMinor: &repair.amount},
			Lines:       []repo.ServiceLineInput{serviceLine(scheduleInspectKey, nil)},
		}, false, usageTestNow)
		require.NoError(t, err)
		visits = append(visits, visit.ID)
		link := repo.IssueVisitInput{IssueRequest: repo.IssueRequest{RequestKey: "link-" + repair.day}, VisitID: visit.ID, Notes: issueSecret}
		_, err = g.LinkIssueVisit(sc, item, issue, link, usageTestNow)
		require.NoError(t, err)
		if i == 0 {
			link.RequestKey = "link-second-issue-to-first-visit"
			_, err := g.LinkIssueVisit(sc, item, other.ID, link, usageTestNow)
			require.NoError(t, err)
		}
	}
	resolve := repo.IssueTransitionInput{IssueRequest: repo.IssueRequest{RequestKey: "resolved"}, ExpectedRevision: 1,
		State: garage.IssueResolved, Notes: "Road test passed"}
	_, err = g.TransitionIssue(sc, item, issue, resolve, usageTestNow)
	require.NoError(t, err)
	resolve.RequestKey, resolve.State = "stale-reopen", garage.IssueReopened
	_, err = g.TransitionIssue(sc, item, issue, resolve, usageTestNow)
	require.ErrorIs(t, err, repo.ErrServiceRevision)
	resolve.RequestKey, resolve.ExpectedRevision, resolve.Notes = "reopened", 2, "Vibration returned"
	_, err = g.TransitionIssue(sc, item, issue, resolve, usageTestNow)
	require.NoError(t, err)
	history, err := g.IssueHistory(sc, item, issue, nil, uuid.Nil, 2)
	require.NoError(t, err)
	require.Equal(t, garage.IssueReopened, history.State)
	require.Empty(t, history.NextFollowup)
	require.Equal(t, issueDay, history.Followups[0].ClosedDate)
	require.NotNil(t, history.NextTimeline)
	next, err := g.IssueHistory(sc, item, issue, history.NextTimeline, uuid.Nil, 20)
	require.NoError(t, err)
	require.Len(t, history.Timeline, 2)
	require.Len(t, next.Timeline, 5)
	verifyPagedIssueTimeline(t, g, sc, item, issue)
	report, err := g.CustomerIssueHistory(sc, item, issue, nil, 20)
	require.NoError(t, err)
	jsonReport, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(jsonReport), issueSecret)
	require.NotContains(t, string(jsonReport), "X-001")
	require.NotContains(t, string(jsonReport), "Balanced wheels")
	service, err := g.ServiceHistory(sc, item, uuid.Nil, uuid.Nil, 10, usageTestNow)
	require.NoError(t, err)
	require.Len(t, service.Visits, 2)
	require.EqualValues(t, 29500, *service.Visits[0].TotalMinor+*service.Visits[1].TotalMinor)
	return followup.ID, visits
}

func verifyPagedIssueTimeline(t *testing.T, g *GarageService, sc Context, item, issue uuid.UUID) {
	t.Helper()
	want := []repo.CustomerIssueEvent{
		{Date: issueDay, Kind: "state", State: garage.IssueReopened},
		{Date: issueDay, Kind: "state", State: garage.IssueResolved},
		{Date: issueDay, Kind: "visit"},
		{Date: issueDay, Kind: "observation"},
		{Date: issueDay, Kind: "state", State: garage.IssueOpen},
		{Date: issueFirstRepairDay, Kind: "visit"},
		{Date: issueFirstRepairDay, Kind: "observation"},
	}
	var cursor *repo.IssueTimelineCursor
	for i, expected := range want {
		private, err := g.IssueHistory(sc, item, issue, cursor, uuid.Nil, 1)
		require.NoError(t, err)
		require.Len(t, private.Timeline, 1)
		event := private.Timeline[0]
		require.Equal(t, expected, repo.CustomerIssueEvent{Date: event.Date, Kind: event.Kind, State: event.State})
		customer, err := g.CustomerIssueHistory(sc, item, issue, cursor, 1)
		require.NoError(t, err)
		require.Equal(t, []repo.CustomerIssueEvent{expected}, customer.Events)
		require.Equal(t, private.NextTimeline, customer.Next)
		cursor = private.NextTimeline
		if i < len(want)-1 {
			require.NotNil(t, cursor)
		}
	}
	require.Nil(t, cursor)
}

func verifyRetiredIssueHistory(t *testing.T, f garageFixture, sc Context, item, issue, inspection, project uuid.UUID) {
	t.Helper()
	g := f.svc.Garage
	for _, lifecycle := range []garage.Lifecycle{garage.Archived, garage.Former} {
		t.Run(string(lifecycle), func(t *testing.T) {
			change := f.client.Entity.UpdateOneID(item).SetArchived(lifecycle == garage.Archived)
			if lifecycle == garage.Former {
				change.SetSoldDate(usageTestNow)
			}
			require.NoError(t, change.Exec(repo.FixtureCtx(sc)))
			detail, err := g.Vehicle(sc, item, false, false)
			require.NoError(t, err)
			require.Equal(t, lifecycle, detail.Lifecycle)
			require.False(t, detail.CanEnable)
			require.Nil(t, detail.Profile)
			require.True(t, detail.HasIssueHistory)
			issues, err := g.Issues(sc, item, "", 10, false)
			require.NoError(t, err)
			require.Len(t, issues.Issues, 2)
			verifyPagedIssueTimeline(t, g, sc, item, issue)
			inspections, err := g.IssueInspections(sc, item, uuid.Nil, uuid.Nil, 10)
			require.NoError(t, err)
			require.Len(t, inspections.Inspections, 1)
			require.Equal(t, inspection, inspections.Inspections[0].ID)
			projects, err := g.RestorationProjects(sc, item, uuid.Nil, 10)
			require.NoError(t, err)
			require.Len(t, projects.Projects, 1)
			require.Equal(t, project, projects.Projects[0].ID)
			_, err = g.RestorationProject(sc, item, project)
			require.NoError(t, err)

			key := repo.IssueRequest{RequestKey: "retired-" + string(lifecycle)}
			_, err = g.SaveIssue(sc, item, issue, repo.IssueEdit{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
			_, err = g.TransitionIssue(sc, item, issue, repo.IssueTransitionInput{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
			_, err = g.RecordIssueObservation(sc, item, issue, repo.IssueObservationInput{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
			_, err = g.SaveIssueFollowup(sc, item, issue, uuid.Nil, repo.IssueFollowupInput{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
			_, err = g.RecordIssueInspection(sc, item, repo.IssueInspectionInput{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
			_, err = g.SaveRestorationProject(sc, item, project, repo.RestorationProjectInput{IssueRequest: key}, usageTestNow)
			require.ErrorIs(t, err, repo.ErrVehicleIneligible)
		})
	}
}

func verifyRestorationPlan(t *testing.T, f garageFixture, sc Context, item, issue, visit uuid.UUID) uuid.UUID {
	t.Helper()
	g := f.svc.Garage
	budget := int64(40000)
	project, err := g.SaveRestorationProject(sc, item, uuid.Nil, repo.RestorationProjectInput{
		IssueRequest: repo.IssueRequest{RequestKey: "restoration-project"}, Name: "Preserve factory components", Status: "active",
		PrivateNotes: issueSecret, BudgetMinor: &budget,
	}, usageTestNow)
	require.NoError(t, err)
	part, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Original trim", Quantity: 1})
	require.NoError(t, err)
	file, err := f.repos.Attachments.Create(sc, part.ID, repo.ItemCreateAttachment{
		Title: "Before restoration", Content: strings.NewReader("original trim evidence"),
	}, attachment.TypePhoto, false)
	require.NoError(t, err)
	task := repo.RestorationTaskInput{IssueRequest: repo.IssueRequest{RequestKey: "store-original"}, Name: "Store original trim",
		Position: 1, Phase: "storage", Status: "blocked", Progress: 40, PartID: &part.ID, StorageLabel: "Shelf 1 / box A",
		PartWanted: "Factory clips", Sourcing: "Call original supplier", Reversal: "Refit original clips", EstimateMinor: &budget,
		Evidence: []repo.EvidenceLink{{AttachmentID: file.ID, Kind: "before"}}}
	plain, err := g.SaveRestorationTask(sc, item, project.ID, uuid.Nil, task, usageTestNow)
	require.NoError(t, err)
	task.RequestKey, task.ExpectedRevision, task.VisitID, task.IssueID = "link-work", 1, &visit, &issue
	_, err = g.SaveRestorationTask(sc, item, project.ID, plain.ID, task, usageTestNow)
	require.NoError(t, err)
	got, err := g.RestorationProject(sc, item, project.ID)
	require.NoError(t, err)
	require.Len(t, got.Tasks, 1)
	require.Equal(t, &issue, got.Tasks[0].IssueID)
	require.Equal(t, &visit, got.Tasks[0].VisitID)
	require.Equal(t, &part.ID, got.Tasks[0].PartID)
	require.Len(t, got.Tasks[0].Evidence, 1)
	require.Equal(t, file.ID, got.Tasks[0].Evidence[0].AttachmentID)
	require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, part.ID, true), repo.ErrAttachmentReferenced)
	return project.ID
}

func verifyIssueArchive(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, issue, inspection, followup, project uuid.UUID) {
	t.Helper()
	dest, err := f.repos.Groups.GroupCreate(sc, "Restore M9", sc.UID)
	require.NoError(t, err)
	job, err := f.repos.Exports.Create(sc, sc.GID)
	require.NoError(t, err)
	artifact, _, err := f.svc.Exports.buildArtifact(sc, job.ID, sc.GID)
	require.NoError(t, err)
	bucket, err := blob.OpenBucket(sc, f.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(artifact))
	require.NoError(t, err)
	restoreTo := func(data []byte) repo.ExportOut {
		t.Helper()
		key := dest.ID.String() + "/imports/" + uuid.NewString() + ".zip"
		require.NoError(t, bucket.WriteAll(sc, f.repos.Attachments.GetFullPath(key), data, nil))
		restore, err := f.repos.Exports.CreateImport(sc, dest.ID, key, int64(len(data)), "")
		require.NoError(t, err)
		f.svc.Exports.RunImport(sc, dest.ID, sc.UID, restore.ID)
		result, err := f.repos.Exports.Get(sc, dest.ID, restore.ID)
		require.NoError(t, err)
		return result
	}
	corrupt := rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
		if name != "garage_issues.json" {
			return payload
		}
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(payload, &rows))
		for _, row := range rows {
			if row["inspection_id"] != nil {
				row["inspection_check"] = 99
			}
		}
		result, err := json.Marshal(rows)
		require.NoError(t, err)
		return result
	})
	invalid := restoreTo(corrupt)
	require.Equal(t, "failed", invalid.Status, invalid.Error)
	require.Contains(t, invalid.Error, "failed check")
	for _, record := range []struct {
		table, field string
		value        any
		message      string
	}{
		{"garage_issue_followups", "due_date", "", "follow-up due date"},
		{"garage_issue_followups", "closed_date", "2026-02-31", "follow-up closure date"},
		{"garage_issue_transitions", "date", "invalid", "issue transition date"},
		{"garage_observations", "codes", `[""]`, "issue observation codes"},
		{"garage_issues", "first_date", "2026-13-01", "first occurrence date"},
		{"garage_issue_visits", "date", "", "repair visit date"},
		{"garage_restoration_tasks", "location_id", nil, "restoration task references"},
	} {
		tampered := rewriteGarageArchive(t, data, func(name string, payload []byte) []byte {
			if name != record.table+".json" {
				return payload
			}
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(payload, &rows))
			require.NotEmpty(t, rows)
			for _, row := range rows {
				if record.field == "location_id" {
					row[record.field] = row["part_id"]
				} else {
					row[record.field] = record.value
				}
			}
			result, err := json.Marshal(rows)
			require.NoError(t, err)
			return result
		})
		invalid := restoreTo(tampered)
		require.Equal(t, "failed", invalid.Status, invalid.Error)
		require.Contains(t, invalid.Error, record.message)
	}
	ready, err := f.svc.Exports.IsGroupReadyForImport(sc, dest.ID)
	require.NoError(t, err)
	require.True(t, ready)
	out := restoreTo(data)
	require.Equal(t, "completed", out.Status, out.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.ID))).Only(sc)
	require.NoError(t, err)
	foreign := sc
	foreign.GID = dest.ID
	g := f.svc.Garage
	_, err = g.IssueHistory(foreign, item.ID, issue, nil, uuid.Nil, 10)
	require.True(t, ent.IsNotFound(err))
	list, err := g.Issues(foreign, restored.ID, "", 10, true)
	require.NoError(t, err)
	require.Len(t, list.Issues, 2)
	for _, row := range list.Issues {
		if row.State == garage.IssueReopened {
			require.NotEqual(t, issue, row.ID)
			detail, err := g.IssueHistory(foreign, restored.ID, row.ID, nil, uuid.Nil, 10)
			require.NoError(t, err)
			require.Len(t, detail.Timeline, 7)
			verifyPagedIssueTimeline(t, g, foreign, restored.ID, row.ID)
			require.NotNil(t, detail.InspectionID)
			require.NotEqual(t, inspection, *detail.InspectionID)
			require.NotEqual(t, followup, detail.Followups[0].ID)
		}
	}
	projects, err := g.RestorationProjects(foreign, restored.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, projects.Projects, 1)
	require.NotEqual(t, project, projects.Projects[0].ID)
	p, err := g.RestorationProject(foreign, restored.ID, projects.Projects[0].ID)
	require.NoError(t, err)
	require.Len(t, p.Tasks, 1)
	require.NotNil(t, p.Tasks[0].VisitID)
	require.NotNil(t, p.Tasks[0].PartID)
	require.Equal(t, "Shelf 1 / box A", p.Tasks[0].StorageLabel)
	require.Len(t, p.Tasks[0].Evidence, 1)
	require.Equal(t, p.Tasks[0].PartID, p.Tasks[0].Evidence[0].ItemID)
	attachment, err := f.repos.Attachments.GetForEntity(foreign, dest.ID, *p.Tasks[0].PartID, p.Tasks[0].Evidence[0].AttachmentID)
	require.NoError(t, err)
	contents, err := bucket.ReadAll(sc, f.repos.Attachments.GetFullPath(attachment.Path))
	require.NoError(t, err)
	require.Equal(t, "original trim evidence", string(contents))
}

func TestGarageIssueInspectionsUseRecordedDates(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			checklist, err := g.SaveIssueChecklist(sc, item.ID, uuid.Nil, repo.IssueChecklistInput{
				IssueRequest: repo.IssueRequest{RequestKey: "list-order"}, Name: "Walkaround",
				Checks: []garage.InspectionCheck{{Name: "Panels"}},
			}, usageTestNow)
			require.NoError(t, err)
			report := func(key, date string, now time.Time) uuid.UUID {
				t.Helper()
				result, err := g.RecordIssueInspection(sc, item.ID, repo.IssueInspectionInput{
					IssueRequest: repo.IssueRequest{RequestKey: key}, ChecklistID: checklist.ID, ChecklistRevision: 1,
					Date: date, Answers: []garage.InspectionAnswer{{Outcome: "pass"}},
				}, now)
				require.NoError(t, err)
				return result.ID
			}
			first := report("first", issueDay, usageTestNow)
			older := report("backdated", "2026-12-24", usageTestNow.Add(time.Minute))
			second := report("second-same-date", issueDay, usageTestNow.Add(2*time.Minute))
			var cursor uuid.UUID
			for i, id := range []uuid.UUID{second, first, older} {
				page, err := g.IssueInspections(sc, item.ID, uuid.Nil, cursor, 1)
				require.NoError(t, err)
				require.Len(t, page.Inspections, 1)
				require.Equal(t, id, page.Inspections[0].ID)
				if i < 2 {
					require.NotNil(t, page.NextReport)
					cursor = *page.NextReport
				} else {
					require.Nil(t, page.NextReport)
				}
			}
		})
	}
}

func TestGarageIssuesConcurrentTransition(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	sc, item := usageFixture(t, f)
	issue, _ := seedFailedIssueInspection(t, f, sc, item.ID)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, state := range []garage.IssueState{garage.IssueInvestigating, garage.IssueMonitoring} {
		wg.Go(func() {
			_, err := f.svc.Garage.TransitionIssue(sc, item.ID, issue, repo.IssueTransitionInput{
				IssueRequest: repo.IssueRequest{RequestKey: string(state)}, ExpectedRevision: 1, State: state,
			}, usageTestNow)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	success, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, repo.ErrServiceRevision)
			conflicts++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, conflicts)
}

func TestGarageIssueFollowupSharedDelivery(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000010)
			sc, item := usageFixture(t, f)
			issue, _ := seedFailedIssueInspection(t, f, sc, item.ID)
			group, err := f.repos.Groups.GroupByID(sc, sc.GID)
			require.NoError(t, err)
			_, err = f.repos.Groups.GroupUpdate(sc, sc.GID, repo.GroupUpdate{
				Name: group.Name, Currency: group.Currency, Garage: &repo.GarageSettingsUpdate{RemindersPaused: new(false)},
			})
			require.NoError(t, err)
			dest, err := f.repos.Notifiers.Create(sc, sc.GID, sc.UID, repo.NotifierCreate{Name: "Fake delivery", URL: "fake-local-delivery", IsActive: true})
			require.NoError(t, err)
			g := f.svc.Garage
			input := repo.IssueFollowupInput{IssueRequest: repo.IssueRequest{RequestKey: "followup-delivery"},
				Title: "Recheck runout", DueDate: issueDay}
			first, err := g.SaveIssueFollowup(sc, item.ID, issue, uuid.Nil, input, usageTestNow)
			require.NoError(t, err)
			store := f.repos.Garage.ReminderStore(false)
			readGeneration := func() int64 {
				t.Helper()
				run, err := store.RunState(sc, sc.GID)
				require.NoError(t, err)
				require.NotNil(t, run)
				return run.DesiredGeneration
			}
			generation := readGeneration()
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(true)}))
			items, _, err := store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
			require.NoError(t, err)
			require.Empty(t, items)
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, item.ID, repo.EntityPatch{Archived: new(false)}))
			require.Equal(t, generation+1, readGeneration())

			update, err := item.AsUpdate()
			require.NoError(t, err)
			update.SoldDate = types.DateFromDBTime(usageTestNow)
			_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
			require.NoError(t, err)
			generation = readGeneration()
			items, _, err = store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
			require.NoError(t, err)
			require.Empty(t, items)
			update.SoldDate = types.Date{}
			_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
			require.NoError(t, err)
			require.Equal(t, generation+1, readGeneration())
			items, _, err = store.Page(sc, sc.GID, uuid.Nil, usageTestNow)
			require.NoError(t, err)
			require.Len(t, items, 1, "an issue-only item must enter the shared evaluation")
			require.Equal(t, item.ID, items[0].ID)
			require.Len(t, items[0].Notices, 1)
			pending := items[0].Notices[0]
			require.Equal(t, first.ID, pending.IssueFollowupID)
			scope := reminders.Scope{GroupID: sc.GID, ItemID: item.ID, DestinationID: dest.ID}
			dispatch, err := store.Claim(sc, scope, pending.Selector, usageTestNow)
			require.NoError(t, err)
			require.NotEqual(t, uuid.Nil, dispatch.Token)
			require.Contains(t, garageReminderMessage(dispatch), "Issue follow-up due")
			require.NoError(t, store.Resolve(sc, scope, dispatch, reminders.Accepted, usageTestNow))
			recorded, err := f.client.GarageDeadline.Query().Where(garagedeadline.IssueFollowupID(first.ID)).Only(sc)
			require.NoError(t, err)
			input.RequestKey, input.ExpectedRevision, input.DueDate = "rescheduled-delivered-followup", 1, "2026-12-26"
			moved, err := g.SaveIssueFollowup(sc, item.ID, issue, first.ID, input, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, first, moved)
			later := usageTestNow.Add(24 * time.Hour)
			dispatch, err = store.Claim(sc, scope, pending.Selector, later)
			require.NoError(t, err)
			require.Equal(t, uuid.Nil, dispatch.Token, "date edit must not replay accepted delivery")
			input.RequestKey, input.ExpectedRevision, input.DueDate = "second-followup", 0, issueDay
			second, err := g.SaveIssueFollowup(sc, item.ID, issue, uuid.Nil, input, usageTestNow)
			require.NoError(t, err)
			items, _, err = store.Page(sc, sc.GID, uuid.Nil, later)
			require.NoError(t, err)
			require.Len(t, items[0].Notices, 2)
			_, err = g.TransitionIssue(sc, item.ID, issue, repo.IssueTransitionInput{IssueRequest: repo.IssueRequest{RequestKey: "resolve-during-evaluation"},
				ExpectedRevision: 1, State: garage.IssueResolved, Notes: "Workshop confirmed the repair"}, later)
			require.NoError(t, err)
			dispatch, err = store.Claim(sc, scope, reminders.Selector{IssueFollowupID: second.ID}, later)
			require.NoError(t, err)
			require.Equal(t, uuid.Nil, dispatch.Token, "resolution after evaluation must be rechecked before claim")
			delivery, err := f.client.GarageDelivery.Query().Where(garagedelivery.DeadlineID(recorded.ID)).Only(sc)
			require.NoError(t, err)
			require.Equal(t, garagedelivery.StateDelivered, delivery.State)

			_, err = f.client.GarageDeadline.Create().SetEntityID(item.ID).SetOccurrenceKey("missing-source").Save(sc)
			require.True(t, ent.IsConstraintError(err))
		})
	}
}

func TestGarageIssueFollowupAndEventCalendars(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			now := time.Date(2026, 12, 22, 14, 55, 0, 0, time.UTC)
			const due = "2026-12-23"
			sc, collection, events := seedGarageEventCalendar(t, f, now, "Asia/Tokyo", due)
			event, err := f.client.ScheduleContext.Get(sc, events[0])
			require.NoError(t, err)
			g := f.svc.Garage
			issue, err := g.SaveIssue(sc, event.EntityID, uuid.Nil, repo.IssueEdit{
				IssueRequest: repo.IssueRequest{RequestKey: "calendar-issue"}, Title: "Check home garage repair", Severity: "low",
			}, now)
			require.NoError(t, err)
			followup, err := g.SaveIssueFollowup(sc, event.EntityID, issue.ID, uuid.Nil, repo.IssueFollowupInput{
				IssueRequest: repo.IssueRequest{RequestKey: "calendar-followup"}, Title: "Inspect bearing", DueDate: due,
			}, now)
			require.NoError(t, err)

			store := f.repos.Garage.ReminderStore(false)
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, event.EntityID, repo.EntityPatch{Archived: new(true)}))
			before, err := store.RunState(sc, sc.GID)
			require.NoError(t, err)
			require.NotNil(t, before)
			require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, event.EntityID, repo.EntityPatch{Archived: new(false)}))
			after, err := store.RunState(sc, sc.GID)
			require.NoError(t, err)
			require.NotNil(t, after)
			require.Equal(t, before.DesiredGeneration+1, after.DesiredGeneration)

			clock := newEventReminderClock(t, f, sc, collection, now)
			var observed []reminders.Key
			clock.engine.Send = func(_ context.Context, dispatch reminders.Dispatch) reminders.Result {
				require.Len(t, dispatch.Sources, 1)
				observed = append(observed, dispatch.Sources[0].Key)
				return reminders.Accepted
			}
			clock.sweep(now, true)
			require.Empty(t, observed)
			clock.expectNext("2026-12-22T15:00:00Z")
			clock.sweep(now.Add(10*time.Minute), false)
			require.Len(t, observed, 1)
			require.Equal(t, event.ID, observed[0].Occurrence.ContextID)
			require.Equal(t, uuid.Nil, observed[0].IssueFollowupID)
			clock.expectNext("2026-12-23T00:00:00Z")

			utcMidnight := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
			clock.sweep(utcMidnight, false)
			require.Len(t, observed, 2)
			require.Equal(t, followup.ID, observed[1].IssueFollowupID)
			clock.sweep(utcMidnight.Add(time.Minute), true)
			require.Len(t, observed, 2)
		})
	}
}

func TestGarageIssuesListTheMostSevereFirst(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000008)
			sc, entity := usageFixture(t, f)
			g, item := f.svc.Garage, entity.ID
			made := map[string]uuid.UUID{}
			for i, title := range []string{"low", "critical", "moderate", "high", "low again", "high again", "critical, fixed"} {
				severity, _, _ := strings.Cut(title, " ")
				issue, err := g.SaveIssue(sc, item, uuid.Nil, repo.IssueEdit{IssueRequest: repo.IssueRequest{RequestKey: fmt.Sprint("issue-", i)},
					Title: title, Severity: strings.TrimSuffix(severity, ",")}, usageTestNow)
				require.NoError(t, err)
				made[title] = issue.ID
			}
			resolve := func(title string, revision int) {
				t.Helper()
				_, err := g.TransitionIssue(sc, item, made[title], repo.IssueTransitionInput{
					IssueRequest: repo.IssueRequest{RequestKey: "resolve-" + title}, ExpectedRevision: revision, State: garage.IssueResolved, Notes: "Fixed"}, usageTestNow)
				require.NoError(t, err)
			}
			// Each change gives another version, so that a reader notices that pages do not fit.
			version := func(open bool) int {
				t.Helper()
				page, err := g.Issues(sc, item, "", 1, open)
				require.NoError(t, err)
				return page.Version
			}
			before := version(true)
			require.Equal(t, before, version(false))
			resolve("critical, fixed", 1)
			require.Greater(t, version(true), before)
			severities := func(open bool, afterFirst func()) (out []string) {
				t.Helper()
				cursor := ""
				for range 10 {
					page, err := g.Issues(sc, item, cursor, 2, open)
					require.NoError(t, err)
					for _, issue := range page.Issues {
						out = append(out, issue.Severity+"/"+string(issue.State))
					}
					if page.NextCursor == "" {
						return out
					}
					if cursor == "" && afterFirst != nil {
						afterFirst()
					}
					cursor = page.NextCursor
				}
				t.Fatal("the pages do not end")
				return nil
			}
			open := []string{"critical/open", "high/open", "high/open", "moderate/open", "low/open", "low/open"}
			require.Equal(t, open, severities(true, nil))
			require.Equal(t, append(slices.Clone(open), "critical/resolved"), severities(false, nil))
			// The issue that a page ends with changes before the next page is read. The
			// next page starts at the same place, with all issues and with the open ones.
			first := func(open bool) string {
				t.Helper()
				page, err := g.Issues(sc, item, "", 1, open)
				require.NoError(t, err)
				require.Equal(t, made["critical"], page.Issues[0].ID)
				return page.NextCursor
			}
			rest := func(cursor string, open bool) (out []string) {
				t.Helper()
				page, err := g.Issues(sc, item, cursor, 10, open)
				require.NoError(t, err)
				for _, issue := range page.Issues {
					out = append(out, issue.Severity+"/"+string(issue.State))
				}
				return out
			}
			all, unresolved := first(false), first(true)
			_, err := g.SaveIssue(sc, item, made["critical"], repo.IssueEdit{IssueRequest: repo.IssueRequest{RequestKey: "milder"},
				ExpectedRevision: 1, Title: "critical", Severity: "low"}, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, append(slices.Clone(open[1:]), open[5]), rest(unresolved, true))
			resolve("critical", 2)
			require.Equal(t, open[1:], rest(unresolved, true))
			require.Equal(t, append(slices.Clone(open[1:]), "critical/resolved", "low/resolved"), rest(all, false))
			for _, cursor := range []string{"9-" + made["low"].String(), made["low"].String(), "x", "1-", "1-x"} {
				_, err := g.Issues(sc, item, cursor, 10, true)
				require.ErrorIs(t, err, garage.ErrIssueInput, cursor)
			}
		})
	}
}
