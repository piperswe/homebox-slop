package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestManagedTagReview(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	group, err := f.repos.Groups.GroupCreate(t.Context(), "Managed tags", uuid.Nil)
	require.NoError(t, err)
	ctx := Context{Context: t.Context(), GID: group.ID, UID: uuid.New()}
	create := func(name string) uuid.UUID {
		tag, err := f.repos.Tags.Create(ctx, group.ID, repo.TagCreate{Name: name})
		require.NoError(t, err)
		return tag.ID
	}
	first, selected := create("Camera"), create("Tripod")
	create("Lenses")
	const model = "private/classifier"
	var calls atomic.Int32
	type request struct {
		Model, State string
		Provider     map[string]any
		Questions    map[string]struct{ Instructions string }
	}
	received := make(chan request, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n > 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var body request
		if r.URL.Path != "/api/v1/decisions" || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- body
		if n == 3 {
			_, _ = fmt.Fprint(w, `{"answers":{"t0":{"type":"noul","noul":0.30}}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"answers":{"t0":{"type":"noul","noul":0.70},"t1":{"type":"noul","noul":0.69}}}`)
	}))
	defer server.Close()
	g := ai.Grant{ID: "tags", Groups: []string{group.ID.String()}, Provider: "openrouter", Endpoint: server.URL + "/api/v1", Networks: []string{aiLoopbackNetwork}, Features: []string{ai.FeatureTags}, Data: []string{"name", "paths"}, Source: "keyless", Version: 1, Attempts: 1, Timeout: 15, Concurrency: 1}
	rt := ai.NewRuntime(ai.NewStore(f.client.Sql(), ai.Policy{Enabled: true, ManualOnly: true, Grants: []ai.Grant{g}}), embed.NewInferenceLimits(3))
	svc := f.svc.TagSuggestions
	svc.runtime = rt
	scope := scopeFor(ctx)
	settings := ai.Settings{
		Connections: []ai.Connection{{ID: "one", Name: "Local", Grant: g.ID, Enabled: true, Attempts: 1, Concurrency: 1, Timeout: 15}},
		Profiles:    []ai.Profile{{ID: "p", Name: "Decide", Connection: "one", Model: model, Operation: "decisions", ReviewSelected: true}},
		Assignments: map[string]ai.Assignment{ai.FeatureTags: {Mode: ai.ModeAssigned, Profile: "p", Data: g.Data}},
	}
	version, err := rt.SaveDraft(ctx, scope, 0, settings)
	require.NoError(t, err)
	ev, err := rt.Probe(ctx, scope, version, ai.FeatureTags, "p", true)
	require.NoError(t, err)
	require.Equal(t, "supported", ev.Status)
	require.Contains(t, (<-received).State, "White square")
	plan, err := rt.Plan(ctx, scope, version, false)
	require.NoError(t, err)
	require.Empty(t, plan.Blocked)
	require.Len(t, plan.Flows, 1)
	_, err = rt.Apply(ctx, scope, ai.Approval{Version: version, Digest: plan.Digest, Approve: []string{plan.Flows[0].Digest}}, false)
	require.NoError(t, err)
	m := svc.EffectiveModel(ctx)
	require.True(t, m.Review)
	require.False(t, m.Vision)
	draft := TagDraft{Name: "Mirrorless", Description: "private", Manufacturer: "private", ModelNumber: "private", Selected: []uuid.UUID{selected}}
	_, err = svc.Decide(ctx, draft, nil, true)
	require.ErrorIs(t, err, ErrCaptureConsent)
	draft.Flow = m.Flow
	_, err = svc.Decide(ctx, draft, [][]byte{{1}}, false)
	require.ErrorIs(t, err, capture.ErrFile)
	require.EqualValues(t, 1, calls.Load())
	check := func() request {
		body := <-received
		require.Equal(t, model, body.Model)
		require.JSONEq(t, `{"name":"Mirrorless"}`, body.State)
		require.Equal(t, map[string]any{"zdr": true, "data_collection": "deny", "allow_fallbacks": false}, body.Provider)
		return body
	}
	ids, err := svc.Suggest(ctx, draft, nil)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{first}, ids)
	body := check()
	require.Len(t, body.Questions, 2)
	require.Contains(t, body.Questions["t0"].Instructions, "Camera")
	require.Contains(t, body.Questions["t1"].Instructions, "Lenses")
	ids, err = svc.Decide(ctx, draft, nil, true)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{selected}, ids)
	body = check()
	require.Len(t, body.Questions, 1)
	require.Contains(t, body.Questions["t0"].Instructions, "Tripod")
	ids, err = svc.Decide(ctx, draft, nil, true)
	require.ErrorIs(t, err, capture.ErrBusy)
	require.Nil(t, ids)
	require.EqualValues(t, 4, calls.Load())
}
