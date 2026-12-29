package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTagSuggestionsDisabled(t *testing.T) {
	owner := newContactOwner(t)
	const path = "/tags/suggestions"
	get := garageRequest(owner, owner.token, http.MethodGet, path, "application/json", nil)
	require.Equal(t, 200, get.Code, get.Body.String())
	require.JSONEq(t, `{"model":"","provider":"","vision":false}`, get.Body.String())
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	require.NoError(t, form.WriteField("draft", `{"name":"Camera"}`))
	require.NoError(t, form.Close())
	post := garageRequest(owner, owner.token, http.MethodPost, path, form.FormDataContentType(), &body)
	require.Equal(t, 422, post.Code, post.Body.String())
}
