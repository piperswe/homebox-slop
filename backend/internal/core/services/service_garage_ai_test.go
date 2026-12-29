package services

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const aiLoopbackNetwork = "127.0.0.1/32"

func TestManagedInvoiceConsent(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx, item := usageFixture(t, f)
	s := f.svc.Garage
	_, err := s.SaveVehicle(ctx, item.ID, repo.VehicleUpdate{Kind: captureFixtureVehicleKind, RequestKey: "managed-vehicle"}, usageTestNow)
	require.NoError(t, err)
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 80, 40))))
	attachment := captureAttachmentFixture(t, f, ctx, item, "invoice.png", original.Bytes())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"fields\":[{\"kind\":\"total\",\"value\":\"125.00\",\"page\":1,\"uncertain\":false}]}"}}]}`)
	}))
	defer server.Close()
	grant := ai.Grant{ID: "garage-loopback", Groups: []string{ctx.GID.String()}, Provider: "openai", Endpoint: server.URL + "/v1", Networks: []string{aiLoopbackNetwork}, Features: []string{ai.FeatureInvoice}, Data: []string{"photos", "documents"}, Source: "keyless", Version: 1, Attempts: 1, Timeout: 15, Concurrency: 1}
	rt := ai.NewRuntime(ai.NewStore(f.client.Sql(), ai.Policy{Enabled: true, ManualOnly: true, Grants: []ai.Grant{grant}}), embed.NewInferenceLimits(3))
	s.capture.runtime = rt
	scope := scopeFor(ctx)
	draft := ai.Settings{Connections: []ai.Connection{{ID: "one", Name: "Local", Grant: grant.ID, Enabled: true, Attempts: 1, Concurrency: 1, Timeout: 15}}, Profiles: []ai.Profile{{ID: "p", Name: "Invoice", Connection: "one", Model: "receipt-reader", Operation: "chat/completions", OutputMode: "json_schema", OutputLimit: 2000}}, Assignments: map[string]ai.Assignment{ai.FeatureInvoice: {Mode: ai.ModeAssigned, Profile: "p", Data: grant.Data}}}
	publish := func(retest bool) {
		st, err := rt.Read(ctx, scope.Group)
		require.NoError(t, err)
		v, err := rt.SaveDraft(ctx, scope, st.Version, draft)
		require.NoError(t, err)
		if retest {
			ev, err := rt.Probe(ctx, scope, v, ai.FeatureInvoice, "p", true)
			require.NoError(t, err)
			require.Equal(t, "supported", ev.Status)
		}
		plan, err := rt.Plan(ctx, scope, v, false)
		require.NoError(t, err)
		require.Empty(t, plan.Blocked)
		require.Len(t, plan.Flows, 1)
		require.Equal(t, retest, plan.Flows[0].Changed)
		_, err = rt.Apply(ctx, scope, ai.Approval{Version: v, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
		require.NoError(t, err)
	}
	preview := func() CaptureRun {
		p, err := s.PreviewCapture(ctx, item.ID, CaptureSelection{Task: ai.FeatureInvoice, AttachmentID: attachment})
		require.NoError(t, err)
		require.Equal(t, server.URL, p.Recipient)
		return CaptureRun{CaptureSelection: p.CaptureSelection, Provider: p.Provider, Token: p.Token, Consent: true}
	}
	publish(true)
	old := preview()
	draft.Profiles[0].OutputLimit++
	publish(true)
	before := calls.Load()
	_, err = s.RunCapture(ctx, item.ID, old, usageTestNow)
	require.ErrorIs(t, err, ErrCaptureConsent)
	require.Equal(t, before, calls.Load())
	next := preview()
	require.NotEqual(t, old.Token, next.Token)
	result, err := s.RunCapture(ctx, item.ID, next, usageTestNow)
	require.NoError(t, err)
	draft.WarningMicros = 1000
	publish(false)
	require.Equal(t, next.Token, preview().Token)
	duplicate, err := s.RunCapture(ctx, item.ID, next, usageTestNow)
	require.NoError(t, err)
	require.Equal(t, result.ID, duplicate.ID)
	require.Equal(t, before+1, calls.Load())
	require.Zero(t, f.client.ServiceVisit.Query().CountX(ctx))
}
