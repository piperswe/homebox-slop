package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReceiptRoutes(t *testing.T) {
	o := newContactOwner(t)
	f := connectorFixture{owner: o}
	_, member := o.member("receipt-member@example.test")
	const root = "/api/v1/receipts"
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	upload := func(data []byte, origin string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", "proof.png")
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		req := httptest.NewRequest(http.MethodPost, root, &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Authorization", "Bearer "+member)
		req.Header.Set("X-Tenant", o.gid.String())
		res := httptest.NewRecorder()
		o.r.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, http.StatusForbidden, upload(b.Bytes(), "https://elsewhere.invalid").Code)
	require.Equal(t, http.StatusRequestEntityTooLarge, upload(make([]byte, 25<<20+1), "").Code)
	res := upload(b.Bytes(), "")
	require.Equal(t, 200, res.Code, res.Body.String())
	var out struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
	require.NotEmpty(t, out.ID)
	id := root + "/" + out.ID
	call := func(method, url string) *httptest.ResponseRecorder {
		return f.request(method, url, member, o.gid.String(), nil)
	}
	for _, url := range []string{root, id} {
		res = call("GET", url)
		require.Equal(t, 200, res.Code)
		require.NotContains(t, res.Body.String(), "storage_path")
	}
	res = call("GET", root+"/status")
	require.Equal(t, 200, res.Code)
	require.JSONEq(t, `{"parserAssigned":false}`, res.Body.String())
	res = call("GET", fmt.Sprintf("%s/contains?sha256=%x", root, sha256.Sum256(b.Bytes())))
	require.JSONEq(t, `{"contains":true}`, res.Body.String())
	require.Equal(t, 400, call("GET", root+"/contains?sha256=a").Code)
	res = call("GET", id+"/original")
	require.Equal(t, b.Bytes(), res.Body.Bytes())
	require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
	require.Contains(t, res.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, 204, call("POST", id+"/reparse").Code)
	require.Equal(t, 403, call("DELETE", id).Code)
	require.Equal(t, 204, f.request("DELETE", id, o.token, o.gid.String(), nil).Code)
	require.Equal(t, 404, call("GET", id).Code)
}
