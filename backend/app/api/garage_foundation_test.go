package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// A real price-bearing record first ships with structured visits. The fixture
// uses the same restrictive currency reference through the owner REST route.
func TestGarageOwnerCurrencyProtection(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	_, err := o.a.db.Sql().ExecContext(ctx, "CREATE TABLE garage_fixture_price (gid uuid NOT NULL, currency text NOT NULL, FOREIGN KEY(gid, currency) REFERENCES groups(id, currency) ON UPDATE RESTRICT)")
	require.NoError(t, err)
	_, err = o.a.db.Sql().ExecContext(ctx, "INSERT INTO garage_fixture_price VALUES (?, 'usd')", o.gid.String())
	require.NoError(t, err)

	request := httptest.NewRequest(http.MethodPut, "/api/v1/groups", strings.NewReader(`{"name":"Renamed","currency":"EUR"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+o.token)
	response := httptest.NewRecorder()
	o.r.ServeHTTP(response, request)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "currency cannot change")

	g, err := o.a.repos.Groups.GroupByID(ctx, o.gid)
	require.NoError(t, err)
	require.Equal(t, "USD", g.Currency)
	require.NotEqual(t, "Renamed", g.Name)

	o.ok("group_update", map[string]any{"name": "MCP name only"})
	g, err = o.a.repos.Groups.GroupByID(ctx, o.gid)
	require.NoError(t, err)
	require.Equal(t, "MCP name only", g.Name)
	require.Equal(t, "USD", g.Currency)
}

func garageRequest(o *mcpOwner, token, method, path, contentType string, body io.Reader) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/api/v1"+path, body)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	o.r.ServeHTTP(response, request)
	return response
}

func garageTrackedItem(t *testing.T, o *mcpOwner) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	item, err := o.a.repos.Entities.Create(ctx, o.gid, repo.EntityCreate{Name: "Tracked", ImportRef: "tracked", Quantity: 1})
	require.NoError(t, err)
	tx, err := o.a.db.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = repo.NewCorrection(ctx, tx, o.gid, item.ID, o.uid, "Owner", "Correction", "old", "new", time.Now())
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return item.ID
}

func TestGarageForeignPatchIsIndistinguishableFromMissingItem(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	tracked := garageTrackedItem(t, o)
	ordinary, err := o.a.repos.Entities.Create(ctx, o.gid, repo.EntityCreate{Name: "Ordinary", Quantity: 1})
	require.NoError(t, err)
	visitor, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{
		Name: "Visitor", Email: "visitor@example.test", Password: "correct horse battery staple",
	})
	require.NoError(t, err)
	token, err := o.a.services.User.Login(ctx, visitor.Email, "correct horse battery staple", false)
	require.NoError(t, err)
	for _, id := range []uuid.UUID{tracked, ordinary.ID, uuid.New()} {
		rec := garageRequest(o, token.Raw, http.MethodPatch, "/entities/"+id.String(), "application/json", strings.NewReader(`{"quantity":2}`))
		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"error":"Not Found"}`, rec.Body.String())
		quantity := 2.0
		err := o.a.repos.Entities.Patch(ctx, visitor.DefaultGroupID, id, repo.EntityPatch{Quantity: &quantity})
		require.True(t, ent.IsNotFound(err), "%v", err)
	}
}

func TestGarageInventoryHTTPConflicts(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	id := garageTrackedItem(t, o)
	item, err := o.a.repos.Entities.GetOneByGroup(ctx, o.gid, id)
	require.NoError(t, err)

	for _, method := range []string{http.MethodPut, http.MethodPatch} {
		rec := garageRequest(o, o.token, method, "/entities/"+id.String(), "application/json", strings.NewReader(`{"name":"Changed","quantity":2}`))
		require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), repo.ErrGarageIdentity.Error())
	}
	rec := garageRequest(o, o.token, http.MethodPut, "/entity-types/"+item.EntityType.ID.String(), "application/json", strings.NewReader(`{"name":"Changed type","isLocation":true}`))
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), repo.ErrGarageIdentity.Error())

	var payload bytes.Buffer
	form := multipart.NewWriter(&payload)
	part, err := form.CreateFormFile("csv", "inventory.csv")
	require.NoError(t, err)
	_, err = io.WriteString(part, "HB.import_ref,HB.name,HB.quantity,HB.serial_number\nnew,New row,1,\ntracked,Tracked,1,changed\n")
	require.NoError(t, err)
	require.NoError(t, form.Close())
	rec = garageRequest(o, o.token, http.MethodPost, "/entities/import", form.FormDataContentType(), &payload)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), repo.ErrGarageReview.Error())
	unchanged, err := o.a.repos.Entities.GetOneByGroup(ctx, o.gid, id)
	require.NoError(t, err)
	require.Equal(t, item, unchanged)
	exists, err := o.a.repos.Entities.CheckRef(ctx, o.gid, "new")
	require.NoError(t, err)
	require.False(t, exists)
}

func TestGarageAttachmentHTTPConflicts(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	item, err := o.a.repos.Entities.Create(ctx, o.gid, repo.EntityCreate{Name: "Evidence", Quantity: 1})
	require.NoError(t, err)
	_, err = o.a.repos.Groups.GroupCreate(ctx, "Other household", o.uid)
	require.NoError(t, err)
	att := garageLinkedAttachment(t, o, item.ID)
	for _, action := range []struct{ method, path string }{
		{http.MethodDelete, "/entities/" + item.ID.String() + "/attachments/" + att.ID.String()},
		{http.MethodDelete, "/entities/" + item.ID.String()},
		{http.MethodPost, "/actions/wipe-inventory"},
		{http.MethodDelete, "/groups"},
	} {
		rec := garageRequest(o, o.token, action.method, action.path, "application/json", strings.NewReader(`{"wipeTags":true}`))
		require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
		require.JSONEq(t, `{"error":"`+repo.ErrAttachmentReferenced.Error()+`"}`, rec.Body.String())
		_, err := o.a.repos.Entities.GetOneByGroup(ctx, o.gid, item.ID)
		require.NoError(t, err)
		found, err := o.a.repos.Attachments.Get(ctx, o.gid, att.ID)
		require.NoError(t, err)
		require.Equal(t, att.Path, found.Path)
		bucket, err := blob.OpenBucket(ctx, o.a.repos.Attachments.GetConnString())
		require.NoError(t, err)
		raw, err := bucket.ReadAll(ctx, o.a.repos.Attachments.GetFullPath(att.Path))
		require.NoError(t, err)
		require.Equal(t, "fixture evidence", string(raw))
		require.NoError(t, bucket.Close())
	}
}

func garageLinkedAttachment(t *testing.T, o *mcpOwner, id uuid.UUID) *ent.Attachment {
	t.Helper()
	ctx := context.Background()
	att, err := o.a.repos.Attachments.Create(ctx, id, repo.ItemCreateAttachment{
		Title: "Evidence", Content: strings.NewReader("fixture evidence"),
	}, attachment.TypeReceipt, false)
	require.NoError(t, err)
	_, err = o.a.db.Sql().ExecContext(ctx, "CREATE TABLE fixture_document (attachment_id uuid NOT NULL REFERENCES attachments(id) ON DELETE RESTRICT)")
	require.NoError(t, err)
	_, err = o.a.db.Sql().ExecContext(ctx, "INSERT INTO fixture_document VALUES (?)", att.ID.String())
	require.NoError(t, err)
	return att
}

func TestGarageMCPGuardsMergeSplitAndReplace(t *testing.T) {
	o := newMCPOwner(t)
	ctx := context.Background()
	tracked := garageTrackedItem(t, o)
	ordinary := o.item("Ordinary", uuid.Nil)
	for _, pair := range [][2]uuid.UUID{{tracked, ordinary}, {ordinary, tracked}} {
		out, isError := o.callAs(o.token, "items_merge", map[string]any{
			testMergeSourceID: pair[0], testMergeTargetID: pair[1], "combineQuantity": false, "sourceDisposition": "keep",
		})
		require.True(t, isError, out)
		require.Contains(t, out, repo.ErrGarageMerge.Error())
	}
	out, isError := o.callAs(o.token, "items_split", map[string]any{"id": tracked, "splitQuantity": 0.5})
	require.True(t, isError, out)
	require.Contains(t, out, repo.ErrGarageIdentity.Error())

	linked := garageLinkedAttachment(t, o, ordinary)
	out, isError = o.callAs(o.token, "attachments_replace", map[string]any{
		"id": linked.ID, "itemId": ordinary, "contentBase64": "bmV3IGZpbGU=", "filename": "replacement.txt",
	})
	require.True(t, isError, out)
	require.Contains(t, out, repo.ErrAttachmentReferenced.Error())
	target := o.item("Target", uuid.Nil)
	out, isError = o.callAs(o.token, "items_merge", map[string]any{
		testMergeSourceID: ordinary, testMergeTargetID: target, "attachmentMode": "move",
	})
	require.True(t, isError, out)
	require.Contains(t, out, repo.ErrAttachmentReferenced.Error())
	require.Empty(t, o.entity(target).Attachments)
	require.False(t, o.entity(ordinary).Archived)
	_, err := o.a.repos.Attachments.Get(ctx, o.gid, linked.ID)
	require.NoError(t, err)
}

func TestGarageMCPMergeRollsBackLateFailure(t *testing.T) {
	o := newMCPOwner(t)
	ctx := context.Background()
	source := o.item("Source rollback", uuid.Nil)
	target := o.item("Target", uuid.Nil)
	child := o.item("Child", source)
	file, err := o.a.repos.Attachments.Create(ctx, source, repo.ItemCreateAttachment{
		Title: "Source evidence", Content: strings.NewReader("bytes"),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	_, err = o.a.db.Sql().ExecContext(ctx, `CREATE TRIGGER reject_archive BEFORE UPDATE ON entities
		WHEN OLD.name = 'Source rollback' AND NEW.archived BEGIN SELECT RAISE(ABORT, 'injected archive failure'); END`)
	require.NoError(t, err)
	out, isError := o.callAs(o.token, "items_merge", map[string]any{
		testMergeSourceID: source, testMergeTargetID: target, "attachmentMode": "move", "moveChildren": true,
	})
	require.True(t, isError, out)
	require.Equal(t, source, o.entity(child).Parent.ID)
	require.False(t, o.entity(source).Archived)
	require.InDelta(t, 1, o.entity(target).Quantity, 0.0001)
	require.Empty(t, o.entity(target).Attachments)
	found, err := o.a.repos.Attachments.Get(ctx, o.gid, file.ID)
	require.NoError(t, err)
	require.Equal(t, file.Path, found.Path)
	jobs, err := o.a.db.AttachmentCleanupJob.Query().Count(ctx)
	require.NoError(t, err)
	require.Zero(t, jobs)

	_, err = o.a.db.Sql().ExecContext(ctx, "DROP TRIGGER reject_archive")
	require.NoError(t, err)
	o.ok("items_merge", map[string]any{
		testMergeSourceID: source, testMergeTargetID: target, "attachmentMode": "move", "moveChildren": true,
	})
	require.True(t, o.entity(source).Archived)
	require.Equal(t, target, o.entity(child).Parent.ID)
	merged := o.entity(target)
	require.InDelta(t, 2, merged.Quantity, 0.0001)
	require.Len(t, merged.Attachments, 1)
	require.Equal(t, file.Path, merged.Attachments[0].Path)
	require.NoError(t, o.a.repos.Attachments.CleanupFiles(ctx, time.Now()))
	bucket, err := blob.OpenBucket(ctx, o.a.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	data, err := bucket.ReadAll(ctx, o.a.repos.Attachments.GetFullPath(file.Path))
	require.NoError(t, err)
	require.Equal(t, "bytes", string(data))
}

func TestGarageSelectedAttachmentDownload(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	item := o.item("Thumbnail owner", uuid.Nil)
	anotherItem := o.item("Another item", uuid.Nil)
	original, err := o.a.repos.Attachments.Create(ctx, item, repo.ItemCreateAttachment{
		Title: "Synthetic manual", Content: strings.NewReader("original evidence"),
	}, attachment.TypeManual, false)
	require.NoError(t, err)
	linkURL := "https://example.test/manual#brakes"
	link, err := o.a.repos.Attachments.CreateExternalLink(ctx, item, linkURL, "External link", repo.MimeTypeLinkURL, attachment.TypeManual)
	require.NoError(t, err)
	validPath, _ := o.a.repos.Attachments.ComputeContentPath(o.gid, []byte("synthetic thumbnail"))
	bucket, err := blob.OpenBucket(ctx, o.a.repos.Attachments.GetConnString())
	require.NoError(t, err)
	defer func() { _ = bucket.Close() }()
	require.NoError(t, bucket.WriteAll(ctx, o.a.repos.Attachments.GetFullPath(validPath), []byte("synthetic thumbnail"), nil))
	thumb, err := o.a.db.Attachment.Create().SetType(attachment.TypeThumbnail).SetMimeType("image/webp").SetPath(validPath).Save(repo.FixtureCtx(ctx))
	require.NoError(t, err)
	require.NoError(t, o.a.db.Attachment.UpdateOneID(original.ID).SetThumbnailID(thumb.ID).Exec(repo.FixtureCtx(ctx)))

	mode := map[string]any{"id": original.ID, "itemId": item, "mode": testAttachmentThumbnail, "encoding": "base64"}
	require.Contains(t, o.ok("attachments_get", mode), "c3ludGhldGljIHRodW1ibmFpbA==")
	download := func(owner, id uuid.UUID) *httptest.ResponseRecorder {
		return garageRequest(o, o.token, http.MethodGet, "/entities/"+owner.String()+"/attachments/"+id.String(), "", nil)
	}
	valid := download(item, thumb.ID)
	require.Equal(t, http.StatusOK, valid.Code, valid.Body.String())
	require.Equal(t, "synthetic thumbnail", valid.Body.String())
	require.Equal(t, http.StatusNotFound, download(anotherItem, thumb.ID).Code)
	redirect := download(item, link.ID)
	require.Equal(t, http.StatusFound, redirect.Code)
	require.Equal(t, linkURL, redirect.Header().Get("Location"))

	for _, tc := range []struct{ name, path, mimeType string }{
		{"external MIME on the selected thumbnail", validPath, "Link/URL; charset=utf-8"},
		{"path outside the collection document namespace", uuid.NewString() + "/documents/thumbnail", "image/webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, o.a.db.Attachment.UpdateOneID(thumb.ID).SetPath(tc.path).SetMimeType(tc.mimeType).Exec(repo.FixtureCtx(ctx)))
			out, isError := o.callAs(o.token, "attachments_get", mode)
			require.True(t, isError, out)
			require.Contains(t, out, repo.ErrInvalidAttachmentReference.Error())
			require.NotContains(t, out, "dataBase64")
			require.Equal(t, http.StatusNotFound, download(item, thumb.ID).Code)
		})
	}

	require.NoError(t, o.a.db.Attachment.UpdateOneID(original.ID).SetPath(uuid.NewString()+"/documents/manual").Exec(repo.FixtureCtx(ctx)))
	out, isError := o.callAs(o.token, "attachments_get", map[string]any{"id": original.ID, "mode": "original", "encoding": "base64"})
	require.True(t, isError, out)
	require.Contains(t, out, repo.ErrInvalidAttachmentReference.Error())
	require.Equal(t, http.StatusNotFound, download(item, original.ID).Code)
}

func TestGarageInvalidVehicleAndWheelHTTPStatus(t *testing.T) {
	o := newContactOwner(t)
	enableTestGarage(t, o)
	item := o.create("items_create", map[string]any{"name": "Garage validation fixture"})
	path := "/entities/" + item.String()
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/vehicle", `{"kind":"unknown-kind","requestKey":"bad-kind"}`},
		{"/wheel-item", `{"kind":"unknown-wheel","requestKey":"bad-wheel"}`},
	} {
		rec := garageRequest(o, o.token, http.MethodPut, path+tc.path, "application/json", strings.NewReader(tc.body))
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
}

func TestCollectionZoneResetAndValidationContract(t *testing.T) {
	t.Setenv("TZ", "Europe/Oslo")
	o := newContactOwner(t)
	put := func(garage json.RawMessage, contact string, status int) []byte {
		t.Helper()
		body, err := json.Marshal(struct {
			Name           string          `json:"name"`
			Currency       string          `json:"currency"`
			Garage         json.RawMessage `json:"garage"`
			ContactMessage string          `json:"contactMessage"`
		}{Name: "Zone test", Currency: "USD", Garage: garage, ContactMessage: contact})
		require.NoError(t, err)
		rec := garageRequest(o, o.token, http.MethodPut, "/groups", "application/json", bytes.NewReader(body))
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}
	zone := func(raw json.RawMessage, expected string) {
		t.Helper()
		var out repo.Group
		require.NoError(t, json.Unmarshal(put(raw, " Trimmed ", http.StatusOK), &out))
		require.Equal(t, expected, out.Garage.TimeZone)
		require.Equal(t, "Trimmed", out.ContactMessage)
	}
	zone(json.RawMessage(`{"timeZone":"America/Chicago"}`), "America/Chicago")
	zone(json.RawMessage(`{}`), "America/Chicago")
	zone(json.RawMessage(`{"timeZone":null}`), "America/Chicago")
	put(json.RawMessage(`{"timeZone":"Invalid/Zone"}`), "", http.StatusBadRequest)
	o.fails("group_update", map[string]any{"garageTimeZone": ""}, "choose a time zone by region and city")
	o.ok("group_update", map[string]any{"garageTimeZone": nil})
	o.ok("group_update", map[string]any{"name": "MCP preserved its zone"})
	stored, err := o.a.repos.Groups.GroupByID(t.Context(), o.gid)
	require.NoError(t, err)
	require.Equal(t, "America/Chicago", stored.Garage.TimeZone)

	zone(json.RawMessage(`{"enabled":true,"timeZone":""}`), "Europe/Oslo")
	var invalid struct {
		Fields map[string]string
	}
	require.NoError(t, json.Unmarshal(put(json.RawMessage(`{}`), strings.Repeat("a", 1001), http.StatusUnprocessableEntity), &invalid))
	require.NotEmpty(t, invalid.Fields["ContactMessage"])
}
