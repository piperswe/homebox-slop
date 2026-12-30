package repo

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func TestReceiptClaimUnits(t *testing.T) {
	for _, tc := range []struct {
		net  int64
		want []int64
	}{{3, []int64{1, 1, 1, 0, 0}}, {1000, []int64{334, 333, 333}}, {1, []int64{1, 0}}} {
		r := ReceiptEvidence{Line: &ent.ReceiptLine{Quantity: float64(len(tc.want)), LineTotal: &tc.net}}
		_, err := r.Allocation(.5)
		require.ErrorIs(t, err, ErrLineClaimed)
		for _, want := range tc.want {
			a, err := r.Allocation(1)
			require.NoError(t, err)
			require.Equal(t, want, a.AmountMinor)
			r.Extra += a.Extra
			r.Taken++
		}
		_, err = r.Allocation(1)
		require.ErrorIs(t, err, ErrLineClaimed)
		r.Extra--
		r.Taken--
		a, err := r.Allocation(1)
		require.NoError(t, err)
		require.Equal(t, tc.want[0], a.AmountMinor)
		r.Line.Quantity = 2.5
		_, err = r.Allocation(1)
		require.ErrorIs(t, err, ErrLineClaimed)
	}
}

func TestReceiptMergeProof(t *testing.T) {
	onBothDialects(t, func(t *testing.T, e testEnv) {
		ctx, g := t.Context(), e.group.ID
		for _, mode := range []string{"skip", "copy", "move"} {
			src, dst := e.item(t, "proof owner"), e.item(t, "target")
			data := []byte("From: a@example.org\r\nDate: Mon, 02 Jan 2006 15:04:05 -0700\r\n\r\n" + uuid.NewString())
			h, _, err := e.repos.Receipts.Upload(ctx, g, e.user.ID, "proof.eml", data)
			require.NoError(t, err)
			line := e.client.ReceiptLine.Create().SetGroupID(g).SetReceiptID(h.ID).SetPosition(1).SetPage(1).SetDescription("cable").SaveX(ctx)
			c := e.client.ReceiptClaim.Create().SetGroupID(g).SetEntityID(src.ID).SetLineID(line.ID).SetQuantity(1).SetAmountMinor(1).SetExtra(0).SaveX(ctx)
			a, _, err := e.repos.Attachments.Upload(ctx, g, src.ID, ItemCreateAttachment{Content: bytes.NewReader(data)}, attachment.TypeReceipt, false, AttachmentUploadOptions{Filename: "proof.eml"})
			require.NoError(t, err)
			e.client.ReceiptAttachment.Create().SetGroupID(g).SetReceiptID(h.ID).SetAttachmentID(a.ID).SaveX(ctx)
			require.ErrorIs(t, e.repos.Attachments.Delete(ctx, g, a.ID), ErrAttachmentReferenced)
			opts := EntityMerge{SourceID: src.ID, TargetID: dst.ID, FieldMode: "skip", AttachmentMode: mode, SourceDisposition: "delete", DryRun: true}
			if mode == "move" {
				keep := opts
				keep.SourceDisposition = "keep"
				_, err = e.repos.Entities.Merge(ctx, g, keep)
				require.ErrorIs(t, err, ErrAttachmentReferenced)
			}
			_, err = e.repos.Entities.Merge(ctx, g, opts)
			require.NoError(t, err)
			_, err = e.client.ReceiptClaim.Get(ctx, c.ID)
			require.NoError(t, err)
			opts.DryRun = false
			_, err = e.repos.Entities.Merge(ctx, g, opts)
			require.NoError(t, err)
			_, err = e.client.ReceiptClaim.Get(ctx, c.ID)
			require.True(t, ent.IsNotFound(err))
		}
	})
}
