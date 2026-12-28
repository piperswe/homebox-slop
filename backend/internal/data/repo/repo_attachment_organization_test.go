package repo

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
)

func selectedField[T any](value T) OptionalAttachmentField[T] {
	return OptionalAttachmentField[T]{Present: true, Value: &value}
}

func TestAttachmentOrganizationLifecycle(t *testing.T) {
	ctx := context.Background()
	items := useEntities(t, 2)
	item := items[0]
	store := tRepos.Attachments
	name, group := "Network driver packages", "software"
	category, err := store.EditCategory(ctx, tGroup.ID, uuid.Nil, AttachmentCategoryEdit{Name: &name, Group: &group})
	require.NoError(t, err)
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	entry, err := archive.Create("vendor-readme.txt")
	require.NoError(t, err)
	_, err = entry.Write([]byte("Driver package fixture"))
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	input := func() ItemCreateAttachment {
		return ItemCreateAttachment{Title: "Install_Win11_10075.zip", Content: bytes.NewReader(raw.Bytes())}
	}
	opts := AttachmentUploadOptions{
		Deduplicate: true, Filename: "Install_Win11_10075.zip", ExplicitFilename: true,
		Edit: AttachmentEdit{
			Title: selectedField("Network driver for Windows 11"),
			Type:  selectedField("driver"), Version: selectedField("01.02b"),
			Metadata: selectedField(map[string]any{"vendor": "Example", "sourceUrl": "https://example.org/drivers"}),
			Targets: selectedField([]attachmentcatalog.Target{
				{Platform: "pc", OS: "windows", OSVersion: "11", Architecture: "x64"},
				{Platform: "pc", OS: "windows", OSVersion: "11", Architecture: "arm64"},
			}),
		},
	}
	first, outcome, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, opts)
	require.NoError(t, err)
	require.False(t, outcome.Deduplicated)
	require.Len(t, outcome.SHA256, 64)
	require.Equal(t, "Install_Win11_10075.zip", EffectiveAttachmentFilename(first))
	require.Equal(t, "Network driver for Windows 11", first.Title)
	require.Equal(t, attachment.TypeDriver, first.Type)

	cached, duplicate, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, opts)
	require.NoError(t, err)
	require.True(t, duplicate.Deduplicated)
	require.Empty(t, duplicate.Differences)
	require.Equal(t, first.ID, cached.ID)
	require.Equal(t, first.Revision, cached.Revision)

	conflictOptions := opts
	conflictOptions.RequestKey, conflictOptions.Principal = uuid.NewString(), "test-principal"
	conflictOptions.Edit.Title = selectedField("A different title")
	_, conflictResult, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, conflictOptions)
	require.NoError(t, err)
	require.Contains(t, conflictResult.Differences, "title")
	_, conflictReplay, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, conflictOptions)
	require.NoError(t, err)
	require.Equal(t, conflictResult, conflictReplay)
	conflictOptions.Deduplicate = false
	_, _, err = store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, conflictOptions)
	require.ErrorAs(t, err, new(*AttachmentConflict))

	hits, err := store.Search(ctx, tGroup.ID, item.ID, AttachmentSearch{Category: "driver", OS: "windows", Architecture: "aarch64", Vendor: "example"})
	require.NoError(t, err)
	require.Len(t, hits.Items, 1)
	hits, err = store.Search(ctx, tGroup.ID, item.ID, AttachmentSearch{OS: "linux", Architecture: "arm64"})
	require.NoError(t, err)
	require.Empty(t, hits.Items)

	changed, err := store.EditDetails(ctx, tGroup.ID, item.ID, first.ID, AttachmentEdit{ExpectedRevision: &first.Revision, CustomCategoryID: selectedField(category.ID)})
	require.NoError(t, err)
	require.Equal(t, attachment.TypeAttachment, changed.Type)
	require.Equal(t, category.ID, *changed.CustomCategoryID)
	require.Equal(t, first.Path, changed.Path)
	_, err = store.EditDetails(ctx, tGroup.ID, item.ID, first.ID, AttachmentEdit{ExpectedRevision: &first.Revision, Type: selectedField("driver")})
	require.ErrorAs(t, err, new(*AttachmentConflict))
	archived := true
	_, err = store.EditCategory(ctx, tGroup.ID, category.ID, AttachmentCategoryEdit{Archived: &archived, ExpectedRevision: &category.Revision})
	require.NoError(t, err)
	after, err := store.EditDetails(ctx, tGroup.ID, item.ID, first.ID, AttachmentEdit{Description: selectedField("Existing archived category"), ExpectedRevision: &changed.Revision})
	require.NoError(t, err)
	require.Equal(t, category.ID, *after.CustomCategoryID)
	_, err = store.Details(ctx, tGroup.ID, items[1].ID, first.ID)
	require.Error(t, err)
	_, err = store.Details(ctx, uuid.New(), item.ID, first.ID)
	require.Error(t, err)

	opts.Deduplicate = false
	opts.RequestKey, opts.Principal = uuid.NewString(), "test-principal"
	copyRow, copyOutcome, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, opts)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, copyRow.ID)
	require.Equal(t, first.Path, copyRow.Path)
	replayed, replayOutcome, err := store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, opts)
	require.NoError(t, err)
	require.Equal(t, copyRow.ID, replayed.ID)
	require.Equal(t, copyOutcome, replayOutcome)
	require.NoError(t, store.DeleteForEntity(ctx, tGroup.ID, item.ID, copyRow.ID))
	_, _, err = store.Upload(ctx, tGroup.ID, item.ID, input(), attachment.TypeDriver, false, opts)
	require.ErrorIs(t, err, ErrAttachmentReceiptUnavailable)

	_, err = store.ReplaceOrganized(ctx, tGroup.ID, item.ID, first.ID, AttachmentReplacement{ExpectedRevision: &after.Revision,
		Filename: "new.zip"}, bytes.NewReader([]byte("replacement")))
	require.ErrorAs(t, err, new(*AttachmentConflict))
	replaced, err := store.ReplaceOrganized(ctx, tGroup.ID, item.ID, first.ID, AttachmentReplacement{ExpectedRevision: &after.Revision,
		Filename: "new.zip", Decisions: map[string]string{"version": "clear", "targets": "keep"}}, bytes.NewReader([]byte("replacement")))
	require.NoError(t, err)
	require.NotEqual(t, first.ID, replaced.Attachment.ID)
	require.Equal(t, category.ID, *replaced.Attachment.CustomCategoryID)
	require.Equal(t, first.Title, replaced.Attachment.Title)
	require.Equal(t, "new.zip", *replaced.Attachment.Filename)
	require.Equal(t, []string{"version"}, replaced.ClearedFields)
	require.Len(t, replaced.Attachment.Targets, 2)
}
