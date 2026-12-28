package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const attachmentTestGroupKey = "group"
const attachmentTestSoftwareGroup = "software"

const testAttachmentThumbnail = "thumbnail"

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
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodDelete, preferences, "").Code)
	pref := jsonBody(request(http.MethodDelete, preferences+"?revision=0", ""), http.StatusOK)
	require.EqualValues(t, 0, pref["revision"])
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPut, preferences,
		`{"revision":0,"favorites":["driver"],"hidden":["driver"]}`).Code)
	jsonBody(request(http.MethodPut, preferences, `{"revision":0,"favorites":["driver"],"hidden":[]}`), http.StatusOK)
	require.Equal(t, http.StatusConflict, request(http.MethodPut, preferences, `{"revision":0,"favorites":[],"hidden":[]}`).Code)
	require.Equal(t, http.StatusConflict, request(http.MethodDelete, preferences+"?revision=0", "").Code)
	require.Contains(t, request(http.MethodGet, preferences, "").Body.String(), "driver")
	jsonBody(request(http.MethodDelete, preferences+"?revision=1", ""), http.StatusOK)

	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPost, root+"/external",
		`{"source_type":"link","external_id":"https://example.org/manual","title":"Manual","attachment_type":"driver","details":{"customCategoryId":"`+categoryID+`"}}`).Code)

	for _, invalid := range []string{"bogus", testAttachmentThumbnail} {
		require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPost, root+"/external",
			`{"source_type":"link","external_id":"https://example.org/manual","title":"Manual","attachment_type":"`+invalid+`","details":{"type":"manual"}}`).Code)
	}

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
	require.Contains(t, request(http.MethodGet, "/entities?attachmentQuery=Treiber", "").Body.String(), id)
	require.NotContains(t, request(http.MethodGet, "/entities?attachmentQuery=no-such-package", "").Body.String(), id)

	meta := jsonBody(request(http.MethodPatch, head+"/metadata", `{"expectedRevision":1,"title":"Renamed driver"}`), http.StatusOK)
	require.Equal(t, "Treiber-ä.txt", meta["filename"])
	download := request(http.MethodGet, head, "")
	require.Equal(t, http.StatusOK, download.Code)
	require.Equal(t, "synthetic driver package", download.Body.String())
	disposition, params, err := mime.ParseMediaType(download.Header().Get("Content-Disposition"))
	require.NoError(t, err)
	require.Equal(t, "attachment", disposition)
	require.Equal(t, "Treiber-ä.txt", params["filename"])
	const unknown = `{"metadata":{"unknownField":null}}`
	require.Equal(t, http.StatusUnprocessableEntity, request(http.MethodPatch, head+"/metadata",
		`{"expectedRevision":2,"metadata":{"unknownField":null}}`).Code)
	mutate := func(path, field, value string, extra ...map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "new.txt")
		require.NoError(t, err)
		_, err = file.Write([]byte("new file bytes"))
		require.NoError(t, err)
		require.NoError(t, form.WriteField(field, value))
		for _, fields := range extra {
			for key, value := range fields {
				require.NoError(t, form.WriteField(key, value))
			}
		}
		require.NoError(t, form.Close())
		return garageRequest(o, o.token, http.MethodPost, path, form.FormDataContentType(), &body)
	}
	require.Equal(t, http.StatusUnprocessableEntity, mutate(root, "details", unknown).Code)
	categoryDetails := `{"customCategoryId":"` + categoryID + `"}`
	require.Equal(t, http.StatusUnprocessableEntity, mutate(root, "details", categoryDetails,
		map[string]string{"customCategoryId": uuid.NewString()}).Code)
	jsonBody(mutate(root, "details", categoryDetails, map[string]string{"customCategoryId": categoryID}), http.StatusCreated)

	const replaceField = "replacement"
	require.Equal(t, http.StatusConflict, mutate(head+"/replacement", replaceField, `{"expectedRevision":1,"filename":"new.txt"}`).Code)
	require.Equal(t, http.StatusUnprocessableEntity, mutate(head+"/replacement", replaceField,
		`{"expectedRevision":2,"filename":"new.txt","edit":`+unknown+`}`).Code)
	replaced := jsonBody(mutate(head+"/replacement", replaceField,
		`{"expectedRevision":2,"filename":"new.txt","decisions":{"targets":"clear"}}`), http.StatusCreated)
	require.Equal(t, id, replaced["replacedId"])
	require.NotEqual(t, id, replaced["attachment"].(map[string]any)["id"])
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

	foreignGroup, err := o.a.repos.Groups.GroupCreate(ctx, "Other attachment collection", o.uid)
	require.NoError(t, err)
	foreignEntity, err := o.a.repos.Entities.Create(ctx, foreignGroup.ID, repo.EntityCreate{Name: "Foreign suggestions", Quantity: 1})
	require.NoError(t, err)
	suggest := garageRequest(o, login.Raw, http.MethodPost, "/attachment-categories/suggestions", "application/json",
		strings.NewReader(`[{"filename":"driver.zip","entityId":"`+foreignEntity.ID.String()+`"}]`))
	require.Equal(t, http.StatusNotFound, suggest.Code, suggest.Body.String())

	for _, path := range []string{"/attachment-categories", "/attachment-preferences", "/attachments/search"} {
		denied := garageRequest(o, login.AttachmentToken, http.MethodGet, path, "", nil)
		require.Equal(t, http.StatusForbidden, denied.Code, path)
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		denied := garageRequest(o, login.AttachmentToken, method, "/attachment-preferences?revision=0", "application/json",
			strings.NewReader(`{"revision":0,"favorites":["driver"]}`))
		require.Equal(t, http.StatusForbidden, denied.Code, denied.Body.String())
	}

	narrowWrite := garageRequest(o, login.AttachmentToken, http.MethodPost, "/attachment-categories", "application/json",
		strings.NewReader(`{"name":"Forbidden credential category","group":"software"}`))
	require.Equal(t, http.StatusForbidden, narrowWrite.Code, narrowWrite.Body.String())

	key, err := o.a.services.User.CreateAPIKey(ctx, member.ID, repo.APIKeyCreate{Name: "attachment-reader"})
	require.NoError(t, err)
	apiCatalog := garageRequest(o, key.Token, http.MethodGet, "/attachment-categories", "", nil)
	require.Equal(t, http.StatusOK, apiCatalog.Code, apiCatalog.Body.String())
	require.Contains(t, apiCatalog.Body.String(), `"canManage":false`)
	o.r = chi.NewMux()
	o.a.mountMCPRoutes(o.r, false)
	raw, denied := o.callAs(login.Raw, "attachment_categories_create", map[string]any{"name": "Forbidden category", attachmentTestGroupKey: attachmentTestSoftwareGroup})
	require.True(t, denied, raw)
	require.Contains(t, raw, "only the owner")
}

func TestMCPAttachmentCatalogAndPreferencesContract(t *testing.T) {
	o := newMCPOwner(t)
	var created struct {
		ID       string
		Revision int
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachment_categories_create", map[string]any{
		"name": "Driver catalog", attachmentTestGroupKey: attachmentTestSoftwareGroup,
	})), &created))
	require.NotEmpty(t, created.ID)
	require.Contains(t, o.ok("attachment_categories_get", map[string]any{"id": created.ID}), "Driver catalog")
	require.Contains(t, o.ok("attachment_categories_get", map[string]any{"id": testDriverAttachmentType}), "heading")
	require.Contains(t, o.ok("attachment_categories_update", map[string]any{
		"id": created.ID, "name": "Renamed category", testEnergyExpectedRevision: created.Revision,
	}), "Renamed category")
	require.Contains(t, o.ok("attachment_categories_archive", map[string]any{
		"id": created.ID, testEnergyExpectedRevision: created.Revision + 1,
	}), `"archived": true`)
	require.Contains(t, o.ok("attachment_categories_restore", map[string]any{
		"id": created.ID, testEnergyExpectedRevision: created.Revision + 2,
	}), `"archived": false`)
	const revision = "revision"
	require.Contains(t, o.ok("attachment_preferences_set", map[string]any{
		revision: 0, "favorites": []string{created.ID}, "hidden": []string{},
	}), created.ID)
	stale, isError := o.callAs(o.token, "attachment_preferences_reset", map[string]any{revision: 0})
	require.True(t, isError, stale)
	require.Contains(t, stale, "conflict")
	require.Contains(t, o.ok("attachment_preferences_get", nil), created.ID)
	require.NotContains(t, o.ok("attachment_preferences_reset", map[string]any{revision: 1}), created.ID)
}

func TestMCPAttachmentWorkloadAndReadonly(t *testing.T) {
	workload := newWorkloadIdentityTest(t)
	a, router, session, _ := configureMCPTestRouter(t, workload.app, services.UserAuthTokenDetail{Raw: workload.session})
	identity := workload.exchangeToken(t)
	owner, err := a.services.User.GetSelf(t.Context(), session)
	require.NoError(t, err)
	o := &mcpOwner{t: t, a: a, r: router, token: session, uid: owner.ID, gid: owner.DefaultGroupID}
	raw, denied := o.callAs(identity, "attachment_categories_list", nil)
	require.False(t, denied, raw)
	require.Contains(t, raw, `"canManage": false`)
	for _, name := range []string{"attachment_preferences_get", "attachment_categories_create"} {
		raw, denied = o.callAs(identity, name, map[string]any{"name": "Denied category", attachmentTestGroupKey: attachmentTestSoftwareGroup})
		require.True(t, denied, raw)
	}

	o.ok("attachment_preferences_set", map[string]any{"revision": 0, "favorites": []string{}, "hidden": []string{testDriverAttachmentType}})
	suggestionInput := map[string]any{"files": []map[string]string{{testKeyFilename: "vendor driver.zip"}}}
	require.NotContains(t, o.ok("attachment_categories_suggest", suggestionInput), `"category": "driver"`)
	raw, denied = o.callAs(identity, "attachment_categories_suggest", suggestionInput)
	require.False(t, denied, raw)
	require.Contains(t, raw, `"category": "driver"`)

	a.bus = eventbus.New()
	o.r = chi.NewMux()
	a.mountRoutes(o.r, errchain.New(mid.Errors(zerolog.Nop())), a.repos)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		rec := garageRequest(o, identity, method, "/attachment-preferences?revision=1", "application/json", strings.NewReader(`{"revision":1}`))
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	}
	suggestionRequest := `[{"filename":"vendor driver.zip"}]`
	rec := garageRequest(o, identity, http.MethodPost, "/attachment-categories/suggestions", "application/json", strings.NewReader(suggestionRequest))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "filename_match")

	readonly := newMCPOwner(t, func(c *config.Config) { c.MCP.Readonly = true })
	require.Contains(t, readonly.ok("attachment_categories_list", nil), "builtins")
	raw, denied = readonly.callAs(readonly.token, "attachment_categories_create", map[string]any{"name": "Denied category", attachmentTestGroupKey: attachmentTestSoftwareGroup})
	require.True(t, denied, raw)
}

func TestMCPAttachmentMutationContract(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("MCP attachment workflow", uuid.Nil).String()
	args := map[string]any{testKeyItemID: id, testKeyFilename: "old.txt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString([]byte("original")),
		"version":            "01", "metadata": map[string]any{"vendor": "Vendor", "checksum": "test-checksum"},
	}
	var upload struct{ AttachmentID string }
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_upload", args)), &upload))
	args["idempotencyKey"], args[serviceTestTitleKey] = "duplicate-retry", "Different display name"
	first := o.ok("attachments_upload", args)
	require.Contains(t, first, "differences")
	require.JSONEq(t, first, o.ok("attachments_upload", args))
	raw, denied := o.callAs(o.token, "attachments_add_link", map[string]any{
		testKeyItemID: id, "url": "https://example.org/manual", "type": testAttachmentThumbnail, serviceTestTitleKey: "Manual",
	})
	require.True(t, denied, raw)
	raw, denied = o.callAs(o.token, "attachments_update", map[string]any{
		testKeyItemID: id, "id": upload.AttachmentID, "type": "",
	})
	require.True(t, denied, raw)
	raw, denied = o.callAs(o.token, "attachments_update", map[string]any{
		testKeyItemID: id, "id": upload.AttachmentID, testEnergyExpectedRevision: 99, "version": nil,
	})
	require.True(t, denied, raw)
	require.Contains(t, raw, "conflict")
	replacement := map[string]any{testKeyItemID: id, "id": upload.AttachmentID, testKeyFilename: "new.txt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString([]byte("replacement")), testEnergyExpectedRevision: 1,
	}
	raw, denied = o.callAs(o.token, "attachments_replace", replacement)
	require.True(t, denied, raw)
	require.Contains(t, raw, "conflict")
	replacement["metadata"] = nil
	replacement["decisions"] = map[string]string{"version": "clear"}
	raw = o.ok("attachments_replace", replacement)
	require.Contains(t, raw, "clearedFields")
	require.Contains(t, raw, "new.txt")
	require.NotContains(t, raw, "test-checksum")
}

func TestMCPAttachmentStandaloneOAuthScopes(t *testing.T) {
	o := newMCPOwner(t)
	grant := func(scope string) string {
		t.Helper()
		browser := newMCPBrowser(t, o.r)
		token := browser.tokens(browser.consent(o.token, scope))
		require.Equal(t, scope, token.Scope)
		return token.AccessToken
	}
	writer, deleter, account := grant(oauth.ScopeInventoryWrite), grant(oauth.ScopeInventoryDelete), grant(oauth.ScopeAccountRead)
	discover := func(token string) string {
		t.Helper()
		rec := mcpPost(o.r, token, mcpListTools)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	const replaceTool, deleteTool = "attachments_replace", "attachments_delete"
	writeTools, deleteTools, accountTools := discover(writer), discover(deleter), discover(account)
	for _, name := range []string{replaceTool, deleteTool} {
		require.NotContains(t, writeTools, name)
		require.Contains(t, deleteTools, name)
	}
	const getPreferences, setPreferences, resetPreferences = "attachment_preferences_get", "attachment_preferences_set", "attachment_preferences_reset"
	require.Contains(t, accountTools, getPreferences)
	raw, denied := o.callAs(account, getPreferences, nil)
	require.False(t, denied, raw)
	require.Contains(t, raw, "favorites")
	for _, name := range []string{setPreferences, resetPreferences} {
		require.NotContains(t, accountTools, name)
		raw, denied = o.callAs(account, name, map[string]any{"revision": 0, "favorites": []string{testDriverAttachmentType}, "hidden": []string{}})
		require.True(t, denied, raw)
		require.Contains(t, raw, "unknown tool")
	}

	item := o.item("Delegated attachment", uuid.Nil)
	raw, denied = o.callAs(writer, "attachments_upload", map[string]any{
		testKeyItemID: item, testKeyFilename: "original.txt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString([]byte("original document")),
	})
	require.False(t, denied, raw)
	var uploaded struct{ AttachmentID uuid.UUID }
	require.NoError(t, json.Unmarshal([]byte(raw), &uploaded))
	require.NotEqual(t, uuid.Nil, uploaded.AttachmentID)
	replace := map[string]any{
		testKeyItemID: item, "id": uploaded.AttachmentID, testKeyFilename: "replacement.txt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString([]byte("replacement document")), testEnergyExpectedRevision: 1,
	}
	for name, args := range map[string]map[string]any{
		replaceTool: replace, deleteTool: {"id": uploaded.AttachmentID, testKeyItemID: item},
	} {
		raw, denied = o.callAs(writer, name, args)
		require.True(t, denied, raw)
		require.Contains(t, raw, "unknown tool")
	}
	raw, denied = o.callAs(deleter, replaceTool, replace)
	require.False(t, denied, raw)
	var replaced repo.AttachmentReplacementResult
	require.NoError(t, json.Unmarshal([]byte(raw), &replaced))
	require.Equal(t, uploaded.AttachmentID, replaced.ReplacedID)
	require.NotEqual(t, uuid.Nil, replaced.Attachment.ID)
	raw, denied = o.callAs(deleter, deleteTool, map[string]any{"id": replaced.Attachment.ID, testKeyItemID: item})
	require.False(t, denied, raw)
	raw, denied = o.callAs(writer, "attachments_get", map[string]any{"id": replaced.Attachment.ID, testKeyItemID: item})
	require.True(t, denied, raw)
}

func TestMCPCategoryRenameAppearsInIncrementalInventory(t *testing.T) {
	o := newMCPOwner(t)
	affected := o.item("Categorized item", uuid.Nil)
	unrelated := o.item("Uncategorized item", uuid.Nil)
	var category repo.AttachmentCategoryView
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachment_categories_create", map[string]any{
		"name": "Original category", attachmentTestGroupKey: attachmentTestSoftwareGroup,
	})), &category))
	o.ok("attachments_upload", map[string]any{
		testKeyItemID: affected, testKeyFilename: "evidence.txt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString([]byte("evidence")),
		"customCategoryId":   category.ID,
	})

	type feed struct {
		Changes   []repo.EntityOut
		Watermark struct {
			ID        string
			UpdatedAt string
		}
	}
	read := func(args map[string]any) feed {
		t.Helper()
		var out feed
		args["view"] = "full"
		require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_changes", args)), &out))
		require.NotEmpty(t, out.Watermark.UpdatedAt)
		return out
	}
	before := read(map[string]any{})
	rename := func(name string, revision int) {
		t.Helper()
		o.ok("attachment_categories_update", map[string]any{"id": category.ID, "name": name, testEnergyExpectedRevision: revision})
	}
	rename("Renamed category", category.Revision)
	after := read(map[string]any{"updatedAfter": before.Watermark.UpdatedAt, "afterId": before.Watermark.ID})
	require.Len(t, after.Changes, 1, "unrelated entity %s must not appear", unrelated)
	require.Equal(t, affected, after.Changes[0].ID)
	require.Len(t, after.Changes[0].Attachments, 1)
	require.NotNil(t, after.Changes[0].Attachments[0].CustomCategoryName)
	require.Equal(t, "Renamed category", *after.Changes[0].Attachments[0].CustomCategoryName)
	rename("Renamed category", category.Revision+1)
	raw := o.ok("inventory_changes", map[string]any{"view": "full", "updatedAfter": after.Watermark.UpdatedAt, "afterId": after.Watermark.ID})
	var unchanged feed
	require.NoError(t, json.Unmarshal([]byte(raw), &unchanged))
	require.Empty(t, unchanged.Changes)
}
