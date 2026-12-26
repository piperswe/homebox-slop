package services

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	entGroup "github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageIssueIndexedDocuments(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			otherScope, other := usageFixture(t, f)
			g := f.svc.Garage
			issue, _ := seedFailedIssueInspection(t, f, sc, item.ID)
			project, err := g.SaveRestorationProject(sc, item.ID, uuid.Nil, repo.RestorationProjectInput{
				IssueRequest: repo.IssueRequest{RequestKey: "project-documents"}, Name: "Preserve bodywork", Status: "active",
			}, usageTestNow)
			require.NoError(t, err)
			otherIssue, _ := seedFailedIssueInspection(t, f, otherScope, other.ID)

			files, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Original document holder", Quantity: 1})
			require.NoError(t, err)
			const privateTitle = "Workshop evidence held by the owner"
			original, err := f.repos.Attachments.Create(sc, files.ID, repo.ItemCreateAttachment{
				Title: privateTitle, Content: strings.NewReader("original documentary evidence"),
			}, attachment.TypePhoto, false)
			require.NoError(t, err)
			doc := indexIssueFixtureDocument(t, f, sc, item.ID, original.ID, privateTitle)
			misplaced := indexIssueFixtureDocument(t, f, sc, files.ID, original.ID, "Index on a different item")

			for _, input := range []struct {
				scope                 Context
				item, issue, document uuid.UUID
			}{
				{sc, item.ID, issue, misplaced},
				{otherScope, other.ID, otherIssue, doc},
			} {
				_, err := g.LinkWorkDocument(input.scope, input.item, input.issue, repo.WorkDocumentIssue,
					repo.WorkDocumentInput{IssueRequest: repo.IssueRequest{RequestKey: uuid.NewString()}, DocumentID: input.document}, usageTestNow)
				require.True(t, ent.IsNotFound(err), "%v", err)
			}
			link := repo.WorkDocumentInput{IssueRequest: repo.IssueRequest{RequestKey: "use-indexed-document"}, DocumentID: doc}
			written, err := g.LinkWorkDocument(sc, item.ID, issue, repo.WorkDocumentIssue, link, usageTestNow)
			require.NoError(t, err)
			replayed, err := g.LinkWorkDocument(sc, item.ID, issue, repo.WorkDocumentIssue, link, usageTestNow)
			require.NoError(t, err)
			require.Equal(t, written.ID, replayed.ID)
			projectLink, err := g.LinkWorkDocument(sc, item.ID, project.ID, repo.WorkDocumentProject, link, usageTestNow)
			require.NoError(t, err)
			require.NotEqual(t, projectLink.ID, written.ID)

			require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, files.ID, true), repo.ErrAttachmentReferenced)
			err = g.RemoveGarageDocument(sc, item.ID, doc, repo.ServiceCommand{RequestKey: "remove-linked-document", ExpectedRevision: 1}, usageTestNow)
			require.Error(t, err)
			history, err := g.IssueHistory(sc, item.ID, issue, nil, uuid.Nil, 20)
			require.NoError(t, err)
			require.Len(t, history.Documents, 1)
			require.Equal(t, files.ID, history.Documents[0].OriginalItemID)
			require.Equal(t, original.ID, history.Documents[0].AttachmentID)
			customer, err := g.CustomerIssueHistory(sc, item.ID, issue, nil, 20)
			require.NoError(t, err)
			report, err := json.Marshal(customer)
			require.NoError(t, err)
			require.NotContains(t, string(report), privateTitle)

			verifyArchivedWorkDocuments(t, f, sc, item, doc, original.ID)
			_, err = g.UnlinkWorkDocument(sc, item.ID, project.ID, written.ID, repo.WorkDocumentProject,
				repo.IssueRequest{RequestKey: "wrong-project-link"}, usageTestNow)
			require.True(t, ent.IsNotFound(err))
			_, err = g.UnlinkWorkDocument(sc, item.ID, project.ID, projectLink.ID, repo.WorkDocumentProject,
				repo.IssueRequest{RequestKey: "unlink-project"}, usageTestNow)
			require.NoError(t, err)
			readProject, err := g.RestorationProject(sc, item.ID, project.ID)
			require.NoError(t, err)
			require.Empty(t, readProject.Documents)
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, item.ID, true))
			require.NoError(t, f.repos.Entities.DeleteWithGarageConfirmation(sc, sc.GID, files.ID, true))
		})
	}
}

func indexIssueFixtureDocument(t *testing.T, f garageFixture, sc Context, itemID, attachmentID uuid.UUID, title string) uuid.UUID {
	t.Helper()
	result, err := f.svc.Garage.SaveGarageDocument(sc, itemID, uuid.Nil, repo.GarageDocumentUpdate{
		ServiceCommand:       repo.ServiceCommand{RequestKey: uuid.NewString()},
		GarageDocumentFields: repo.GarageDocumentFields{AttachmentID: attachmentID, Title: title, Category: "photo", DocumentOn: issueDay},
	}, usageTestNow)
	require.NoError(t, err)
	return result.ID
}

func verifyArchivedWorkDocuments(t *testing.T, f garageFixture, sc Context, item repo.EntityOut, originalDoc, originalAttachment uuid.UUID) {
	t.Helper()
	group, err := f.repos.Groups.GroupCreate(sc, "Restore issue document links", sc.UID)
	require.NoError(t, err)
	dest := sc
	dest.GID = group.ID
	result := importReminderFixture(t, f, dest, exportReminderFixture(t, f, sc))
	require.Equal(t, "completed", result.Status, result.Error)
	restored, err := f.client.Entity.Query().Where(entity.Name(item.Name), entity.HasGroupWith(entGroup.ID(group.ID))).Only(dest)
	require.NoError(t, err)
	g := f.svc.Garage
	open, err := g.Issues(dest, restored.ID, uuid.Nil, 10, true)
	require.NoError(t, err)
	require.Len(t, open.Issues, 1)
	issue, err := g.IssueHistory(dest, restored.ID, open.Issues[0].ID, nil, uuid.Nil, 20)
	require.NoError(t, err)
	require.Len(t, issue.Documents, 1)
	want := issue.Documents[0]
	require.NotEqual(t, want.DocumentID, originalDoc)
	require.NotEqual(t, want.AttachmentID, originalAttachment)
	require.NotEqual(t, want.OriginalItemID, restored.ID)
	projects, err := g.RestorationProjects(dest, restored.ID, uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, projects.Projects, 1)
	project, err := g.RestorationProject(dest, restored.ID, projects.Projects[0].ID)
	require.NoError(t, err)
	require.Len(t, project.Documents, 1)
	require.Equal(t, want.DocumentID, project.Documents[0].DocumentID)
	require.Equal(t, want.AttachmentID, project.Documents[0].AttachmentID)
	require.Equal(t, want.OriginalItemID, project.Documents[0].OriginalItemID)
}
