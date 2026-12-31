package services

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/receiptattachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestReceiptArchive_RoundTrip(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("TEST_POSTGRES_URL"), 0)
			sc, item := usageFixture(t, f)
			var b bytes.Buffer
			require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
			r, _, err := f.repos.Receipts.Upload(sc, sc.GID, sc.UID, "first.png", b.Bytes())
			require.NoError(t, err)
			require.NoError(t, f.client.Receipt.UpdateOneID(r.ID).SetMerchant("PRIVATE").SetState("parsed").Exec(sc))
			_, _, err = f.repos.Receipts.Upload(sc, sc.GID, sc.UID, "second.png", append(b.Bytes(), 1))
			require.NoError(t, err)
			typ, err := f.repos.EntityTypes.GetDefault(sc, sc.GID, false)
			require.NoError(t, err)
			other, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: "Second", Quantity: 1, EntityTypeID: typ.ID})
			require.NoError(t, err)
			for _, i := range []repo.EntityOut{item, other} {
				a, _, err := f.repos.Attachments.Upload(sc, sc.GID, i.ID, repo.ItemCreateAttachment{Title: "Proof", Content: bytes.NewReader(b.Bytes())}, attachment.TypeReceipt, false, repo.AttachmentUploadOptions{Filename: "proof.png"})
				require.NoError(t, err)
				if i.ID == item.ID {
					require.NoError(t, f.client.Attachment.UpdateOne(a).ClearSha256().Exec(sc))
				}
				require.NoError(t, f.client.ReceiptAttachment.Create().SetGroupID(sc.GID).SetReceiptID(r.ID).SetAttachmentID(a.ID).Exec(sc))
			}
			raw := exportReminderFixture(t, f, sc)
			blobs := 0
			crafted := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
				require.False(t, strings.HasPrefix(name, attachmentsDir))
				if strings.HasPrefix(name, "receipts/") {
					blobs++
				}
				if name != "receipts.json" {
					return data
				}
				require.NotContains(t, string(data), "PRIVATE")
				var rows []map[string]any
				require.NoError(t, json.Unmarshal(data, &rows))
				for _, row := range rows {
					row["state"] = "parsed"
					row["merchant"] = "fake"
					row["filename"] = "4111111111111111.png"
					row[receiptMIME] = "text/html"
				}
				data, err := json.Marshal(rows)
				require.NoError(t, err)
				return data
			})
			require.Equal(t, 2, blobs)
			dest := historyArchiveDestination(t, f, sc, "Restored")
			job := importReminderFixture(t, f, dest, crafted)
			require.Equal(t, "completed", job.Status, job.Error)
			rows, err := f.client.Receipt.Query().Where(receipt.GroupID(dest.GID)).All(sc)
			require.NoError(t, err)
			require.Len(t, rows, 2)
			for _, h := range rows {
				require.Equal(t, "uploaded", h.State)
				require.Empty(t, h.Merchant)
				require.Nil(t, h.UploadedBy)
				require.NotEqual(t, r.ID, h.ID)
				require.Equal(t, "[removed].png", h.Filename)
				require.Equal(t, "image/png", h.MimeType)
				data, _, err := f.repos.Receipts.Original(sc, dest.GID, h.ID)
				require.NoError(t, err)
				require.True(t, bytes.HasPrefix(data, b.Bytes()))
			}
			links, err := f.client.ReceiptAttachment.Query().Where(receiptattachment.GroupID(dest.GID)).WithAttachment().WithReceipt().All(sc)
			require.NoError(t, err)
			require.Len(t, links, 2)
			for _, link := range links {
				require.Equal(t, link.Edges.Receipt.StoragePath, link.Edges.Attachment.Path)
			}
			bad := rewriteGarageArchive(t, raw, func(name string, data []byte) []byte {
				if strings.HasPrefix(name, "receipts/") {
					data[0]++
				}
				return data
			})
			job = importReminderFixture(t, f, historyArchiveDestination(t, f, sc, "Invalid"), bad)
			require.NotEqual(t, "completed", job.Status)
		})
	}
}

func TestReceiptArchiveBeforeDirectory(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 20261231000055)
	sc, _ := usageFixture(t, f)
	raw := rewriteGarageArchive(t, exportReminderFixture(t, f, sc), func(name string, data []byte) []byte {
		switch name {
		case receiptTable + ".json", receiptLinks + ".json":
			return nil
		case manifestFile:
			var mf Manifest
			require.NoError(t, json.Unmarshal(data, &mf))
			mf.SchemaVersion = itemHistoryArchiveVersion
			delete(mf.Counts, receiptTable)
			delete(mf.Counts, receiptLinks)
			out, err := json.Marshal(mf)
			require.NoError(t, err)
			return out
		}
		return data
	})
	job := importReminderFixture(t, f, historyArchiveDestination(t, f, sc, "Before receipts"), raw)
	require.Equal(t, "completed", job.Status, job.Error)
}

func TestReceiptArchiveRejectsUnsafeOriginals(t *testing.T) {
	for _, data := range [][]byte{[]byte("MZ executable"), make([]byte, 30<<20)} {
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, err := z.Create(receiptDir + digest)
		require.NoError(t, err)
		_, err = w.Write(data)
		require.NoError(t, err)
		require.NoError(t, z.Close())
		zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		require.NoError(t, err)
		row := map[string]any{"filename": "bill.png", "size": json.Number(strconv.Itoa(len(data))), "sha256": digest, receiptMIME: "image/png"}
		_, err = readReceiptEntry(t.Context(), newImportReadBudget(32<<20), zr.File[0], row)
		require.ErrorIs(t, err, errReceiptArchive)
	}
}

func TestReceiptArchiveHistorySource(t *testing.T) {
	old, id := uuid.NewString(), uuid.NewString()
	for _, known := range []bool{false, true} {
		row := map[string]any{"source": `{"kind":"held_item","receiptId":"` + old + `"}`}
		ids := archiveRowIDs{}
		if known {
			ids[receiptTable] = map[string]string{old: id}
		}
		remapReceiptSource(row, ids)
		require.NotContains(t, row["source"], old)
		if known {
			require.Contains(t, row["source"], id)
		} else {
			require.NotContains(t, row["source"], "receiptId")
		}
	}
}
