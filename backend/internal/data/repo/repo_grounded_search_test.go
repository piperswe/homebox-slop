package repo

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
)

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestAttachmentRepoPublishesAttachmentMutationWithExactGID(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	bus := eventbus.New()
	events := make(chan uuid.UUID, 8)
	bus.Subscribe(eventbus.EventAttachmentMutation, func(data any) {
		events <- data.(eventbus.GroupMutationEvent).GID
	})
	busDone := make(chan struct{})
	go func() {
		defer close(busDone)
		_ = bus.Run(ctx)
	}()
	defer func() {
		cancel()
		<-busDone
	}()

	waitEvent := func(op string) uuid.UUID {
		t.Helper()
		select {
		case gid := <-events:
			return gid
		case <-time.After(2 * time.Second):
			t.Fatalf("expected EventAttachmentMutation for %s", op)
			return uuid.Nil
		}
	}

	attRepo := &AttachmentRepo{
		db:        tRepos.Attachments.db,
		storage:   tRepos.Attachments.storage,
		thumbnail: tRepos.Attachments.thumbnail,
		bus:       bus,
	}

	entRow := useEntities(t, 1)[0]
	imgBytes := testPNGBytes(t)

	// Create passes uuid.Nil as gid internally; event MUST still carry tGroup.ID.
	created, err := attRepo.Create(ctx, entRow.ID, ItemCreateAttachment{
		Title:   "photo.png",
		Content: bytes.NewReader(imgBytes),
	}, attachment.TypePhoto, true)
	require.NoError(t, err)
	require.Equal(t, tGroup.ID, waitEvent("Create"))

	// CreateThumbnail changes the grounded cache key path.
	require.NoError(t, attRepo.CreateThumbnail(ctx, tGroup.ID, created.ID, created.Title, created.Path))
	require.Equal(t, tGroup.ID, waitEvent("CreateThumbnail"))

	// UpdateMetadata (rename / type / primary).
	newTitle := "renamed.png"
	_, err = attRepo.UpdateMetadata(ctx, tGroup.ID, entRow.ID, created.ID, &newTitle, nil, nil)
	require.NoError(t, err)
	require.Equal(t, tGroup.ID, waitEvent("UpdateMetadata"))

	// DeleteForEntity.
	require.NoError(t, attRepo.DeleteForEntity(ctx, tGroup.ID, entRow.ID, created.ID))
	require.Equal(t, tGroup.ID, waitEvent("DeleteForEntity"))
}

func TestDecisionPhotos(t *testing.T) {
	ctx := t.Context()
	item := useEntities(t, 1)[0]
	for i := 0; i < 4; i++ {
		_, err := tRepos.Attachments.Create(ctx, item.ID, ItemCreateAttachment{Title: "view.png", Content: bytes.NewReader(testPNGBytes(t))}, attachment.TypePhoto, i == 3)
		require.NoError(t, err)
	}
	for _, vision := range []bool{true, false} {
		_, err := tRepos.Entities.DecisionPhotos(ctx, uuid.New(), item.ID, vision)
		require.Error(t, err)
		photos, err := tRepos.Entities.DecisionPhotos(ctx, tGroup.ID, item.ID, vision)
		require.NoError(t, err)
		if vision {
			require.Len(t, photos, 3)
		} else {
			require.Empty(t, photos)
		}
	}
}
