package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func TestReceiptVectors(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, g, r := t.Context(), e.group.ID, e.repos.Receipts
		h, _, err := r.Upload(ctx, g, e.user.ID, "a.eml", []byte("From: a@example.org\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\n"+uuid.NewString()))
		require.NoError(t, err)
		require.NoError(t, e.client.Receipt.UpdateOneID(h.ID).SetState("parsed").Exec(ctx))
		line, err := e.client.ReceiptLine.Create().SetGroupID(g).SetReceiptID(h.ID).SetDescription("sample").SetPage(1).SetPosition(1).Save(ctx)
		require.NoError(t, err)
		j := ReceiptJob{Group: g, ID: h.ID}
		v := map[uuid.UUID][]byte{line.ID: {1, 2, 3, 4}}
		var fenceErr error
		f := func(context.Context, ent.FenceTx) error { return fenceErr }
		fenceErr = errors.New("disabled")
		require.ErrorIs(t, r.SaveVectors(ctx, j, "key", v, f), fenceErr)
		rows, err := r.Unindexed(ctx, j, "key", 2)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		fenceErr = nil
		require.NoError(t, r.SaveVectors(ctx, j, "key", v, f))
		rows, err = r.Unindexed(ctx, j, "key", 2)
		require.NoError(t, err)
		require.Empty(t, rows)
		rows, err = r.Unindexed(ctx, j, "other", 2)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		other, err := r.SearchLines(ctx, uuid.New())
		require.NoError(t, err)
		require.Empty(t, other)
		require.NoError(t, r.Reparse(ctx, g, h.ID))
		require.Error(t, r.SaveVectors(ctx, j, "other", v, f))
	})
}
