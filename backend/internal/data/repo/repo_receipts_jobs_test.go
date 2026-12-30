package repo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func TestReceiptParseLease(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, g, r := t.Context(), e.group.ID, e.repos.Receipts
		h, _, err := r.Upload(ctx, g, e.user.ID, "x.eml", []byte("From: a@example.org\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\n"+uuid.NewString()))
		require.NoError(t, err)
		for i := range 3 {
			j, ok, err := r.ClaimForParse(ctx, g, h.ID, time.Now(), time.Minute)
			require.NoError(t, err)
			require.True(t, ok)
			_, ok, err = r.ClaimForParse(ctx, g, h.ID, time.Now(), time.Minute)
			require.NoError(t, err)
			require.False(t, ok)
			require.NoError(t, r.FailParse(ctx, j, nil, false))
			require.Error(t, r.FailParse(ctx, j, nil, false))
			out, err := r.Get(ctx, g, h.ID)
			require.NoError(t, err)
			require.Equal(t, i == 2, out.State == "failed")
		}
		require.NoError(t, r.Reparse(ctx, g, h.ID))
		j, ok, err := r.ClaimForParse(ctx, g, h.ID, time.Now().Add(-time.Hour), time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		require.Error(t, r.FailParse(ctx, j, nil, false))
		require.NoError(t, r.ReapParses(ctx, time.Now()))
		j, ok, err = r.ClaimForParse(ctx, g, h.ID, time.Now(), time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, r.Reparse(ctx, g, h.ID))
		require.Error(t, r.SaveParsed(ctx, j, nil, ReceiptParsedFields{}, nil))
		revoked := errors.New("revoked")
		f := func(context.Context, ent.FenceTx) error { return revoked }
		for i := range 4 {
			j, ok, err = r.ClaimForParse(ctx, g, h.ID, time.Now(), time.Minute)
			require.NoError(t, err)
			require.True(t, ok)
			if i%2 == 0 {
				require.ErrorIs(t, r.SaveParsed(ctx, j, f, ReceiptParsedFields{}, nil), revoked)
			} else {
				require.NoError(t, r.FailParse(ctx, j, f, false))
			}
		}
		j, ok, err = r.ClaimForParse(ctx, g, h.ID, time.Now(), time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, r.SaveParsed(ctx, j, nil, ReceiptParsedFields{Kind: "invoice", Currency: "USD", CurrencyExponent: 2}, []ReceiptLineCreate{{Position: 1, Quantity: 1, Page: 1, Description: "item"}}))
		out, err := r.Get(ctx, g, h.ID)
		require.NoError(t, err)
		require.Len(t, out.Lines, 1)
		require.Equal(t, "parsed", out.State)
	})
}
