package services

import (
	"context"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEntityService_AddAttachment(t *testing.T) {
	temp := os.TempDir()

	svc := &EntityService{
		repo:     tRepos,
		filepath: temp,
	}

	loc, err := tRepos.Entities.CreateContainer(context.Background(), tGroup.ID, repo.EntityCreate{
		Name: "test",
	})
	require.NoError(t, err)
	assert.NotNil(t, loc)
	t.Cleanup(func() { require.NoError(t, tRepos.Entities.Delete(context.Background(), loc.ID)) })

	itmC := repo.EntityCreate{
		Name:        fk.Str(10),
		Description: fk.Str(10),
		ParentID:    loc.ID,
	}

	itm, err := svc.repo.Entities.Create(context.Background(), tGroup.ID, itmC)
	require.NoError(t, err)
	assert.NotNil(t, itm)
	t.Cleanup(func() {
		err := svc.repo.Entities.Delete(context.Background(), itm.ID)
		require.NoError(t, err)
	})

	contents := fk.Str(1000)
	reader := strings.NewReader(contents)

	// Setup
	afterAttachment, err := svc.AttachmentAdd(tCtx, itm.ID, "testfile.txt", "attachment", false, reader)
	require.NoError(t, err)
	assert.NotNil(t, afterAttachment)

	// Check that the file exists
	storedPath := afterAttachment.Attachments[0].Path

	// path should now be relative: {group}/{documents}
	assert.Equal(t, path.Join(tGroup.ID.String(), "documents"), path.Dir(storedPath))

	// Check that the file contents are correct
	bts, err := os.ReadFile(path.Join(os.TempDir(), storedPath))
	require.NoError(t, err)
	assert.Equal(t, contents, string(bts))
}

func TestEntityService_AddAttachment_InvalidStorage(t *testing.T) {
	// Create a service with an invalid storage path to simulate the issue
	svc := &EntityService{
		repo:     tRepos,
		filepath: "/nonexistent/path/that/should/not/exist",
	}

	// Create a temporary repo with invalid storage config
	invalidRepos := repo.New(tClient, tbus, config.Storage{
		PrefixPath: "/",
		ConnString: "file:///nonexistent/directory/that/does/not/exist",
	}, "mem://{{ .Topic }}", config.Thumbnail{
		Enabled: false,
		Width:   0,
		Height:  0,
	}, nil)

	svc.repo = invalidRepos

	loc, err := invalidRepos.Entities.CreateContainer(context.Background(), tGroup.ID, repo.EntityCreate{
		Name: "test-invalid",
	})
	require.NoError(t, err)
	assert.NotNil(t, loc)
	t.Cleanup(func() { require.NoError(t, invalidRepos.Entities.Delete(context.Background(), loc.ID)) })

	itmC := repo.EntityCreate{
		Name:        fk.Str(10),
		Description: fk.Str(10),
		ParentID:    loc.ID,
	}

	itm, err := invalidRepos.Entities.Create(context.Background(), tGroup.ID, itmC)
	require.NoError(t, err)
	assert.NotNil(t, itm)
	t.Cleanup(func() {
		err := invalidRepos.Entities.Delete(context.Background(), itm.ID)
		require.NoError(t, err)
	})

	contents := fk.Str(1000)
	reader := strings.NewReader(contents)

	// Attempt to add attachment with invalid storage - should return an error
	_, err = svc.AttachmentAdd(tCtx, itm.ID, "testfile.txt", "attachment", false, reader)

	// This should return an error now (after the fix)
	assert.Error(t, err, "AttachmentAdd should return an error when storage is invalid")
}

func TestEntityServiceAttachmentMutationRejectsUnrelatedItem(t *testing.T) {
	svc := &EntityService{repo: tRepos}
	ctx := context.Background()
	loc, err := tRepos.Entities.CreateContainer(ctx, tGroup.ID, repo.EntityCreate{Name: "Attachment owner location"})
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, tGroup.ID, repo.EntityCreate{Name: "Attachment owner", ParentID: loc.ID})
	require.NoError(t, err)
	unrelated, err := tRepos.Entities.Create(ctx, tGroup.ID, repo.EntityCreate{Name: "Unrelated item", ParentID: loc.ID})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, tRepos.Entities.Delete(ctx, item.ID))
		require.NoError(t, tRepos.Entities.Delete(ctx, unrelated.ID))
		require.NoError(t, tRepos.Entities.Delete(ctx, loc.ID))
	})
	out, err := svc.AttachmentAdd(tCtx, item.ID, "manual.txt", "manual", false, strings.NewReader("manual"))
	require.NoError(t, err)
	require.Len(t, out.Attachments, 1)
	att := out.Attachments[0]
	update := &repo.ItemAttachmentUpdate{ID: att.ID, Type: "receipt", Title: "Edited"}
	_, err = svc.AttachmentUpdate(tCtx, tGroup.ID, unrelated.ID, update)
	require.True(t, ent.IsNotFound(err))
	require.True(t, ent.IsNotFound(svc.AttachmentDeleteForEntity(ctx, tGroup.ID, unrelated.ID, att.ID)))

	unmodified, err := tRepos.Attachments.GetForEntity(ctx, tGroup.ID, item.ID, att.ID)
	require.NoError(t, err)
	assert.Equal(t, "manual", unmodified.Type.String())
	assert.Equal(t, "manual.txt", unmodified.Title)
	edited, err := svc.AttachmentUpdate(tCtx, tGroup.ID, item.ID, update)
	require.NoError(t, err)
	require.Len(t, edited.Attachments, 1)
	assert.Equal(t, "receipt", edited.Attachments[0].Type)
	assert.Equal(t, "Edited", edited.Attachments[0].Title)
	require.NoError(t, svc.AttachmentDeleteForEntity(ctx, tGroup.ID, item.ID, att.ID))
}
