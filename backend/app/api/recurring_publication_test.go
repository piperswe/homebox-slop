package main

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gocloud.dev/pubsub"
)

func TestRequiredPublicationID(t *testing.T) {
	for _, val := range []string{"", "invalid", uuid.Nil.String()} {
		_, err := requiredPublicationID(&pubsub.Message{Metadata: map[string]string{"id": val}}, "id")
		require.Error(t, err)
	}
	_, err := requiredPublicationID(nil, "id")
	require.Error(t, err)
	id := uuid.New()
	got, err := requiredPublicationID(&pubsub.Message{Metadata: map[string]string{"id": id.String()}}, "id")
	require.NoError(t, err)
	assert.Equal(t, id, got)
}

func TestMalformedThumbnailPublicationDoesNotCreateThumbnail(t *testing.T) {
	ctx := context.Background()
	gid, aid := uuid.New(), uuid.New()
	calls := 0
	create := func(_ context.Context, groupID, attachmentID uuid.UUID, title, path string) error {
		calls++
		assert.Equal(t, gid, groupID)
		assert.Equal(t, aid, attachmentID)
		assert.Equal(t, "test", title)
		assert.Equal(t, "path", path)
		return nil
	}
	for _, msg := range []*pubsub.Message{
		nil,
		{Metadata: map[string]string{"group_id": "bad", "attachment_id": aid.String()}},
		{Metadata: map[string]string{"group_id": gid.String(), "attachment_id": "bad"}},
		{Metadata: map[string]string{"group_id": gid.String(), "attachment_id": uuid.Nil.String()}},
	} {
		handleThumbnailPublication(ctx, msg, create)
	}
	assert.Zero(t, calls)
	handleThumbnailPublication(ctx, &pubsub.Message{Metadata: map[string]string{
		"group_id": gid.String(), "attachment_id": aid.String(), serviceTestTitleKey: "test", "path": "path",
	}}, create)
	assert.Equal(t, 1, calls)
}
