package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCopyBarcodesAction(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("Shelf radio", uuid.Nil)
	o.put(o.token, id, func(body map[string]any) {
		body["fields"] = []map[string]any{{"name": "UPC", "type": "text", keyTextValue: " 0360-0029-1452 "}}
	})
	_, member := o.member("helper@example.com")

	rec := o.rest(http.MethodPost, "/actions/copy-barcodes", member, map[string]any{"field": "UPC"})
	assert.Equal(t, http.StatusForbidden, rec.Code, "only an owner may run a collection-wide action")
	assert.Empty(t, o.entity(id).ProductBarcode)

	for _, body := range []map[string]any{{}, {"field": ""}} {
		rec = o.rest(http.MethodPost, "/actions/copy-barcodes", o.token, body)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	}

	rec = o.rest(http.MethodPost, "/actions/copy-barcodes", o.token, map[string]any{"field": "UPC"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result struct {
		Completed int `json:"completed"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	assert.Equal(t, 1, result.Completed)
	got := o.entity(id)
	assert.Equal(t, "036000291452", got.ProductBarcode)
	require.Len(t, got.Fields, 1, "the custom field stays")
	assert.Equal(t, []uuid.UUID{id}, o.byBarcode("036000291452"))

	_, page := o.history(o.token, id.String(), "")
	change := historyChange(t, page, keyProductBarcode)
	assert.JSONEq(t, `"036000291452"`, string(change.New))
	assert.Equal(t, historyOwner, change.Actor.Label)
}
