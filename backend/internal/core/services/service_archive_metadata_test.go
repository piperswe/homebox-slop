package services

import (
	"bytes"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/labelmaker"
)

func TestArchiveSharedLabelsAndContactSettings(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, _ := usageFixture(t, f)
			message, details := "Return this labelled item", "fixture@example.test"
			require.NoError(t, f.client.Group.UpdateOneID(sc.GID).
				SetContactMessage(message).SetContactDetails(details).Exec(sc))
			canvas := map[string]interface{}{
				"objects": []interface{}{map[string]interface{}{
					"type": "rect", "left": float64(2), "top": float64(2),
					"width": float64(10), "height": float64(10), "fill": "#000000",
				}},
			}
			shared, err := f.repos.LabelTemplates.Create(sc, sc.GID, sc.UID, repo.LabelTemplateCreate{
				Name: "Shared design", Description: "Archive test", IsShared: true, Width: 30, Height: 20,
				OutputFormat: "png", DPI: 180, CanvasData: canvas, OffsetX: 0.5, OffsetY: -0.2,
				SheetLayout: &labelmaker.SheetLayout{PageWidth: 210, PageHeight: 297, Columns: 4, Rows: 8},
			})
			require.NoError(t, err)
			_, err = f.repos.LabelTemplates.Create(sc, sc.GID, sc.UID, repo.LabelTemplateCreate{
				Name: "Private source label", Width: 20, Height: 10, OutputFormat: "png", DPI: 180,
			})
			require.NoError(t, err)
			raw := exportReminderFixture(t, f, sc)
			newDestination := func(name string) Context {
				t.Helper()
				group, err := f.repos.Groups.GroupCreate(sc, name, uuid.Nil)
				require.NoError(t, err)
				owner, err := f.repos.Users.Create(sc, repo.UserCreate{
					Name: "Destination owner", Email: uuid.NewString() + "@example.test", DefaultGroupID: group.ID, IsOwner: true,
				})
				require.NoError(t, err)
				return Context{Context: sc.Context, GID: group.ID, UID: owner.ID, User: &owner}
			}
			dest := newDestination("Shared label archive target")
			private, err := f.repos.LabelTemplates.Create(dest, dest.GID, dest.UID, repo.LabelTemplateCreate{
				Name: "Private destination label", Width: 20, Height: 10, OutputFormat: "png", DPI: 180,
			})
			require.NoError(t, err)
			job := importReminderFixture(t, f, dest, raw)
			require.Equal(t, "completed", job.Status, job.Error)
			restored, err := f.repos.Groups.GroupByID(dest, dest.GID)
			require.NoError(t, err)
			assert.Equal(t, message, restored.ContactMessage)
			assert.Equal(t, details, restored.ContactDetails)
			labels, err := f.repos.LabelTemplates.GetAll(dest, dest.GID, dest.UID)
			require.NoError(t, err)
			require.Len(t, labels, 2)
			for _, l := range labels {
				if l.ID == private.ID {
					assert.False(t, l.IsShared)
					continue
				}
				require.Equal(t, shared.Name, l.Name, "source private template must not be exported")
				got, err := f.repos.LabelTemplates.GetOne(dest, dest.GID, dest.UID, l.ID)
				require.NoError(t, err)
				assert.NotEqual(t, shared.ID, got.ID)
				assert.Equal(t, dest.UID, got.OwnerID)
				assert.True(t, got.IsShared)
				assert.Equal(t, shared.CanvasData, got.CanvasData)
				assert.Equal(t, shared.SheetLayout, got.SheetLayout)
				assert.Equal(t, shared.DPI, got.DPI)
				assert.InDelta(t, shared.OffsetX, got.OffsetX, 1e-9)
				assert.InDelta(t, shared.OffsetY, got.OffsetY, 1e-9)
				renderer, err := labelmaker.NewTemplateRenderer()
				require.NoError(t, err)
				png, err := renderer.RenderPreview(&labelmaker.TemplateData{
					ID: got.ID, Name: got.Name, Width: got.Width, Height: got.Height,
					DPI: got.DPI, CanvasData: got.CanvasData, OutputFormat: got.OutputFormat,
				})
				require.NoError(t, err)
				require.True(t, bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")))
			}

			oldDest := newDestination("Legacy archive target")
			require.NoError(t, f.client.Group.UpdateOneID(oldDest.GID).SetContactDetails("Keep existing").Exec(oldDest))
			job = importReminderFixture(t, f, oldDest, garageArchiveForVersion(t, raw, labelContactArchiveVersion-1))
			require.Equal(t, "completed", job.Status, job.Error)
			legacy, err := f.repos.Groups.GroupByID(oldDest, oldDest.GID)
			require.NoError(t, err)
			assert.Equal(t, "Keep existing", legacy.ContactDetails)
			oldLabels, err := f.repos.LabelTemplates.GetAll(oldDest, oldDest.GID, oldDest.UID)
			require.NoError(t, err)
			assert.Empty(t, oldLabels)
		})
	}
}
