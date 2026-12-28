package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

func TestInventoryPathAndExternalAttachmentContracts(t *testing.T) {
	o := newMCPOwner(t)
	room := o.location("Test room", uuid.Nil)
	id := o.item("Test item", room)
	const entities = "/entities/"
	const external = "/attachments/external"
	missing := entities + uuid.NewString()
	item := entities + id.String()

	rec := o.rest(http.MethodGet, item+"/path", o.token, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var entries []repo.EntityPath
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &entries))
	require.Len(t, entries, 2)
	require.Equal(t, repo.EntityPathTypeLocation, entries[0].Type)
	require.Equal(t, repo.EntityPathTypeItem, entries[1].Type)
	rec = o.rest(http.MethodGet, missing+"/path", o.token, nil)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	rec = o.rest(http.MethodPost, item+external, o.token, map[string]string{
		"source_type": "", "external_id": "https://example.invalid",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	var response mid.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Contains(t, response.Fields, "source_type")

	rec = o.rest(http.MethodPost, missing+external, o.token, map[string]string{
		"source_type": "link", "external_id": "https://example.invalid",
	})
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}
