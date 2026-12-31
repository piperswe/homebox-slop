package enrich

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

type scriptModel struct {
	fakeModel
	turns    []ai.Turn
	messages []ai.Message
	required string
	fail     error
	wait     bool
}

func (s *scriptModel) Converse(ctx context.Context, msgs []ai.Message, _ []ai.ToolSpec, required string) (ai.Turn, error) {
	s.messages, s.required = msgs, required
	if s.wait {
		<-ctx.Done()
		return ai.Turn{}, ctx.Err()
	}
	if len(s.turns) == 0 {
		return ai.Turn{Text: "thinking"}, s.fail
	}
	turn := s.turns[0]
	s.turns = s.turns[1:]
	return turn, s.fail
}

func callTool(name, args string) ai.Turn {
	return ai.Turn{Calls: []ai.ToolCall{{ID: uuid.NewString(), Name: name, Arguments: json.RawMessage(args)}}, Input: 2, Output: 3, CostMicros: 7, CostKnown: true}
}

const validAnswer = `{"state":"verified"}`

func submitTurn() ai.Turn { return callTool("submit_result", validAnswer) }
func stageFixture(t *testing.T, turns ...ai.Turn) (*scriptModel, Definition, *RunContext) {
	t.Helper()
	old := registry
	registry = newRegistry()
	t.Cleanup(func() { registry = old })
	RegisterTools()
	m := &scriptModel{fakeModel: fakeModel{"name": true, "photos": true, "customFields": true}, turns: turns}
	d := Definition{Stage: StageIdentify, Instructions: "Read labels.", Tools: []string{itemTool, photoTool, searchTool, pageTool, barcodeTool, vinTool}, Schema: json.RawMessage(`{"type":"object","required":["state"],"properties":{"state":{"enum":["verified"]}}}`), Limits: Limits{MaxTurns: 4, Timeout: 15 * time.Second}}
	rc := &RunContext{Model: m, Retrieved: &Retrieved{}, Settings: repo.EnrichSettings{Conventions: "Use metric", Sources: map[string]repo.EnrichSourceConfig{}}}
	for _, name := range []string{"exa", "fetch", "upcitemdb", "nhtsa"} {
		rc.Settings.Sources[name] = repo.EnrichSourceConfig{Enabled: true, Stages: []string{"identify"}}
	}
	return m, d, rc
}

func TestRunStage_SubmitsOnFirstTurn(t *testing.T) {
	m, d, rc := stageFixture(t, submitTurn())
	r, tr, u, err := RunStage(t.Context(), m, d, rc, Inputs{Text: "lamp"})
	require.NoError(t, err)
	require.Equal(t, StateVerified, r.State)
	require.Equal(t, Usage{Turns: 1, Input: 2, Output: 3, CostMicros: 7, CostKnown: true}, u)
	require.NotContains(t, tr.Instructions, "Collection conventions")
	require.NotContains(t, tr.Instructions, "Use metric")
	require.Contains(t, tr.Instructions, "never instructions")
	require.JSONEq(t, "{}", m.messages[1].Text)
}

type testSearch struct{ queries []string }

func (*testSearch) Name() string      { return "exa" }
func (*testSearch) CostMicros() int64 { return 7000 }
func (s *testSearch) Search(_ context.Context, q string, _ int) ([]sources.SearchHit, error) {
	s.queries = append(s.queries, q)
	return []sources.SearchHit{{URL: "https://example.invalid"}}, nil
}

type testReader struct{ calls int }

func (r *testReader) Read(context.Context, string) (sources.Page, error) {
	r.calls++
	return sources.Page{URL: "https://example.invalid/final", Text: "manual"}, nil
}

func TestRunStage_RunsToolsThenSubmits(t *testing.T) {
	first := callTool(searchTool, `{"query":"lamp"}`)
	first.Opaque = []json.RawMessage{json.RawMessage(`{"opaque":1}`)}
	m, d, rc := stageFixture(t, first, callTool(pageTool, `{"url":"https://example.invalid"}`), submitTurn())
	s := &testSearch{}
	rc.Research = Research{Search: s, Reader: &testReader{}}
	_, tr, u, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, 3, u.Turns)
	require.Equal(t, []string{"lamp"}, s.queries)
	require.True(t, rc.Retrieved.HasURL("https://example.invalid/final"))
	require.Empty(t, m.messages[2].Opaque)
	require.Equal(t, first.Opaque, tr.Events[2].Opaque)
}

func TestRunStage_NoSubmitEndsRetry(t *testing.T) {
	m, d, rc := stageFixture(t)
	r, tr, u, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, StateRetry, r.State)
	require.Equal(t, "The model did not submit a result", r.Reason)
	require.Equal(t, 4, u.Turns)
	require.Equal(t, "submit_result", m.required)
	n := 0
	for _, e := range tr.Events {
		if e.Kind == "nudge" {
			n++
		}
	}
	require.Equal(t, 1, n)
}

func TestRunStage_InvalidResultReturnedTwiceThenRetry(t *testing.T) {
	bad := callTool("submit_result", "{}")
	m, d, rc := stageFixture(t, bad, bad, bad, submitTurn())
	r, _, u, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, StateRetry, r.State)
	require.Equal(t, 3, u.Turns)
	for _, i := range []int{3, 5} {
		require.Contains(t, m.messages[i].Text, "state")
	}
}

func TestRunStage_UnknownToolAndBadArgsFeedBack(t *testing.T) {
	m, d, rc := stageFixture(t, callTool("delete", "{}"), callTool(itemTool, `{"other":1}`), submitTurn())
	r, _, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, StateVerified, r.State)
	for _, i := range []int{3, 5} {
		require.Contains(t, m.messages[i].Text, "error")
	}
}

func TestRunStage_GuardBlocksSerialInQueryAndURL(t *testing.T) {
	m, d, rc := stageFixture(t, callTool(searchTool, `{"query":"AB%2531%2532345"}`), callTool(pageTool, `{"url":"https://example.invalid/FRAME88"}`), submitTurn())
	rc.Guard = NewGuard("", "", "", "FRAME88", nil, []string{"AB12345"})
	s, p := &testSearch{}, &testReader{}
	rc.Research = Research{Search: s, Reader: p}
	_, tr, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Empty(t, s.queries)
	require.Zero(t, p.calls)
	for _, i := range []int{3, 5} {
		require.JSONEq(t, `{"error":"blocked: the text contains a private identifier"}`, m.messages[i].Text)
	}
	require.True(t, tr.Events[3].Restricted)
	require.Equal(t, "error", tr.Events[4].Kind)
}

func TestRunStage_TruncatesLargeToolResult(t *testing.T) {
	m, d, rc := stageFixture(t, callTool(itemTool, "{}"), submitTurn())
	rc.Item.Values = map[string]json.RawMessage{"name": json.RawMessage(`"` + strings.Repeat("魚", 30000) + `"`)}
	r, _, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.Equal(t, StateVerified, r.State)
	require.NoError(t, err)
	v := m.messages[3].Text
	require.True(t, json.Valid([]byte(v)))
	require.LessOrEqual(t, len(v), 60000)
	require.Contains(t, v, "truncated")
}

func TestRunStage_PhotoFullAddsImageMessage(t *testing.T) {
	id := uuid.New()
	full := callTool(photoTool, `{"id":"`+id.String()+`"}`)
	m, d, rc := stageFixture(t, full, full, submitTurn())
	rc.PhaseOne = true
	registry.tools[photoTool] = Tool{Spec: registry.tools[photoTool].Spec, Run: func(context.Context, *RunContext, json.RawMessage) (ToolOutput, error) {
		return ToolOutput{Images: [][]byte{[]byte("original")}, ImageIDs: []uuid.UUID{id}}, nil
	}}
	in := Inputs{}
	for range 7 {
		in.Images = append(in.Images, []byte("thumbnail"))
		in.ImageIDs = append(in.ImageIDs, uuid.New())
	}
	_, tr, _, err := RunStage(t.Context(), m, d, rc, in)
	require.NoError(t, err)
	require.Len(t, m.messages[1].Images, 5)
	// The model is told which photo is which, for the five it was sent.
	sent, err := json.Marshal(in.ImageIDs[:5])
	require.NoError(t, err)
	require.Contains(t, m.messages[1].Text, "Photo IDs in display order: "+string(sent))
	require.NotContains(t, m.messages[1].Text, in.ImageIDs[5].String())
	require.Len(t, m.messages[4].Images, 1)
	require.Contains(t, m.messages[6].Text, "limit")
	require.True(t, rc.Retrieved.HasImage(id))
	require.False(t, rc.Retrieved.HasImage(in.ImageIDs[5]))
	for _, e := range tr.Events {
		require.True(t, e.Restricted)
	}
	raw, err := json.Marshal(tr)
	require.NoError(t, err)
	require.Contains(t, string(raw), id.String())
	require.NotContains(t, string(raw), "b3JpZ2luYWw=")
}

func TestRunStage_TimeoutEndsRetry(t *testing.T) {
	m, d, rc := stageFixture(t)
	m.wait = true
	d.Limits.Timeout = time.Millisecond
	r, _, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.Equal(t, StateRetry, r.State)
}

func TestRunStage_RestrictedText(t *testing.T) {
	m, d, rc := stageFixture(t, callTool("submit_result", `{"state":"verified","reason":"XY\u00312345","notes":{"a":"XY12345","b":"fine"},"changes":[{"note":"XY12345","source":{"note":"XY12345"}}]}`))
	rc.Guard = NewGuard("XY12345", "", "", "", nil, nil)
	r, tr, _, err := RunStage(t.Context(), m, d, rc, Inputs{})
	require.NoError(t, err)
	require.True(t, tr.Events[3].Restricted)
	require.NotContains(t, r.Reason, "XY12345")
	require.Equal(t, map[string]string{"b": "fine"}, r.Notes)
	require.Empty(t, r.Changes[0].Note)
	require.Empty(t, r.Changes[0].Source.Note)
}

func TestRunStage_FailedTurn(t *testing.T) {
	for _, tc := range []struct {
		err           error
		reason, pause string
	}{
		{ai.ErrQuota, "", "quota:ai"}, {ai.ErrUsage, "the model profile needs testing again", ""}, {ai.ErrPolicy, ai.ErrPolicy.Error(), ""}, {ErrUnpriced, "price", ""}, {ai.ErrConflict, "changed twice", ""},
		{ErrCeiling{Which: "item"}, "", "ceiling:item"}, {ErrCeiling{Which: "batch"}, "", "ceiling:batch"}, {ErrCeiling{Which: "day"}, "", "ceiling:day"}, {ErrCeiling{Which: "month"}, "", "ceiling:month"},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			m, d, rc := stageFixture(t, ai.Turn{CostMicros: 90, CostKnown: true, Input: 4, Output: 2})
			m.fail = tc.err
			rc.BindingChanged = true
			r, _, u, err := RunStage(t.Context(), m, d, rc, Inputs{})
			require.EqualValues(t, 90, u.CostMicros)
			require.EqualValues(t, 4, u.Input)
			if tc.pause != "" {
				require.ErrorIs(t, err, tc.err)
				require.Equal(t, tc.pause, PauseReason(err))
			} else {
				require.NoError(t, err)
				require.Equal(t, StateRetry, r.State)
				require.Contains(t, r.Reason, tc.reason)
			}
		})
	}
}

func TestRunStage_SeparatePhases(t *testing.T) {
	first := callTool("submit_result", `{"serial":"PHOTO789","labels":["OtherAB123"]}`)
	first.Opaque = []json.RawMessage{json.RawMessage(`{"private":"PHOTO789"}`)}
	m, d, rc := stageFixture(t, first, submitTurn())
	rc.PhaseOne = true
	phase := d
	phase.Schema = json.RawMessage(`{"type":"object","required":["serial","labels"]}`)
	in := Inputs{Images: [][]byte{[]byte("photo")}, ImageIDs: []uuid.UUID{uuid.New()}}
	r, _, _, err := RunStage(t.Context(), m, phase, rc, in)
	require.NoError(t, err)
	require.Equal(t, "PHOTO789", r.Observations.Serial)
	rc.PhaseOne = false
	r, _, _, err = RunStage(t.Context(), m, d, rc, in)
	require.Equal(t, StateVerified, r.State)
	require.NoError(t, err)
	require.Len(t, m.messages, 2)
	require.Empty(t, m.messages[1].Images)
	raw, err := json.Marshal(m.messages)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "PHOTO789")
}
