package enrich

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestIdentityKey_ExactOnlyAndCaseInsensitive(t *testing.T) {
	id := Identity{Brand: " Acme ", Model: "X|10", Level: "exact"}
	k, ok := IdentityKey(id)
	require.True(t, ok)
	require.Len(t, k, 64)
	id.Brand = "acme"
	same, _ := IdentityKey(id)
	require.Equal(t, k, same)
	id.Brand = "acme|X"
	id.Model = "10"
	other, _ := IdentityKey(id)
	require.NotEqual(t, k, other)
	id.Level = "family"
	_, ok = IdentityKey(id)
	require.False(t, ok)
	id.Level = "exact"
	id.Model = " "
	_, ok = IdentityKey(id)
	require.False(t, ok)
}

func TestMatchesHistory_AttachmentAdded(t *testing.T) {
	id := uuid.New()
	row := repo.ItemChange{Kind: repo.HistoryAttachmentAdded, RefID: &id}
	var item repo.EntityOut
	require.False(t, MatchesHistory(item, row))
	item.Attachments = []repo.ItemAttachment{{ID: id}}
	require.True(t, MatchesHistory(item, row))
	row.RefID = nil
	require.False(t, MatchesHistory(item, row))
}
