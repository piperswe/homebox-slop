package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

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
