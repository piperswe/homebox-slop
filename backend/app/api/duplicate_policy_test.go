package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"gocloud.dev/blob"
)

const (
	testDuplicateAttachmentEncoding = "base64"
	testDuplicateEncodingKey        = "encoding"
)

func TestCreationPathsRespectAssetNumberingPolicy(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "disabled"
		if enabled {
			name = "enabled"
		}
		t.Run(name, func(t *testing.T) {
			o := newContactOwner(t)
			ctx := context.Background()
			o.a.services = services.New(o.a.repos, services.WithAutoIncrementAssetID(enabled))
			o.r = chi.NewMux()
			o.a.mountRoutes(o.r, errchain.New(mid.Errors(zerolog.Nop())), o.a.repos)
			room := o.location("Numbering fixture room", uuid.Nil)
			source := o.create("items_create", map[string]any{"name": "Numbering fixture item", keyParentID: room, testEnergyQuantity: 2})
			tmpl, err := o.a.repos.EntityTemplates.Create(ctx, o.gid, repo.EntityTemplateCreate{Name: "Numbering fixture template"})
			require.NoError(t, err)
			payload, err := json.Marshal(map[string]any{"name": "From fixture template", keyParentID: room})
			require.NoError(t, err)
			rec := garageRequest(o, o.token, http.MethodPost, "/templates/"+tmpl.ID.String()+"/create-item", "application/json", bytes.NewReader(payload))
			require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
			var fromTemplate repo.EntityOut
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fromTemplate))
			duplicate := o.create("items_duplicate", map[string]any{"id": source})
			var split struct {
				Created repo.EntityOut `json:"splitRecord"`
			}
			require.NoError(t, json.Unmarshal([]byte(o.ok("items_split", map[string]any{"id": source, testMCPSplitQty: 1})), &split))
			require.NotEqual(t, uuid.Nil, split.Created.ID)
			ids := []repo.AssetID{o.entity(room).AssetID, o.entity(source).AssetID, o.entity(fromTemplate.ID).AssetID, o.entity(duplicate).AssetID, o.entity(split.Created.ID).AssetID}
			if enabled {
				seen := map[repo.AssetID]bool{}
				for _, id := range ids {
					require.Positive(t, id)
					require.False(t, seen[id])
					seen[id] = true
				}
			} else {
				for _, id := range ids {
					require.True(t, id.Nil(), "numbering disabled should leave the asset ID unset")
				}
			}
		})
	}
}

func TestDuplicateRetainsIndependentThumbnailAndWarrantyReminder(t *testing.T) {
	o := newMCPOwner(t)
	ctx := context.Background()
	source := o.item("Duplicate fixture item", uuid.Nil)
	update, err := o.entity(source).AsUpdate()
	require.NoError(t, err)
	update.NotifyWarrantyExpiration = true
	_, err = o.a.repos.Entities.UpdateByGroup(ctx, o.gid, update)
	require.NoError(t, err)
	photo, err := o.a.repos.Attachments.Create(ctx, source, repo.ItemCreateAttachment{
		Title: "Photo fixture", Content: strings.NewReader("synthetic photo"),
	}, attachment.TypePhoto, true)
	require.NoError(t, err)
	thumbnailPath := o.gid.String() + "/documents/" + uuid.NewString() + ".webp"
	bucket, err := blob.OpenBucket(ctx, o.a.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	require.NoError(t, bucket.WriteAll(ctx, o.a.repos.Attachments.GetFullPath(thumbnailPath), []byte("synthetic thumbnail"), nil))
	thumb, err := o.a.db.Attachment.Create().SetType(attachment.TypeThumbnail).SetMimeType("image/webp").SetPath(thumbnailPath).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	require.NoError(t, o.a.db.Attachment.UpdateOneID(photo.ID).SetThumbnailID(thumb.ID).Exec(repo.FixtureCtx(ctx)))
	copyID := o.create("items_duplicate", map[string]any{"id": source, "copyAttachments": true})
	copied := o.entity(copyID)
	require.True(t, copied.NotifyWarrantyExpiration)
	require.Len(t, copied.Attachments, 1)
	require.NotNil(t, copied.ThumbnailId)
	require.NotEqual(t, thumb.ID, *copied.ThumbnailId)
	require.Contains(t, o.ok("attachments_get", map[string]any{"id": copied.Attachments[0].ID, "itemId": copyID, "mode": testAttachmentThumbnail, testDuplicateEncodingKey: testDuplicateAttachmentEncoding}), "c3ludGhldGljIHRodW1ibmFpbA==")
}
