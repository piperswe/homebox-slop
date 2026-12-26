package services

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageIssueVisitCorrections(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			g := f.svc.Garage
			observationDay := usageTestNow.AddDate(0, 0, -1).Format(time.DateOnly)
			input := repo.ServiceVisitInput{
				ServiceCommand: repo.ServiceCommand{RequestKey: "create-first-repair"},
				Title:          "Initial repair title", Date: issueDay,
				ServiceCost: garage.ServiceCost{Payer: testServiceCurrentOwner, CostKind: testServiceActual, Currency: "usd", TotalMinor: new(int64(1000))},
			}
			direct, err := g.SaveServiceVisit(sc, item.ID, uuid.Nil, input, false, usageTestNow)
			require.NoError(t, err)
			var issues []uuid.UUID
			var anchors []*repo.IssueTimelineCursor
			for _, title := range []string{"Recurring vibration", "Intermittent clicking"} {
				issue, err := g.SaveIssue(sc, item.ID, uuid.Nil, repo.IssueEdit{
					IssueRequest: repo.IssueRequest{RequestKey: uuid.NewString()}, Title: title, Severity: "low",
				}, usageTestNow)
				require.NoError(t, err)
				_, err = g.RecordIssueObservation(sc, item.ID, issue.ID, repo.IssueObservationInput{
					IssueRequest: repo.IssueRequest{RequestKey: uuid.NewString()},
					Date:         observationDay, Source: "Correction fixture", Symptoms: "Reproduced on road test", PrivateNotes: issueSecret,
				}, usageTestNow)
				require.NoError(t, err)
				linkRepairForCorrection(t, g, sc, item.ID, issue.ID, direct.ID)
				before, err := g.IssueHistory(sc, item.ID, issue.ID, nil, uuid.Nil, 1)
				require.NoError(t, err)
				require.Equal(t, "visit", before.Timeline[0].Kind)
				require.NotNil(t, before.NextTimeline)
				issues, anchors = append(issues, issue.ID), append(anchors, before.NextTimeline)
			}
			input.RequestKey, input.ExpectedRevision = "correct-first-repair", direct.Revision
			input.Title, input.Date = "Corrected standalone repair", issueFirstRepairDay
			direct, err = g.SaveServiceVisit(sc, item.ID, direct.ID, input, false, usageTestNow)
			require.NoError(t, err)
			for i, issue := range issues {
				_, err := g.IssueHistory(sc, item.ID, issue, anchors[i], uuid.Nil, 10)
				require.ErrorIs(t, err, repo.ErrServiceRevision)
				_, err = g.CustomerIssueHistory(sc, item.ID, issue, anchors[i], 10)
				require.ErrorIs(t, err, repo.ErrServiceRevision)
				checkIssueRepairTimeline(t, g, sc, item.ID, issue, observationDay, correctedRepair{
					date: direct.Date, title: direct.Title, visit: &direct.ID,
				})
			}

			other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second invoice item", Quantity: 1})
			require.NoError(t, err)
			input.ServiceCommand = repo.ServiceCommand{}
			input.Title, input.Date = "Initial invoice repair", issueDay
			in := repo.ServiceInvoiceInput{ServiceCommand: repo.ServiceCommand{RequestKey: "create-repair-invoice"},
				Currency: "usd", TotalMinor: 2000, Items: []repo.ServiceInvoiceItem{
					{ItemID: item.ID, Visit: input}, {ItemID: other.ID, Visit: input},
				}}
			invoice, err := g.SaveServiceInvoice(sc, uuid.Nil, in, usageTestNow)
			require.NoError(t, err)
			for _, visit := range invoice.Visits {
				for i := range in.Items {
					if in.Items[i].ItemID == visit.ItemID {
						in.Items[i].VisitID, in.Items[i].Visit.ExpectedRevision = &visit.ID, visit.Revision
					}
				}
			}
			invoicedID := *in.Items[0].VisitID
			for _, issue := range issues {
				linkRepairForCorrection(t, g, sc, item.ID, issue, invoicedID)
			}
			in.RequestKey, in.ExpectedRevision = "reject-repair-invoice-correction", invoice.Revision
			correctedInvoiceDay := usageTestNow.AddDate(0, 0, -4).Format(time.DateOnly)
			in.Items[0].Visit.Title, in.Items[0].Visit.Date = "Corrected invoice repair", correctedInvoiceDay
			in.Items[1].Visit.Date = usageTestNow.AddDate(0, 0, 1).Format(time.DateOnly)
			_, err = g.SaveServiceInvoice(sc, invoice.ID, in, usageTestNow)
			require.ErrorIs(t, err, garage.ErrServiceInput)
			timeline, err := g.IssueHistory(sc, item.ID, issues[0], nil, uuid.Nil, 1)
			require.NoError(t, err)
			require.Equal(t, input.Title, timeline.Timeline[0].Title)
			require.Equal(t, issueDay, timeline.Timeline[0].Date)

			in.RequestKey, in.Items[1].Visit.Date = "correct-repair-invoice", issueDay
			_, err = g.SaveServiceInvoice(sc, invoice.ID, in, usageTestNow)
			require.NoError(t, err)
			require.NoError(t, g.DeleteServiceVisit(sc, item.ID, direct.ID, repo.ServiceCommand{
				RequestKey: "delete-corrected-visit", ExpectedRevision: direct.Revision,
			}, usageTestNow))
			repaired := []correctedRepair{
				{date: direct.Date, title: direct.Title},
				{date: correctedInvoiceDay, title: in.Items[0].Visit.Title, visit: &invoicedID},
			}
			for _, issue := range issues {
				checkIssueRepairTimeline(t, g, sc, item.ID, issue, observationDay, repaired...)
			}

			dest, err := f.repos.Groups.GroupCreate(sc, "Restored corrected repairs", sc.UID)
			require.NoError(t, err)
			scRestored := sc
			scRestored.GID = dest.ID
			result := importReminderFixture(t, f, scRestored, exportReminderFixture(t, f, sc))
			require.Equal(t, "completed", result.Status, result.Error)
			restoredItem, err := f.client.Entity.Query().
				Where(entity.Name(item.Name), entity.HasGroupWith(group.ID(dest.ID))).Only(scRestored)
			require.NoError(t, err)
			list, err := g.Issues(scRestored, restoredItem.ID, uuid.Nil, 10, false)
			require.NoError(t, err)
			require.Len(t, list.Issues, 2)
			visits, err := g.ServiceHistory(scRestored, restoredItem.ID, uuid.Nil, uuid.Nil, 10, usageTestNow)
			require.NoError(t, err)
			require.Len(t, visits.Visits, 1)
			require.NotEqual(t, invoicedID, visits.Visits[0].ID)
			repaired[1].visit = &visits.Visits[0].ID
			for _, issue := range list.Issues {
				checkIssueRepairTimeline(t, g, scRestored, restoredItem.ID, issue.ID, observationDay, repaired...)
			}
		})
	}
}

func linkRepairForCorrection(t *testing.T, g *GarageService, sc Context, item, issue, visit uuid.UUID) {
	t.Helper()
	_, err := g.LinkIssueVisit(sc, item, issue, repo.IssueVisitInput{
		IssueRequest: repo.IssueRequest{RequestKey: uuid.NewString()}, VisitID: visit, Notes: issueSecret,
	}, usageTestNow)
	require.NoError(t, err)
}

type correctedRepair struct {
	date, title string
	visit       *uuid.UUID
}

func checkIssueRepairTimeline(t *testing.T, g *GarageService, sc Context, item, issue uuid.UUID, observationDay string, want ...correctedRepair) {
	t.Helper()
	private, err := g.IssueHistory(sc, item, issue, nil, uuid.Nil, 10)
	require.NoError(t, err)
	customer, err := g.CustomerIssueHistory(sc, item, issue, nil, 10)
	require.NoError(t, err)
	var repairs []correctedRepair
	var customerEvents []repo.CustomerIssueEvent
	for _, event := range private.Timeline {
		if event.Kind == "visit" {
			require.Equal(t, issueSecret, event.PrivateNotes)
			repairs = append(repairs, correctedRepair{date: event.Date, title: event.Title, visit: event.VisitID})
		}
	}
	for _, event := range customer.Events {
		if event.Kind != "state" {
			customerEvents = append(customerEvents, event)
		}
	}
	wantEvents := []repo.CustomerIssueEvent{{Date: observationDay, Kind: "observation"}}
	for _, repair := range want {
		wantEvents = append(wantEvents, repo.CustomerIssueEvent{Date: repair.date, Kind: "visit"})
	}
	require.Equal(t, want, repairs)
	require.Equal(t, wantEvents, customerEvents)
}
