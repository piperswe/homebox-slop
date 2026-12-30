package ai

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// scripted is a provider that records each request body and replays replies in order.
type scripted struct {
	mu      sync.Mutex
	bodies  [][]byte
	replies []string
	path    string
	delay   time.Duration
	hold    chan struct{}
	// fail is how many requests, from the first, are answered with a 500.
	fail int
	// respond, when set, chooses the reply and an optional gate from the request.
	respond func(body []byte) (reply string, gate <-chan struct{})
}

func (s *scripted) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.bodies = append(s.bodies, raw)
	n := len(s.bodies)
	reply := ""
	if len(s.replies) > 0 {
		reply = s.replies[min(n, len(s.replies))-1]
	}
	path, delay, respond := s.path, s.delay, s.respond
	failed := n <= s.fail
	var hold <-chan struct{} = s.hold
	s.mu.Unlock()
	if path != "" && r.URL.Path != path {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if respond != nil {
		reply, hold = respond(raw)
	}
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if failed {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_, _ = io.WriteString(w, reply)
}

func (s *scripted) body(t *testing.T, i int) []byte {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Greater(t, len(s.bodies), i)
	return s.bodies[i]
}

func (s *scripted) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

// converseFixture binds a draft profile for one enrichment feature to a scripted provider.
func converseFixture(t *testing.T, op, feature string, s *scripted, edit func(*Target, *Settings)) (*Runtime, Binding) {
	t.Helper()
	db := fixtureDB(t, config.DriverSqlite3)
	g := enrichTarget()
	g.Source, g.Concurrency = sourceKeyless, 8
	d := enrichDraft()
	d.Connections[0].Concurrency = 8
	d.Profiles = []Profile{{ID: "p1", Name: "Agent", Connection: "one", Model: "m", Operation: op, OutputLimit: 4096, OutputMode: "json_schema", Reasoning: "low"}}
	d.Assignments = map[string]Assignment{}
	if edit != nil {
		edit(&g, &d)
	}
	policy := Options{ManualOnly: true}
	if s.path == "" {
		s.path = "/v1/" + op
	}
	server := newLocalServer(t, s.handler)
	g.Endpoint, g.Networks = server+"/v1", []string{"127.0.0.1/32"}
	require.True(t, g.validEndpoint())
	policy.TestTargets = []Target{g}
	rt := NewRuntime(NewStore(db, policy), embed.NewInferenceLimits(8))
	scope := addScope(t, rt.db)
	version, err := rt.SaveDraft(t.Context(), scope, 0, d)
	require.NoError(t, err)
	return rt, draftBinding(t, rt, scope, version, feature, "p1")
}

func draftBinding(t *testing.T, rt *Runtime, scope Scope, version int64, feature, id string) Binding {
	t.Helper()
	st, err := rt.Read(t.Context(), scope.Group)
	require.NoError(t, err)
	b, err := rt.binding(scope, st.Draft, version, feature, id)
	require.NoError(t, err)
	b.draft = true
	b.monthly = st.Draft.MonthlyMicros
	req, _ := requirement(feature)
	b.data = req.Data
	return b
}

func picture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

var echoTool = ToolSpec{Name: "echo", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}

func TestConverse_RejectsNonStageFeature(t *testing.T) {
	b := Binding{route: route{feature: FeatureTags, profile: Profile{Operation: opChat, OutputLimit: 10}}}
	_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.ErrorIs(t, err, ErrPolicy)
	b.feature = FeatureInvoice
	_, err = b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.ErrorIs(t, err, ErrPolicy)
}

func TestConverse_ValidatesInput(t *testing.T) {
	b := Binding{route: route{feature: FeatureEnrichRecord, profile: Profile{Operation: opChat, OutputLimit: 10}}, data: []string{"name"}}
	user := []Message{{Role: "user", Text: "u"}}
	many := make([]ToolSpec, 33)
	for i := range many {
		many[i] = ToolSpec{Name: "t" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Parameters: json.RawMessage(`{"type":"object"}`)}
	}
	for name, tc := range map[string]struct {
		msgs    []Message
		tools   []ToolSpec
		require string
	}{
		"tool name":         {user, []ToolSpec{{Name: "Echo", Parameters: json.RawMessage(`{}`)}}, ""},
		"long tool name":    {user, []ToolSpec{{Name: "a123456789012345678901234567890123456789012345678901234567890123x", Parameters: json.RawMessage(`{}`)}}, ""},
		"schema array":      {user, []ToolSpec{{Name: "echo", Parameters: json.RawMessage(`[]`)}}, ""},
		"schema invalid":    {user, []ToolSpec{{Name: "echo", Parameters: json.RawMessage(`{`)}}, ""},
		"duplicate tools":   {user, []ToolSpec{echoTool, echoTool}, ""},
		"too many tools":    {user, many, ""},
		"unknown required":  {user, []ToolSpec{echoTool}, "unknown_tool"},
		"no messages":       {nil, nil, ""},
		"unknown role":      {[]Message{{Role: "developer", Text: "u"}}, nil, ""},
		"tool without call": {[]Message{{Role: "tool", Text: "{}"}}, nil, ""},
		"assistant images":  {[]Message{{Role: roleAssistant, Text: "x", Images: [][]byte{{1}}}}, nil, ""},
		"calls on user":     {[]Message{{Role: "user", Text: "x", Calls: []ToolCall{{ID: "a", Name: "echo"}}}}, nil, ""},
	} {
		_, err := b.Converse(t.Context(), tc.msgs, tc.tools, tc.require)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

func TestConverse_ImagesNeedPhotosDataClass(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 10, 2)}}
	_, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(_ *Target, d *Settings) { d.Profiles[0].Vision = true })
	msgs := []Message{{Role: "user", Text: "u", Images: [][]byte{picture(t, 8, 8)}}}
	denied := b
	denied.data = []string{"name", classSerials}
	_, err := denied.Converse(t.Context(), msgs, nil, "")
	require.ErrorIs(t, err, ErrInvalid)
	blind := b
	blind.profile.Vision = false
	_, err = blind.Converse(t.Context(), msgs, nil, "")
	require.ErrorIs(t, err, ErrInvalid)
	require.Zero(t, s.count(), "nothing may leave before the class is checked")
	_, err = b.Converse(t.Context(), msgs, nil, "")
	require.NoError(t, err)
	require.Equal(t, 1, s.count())
}

func TestConverse_ImagesAreBoundedAndReencoded(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 10, 2)}}
	_, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(_ *Target, d *Settings) { d.Profiles[0].Vision = true })
	seven := make([][]byte, 7)
	for i := range seven {
		seven[i] = picture(t, 4, 4)
	}
	_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u", Images: seven}}, nil, "")
	require.ErrorIs(t, err, ErrInvalid)
	// Images in earlier messages are sent again, so they count toward the turn.
	_, err = b.Converse(t.Context(), []Message{{Role: "user", Text: "a", Images: seven[:4]}, {Role: "user", Text: "b", Images: seven[:3]}}, nil, "")
	require.ErrorIs(t, err, ErrInvalid)
	_, err = b.Converse(t.Context(), []Message{{Role: "user", Text: "u", Images: [][]byte{[]byte("not an image")}}}, nil, "")
	require.ErrorIs(t, err, ErrInvalid)
	require.Zero(t, s.count())

	_, err = b.Converse(t.Context(), []Message{{Role: "user", Text: "u", Images: [][]byte{picture(t, 3136, 784), picture(t, 40, 30)}}}, nil, "")
	require.NoError(t, err)
	var sent struct {
		Messages []struct {
			Content []struct {
				Type     string
				ImageURL struct{ URL string } `json:"image_url"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(s.body(t, 0), &sent))
	parts := sent.Messages[0].Content
	require.Len(t, parts, 3)
	for i, want := range []image.Point{{X: 1568, Y: 392}, {X: 40, Y: 30}} {
		raw := dataURL(t, parts[i+1].ImageURL.URL)
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		require.NoError(t, err, "every image is sent as JPEG")
		require.Equal(t, want, image.Pt(cfg.Width, cfg.Height))
	}
}

func newLocalServer(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	return server.URL
}

func dataURL(t *testing.T, url string) []byte {
	t.Helper()
	const prefix = "data:image/jpeg;base64,"
	require.True(t, strings.HasPrefix(url, prefix))
	raw, err := base64.StdEncoding.DecodeString(url[len(prefix):])
	require.NoError(t, err)
	return raw
}

func chatText(text string, in, out int) string {
	raw, _ := json.Marshal(map[string]any{"id": "chatcmpl-1", "object": "chat.completion", keyModel: "m",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}},
		"usage":   map[string]int{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out}})
	return string(raw)
}

func chatCalls(in, out int, calls ...[3]string) string {
	list := make([]any, len(calls))
	for i, call := range calls {
		list[i] = map[string]any{"id": call[0], "type": "function", "function": map[string]string{"name": call[1], "arguments": call[2]}}
	}
	raw, _ := json.Marshal(map[string]any{"id": "chatcmpl-1", "object": "chat.completion", keyModel: "m",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{"role": "assistant", "content": nil, "tool_calls": list}}},
		"usage":   map[string]int{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out}})
	return string(raw)
}

func converseDB(t *testing.T) *sql.DB { return fixtureDB(t, config.DriverSqlite3) }

// captureRuntime binds a Garage invoice profile with a token price to a scripted provider.
func captureRuntime(t *testing.T, db *sql.DB, s *scripted) (*Runtime, Scope, int64) {
	t.Helper()
	if s.path == "" {
		s.path = "/v1/" + opChat
	}
	g := testTarget()
	g.Source, g.Features, g.Data = sourceKeyless, []string{FeatureInvoice}, []string{classDocuments, FeaturePhotos}
	g.Endpoint, g.Networks = newLocalServer(t, s.handler)+"/v1", []string{"127.0.0.1/32"}
	g.Prices = map[string]Price{"m": {InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000)}}
	require.True(t, g.validEndpoint())
	rt := NewRuntime(NewStore(db, Options{ManualOnly: true, TestTargets: []Target{g}}), embed.NewInferenceLimits(4))
	scope := addScope(t, db)
	d := testDraft()
	d.Profiles[0] = Profile{ID: "p1", Name: "Receipt", Connection: "one", Model: "m", Operation: opChat, OutputMode: "json_schema", OutputLimit: 2000}
	d.Assignments = map[string]Assignment{FeatureInvoice: {Mode: ModeAssigned, Profile: "p1", Data: g.Data}}
	version, err := rt.SaveDraft(t.Context(), scope, 0, d)
	require.NoError(t, err)
	return rt, scope, version
}
