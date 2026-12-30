package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestProfileEvidence(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			var bad atomic.Bool
			rt := mockRuntime(t, driver, func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Model string
					Input []string
				}
				if r.Header.Get("Authorization") != "Bearer secret" || r.URL.Path != "/v1/embeddings" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Model != "Example/Arbitrary" {
					w.WriteHeader(401)
					return
				}
				if bad.Load() {
					_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0,null]}]}`)
					return
				}
				if len(payload.Input) == 1 {
					_, _ = fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0,1]}]}`)
					return
				}
				_, _ = fmt.Fprint(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
			})
			ctx := t.Context()
			scope := addScope(t, rt.db)
			d := testDraft()
			second := d.Profiles[0]
			second.ID = "p2"
			second.Normalize = true
			d.Profiles = append(d.Profiles, second)
			_, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			_, err = rt.SetCredential(ctx, scope, 1, "one", "secret")
			require.NoError(t, err)
			_, err = rt.Probe(ctx, scope, 2, FeatureSearch, "p1", false)
			require.ErrorIs(t, err, ErrPolicy)
			result, err := rt.Compare(ctx, scope, 2, FeatureSearch, []string{"p1", "p2"}, true)
			require.NoError(t, err)
			for _, e := range result {
				require.Equal(t, "supported", e.Status)
				require.Equal(t, 2, e.Attempts)
			}
			st, err := rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			require.Zero(t, st.ActiveRevision)
			observed, err := rt.EvidenceFor(ctx, scope, st.Draft)
			require.NoError(t, err)
			require.Equal(t, result, observed)
			bad.Store(true)
			e, err := rt.Probe(ctx, scope, 2, FeatureSearch, "p1", true)
			require.NoError(t, err)
			require.Equal(t, "unsupported", e.Status)
			_, err = rt.SetCredential(ctx, scope, 2, "one", "changed")
			require.NoError(t, err)
			st, err = rt.Read(ctx, scope.Group)
			require.NoError(t, err)
			observed, err = rt.EvidenceFor(ctx, scope, st.Draft)
			require.NoError(t, err)
			require.Equal(t, "unknown", observed[0].Status)
		})
	}
}

func TestResponsesCaptureProbe(t *testing.T) {
	for _, mode := range []string{"json_object", "json_schema"} {
		t.Run(mode, func(t *testing.T) {
			type request struct {
				Text  struct{ Format map[string]any }
				Input []struct {
					Role    string
					Content json.RawMessage
				}
				ResponseFormat json.RawMessage `json:"response_format"`
			}
			sent := make(chan request, 1)
			rt := mockRuntime(t, config.DriverSqlite3, func(w http.ResponseWriter, r *http.Request) {
				var body request
				if r.URL.Path != "/v1/responses" || json.NewDecoder(r.Body).Decode(&body) != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				sent <- body
				_, _ = fmt.Fprint(w, `{"id":"resp_1","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"fields\":[{\"kind\":\"total\",\"value\":\"125.00\",\"page\":1,\"uncertain\":false}]}"}]}]}`)
			})
			ctx := t.Context()
			scope := addScope(t, rt.db)
			target := &rt.options.TestTargets[0]
			target.Source, target.Features, target.Data = sourceKeyless, []string{FeatureInvoice}, []string{classDocuments, "photos"}
			d := testDraft()
			d.Profiles[0] = Profile{ID: "p1", Name: "Receipt", Connection: "one", Model: "private/reader", Operation: opResponses, OutputMode: mode, OutputLimit: 2000}
			d.Assignments = map[string]Assignment{FeatureInvoice: {Mode: ModeAssigned, Profile: "p1", Data: target.Data}}
			version, err := rt.SaveDraft(ctx, scope, 0, d)
			require.NoError(t, err)
			result, err := rt.Probe(ctx, scope, version, FeatureInvoice, "p1", true)
			require.NoError(t, err)
			require.Equal(t, supportedStatus, result.Status)
			require.Equal(t, 1, result.Attempts)
			body := <-sent
			require.Nil(t, body.ResponseFormat)
			require.Len(t, body.Input, 2)
			require.Equal(t, "system", body.Input[0].Role)
			require.Contains(t, string(body.Input[1].Content), "input_image")
			require.Equal(t, mode, body.Text.Format["type"])
			if mode == "json_object" {
				require.Len(t, body.Text.Format, 1)
				require.Contains(t, string(body.Input[0].Content), "garage_capture")
			} else {
				require.Equal(t, "garage_capture", body.Text.Format["name"])
				require.Contains(t, body.Text.Format, "schema")
			}
		})
	}
}
