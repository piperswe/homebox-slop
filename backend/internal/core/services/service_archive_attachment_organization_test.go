package services

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestAttachmentOrganizationArchive(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx, item := garageOwnershipFixture(t, f)
			name, catalogGroup := "Vendor reference links", "software"
			cat, err := f.repos.Attachments.EditCategory(ctx, ctx.GID, uuid.Nil, repo.AttachmentCategoryEdit{Name: &name, Group: &catalogGroup})
			require.NoError(t, err)
			destination, err := f.repos.Groups.GroupCreate(ctx, "Category-only destination", ctx.UID)
			require.NoError(t, err)
			ready, err := f.svc.Exports.isGroupReadyForImport(ctx, f.svc.Exports.db.Sql(), destination.ID)
			require.NoError(t, err)
			require.True(t, ready)
			_, err = f.repos.Attachments.EditCategory(ctx, destination.ID, uuid.Nil, repo.AttachmentCategoryEdit{Name: &name, Group: &catalogGroup})
			require.NoError(t, err)
			ready, err = f.svc.Exports.isGroupReadyForImport(ctx, f.svc.Exports.db.Sql(), destination.ID)
			require.NoError(t, err)
			require.False(t, ready)

			_, err = f.repos.Attachments.CreateOrganizedLink(ctx, ctx.GID, item.ID, "https://example.org/downloads", "Vendor download page",
				repo.MimeTypeLinkURL, attachment.TypeAttachment, repo.AttachmentEdit{
					CustomCategoryID: repo.OptionalAttachmentField[uuid.UUID]{Present: true, Value: &cat.ID},
				})
			require.NoError(t, err)
			var data bytes.Buffer
			archive := zip.NewWriter(&data)
			entry, err := archive.Create("driver-info.txt")
			require.NoError(t, err)
			_, err = entry.Write([]byte("driver archive fixture"))
			require.NoError(t, err)
			require.NoError(t, archive.Close())
			const filename = "Vendor_01.02b.zip"
			version := "01.02b"
			targets := []attachmentcatalog.Target{{Platform: "pc", OS: "windows", Architecture: "x64"}, {Platform: "pc", OS: "windows", Architecture: "arm64"}}
			options := repo.AttachmentUploadOptions{Filename: filename, Deduplicate: true, Edit: repo.AttachmentEdit{
				Version: repo.OptionalAttachmentField[string]{Present: true, Value: &version},
				Targets: repo.OptionalAttachmentField[[]attachmentcatalog.Target]{Present: true, Value: &targets},
			}}
			upload := func() (*ent.Attachment, repo.AttachmentUploadOutcome, error) {
				return f.repos.Attachments.Upload(ctx, ctx.GID, item.ID,
					repo.ItemCreateAttachment{Title: filename, Content: bytes.NewReader(data.Bytes())}, attachment.TypeDriver, false, options)
			}
			driver, outcome, err := upload()
			require.NoError(t, err)
			_, replay, err := upload()
			require.NoError(t, err)
			require.True(t, replay.Deduplicated)
			require.Equal(t, driver.ID, replay.AttachmentID)
			title := "Renamed vendor package"
			_, err = f.repos.Attachments.EditDetails(ctx, ctx.GID, item.ID, driver.ID, repo.AttachmentEdit{
				ExpectedRevision: &driver.Revision, Title: repo.OptionalAttachmentField[string]{Present: true, Value: &title},
			})
			require.NoError(t, err)
			archived := true
			_, err = f.repos.Attachments.EditCategory(ctx, ctx.GID, cat.ID, repo.AttachmentCategoryEdit{ExpectedRevision: &cat.Revision, Archived: &archived})
			require.NoError(t, err)
			restoredContext, restoredID := restoreOwnershipFixture(t, f, ctx, item)
			found, err := f.repos.Attachments.Search(restoredContext, restoredContext.GID, restoredID, repo.AttachmentSearch{Category: "driver", OS: "windows", Architecture: "arm64"})
			require.NoError(t, err)
			require.Len(t, found.Items, 1)
			restored := found.Items[0]
			require.NotEqual(t, driver.ID, restored.ID)
			require.NotEqual(t, driver.Path, restored.Path)
			require.Equal(t, filename, *restored.Filename)
			require.Equal(t, title, restored.Title)
			full, err := f.repos.Attachments.Details(restoredContext, restoredContext.GID, restoredID, restored.ID)
			require.NoError(t, err)
			require.Equal(t, outcome.SHA256, *full.SHA256)
			require.Equal(t, version, full.Version)
			require.Len(t, full.Targets, 2)
			bucket, err := blob.OpenBucket(ctx, f.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = bucket.Close() }()
			content, err := bucket.ReadAll(ctx, f.repos.Attachments.GetFullPath(restored.Path))
			require.NoError(t, err)
			require.Equal(t, data.Bytes(), content)
			categories, err := f.repos.Attachments.Categories(restoredContext, restoredContext.GID, true)
			require.NoError(t, err)
			require.Len(t, categories, 1)
			require.NotEqual(t, cat.ID, categories[0].ID)
			require.True(t, categories[0].Archived)
			links, err := f.repos.Attachments.Search(restoredContext, restoredContext.GID, restoredID,
				repo.AttachmentSearch{Category: categories[0].ID.String()})
			require.NoError(t, err)
			require.Len(t, links.Items, 1)
			require.Equal(t, "https://example.org/downloads", links.Items[0].Path)
			require.Nil(t, links.Items[0].Filename)
		})
	}
}

func TestLegacyArchiveRejectsNewAttachmentOrganizationFields(t *testing.T) {
	version := Manifest{SchemaVersion: attachmentOrganizationArchiveVersion - 1}
	legacy := map[string]any{"id": uuid.NewString(), "type": attachment.TypeManual.String(), "title": "Manual.pdf", "mime_type": "application/pdf"}
	newField := map[string]any{"type": attachment.TypeManual.String(), "filename": "Manual.pdf"}
	require.ErrorContains(t, validateAttachmentOrganizationArchive("", version, []map[string]any{newField}), "requires archive version")
	newType := map[string]any{"type": "driver"}
	require.ErrorContains(t, validateAttachmentOrganizationArchive("", version, []map[string]any{newType}), "newer archive")
	require.NoError(t, validateAttachmentOrganizationArchive("", version, []map[string]any{legacy}))
	require.Equal(t, "Manual.pdf", legacy["legacy_filename"])
	for _, title := range []any{nil, "", "..", "invalid\nname"} {
		row := map[string]any{"id": uuid.NewString(), "type": attachment.TypeManual.String(), "title": title, "mime_type": "application/pdf"}
		require.NoError(t, validateAttachmentOrganizationArchive("", version, []map[string]any{row}))
		require.NotContains(t, row, "legacy_filename")
	}
}

func TestBuyerHistoryOmitsPrivateAttachmentMetadata(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx, item := garageOwnershipFixture(t, f)
	text := "Private attachment description"
	values := map[string]any{"merchant": "Private merchant", "orderReference": "Private order", "sender": "Private sender"}
	attachmentRow, _, err := f.repos.Attachments.Upload(ctx, ctx.GID, item.ID,
		repo.ItemCreateAttachment{Content: bytes.NewReader([]byte("public evidence"))}, attachment.TypeProvenance, false,
		repo.AttachmentUploadOptions{Filename: "private-upload-name.txt", Edit: repo.AttachmentEdit{
			Description: repo.OptionalAttachmentField[string]{Present: true, Value: &text},
			Metadata:    repo.OptionalAttachmentField[map[string]any]{Present: true, Value: &values},
		}})
	require.NoError(t, err)
	title := "Public evidence"
	_, err = f.repos.Attachments.EditDetails(ctx, ctx.GID, item.ID, attachmentRow.ID, repo.AttachmentEdit{
		Title: repo.OptionalAttachmentField[string]{Present: true, Value: &title},
	})
	require.NoError(t, err)
	selection := garage.BuyerHistorySelection{AttachmentIDs: []uuid.UUID{attachmentRow.ID}}
	preview, err := f.svc.Garage.GarageBuyerHistory(ctx, item.ID, selection, usageTestNow)
	require.NoError(t, err)
	encoded, err := json.Marshal(preview)
	require.NoError(t, err)
	data, _, _, err := f.svc.Garage.GarageBuyerExport(ctx, item.ID,
		GarageBuyerDownload{BuyerHistorySelection: selection, PreviewToken: preview.PreviewToken}, usageTestNow)
	require.NoError(t, err)
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	require.Len(t, archive.File, 2)
	for _, file := range archive.File {
		content, err := fs.ReadFile(archive, file.Name)
		require.NoError(t, err)
		for _, private := range []string{text, "Private merchant", "Private order", "Private sender", "private-upload-name.txt"} {
			require.NotContains(t, string(encoded), private)
			require.NotContains(t, file.Name, private)
			require.NotContains(t, string(content), private)
		}
	}
}

func TestAttachmentOrganizationArchiveRejectsMalformedRows(t *testing.T) {
	spool := t.TempDir()
	for _, file := range []string{"attachment_categories.json", "attachment_targets.json"} {
		require.NoError(t, os.WriteFile(filepath.Join(spool, file), nil, 0o600))
	}
	manifest := Manifest{SchemaVersion: attachmentOrganizationArchiveVersion, GroupID: uuid.New()}
	base := func() map[string]any {
		return map[string]any{"id": uuid.NewString(), "revision": json.Number("1"),
			"type": "driver", "title": "Synthetic driver", "filename": "file.zip", "mime_type": "application/zip",
			"metadata": "{}"}
	}
	require.NoError(t, validateAttachmentOrganizationArchive(spool, manifest, []map[string]any{base()}))
	for _, unsafe := range []string{"", "..", "invalid\nname"} {
		row := base()
		row["title"], row["legacy_filename"] = unsafe, unsafe
		require.NoError(t, validateAttachmentOrganizationArchive(spool, manifest, []map[string]any{row}))
		require.Equal(t, unsafe, row["title"])
		require.NotContains(t, row, "legacy_filename")
	}

	for _, check := range []struct {
		field string
		value any
	}{
		{"revision", json.Number("0")}, {"revision", true}, {"metadata", json.Number("10")},
		{"metadata", "null"}, {"metadata", ""}, {"description", false}, {"document_date", json.Number("20260101")},
		{"legacy_filename", json.Number("2")}, {"filename", "../file.zip"}, {"custom_category_id", uuid.NewString()},
	} {
		t.Run(check.field, func(t *testing.T) {
			row := base()
			row[check.field] = check.value
			require.Error(t, validateAttachmentOrganizationArchive(spool, manifest, []map[string]any{row}))
		})
	}
}
