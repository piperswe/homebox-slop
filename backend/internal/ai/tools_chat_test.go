package ai

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	callA = "call_a"
	call1 = "call_1"
)

func conversation() []Message {
	return []Message{
		{Role: roleSystem, Text: "s"},
		{Role: "user", Text: "u"},
		{Role: roleAssistant, Calls: []ToolCall{{ID: call1, Name: "echo", Arguments: json.RawMessage(`{"value":"x"}`)}}},
		{Role: "tool", CallID: call1, Text: `{"ok":true}`},
	}
}

func TestConverse_ChatBuildsRequest(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 10, 2)}}
	_, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(_ *Target, d *Settings) { d.Profiles[0].Vision = true })
	msgs := conversation()
	msgs[1].Images = [][]byte{picture(t, 8, 8)}
	_, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	var sent struct {
		Messages []struct {
			Content json.RawMessage
		}
	}
	body := s.body(t, 0)
	require.NoError(t, json.Unmarshal(body, &sent))
	var parts []struct {
		ImageURL struct{ URL string } `json:"image_url"`
	}
	require.NoError(t, json.Unmarshal(sent.Messages[1].Content, &parts))
	url := parts[1].ImageURL.URL
	dataURL(t, url)
	require.JSONEq(t, `{"model":"m","messages":[
  {"role":"system","content":"s"},
  {"role":"user","content":[{"type":"text","text":"u"},{"type":"image_url","image_url":{"url":"`+url+`"}}]},
  {"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"echo","arguments":"{\"value\":\"x\"}"}}]},
  {"role":"tool","tool_call_id":"call_1","content":"{\"ok\":true}"}],
 "tools":[{"type":"function","function":{"name":"echo","description":"d","parameters":{"type":"object"}}}],
 "tool_choice":"auto","max_tokens":4096,"reasoning_effort":"low"}`, string(body))
}

func TestConverse_ChatOmitsUnsetOptions(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 10, 2)}}
	half := 0.5
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(_ *Target, d *Settings) {
		d.Profiles[0].Reasoning, d.Profiles[0].Temperature, d.Profiles[0].OutputLimit = "", &half, 900
	})
	_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"m","messages":[{"role":"user","content":"u"}],"max_tokens":900,"temperature":0.5}`, string(s.body(t, 0)))
}

func TestConverse_ChatParsesToolCalls(t *testing.T) {
	s := &scripted{replies: []string{chatCalls(10, 2, [3]string{callA, "echo", `{"value":"x"}`}, [3]string{"call_b", "lookup", ""})}}
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
	turn, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	require.Empty(t, turn.Text)
	require.Equal(t, []ToolCall{
		{ID: callA, Name: "echo", Arguments: json.RawMessage(`{"value":"x"}`)},
		{ID: "call_b", Name: "lookup", Arguments: json.RawMessage(`{}`)},
	}, turn.Calls)
}

func TestConverse_ChatParsesText(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 10, 2)}}
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
	turn, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	require.Equal(t, "done", turn.Text)
	require.Empty(t, turn.Calls)
	require.Empty(t, turn.Opaque)
}

func TestConverse_ChatRequireForcesTool(t *testing.T) {
	s := &scripted{replies: []string{chatCalls(10, 2, [3]string{callA, "echo", `{}`})}}
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
	_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "echo")
	require.NoError(t, err)
	var sent struct {
		ToolChoice json.RawMessage `json:"tool_choice"`
	}
	require.NoError(t, json.Unmarshal(s.body(t, 0), &sent))
	require.JSONEq(t, `{"type":"function","function":{"name":"echo"}}`, string(sent.ToolChoice))
}

func TestConverse_ChatRejectsBadReplies(t *testing.T) {
	cut := strings.Replace(chatText("partial", 10, 2), `"finish_reason":"stop"`, `"finish_reason":"length"`, 1)
	for name, reply := range map[string]string{
		"arguments":    chatCalls(10, 2, [3]string{callA, "echo", `{`}),
		"array":        chatCalls(10, 2, [3]string{callA, "echo", `[]`}),
		"missing id":   chatCalls(10, 2, [3]string{"", "echo", `{}`}),
		"duplicate id": chatCalls(10, 2, [3]string{"a", "echo", `{}`}, [3]string{"a", "echo", `{}`}),
		"tool name":    chatCalls(10, 2, [3]string{"a", "Echo It", `{}`}),
		"truncated":    cut,
		"empty":        chatText("", 10, 2),
		"no choices":   `{"id":"chatcmpl-1","object":"chat.completion","choices":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{replies: []string{reply}}
			_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
			_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "")
			require.ErrorIs(t, err, errProtocol)
		})
	}
}

func testRate(n int64) *int64 { return &n }

func tokenPrice(g *Target, in, out int64) {
	g.Prices = map[string]Price{"m": {InputPerMillion: testRate(in), OutputPerMillion: testRate(out)}}
}

func TestConverse_ReportsUsageAndCost(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 100, 20)}}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, _ *Settings) { tokenPrice(g, 2000000, 8000000) })
	turn, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.NoError(t, err)
	require.Equal(t, int64(100), turn.Input)
	require.Equal(t, int64(20), turn.Output)
	require.True(t, turn.CostKnown)
	require.Equal(t, int64(200+160), turn.CostMicros)
	// With no cap the spend is still recorded.
	spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(360), spent)

	unpriced := &scripted{replies: []string{chatText("done", 100, 20)}}
	_, b = converseFixture(t, opChat, FeatureEnrichRecord, unpriced, nil)
	turn, err = b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.NoError(t, err)
	require.False(t, turn.CostKnown)
	require.Zero(t, turn.CostMicros)
}

// reserved is what one text turn holds while it is in flight.
func turnReserve(body []byte, limit, in, out int64) int64 {
	return ((int64(len(body))*2+4096)*in+999999)/1000000 + (limit*out+999999)/1000000
}

func TestConverse_ReservesAndSettlesUnderMonthlyCap(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 100, 20)}, hold: make(chan struct{})}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, _ *Settings) { tokenPrice(g, 1000000, 1000000) })
	msgs := []Message{{Role: "user", Text: "u"}}
	ctx := t.Context()
	// Learn the size of one reservation from an uncapped call held in flight.
	done := make(chan error, 1)
	go func() { _, err := b.Converse(ctx, msgs, nil, ""); done <- err }()
	require.Eventually(t, func() bool { return s.count() == 1 }, 5*time.Second, 5*time.Millisecond)
	held, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	r := turnReserve(s.body(t, 0), 4096, 1000000, 1000000)
	require.Equal(t, r, held, "an open reservation counts as spend")
	close(s.hold)
	require.NoError(t, <-done)
	spent, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(120), spent, "settlement replaces the reservation with the real usage")

	// Room for the settled spend plus one reservation, and one token short of a second.
	b.monthly = 120 + 120 + r - 1
	s.mu.Lock()
	s.hold = nil
	s.mu.Unlock()
	_, err = b.Converse(ctx, msgs, nil, "")
	require.NoError(t, err)
	_, err = b.Converse(ctx, msgs, nil, "")
	require.ErrorIs(t, err, ErrBudget)
	require.Equal(t, 2, s.count(), "a refused turn is never sent")
	spent, err = rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(240), spent)
}

// K2: with nothing settled, four reservations of R fit a ceiling of 4R and a fifth does not.
func TestConverse_ConcurrentReservationsNeverPassCeiling(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 100, 20)}, hold: make(chan struct{})}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, _ *Settings) { tokenPrice(g, 1000000, 1000000) })
	msgs := []Message{{Role: "user", Text: "u"}}
	raw, err := b.body(chatTurn(b.profile, msgs, nil, ""))
	require.NoError(t, err)
	r := turnReserve(raw, 4096, 1000000, 1000000)
	b.monthly = 4 * r
	ctx := t.Context()
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.Converse(ctx, msgs, nil, "")
			results <- err
		}()
	}
	require.Eventually(t, func() bool { return s.count() == 4 }, 5*time.Second, 5*time.Millisecond)
	held, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, 4*r, held)
	_, err = b.Converse(ctx, msgs, nil, "")
	require.ErrorIs(t, err, ErrBudget)
	require.Equal(t, 4, s.count())
	close(s.hold)
	wg.Wait()
	for i := 0; i < 4; i++ {
		require.NoError(t, <-results)
	}
	spent, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(4*120), spent)
}

func visionProfile(_ *Target, d *Settings) { d.Profiles[0].Vision = true }

func photoTurn(t *testing.T) []Message {
	t.Helper()
	return []Message{{Role: "user", Text: "u", Images: [][]byte{picture(t, 1600, 1200)}}}
}

// D1 and K1: a photo is reserved at the owner's stated bound, never at its base64 length.
func TestConverse_PhotoUnderCeilingNeedsABound(t *testing.T) {
	const charged = 25000
	reply := chatText("done", charged+50, 20)
	ctx := t.Context()

	s := &scripted{replies: []string{chatText("done", 50, 20)}}
	_, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) { tokenPrice(g, 1000000, 1000000); visionProfile(g, d) })
	b.monthly = 1 << 40
	_, err := b.Converse(ctx, photoTurn(t), nil, "")
	require.ErrorIs(t, err, ErrBudget)
	require.ErrorContains(t, err, "imageTokens")
	require.Zero(t, s.count(), "an unbounded photo is refused before it leaves")
	// The same profile still takes text under the ceiling.
	_, err = b.Converse(ctx, []Message{{Role: "user", Text: "u"}}, nil, "")
	require.NoError(t, err)

	// L3: a request fee beside a positive input price does not bound the photo.
	s = &scripted{replies: []string{reply}}
	_, b = converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) {
		g.Prices = map[string]Price{"m": {Request: testRate(500), InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000)}}
		visionProfile(g, d)
	})
	b.monthly = 1 << 40
	_, err = b.Converse(ctx, photoTurn(t), nil, "")
	require.ErrorIs(t, err, ErrBudget)
	require.Zero(t, s.count())

	// A fixed request price bounds it, as it always has.
	s = &scripted{replies: []string{reply}}
	rt, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) {
		g.Prices = map[string]Price{"m": {Request: testRate(700)}}
		visionProfile(g, d)
	})
	b.monthly = 1 << 40
	_, err = b.Converse(ctx, photoTurn(t), nil, "")
	require.NoError(t, err)
	spent, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(700), spent)

	// With imageTokens the reservation is text plus the stated bound.
	s = &scripted{replies: []string{reply}, hold: make(chan struct{})}
	rt, b = converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) {
		g.Prices = map[string]Price{"m": {InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000), ImageTokens: testRate(26000)}}
		visionProfile(g, d)
	})
	b.monthly = 1 << 40
	done := make(chan error, 1)
	photo := photoTurn(t)
	go func() { _, err := b.Converse(ctx, photo, nil, ""); done <- err }()
	require.Eventually(t, func() bool { return s.count() == 1 }, 5*time.Second, 5*time.Millisecond)
	body := s.body(t, 0)
	var sent struct {
		Messages []struct {
			Content []struct {
				ImageURL struct{ URL string } `json:"image_url"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	inline := int64(len(sent.Messages[0].Content[1].ImageURL.URL) - len("data:image/jpeg;base64,"))
	require.Greater(t, inline, int64(20000), "the fixture is a real photo-sized payload")
	text := int64(len(body)) - inline
	held, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, text*2+4096+26000+4096, held)
	close(s.hold)
	require.NoError(t, <-done)
	spent, err = rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(charged+50+20), spent)
}

// L3: with no ceiling anywhere, a photo with no stated bound runs, its real
// cost is recorded even as the month's first charge, and nothing is suspended.
func TestConverse_UncappedPhotoRecordsRealSpend(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 25050, 20)}}
	rt, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) { tokenPrice(g, 1000000, 1000000); visionProfile(g, d) })
	ctx := t.Context()
	before, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Zero(t, before)
	turn, err := b.Converse(ctx, photoTurn(t), nil, "")
	require.NoError(t, err, "usage above an unbounded reservation is not a provider fault")
	require.Equal(t, int64(25070), turn.CostMicros)
	spent, err := rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(25070), spent)
	_, err = b.Converse(ctx, photoTurn(t), nil, "")
	require.NoError(t, err)

	// The settlement alone creates the month's row when no reservation did.
	free := &scripted{replies: []string{chatText("done", 25050, 20)}}
	rt, b = converseFixture(t, opChat, FeatureEnrichIdentify, free, func(g *Target, d *Settings) { tokenPrice(g, 1000000, 1000000); visionProfile(g, d) })
	res, err := rt.Reserve(ctx, Allowance{Scope: b.scope, Feature: b.feature, Profile: "p1", MaxInput: 10, Price: Price{InputPerMillion: testRate(0), OutputPerMillion: testRate(1000000)}}, 1)
	require.NoError(t, err)
	require.NoError(t, res.Attempt(ctx, false))
	require.NoError(t, res.Finish(ctx, time.Millisecond, false, 10, 30, bill{30, true, costManual}))
	spent, err = rt.MonthSpend(ctx, b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(30), spent)
}

// J1: a bounded reservation that the provider overruns is settled in full and reported.
func TestConverse_UsageAboveReservationIsAFault(t *testing.T) {
	s := &scripted{replies: []string{chatText("done", 100, 9000)}}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, d *Settings) {
		tokenPrice(g, 1000000, 1000000)
		d.Profiles[0].OutputLimit = 16
	})
	b.monthly = 1 << 40
	turn, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, nil, "")
	require.ErrorIs(t, err, ErrUsage)
	// The caller is told what the overrun cost, as the ledger is.
	require.True(t, turn.CostKnown)
	require.EqualValues(t, 9100, turn.CostMicros)
	spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(9100), spent)
}

// H11: an enrichment ceiling the AI layer cannot see still refuses an unpriced profile.
func TestConverse_UnpricedAndFreeUnderAnEnrichmentCeiling(t *testing.T) {
	msgs := []Message{{Role: "user", Text: "u"}}
	s := &scripted{replies: []string{chatText("done", 100, 20)}}
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
	_, err := b.Converse(t.Context(), msgs, nil, "")
	require.NoError(t, err, "with no ceiling anywhere an unpriced profile runs")
	_, err = b.Converse(WithCeiling(t.Context()), msgs, nil, "")
	require.ErrorIs(t, err, ErrBudget)
	require.ErrorContains(t, err, "no price")
	require.Equal(t, 1, s.count())

	for name, price := range map[string]Price{
		"zero request": {Request: testRate(0)},
		"zero tokens":  {InputPerMillion: testRate(0), OutputPerMillion: testRate(0)},
	} {
		s = &scripted{replies: []string{chatText("done", 100, 20)}}
		rt, b := converseFixture(t, opChat, FeatureEnrichIdentify, s, func(g *Target, d *Settings) {
			g.Prices = map[string]Price{"m": price}
			visionProfile(g, d)
		})
		b.monthly = 5
		turn, err := b.Converse(WithCeiling(t.Context()), photoTurn(t), nil, "")
		require.NoError(t, err, name)
		require.True(t, turn.CostKnown, name)
		require.Zero(t, turn.CostMicros, name)
		spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
		require.NoError(t, err)
		require.Zero(t, spent, name)
	}
}

// F1: capture also sends images over chat, and keeps failing closed under a cap.
func TestCaptureUnderMonthlyCapStillFailsClosed(t *testing.T) {
	s := &scripted{replies: []string{chatText(`{"fields":[]}`, 100, 20)}}
	db := converseDB(t)
	rt, scope, version := captureRuntime(t, db, s)
	b := draftBinding(t, rt, scope, version, FeatureInvoice, "p1")
	b.monthly = 1 << 40
	body := []byte(`{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,AAAA"}}]}],"response_format":{"type":"json_schema","json_schema":{"name":"x","schema":{"type":"object"}}}}`)
	_, err := b.generate(t.Context(), body)
	require.ErrorIs(t, err, ErrBudget)
	require.Zero(t, s.count())
	b.monthly = 0
	_, err = b.generate(t.Context(), body)
	require.NoError(t, err)
	spent, err := rt.MonthSpend(t.Context(), scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(120), spent, "uncapped capture records the measured cost")
}

// B5: a tool turn may run as long as the connection allows, and no longer.
func TestConverse_TurnHonoursConnectionTimeout(t *testing.T) {
	const unit = 10 * time.Millisecond
	msgs := []Message{{Role: "user", Text: "u"}}
	slow := func() *scripted { return &scripted{replies: []string{chatText("done", 10, 2)}, delay: 90 * unit} }

	s := slow()
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, nil)
	rt.unit = unit
	require.Equal(t, 120, b.connection.Timeout)
	started := time.Now()
	turn, err := b.Converse(t.Context(), msgs, nil, "")
	require.NoError(t, err, "a 90 second turn fits a 120 second connection")
	require.Equal(t, "done", turn.Text)
	require.GreaterOrEqual(t, time.Since(started), 90*unit)

	s = slow()
	rt, b = converseFixture(t, opChat, FeatureEnrichRecord, s, func(_ *Target, d *Settings) { d.Connections[0].Timeout = 25 })
	rt.unit = unit
	started = time.Now()
	_, err = b.Converse(t.Context(), msgs, nil, "")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(started), 80*unit, "the default connection still stops at 25 seconds")
}

func TestConverse_ReportedCostAndRouting(t *testing.T) {
	reply := strings.Replace(chatText("done", 10, 2), `"usage":{`, `"usage":{"cost":0.000027,`, 1)
	s := &scripted{replies: []string{reply}}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, _ *Settings) { g.Prices = map[string]Price{"m": {Request: testRate(50)}} })
	b.target.Provider = providerRouter
	b.monthly = 50
	turn, err := b.Converse(t.Context(), []Message{{Role: roleUser, Text: "hello"}}, nil, "")
	require.NoError(t, err)
	require.True(t, turn.CostKnown)
	require.EqualValues(t, 27, turn.CostMicros)
	require.Contains(t, string(s.body(t, 0)), `"zdr":true`)
	spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.EqualValues(t, 27, spent)
	b.monthly = 100
	b.target.Prices["m"] = Price{Request: testRate(0)}
	_, err = b.Converse(t.Context(), []Message{{Role: roleUser, Text: "hello"}}, nil, "")
	require.ErrorIs(t, err, ErrUsage)
	spent, err = rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.EqualValues(t, 54, spent)
}

// A turn that is retried reports what every attempt cost, as the ledger does.
func TestConverse_CostCoversEveryAttempt(t *testing.T) {
	twice := func(g *Target, d *Settings) { g.Attempts, d.Connections[0].Attempts = 2, 2 }
	s := &scripted{fail: 1, replies: []string{chatText("done", 10, 2)}}
	rt, b := converseFixture(t, opChat, FeatureEnrichRecord, s, func(g *Target, d *Settings) {
		twice(g, d)
		g.Prices = map[string]Price{"m": {Request: testRate(100)}}
	})
	turn, err := b.Converse(t.Context(), conversation(), nil, "")
	require.NoError(t, err)
	require.Equal(t, 2, s.count())
	require.True(t, turn.CostKnown)
	require.EqualValues(t, 200, turn.CostMicros)
	spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.EqualValues(t, 200, spent)

	// A failed attempt nobody can price leaves the whole turn's cost unknown.
	s = &scripted{fail: 1, replies: []string{strings.Replace(chatText("done", 10, 2), `"usage":{`, `"usage":{"cost":0.000027,`, 1)}}
	_, b = converseFixture(t, opChat, FeatureEnrichRecord, s, twice)
	b.target.Provider = providerRouter
	turn, err = b.Converse(t.Context(), conversation(), nil, "")
	require.NoError(t, err)
	require.Equal(t, 2, s.count())
	require.False(t, turn.CostKnown)
	require.EqualValues(t, 27, turn.CostMicros)
}

// A reply the provider charged for is counted even when it cannot be used.
func TestConverse_FailedTurnReportsItsCost(t *testing.T) {
	priced := func(g *Target, d *Settings) {
		g.Attempts, d.Connections[0].Attempts = 2, 2
		g.Prices = map[string]Price{"m": {Request: testRate(100)}}
	}
	cut := strings.Replace(chatText("done", 10, 2), `"finish_reason":"stop"`, `"finish_reason":"length"`, 1)
	require.Contains(t, cut, `"finish_reason":"length"`)
	_, b := converseFixture(t, opChat, FeatureEnrichRecord, &scripted{replies: []string{cut}}, priced)
	turn, err := b.Converse(t.Context(), conversation(), nil, "")
	require.Error(t, err)
	require.Empty(t, turn.Text)
	require.True(t, turn.CostKnown)
	require.EqualValues(t, 100, turn.CostMicros)
	require.EqualValues(t, 10, turn.Input)

	_, b = converseFixture(t, opChat, FeatureEnrichRecord, &scripted{fail: 2}, priced)
	turn, err = b.Converse(t.Context(), conversation(), nil, "")
	require.ErrorIs(t, err, ErrProvider)
	require.True(t, turn.CostKnown)
	require.EqualValues(t, 200, turn.CostMicros)
}
