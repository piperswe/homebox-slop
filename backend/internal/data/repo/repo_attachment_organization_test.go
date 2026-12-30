package repo

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentuploadreceipt"
	"gocloud.dev/blob"
)

const attachmentFixtureWindows = "windows"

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
				{Platform: "pc", OS: attachmentFixtureWindows, OSVersion: "11", Architecture: "x64"},
				{Platform: "pc", OS: attachmentFixtureWindows, OSVersion: "11", Architecture: "arm64"},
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

	hits, err := store.Search(ctx, tGroup.ID, item.ID, AttachmentSearch{Category: "driver", OS: attachmentFixtureWindows, Architecture: "aarch64", Vendor: "example"})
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

func TestAttachmentOrganizationCopies(t *testing.T) {
	ctx := context.Background()
	items := useEntities(t, 2)
	source, destination := items[0], items[1]
	store := tRepos.Attachments
	opts := AttachmentUploadOptions{
		Filename: "driver.zip",
		Edit: AttachmentEdit{
			Title:   selectedField("Driver package"),
			Version: selectedField("01.02b"),
			Targets: selectedField([]attachmentcatalog.Target{{OS: attachmentFixtureWindows, Architecture: "arm64"}}),
		},
	}
	upload := func(entityID uuid.UUID, options AttachmentUploadOptions) *ent.Attachment {
		t.Helper()
		row, _, err := store.Upload(ctx, tGroup.ID, entityID,
			ItemCreateAttachment{Content: bytes.NewReader([]byte("shared driver bytes"))},
			attachment.TypeDriver, false, options)
		require.NoError(t, err)
		return row
	}
	exact := upload(source.ID, opts)
	destinationCopy := upload(destination.ID, opts)
	other := opts
	other.Edit.Title = selectedField("Alternate driver title")
	distinct := upload(source.ID, other)
	require.Equal(t, exact.Path, distinct.Path)
	_, err := store.CreateOrganizedLink(ctx, tGroup.ID, source.ID, "https://example.org/manual", "Vendor documentation",
		MimeTypeLinkURL, attachment.TypeManual, AttachmentEdit{})
	require.NoError(t, err)
	options := EntityMerge{SourceID: source.ID, TargetID: destination.ID, DryRun: true, AttachmentMode: "move", SourceDisposition: "keep"}
	preview, err := tRepos.Entities.Merge(ctx, tGroup.ID, options)
	require.NoError(t, err)
	require.Contains(t, preview.Preview.AttachmentDecisions, MergeAttachmentDecision{
		SourceID: exact.ID, MatchedID: &destinationCopy.ID, Decision: "collapse",
	})
	require.Contains(t, preview.Preview.AttachmentDecisions, MergeAttachmentDecision{
		SourceID: distinct.ID, Decision: "copy", SharedPathDifferentMetadata: true,
	})
	options.DryRun = false
	moved, err := tRepos.Entities.Merge(ctx, tGroup.ID, options)
	require.NoError(t, err)
	require.Equal(t, 2, moved.CopiedAttachments)
	duplicated, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, destination.ID, DuplicateOptions{CopyAttachments: true})
	require.NoError(t, err)
	require.Len(t, duplicated.Attachments, 3)
	for _, copied := range duplicated.Attachments {
		if IsExternalAttachment(copied.MimeType) {
			require.Equal(t, "https://example.org/manual", copied.Path)
			continue
		}
		details, err := store.Details(ctx, tGroup.ID, duplicated.ID, copied.ID)
		require.NoError(t, err)
		require.Equal(t, "01.02b", details.Version)
		require.Equal(t, opts.Filename, *details.Filename)
		require.Len(t, details.Targets, 1)
		require.Equal(t, "arm64", details.Targets[0].Architecture)
		bucket, err := blob.OpenBucket(ctx, store.GetConnString())
		require.NoError(t, err)
		content, err := bucket.ReadAll(ctx, store.GetFullPath(copied.Path))
		require.NoError(t, bucket.Close())
		require.NoError(t, err)
		require.Equal(t, "shared driver bytes", string(content))
	}
}

func TestAttachmentUploadReceiptExpiryAndWipe(t *testing.T) {
	ctx := context.Background()
	group, err := tRepos.Groups.GroupCreate(ctx, "Isolated attachment receipt tests", tUser.ID)
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, group.ID, EntityCreate{Name: "Receipt test item", Quantity: 1})
	require.NoError(t, err)
	store := tRepos.Attachments
	options := AttachmentUploadOptions{Filename: "original.txt", Principal: tUser.ID.String(), RequestKey: uuid.NewString()}
	upload := func(content string) uuid.UUID {
		t.Helper()
		row, _, err := store.Upload(ctx, group.ID, item.ID, ItemCreateAttachment{Content: bytes.NewBufferString(content)}, attachment.TypeAttachment, false, options)
		require.NoError(t, err)
		return row.ID
	}
	initial := upload("initial bytes")
	_, err = store.db.Sql().ExecContext(ctx, "UPDATE attachment_upload_receipts SET expires_at = ? WHERE group_id = ?", time.Now().Add(-time.Hour), group.ID)
	require.NoError(t, err)
	updated := upload("new bytes")
	require.NotEqual(t, initial, updated)
	require.Equal(t, updated, upload("new bytes"))
	query := store.db.AttachmentUploadReceipt.Query().Where(attachmentuploadreceipt.GroupID(group.ID))
	count, err := query.Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	_, err = tRepos.Entities.WipeInventory(ctx, group.ID, false, false, false)
	require.NoError(t, err)
	count, err = query.Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestAttachmentDeduplicationRetriesUnreadableLegacyOriginal(t *testing.T) {
	ctx := context.Background()
	item := useEntities(t, 1)[0]
	store := tRepos.Attachments
	options := AttachmentUploadOptions{Filename: "legacy.txt"}
	original, _, err := store.Upload(ctx, tGroup.ID, item.ID,
		ItemCreateAttachment{Content: bytes.NewBufferString("old!")}, attachment.TypeAttachment, false, options)
	require.NoError(t, err)
	require.NoError(t, store.db.Attachment.UpdateOneID(original.ID).ClearSha256().Exec(FixtureCtx(ctx)))
	bucket, err := blob.OpenBucket(ctx, store.GetConnString())
	require.NoError(t, err)
	require.NoError(t, bucket.Delete(ctx, store.GetFullPath(original.Path)))
	require.NoError(t, bucket.Close())
	options.Deduplicate = true
	_, _, err = store.Upload(ctx, tGroup.ID, item.ID,
		ItemCreateAttachment{Content: bytes.NewBufferString("new!")}, attachment.TypeAttachment, false, options)
	require.ErrorIs(t, err, ErrAttachmentRetry)
}

func TestAttachmentPrimaryChangesInvalidateOnlyChangedRevisions(t *testing.T) {
	ctx := context.Background()
	item := useEntities(t, 1)[0]
	store := tRepos.Attachments
	upload := func(name string) *ent.Attachment {
		t.Helper()
		row, _, err := store.Upload(ctx, tGroup.ID, item.ID,
			ItemCreateAttachment{Content: bytes.NewBufferString(name)}, attachment.TypePhoto, false,
			AttachmentUploadOptions{Filename: name + ".png"})
		require.NoError(t, err)
		return row
	}
	first := upload("first")
	require.Equal(t, 1, first.Revision)
	demote := false
	sole, err := store.EditDetails(ctx, tGroup.ID, item.ID, first.ID,
		AttachmentEdit{Primary: &demote, ExpectedRevision: &first.Revision})
	require.NoError(t, err)
	require.True(t, sole.Primary)
	require.Equal(t, first.Revision, sole.Revision)
	second, third := upload("second"), upload("third")
	require.Equal(t, 1, second.Revision)
	require.Equal(t, 1, third.Revision)
	require.True(t, first.Primary)
	preferred := true
	promoted, err := store.EditDetails(ctx, tGroup.ID, item.ID, second.ID,
		AttachmentEdit{Primary: &preferred, ExpectedRevision: &second.Revision})
	require.NoError(t, err)
	require.True(t, promoted.Primary)
	require.Equal(t, second.Revision+1, promoted.Revision)

	_, err = store.UpdateLegacyMetadata(ctx, tGroup.ID, item.ID, ItemAttachmentUpdate{
		ID: first.ID, Type: attachment.TypePhoto.String(), Title: "Stale rename",
		Primary: true, ExpectedRevision: &first.Revision,
	})
	var conflict *AttachmentConflict
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, first.ID, conflict.ID)
	require.Equal(t, first.Revision+1, conflict.Revision)

	demoted, err := store.GetForEntity(ctx, tGroup.ID, item.ID, first.ID)
	require.NoError(t, err)
	require.False(t, demoted.Primary)
	require.Equal(t, first.Title, demoted.Title)
	current, err := store.GetForEntity(ctx, tGroup.ID, item.ID, second.ID)
	require.NoError(t, err)
	require.True(t, current.Primary)
	require.Equal(t, promoted.Revision, current.Revision)
	unchanged, err := store.GetForEntity(ctx, tGroup.ID, item.ID, third.ID)
	require.NoError(t, err)
	require.False(t, unchanged.Primary)
	require.Equal(t, third.Revision, unchanged.Revision)

	require.NoError(t, store.DeleteForEntity(ctx, tGroup.ID, item.ID, second.ID))
	fallback, err := store.GetForEntity(ctx, tGroup.ID, item.ID, first.ID)
	require.NoError(t, err)
	require.True(t, fallback.Primary)
	require.Equal(t, demoted.Revision+1, fallback.Revision)
	unchanged, err = store.GetForEntity(ctx, tGroup.ID, item.ID, third.ID)
	require.NoError(t, err)
	require.Equal(t, third.Revision, unchanged.Revision)
}

func TestAttachmentPrimaryInitialRevisionForReclassificationAndLinks(t *testing.T) {
	ctx := context.Background()
	items := useEntities(t, 2)
	store := tRepos.Attachments
	document, _, err := store.Upload(ctx, tGroup.ID, items[0].ID,
		ItemCreateAttachment{Content: bytes.NewBufferString("fixture")}, attachment.TypeAttachment, false,
		AttachmentUploadOptions{Filename: "fixture.png"})
	require.NoError(t, err)
	converted, err := store.EditDetails(ctx, tGroup.ID, items[0].ID, document.ID,
		AttachmentEdit{Type: selectedField(attachment.TypePhoto.String()), ExpectedRevision: &document.Revision})
	require.NoError(t, err)
	require.True(t, converted.Primary)
	require.Equal(t, document.Revision+1, converted.Revision)
	link, err := store.CreateOrganizedLink(ctx, tGroup.ID, items[1].ID, "https://example.org/photo.png",
		"Photo link", MimeTypeLinkURL, attachment.TypePhoto, AttachmentEdit{})
	require.NoError(t, err)
	require.True(t, link.Primary)
	require.Equal(t, 1, link.Revision)
}

func TestAttachmentReplacementIgnoresUnusableLegacyFilename(t *testing.T) {
	ctx := context.Background()
	item := useEntities(t, 1)[0]
	store := tRepos.Attachments
	row, _, err := store.Upload(ctx, tGroup.ID, item.ID, ItemCreateAttachment{Content: bytes.NewBufferString("original")},
		attachment.TypeAttachment, false, AttachmentUploadOptions{Filename: "fixture.txt"})
	require.NoError(t, err)
	require.NoError(t, store.db.Attachment.UpdateOneID(row.ID).ClearFilename().SetLegacyFilename("..").Exec(FixtureCtx(ctx)))
	details, err := store.Details(ctx, tGroup.ID, item.ID, row.ID)
	require.NoError(t, err)
	require.Nil(t, details.LegacyFilename)
	replaced, err := store.ReplaceOrganized(ctx, tGroup.ID, item.ID, row.ID,
		AttachmentReplacement{ExpectedRevision: &row.Revision}, bytes.NewBufferString("replacement"))
	require.NoError(t, err)
	require.Nil(t, replaced.Attachment.LegacyFilename)
}
