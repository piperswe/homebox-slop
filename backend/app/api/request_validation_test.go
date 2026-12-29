package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func TestMaintenanceRequestValidationPreservesEntry(t *testing.T) {
	f := newConnectorFixture(t)
	ctx := t.Context()
	entry, err := f.owner.a.repos.MaintEntry.Create(ctx, f.owner.gid, f.item, repo.MaintenanceEntryCreate{
		Name: "Original maintenance", ScheduledDate: types.DateFromString(testDate),
	})
	require.NoError(t, err)
	for _, endpoint := range []struct{ method, path string }{
		{http.MethodPost, f.path + "/maintenance"},
		{http.MethodPut, "/api/v1/maintenance/" + entry.ID.String()},
	} {
		for _, tc := range []struct {
			name, description, date string
			status                  int
		}{
			{"Entry", "", "", http.StatusBadRequest},
			{"", "", testDate, http.StatusUnprocessableEntity},
			{strings.Repeat("é", 128), "", testDate, http.StatusUnprocessableEntity},
			{"Entry", strings.Repeat("x", 2501), testDate, http.StatusUnprocessableEntity},
		} {
			body := map[string]string{"name": tc.name, keyDescription: tc.description}
			if tc.date != "" {
				body["scheduledDate"] = tc.date
			}
			data, err := json.Marshal(body)
			require.NoError(t, err)
			req := httptest.NewRequest(endpoint.method, endpoint.path, bytes.NewReader(data))
			req.Header.Set("Authorization", "Bearer "+f.owner.token)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			f.owner.r.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
		}
	}
	unchanged, err := f.owner.a.db.MaintenanceEntry.Get(ctx, entry.ID)
	require.NoError(t, err)
	require.Equal(t, entry.Name, unchanged.Name)
	require.Equal(t, entry.Description, unchanged.Description)
	require.True(t, entry.ScheduledDate.Time().Equal(unchanged.ScheduledDate))
}

func TestInventoryRequestValidation(t *testing.T) {
	f := newConnectorFixture(t)
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"missing asset pagination partner", http.MethodGet, "/api/v1/assets/000-042?pageSize=2", "", http.StatusBadRequest},
		{"oversize connector event", http.MethodPost, f.path + "/connectors", "{\"source\":\"" + strings.Repeat("x", 5000) + "\"}", http.StatusRequestEntityTooLarge},
		{"oversize connector trailing bytes", http.MethodPost, f.path + "/connectors", "{}" + strings.Repeat(" ", 5000), http.StatusRequestEntityTooLarge},
		{"malformed capture", http.MethodPost, f.path + "/capture", "{\"", http.StatusBadRequest},
		{"oversize capture", http.MethodPost, f.path + "/capture", "{\"note\":\"" + strings.Repeat("x", 270000) + "\"}", http.StatusRequestEntityTooLarge},
		{"maintenance date", http.MethodPost, f.path + "/maintenance", "{\"name\":\"entry\",\"scheduledDate\":\"not-a-date\"}", http.StatusBadRequest},
		{"maintenance string cost", http.MethodPost, f.path + "/maintenance", "{\"name\":\"entry\",\"cost\":0}", http.StatusBadRequest},
		{"maintenance requires a date", http.MethodPost, f.path + "/maintenance", "{\"name\":\"entry\"}", http.StatusBadRequest},
		{"maintenance update requires name", http.MethodPut, "/api/v1/maintenance/" + uuid.NewString(), "{\"scheduledDate\":\"2026-12-27\"}", http.StatusUnprocessableEntity},
		{"missing tag parent", http.MethodPost, "/api/v1/tags", "{\"name\":\"parent test\",\"parentId\":\"" + uuid.NewString() + "\"}", http.StatusNotFound},
		{"missing tag before walking hierarchy", http.MethodPut, "/api/v1/tags/" + uuid.NewString(), "{\"name\":\"update\",\"parentId\":\"" + uuid.NewString() + "\"}", http.StatusNotFound},
		{"tag text byte limit", http.MethodPost, "/api/v1/tags", "{\"name\":\"" + strings.Repeat("é", 128) + "\"}", http.StatusUnprocessableEntity},
		{"answer query required", http.MethodGet, f.path + "/service-operations/answers", "", http.StatusUnprocessableEntity},
		{"answer query revision syntax", http.MethodGet, f.path + "/service-operations/answers?operation=oil&revision=abc", "", http.StatusBadRequest},
		{"answer query zero role", http.MethodGet, f.path + "/service-operations/answers?operation=oil&revision=1&roleId=" + uuid.Nil.String(), "", http.StatusBadRequest},
		{"buyer history decode", http.MethodPost, f.path + "/buyer-history/download", "[", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+f.owner.token)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			f.owner.r.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
		})
	}
}

func TestInventoryImportInvalidFile(t *testing.T) {
	o := newContactOwner(t)
	for _, tc := range []struct {
		name, field, data string
	}{
		{"missing csv field", "other", "HB.name,HB.location\nBox,Room\n"},
		{"malformed csv", "csv", "HB.name,HB.location\n\"Box,Room\n"},
		{"empty csv", "csv", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile(tc.field, "inventory.csv")
			require.NoError(t, err)
			_, err = part.Write([]byte(tc.data))
			require.NoError(t, err)
			require.NoError(t, form.Close())
			req := httptest.NewRequest(http.MethodPost, "/api/v1/entities/import", &body)
			req.Header.Set("Authorization", "Bearer "+o.token)
			req.Header.Set("Content-Type", form.FormDataContentType())
			rec := httptest.NewRecorder()
			o.r.ServeHTTP(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestUserEmailConflictResponse(t *testing.T) {
	o := newMCPOwner(t)
	owner, err := o.a.repos.Users.GetOneID(t.Context(), o.uid)
	require.NoError(t, err)
	const otherEmail = "other@example.invalid"
	_, err = o.a.services.User.RegisterUser(t.Context(), services.UserRegistration{
		Name: "Other", Email: otherEmail, Password: "ordinary test password",
	})
	require.NoError(t, err)
	create := o.rest(http.MethodPost, "/users/register", "", services.UserRegistration{
		Name: "Duplicate", Email: owner.Email, Password: "ordinary test password",
	})
	update := o.rest(http.MethodPut, "/users/self", o.token, repo.UserUpdate{Name: "Owner", Email: otherEmail})
	for _, rec := range []*httptest.ResponseRecorder{create, update} {
		require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), repo.ErrUserEmailConflict.Error())
		require.NotContains(t, rec.Body.String(), "users.email")
		require.NotContains(t, rec.Body.String(), "constraint")
	}
}

// A legacy mixed-case row predates canonicalized writes. Both public write
// paths must reject a case-variant collision without invalidating its login.
func TestLegacyMixedCaseEmailConflictResponse(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			o := newMCPOwner(t)
			ctx := t.Context()
			const mixed = "MiXeD@ExAmPlE.invalid"
			const password = "ordinary synthetic fixture password"
			legacy, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{Name: "Legacy", Email: strings.ToLower(mixed), Password: password})
			require.NoError(t, err)
			require.NoError(t, o.a.db.User.UpdateOneID(legacy.ID).SetEmail(mixed).Exec(ctx))
			var rec *httptest.ResponseRecorder
			if method == http.MethodPost {
				rec = o.rest(method, "/users/register", "", services.UserRegistration{Name: "Duplicate", Email: strings.ToLower(mixed), Password: password})
			} else {
				rec = o.rest(method, "/users/self", o.token, repo.UserUpdate{Name: "Owner", Email: strings.ToLower(mixed)})
			}
			require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), repo.ErrUserEmailConflict.Error())
			require.NotContains(t, rec.Body.String(), "users.email")
			for _, email := range []string{mixed, strings.ToLower(mixed)} {
				tokens, err := o.a.services.User.Login(ctx, email, password, false)
				require.NoError(t, err)
				require.NotEmpty(t, tokens.Raw)
			}
		})
	}
}

func TestTagHierarchyRequestErrors(t *testing.T) {
	owner := newContactOwner(t)
	call := func(method string, id uuid.UUID, body string, status int, message string) {
		t.Helper()
		request := httptest.NewRequest(method, "/api/v1/tags/"+id.String(), strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+owner.token)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		owner.r.ServeHTTP(recorder, request)
		require.Equal(t, status, recorder.Code, recorder.Body.String())
		if message != "" {
			require.Contains(t, recorder.Body.String(), message)
		}
	}
	create := func(name string, parent uuid.UUID) uuid.UUID {
		t.Helper()
		tag, err := owner.a.repos.Tags.Create(t.Context(), owner.gid, repo.TagCreate{Name: name, ParentID: parent})
		require.NoError(t, err)
		return tag.ID
	}
	update := func(parent uuid.UUID) string { return `{"name":"fixture","parentId":"` + parent.String() + `"}` }
	root := create("root", uuid.Nil)
	child := create("child", root)
	deep := create("deep", create("lower", create("upper", child)))
	call(http.MethodPut, uuid.New(), update(uuid.New()), http.StatusNotFound, repo.ErrTagNotFound.Error())
	call(http.MethodPut, root, update(uuid.New()), http.StatusNotFound, repo.ErrTagParentNotFound.Error())
	call(http.MethodPut, root, update(child), http.StatusConflict, repo.ErrTagCycle.Error())
	other := create("other", uuid.Nil)
	call(http.MethodPut, other, update(deep), http.StatusConflict, repo.ErrTagMaxDepth.Error())
	call(http.MethodDelete, uuid.New(), "", http.StatusNotFound, repo.ErrTagNotFound.Error())
	call(http.MethodDelete, other, "", http.StatusNoContent, "")
	owner.fails("tags_delete", map[string]any{"id": other}, "not_found")
}
