package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestNotifierURLValidationRESTAndMCP(t *testing.T) {
	o := newContactOwner(t, func(c *config.Config) {
		c.Notifier.AllowNets = []string{"127.0.0.0/8"}
	})
	const mqttURL = "mqtt://127.0.0.1:1883/fixture"
	const notifierPath = "/notifiers"
	rec := garageRequest(o, o.token, http.MethodPost, notifierPath, "application/json", strings.NewReader(`{"name":"MQTT fixture","isActive":false,"url":"`+mqttURL+`"}`))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created repo.NotifierOut
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.Equal(t, mqttURL, created.URL)
	id := o.create("notifiers_create", map[string]any{"name": "MQTTS fixture", "url": "mqtts://127.0.0.1:8883/fixture", "isActive": false})
	for _, raw := range []string{"slack+https://synthetic", "slack://", "slack://%zz", "generic+ftp://127.0.0.1/fixture"} {
		t.Run(raw, func(t *testing.T) {
			payload, err := json.Marshal(map[string]any{"name": "Invalid fixture", "url": raw})
			require.NoError(t, err)
			rec := garageRequest(o, o.token, http.MethodPost, notifierPath, "application/json", strings.NewReader(string(payload)))
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			rec = garageRequest(o, o.token, http.MethodPut, notifierPath+"/"+created.ID.String(), "application/json", strings.NewReader(string(payload)))
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			o.fails("notifiers_create", map[string]any{"name": "Invalid fixture", "url": raw}, "shoutrrr")
			o.fails("notifiers_update", map[string]any{"id": id, "url": raw}, "shoutrrr")
		})
	}
	// The newly accepted service still uses the initial destination policy.
	o.fails("notifiers_create", map[string]any{"name": "Blocked fixture", "url": "mqtt://192.0.2.1:1883/fixture"}, "allowed networks")
	list, err := o.a.repos.Notifiers.GetByUser(context.Background(), o.uid, o.gid)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, saved := range list {
		require.False(t, saved.IsActive)
		require.Contains(t, []string{mqttURL, "mqtts://127.0.0.1:8883/fixture"}, saved.URL)
	}
}
