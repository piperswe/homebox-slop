package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

func TestRESTAttachmentOrganization(t *testing.T) {
	o := newContactOwner(t)
	item := o.item("USB adapter", uuid.Nil)
	root := "/entities/" + item.String() + "/attachments"
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		return garageRequest(o, o.token, method, path, "application/json", strings.NewReader(body))
	}
	jsonBody := func(response *httptest.ResponseRecorder, status int) map[string]any {
		t.Helper()
		require.Equal(t, status, response.Code, response.Body.String())
		var data map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &data))
		return data
	}
	categories := "/attachment-categories"
	custom := jsonBody(request(http.MethodPost, categories, `{"name":"Adapter downloads","group":"software"}`), http.StatusCreated)
	require.Equal(t, "software", custom["group"])
	require.NotContains(t, custom, "name_key")
	categoryID := custom["id"].(string)
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPost, categories, `{"name":"Adapter downloads","group":"software"}`).Code)
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPost, categories+"/"+categoryID+"/archive",
		`{"expectedRevision":1,"name":"Unexpected rename"}`).Code)
	jsonBody(request(http.MethodPost, categories+"/"+categoryID+"/archive", `{"expectedRevision":1}`), http.StatusOK)
	jsonBody(request(http.MethodPost, categories+"/"+categoryID+"/restore", `{"expectedRevision":2}`), http.StatusOK)

	const preferences = "/attachment-preferences"
	pref := jsonBody(request(http.MethodDelete, preferences, ""), http.StatusOK)
	require.EqualValues(t, 0, pref["revision"])
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPut, preferences,
		`{"revision":0,"favorites":["driver"],"hidden":["driver"]}`).Code)
	jsonBody(request(http.MethodPut, preferences, `{"revision":0,"favorites":["driver"],"hidden":[]}`), http.StatusOK)
	require.Equal(t, http.StatusConflict, request(http.MethodPut, preferences, `{"revision":0,"favorites":[],"hidden":[]}`).Code)
	jsonBody(request(http.MethodDelete, preferences, ""), http.StatusOK)

	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPost, root+"/external",
		`{"source_type":"link","external_id":"https://example.org/manual","title":"Manual","attachment_type":"driver","details":{"customCategoryId":"`+categoryID+`"}}`).Code)

	upload := func(title, key, deduplicate string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "part.txt")
		require.NoError(t, err)
		_, err = file.Write([]byte("synthetic driver package"))
		require.NoError(t, err)
		for field, value := range map[string]string{
			"filename": "Treiber-ä.txt", "name": "legacy.txt", "type": testDriverAttachmentType, "title": title,
			"idempotencyKey": key, "deduplicate": deduplicate,
			"details": `{"targets":[{"os":"windows","architecture":"aarch64"}]}`,
		} {
			require.NoError(t, form.WriteField(field, value))
		}
		require.NoError(t, form.Close())
		return garageRequest(o, o.token, http.MethodPost, root, form.FormDataContentType(), &body)
	}
	created := jsonBody(upload("Original display title", "", ""), http.StatusCreated)
	id := created["attachmentId"].(string)
	head := root + "/" + id
	conflict := jsonBody(upload("Different title", "review-retry", "true"), http.StatusConflict)
	replay := jsonBody(upload("Different title", "review-retry", "true"), http.StatusConflict)
	require.Equal(t, conflict, replay)
	require.Equal(t, http.StatusConflict, upload("Different title", "review-retry", "false").Code)
	require.Contains(t, request(http.MethodGet, "/entities?attachmentCategory=driver&attachmentOS=windows&attachmentArchitecture=arm64", "").Body.String(), id)
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPatch, head+"/metadata", `{"title":"Missing revision"}`).Code)
	meta := jsonBody(request(http.MethodPatch, head+"/metadata", `{"expectedRevision":1,"title":"Renamed driver"}`), http.StatusOK)
	require.Equal(t, "Treiber-ä.txt", meta["filename"])
	download := request(http.MethodGet, head, "")
	require.Equal(t, http.StatusOK, download.Code)
	require.Equal(t, "synthetic driver package", download.Body.String())
	disposition, params, err := mime.ParseMediaType(download.Header().Get("Content-Disposition"))
	require.NoError(t, err)
	require.Equal(t, "attachment", disposition)
	require.Equal(t, "Treiber-ä.txt", params["filename"])
}

func TestRESTAttachmentCredentialBoundaries(t *testing.T) {
	o := newContactOwner(t)
	ctx := context.Background()
	invite := hasher.GenerateToken()
	_, err := o.a.repos.Groups.InvitationCreate(ctx, o.gid, repo.GroupInvitationCreate{
		Token: invite.Hash, Uses: 1, ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	const email, password = "member-attachments@example.test", "strong member password"
	member, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{
		GroupToken: invite.Raw, Name: "Member", Email: email, Password: password,
	})
	require.NoError(t, err)
	require.Equal(t, o.gid, member.DefaultGroupID)
	login, err := o.a.services.User.Login(ctx, email, password, false)
	require.NoError(t, err)
	catalog := garageRequest(o, login.Raw, http.MethodGet, "/attachment-categories", "", nil)
	require.Equal(t, http.StatusOK, catalog.Code, catalog.Body.String())
	require.Contains(t, catalog.Body.String(), `"canManage":false`)
	rejected := garageRequest(o, login.Raw, http.MethodPost, "/attachment-categories", "application/json",
		strings.NewReader(`{"name":"Member category","group":"general"}`))
	require.Equal(t, http.StatusForbidden, rejected.Code, rejected.Body.String())

	for _, path := range []string{"/attachment-categories", "/attachment-preferences", "/attachments/search"} {
		denied := garageRequest(o, login.AttachmentToken, http.MethodGet, path, "", nil)
		require.Equal(t, http.StatusForbidden, denied.Code, path)
	}
	key, err := o.a.services.User.CreateAPIKey(ctx, member.ID, repo.APIKeyCreate{Name: "attachment-reader"})
	require.NoError(t, err)
	apiCatalog := garageRequest(o, key.Token, http.MethodGet, "/attachment-categories", "", nil)
	require.Equal(t, http.StatusOK, apiCatalog.Code, apiCatalog.Body.String())
	require.Contains(t, apiCatalog.Body.String(), `"canManage":false`)
}
