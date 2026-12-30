package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	reasoningItem = `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"gAAAA-opaque"}`
	callItem      = `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"echo","arguments":"{\"value\":\"x\"}","status":"completed"}`
	messageItem   = `{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"done","annotations":[]}]}`
)

func responsesReplyJSON(status string, in, out int, items ...string) string {
	return `{"id":"resp_1","object":"response","created_at":1,"model":"m","status":"` + status + `","output":[` + strings.Join(items, ",") +
		`],"usage":{"input_tokens":` + itoa(in) + `,"output_tokens":` + itoa(out) + `,"total_tokens":` + itoa(in+out) + `}}`
}

func itoa(n int) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

func TestConverse_ResponsesBuildsRequest(t *testing.T) {
	s := &scripted{replies: []string{responsesReplyJSON("completed", 10, 2, messageItem)}}
	_, b := converseFixture(t, opResponses, FeatureEnrichIdentify, s, visionProfile)
	msgs := []Message{
		{Role: roleSystem, Text: "s"},
		{Role: "user", Text: "u", Images: [][]byte{picture(t, 8, 8)}},
		{Role: roleAssistant, Calls: []ToolCall{{ID: call1, Name: "echo", Arguments: json.RawMessage(`{"value":"x"}`)}},
			Opaque: []json.RawMessage{json.RawMessage(`{"type":"reasoning","id":"rs_1","encrypted_content":"..."}`),
				json.RawMessage(`{"type":"function_call","call_id":"call_1","name":"echo","arguments":"{\"value\":\"x\"}"}`)}},
		{Role: "tool", CallID: call1, Text: `{"ok":true}`},
	}
	_, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	body := s.body(t, 0)
	var sent struct {
		Input []struct {
			Content []struct {
				ImageURL string `json:"image_url"`
			}
		}
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	url := sent.Input[1].Content[1].ImageURL
	dataURL(t, url)
	require.JSONEq(t, `{"model":"m","store":false,"include":["reasoning.encrypted_content"],
 "input":[
  {"role":"system","content":[{"type":"input_text","text":"s"}]},
  {"role":"user","content":[{"type":"input_text","text":"u"},{"type":"input_image","image_url":"`+url+`"}]},
  {"type":"reasoning","id":"rs_1","encrypted_content":"..."},
  {"type":"function_call","call_id":"call_1","name":"echo","arguments":"{\"value\":\"x\"}"},
  {"type":"function_call_output","call_id":"call_1","output":"{\"ok\":true}"}],
 "tools":[{"type":"function","name":"echo","description":"d","parameters":{"type":"object"}}],
 "tool_choice":"auto","max_output_tokens":4096,"reasoning":{"effort":"low"}}`, string(body))
}

func TestConverse_ResponsesRequireAndRebuiltHistory(t *testing.T) {
	s := &scripted{replies: []string{responsesReplyJSON("completed", 10, 2, callItem)}}
	_, b := converseFixture(t, opResponses, FeatureEnrichRecord, s, func(_ *Target, d *Settings) { d.Profiles[0].Reasoning = "" })
	// A turn that did not come from this format has no items to replay and is rebuilt.
	msgs := []Message{
		{Role: "user", Text: "u"},
		{Role: roleAssistant, Text: "thinking aloud", Calls: []ToolCall{{ID: "call_9", Name: "echo", Arguments: json.RawMessage(`{"value":"y"}`)}}},
		{Role: "tool", CallID: "call_9", Text: "ok"},
	}
	_, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "echo")
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"m","store":false,
 "input":[
  {"role":"user","content":[{"type":"input_text","text":"u"}]},
  {"role":"assistant","content":[{"type":"output_text","text":"thinking aloud"}]},
  {"type":"function_call","call_id":"call_9","name":"echo","arguments":"{\"value\":\"y\"}"},
  {"type":"function_call_output","call_id":"call_9","output":"ok"}],
 "tools":[{"type":"function","name":"echo","description":"d","parameters":{"type":"object"}}],
 "tool_choice":{"type":"function","name":"echo"},"max_output_tokens":4096}`, string(s.body(t, 0)))
}

func TestConverse_ResponsesParsesFunctionCalls(t *testing.T) {
	second := strings.Replace(strings.Replace(callItem, call1, "call_2", 1), "fc_1", "fc_2", 1)
	s := &scripted{replies: []string{responsesReplyJSON("completed", 100, 20, reasoningItem, callItem, second)}}
	rt, b := converseFixture(t, opResponses, FeatureEnrichRecord, s, func(g *Target, _ *Settings) { tokenPrice(g, 2000000, 8000000) })
	turn, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	require.Empty(t, turn.Text)
	require.Equal(t, []ToolCall{
		{ID: call1, Name: "echo", Arguments: json.RawMessage(`{"value":"x"}`)},
		{ID: "call_2", Name: "echo", Arguments: json.RawMessage(`{"value":"x"}`)},
	}, turn.Calls)
	require.Len(t, turn.Opaque, 3)
	require.JSONEq(t, reasoningItem, string(turn.Opaque[0]))
	require.JSONEq(t, callItem, string(turn.Opaque[1]))
	require.Equal(t, int64(100), turn.Input)
	require.Equal(t, int64(20), turn.Output)
	require.True(t, turn.CostKnown)
	require.Equal(t, int64(360), turn.CostMicros)
	spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
	require.NoError(t, err)
	require.Equal(t, int64(360), spent)
}

func TestConverse_ResponsesReplaysOpaqueItems(t *testing.T) {
	bare := `{"type":"reasoning","id":"rs_bare","summary":[]}`
	s := &scripted{replies: []string{
		responsesReplyJSON("completed", 10, 2, reasoningItem, bare, callItem),
		responsesReplyJSON("completed", 10, 2, messageItem),
	}}
	_, b := converseFixture(t, opResponses, FeatureEnrichRecord, s, nil)
	msgs := []Message{{Role: roleSystem, Text: "s"}, {Role: "user", Text: "u"}}
	first, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	msgs = append(msgs, Message{Role: roleAssistant, Text: first.Text, Calls: first.Calls, Opaque: first.Opaque},
		Message{Role: "tool", CallID: first.Calls[0].ID, Text: `{"ok":true}`})
	second, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "")
	require.NoError(t, err)
	require.Equal(t, "done", second.Text)
	require.Empty(t, second.Calls)
	var sent struct {
		Input []json.RawMessage
	}
	require.NoError(t, json.Unmarshal(s.body(t, 1), &sent))
	require.Len(t, sent.Input, 5)
	require.JSONEq(t, reasoningItem, string(sent.Input[2]), "the reasoning item is replayed unchanged")
	require.JSONEq(t, callItem, string(sent.Input[3]), "the function call is replayed unchanged")
	require.JSONEq(t, `{"type":"function_call_output","call_id":"call_1","output":"{\"ok\":true}"}`, string(sent.Input[4]))
	require.NotContains(t, string(s.body(t, 1)), "rs_bare", "a reasoning item with no encrypted content cannot be resolved without storage")
}

func TestConverse_ResponsesRejectsBadReplies(t *testing.T) {
	refusal := `{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"refusal","refusal":"no"}]}`
	for name, reply := range map[string]string{
		"incomplete":  responsesReplyJSON("incomplete", 10, 2, messageItem),
		"failed":      responsesReplyJSON("failed", 10, 2),
		"empty":       responsesReplyJSON("completed", 10, 2, reasoningItem),
		"arguments":   responsesReplyJSON("completed", 10, 2, strings.Replace(callItem, `"{\"value\":\"x\"}"`, `"{"`, 1)),
		"no call id":  responsesReplyJSON("completed", 10, 2, strings.Replace(callItem, `"call_id":"call_1",`, ``, 1)),
		"duplicate":   responsesReplyJSON("completed", 10, 2, callItem, callItem),
		"refusal":     responsesReplyJSON("completed", 10, 2, refusal),
		"not objects": `{"id":"resp_1","object":"response","status":"completed","output":[1]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := &scripted{replies: []string{reply}}
			_, b := converseFixture(t, opResponses, FeatureEnrichRecord, s, nil)
			_, err := b.Converse(t.Context(), []Message{{Role: "user", Text: "u"}}, []ToolSpec{echoTool}, "")
			require.ErrorIs(t, err, errProtocol)
		})
	}
}

func TestConverse_SameConversationOnBothFormats(t *testing.T) {
	for _, tc := range []struct {
		op      string
		replies []string
	}{
		{opChat, []string{chatCalls(10, 2, [3]string{call1, "echo", `{"value":"x"}`}), chatText("done", 10, 2)}},
		{opResponses, []string{responsesReplyJSON("completed", 10, 2, reasoningItem, callItem), responsesReplyJSON("completed", 10, 2, messageItem)}},
	} {
		t.Run(tc.op, func(t *testing.T) {
			s := &scripted{replies: tc.replies}
			_, b := converseFixture(t, tc.op, FeatureEnrichRecord, s, nil)
			msgs := []Message{{Role: roleSystem, Text: "Call echo, then answer."}, {Role: "user", Text: "go"}}
			turn, err := b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "echo")
			require.NoError(t, err)
			require.Len(t, turn.Calls, 1)
			require.Equal(t, "echo", turn.Calls[0].Name)
			require.JSONEq(t, `{"value":"x"}`, string(turn.Calls[0].Arguments))
			msgs = append(msgs, Message{Role: roleAssistant, Text: turn.Text, Calls: turn.Calls, Opaque: turn.Opaque},
				Message{Role: "tool", CallID: turn.Calls[0].ID, Text: `{"value":"x"}`})
			turn, err = b.Converse(t.Context(), msgs, []ToolSpec{echoTool}, "")
			require.NoError(t, err)
			require.Equal(t, "done", turn.Text)
			require.Empty(t, turn.Calls)
			require.Equal(t, 2, s.count())
		})
	}
}
