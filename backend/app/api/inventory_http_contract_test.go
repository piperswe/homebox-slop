package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

func TestInventoryPathAndExternalAttachmentContracts(t *testing.T) {
	o := newMCPOwner(t)
	router := chi.NewMux()
	o.a.mountRoutes(router, errchain.New(mid.Errors(log.Logger)), o.a.repos)
	o.r = router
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

	rec = garageRequest(o, o.token, http.MethodPost, item+external, "application/json",
		strings.NewReader(`{"source_type":"","external_id":"https://example.invalid"}`))
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	var response mid.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Contains(t, response.Fields, "source_type")

	rec = garageRequest(o, o.token, http.MethodPost, missing+external, "application/json",
		strings.NewReader(`{"source_type":"link","external_id":"https://example.invalid"}`))
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}
