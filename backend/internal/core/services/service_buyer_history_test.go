package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBuyerFilePathWithMediaTypeParameters(t *testing.T) {
	id := uuid.New()
	ids := []uuid.UUID{id}
	require.Equal(t, "attachments/file-01.txt", buyerFilePath(ids, id, "text/plain; charset=utf-8"))
	require.Equal(t, "attachments/file-01.bin", buyerFilePath(ids, id, "application/octet-stream"))
	require.Equal(t, "attachments/file-01.bin", buyerFilePath(ids, id, "text/plain; invalid"))
}
