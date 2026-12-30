package ai

// Item shapes follow the OpenAI Responses guides, read in December 2026:
//
//   - Function calling: https://developers.openai.com/api/docs/guides/function-calling?api-mode=responses
//   - Reasoning without stored responses: https://developers.openai.com/api/docs/guides/reasoning?api-mode=responses
//   - Conversation state: https://developers.openai.com/api/docs/guides/conversation-state
//
// With store false a provider returns reasoning items with encrypted_content,
// and every returned item is replayed in order on the next turn. The include
// value "reasoning.encrypted_content" is still accepted for compatibility, so
// it is sent whenever the profile asks for reasoning and omitted otherwise,
// because an endpoint serving a model without reasoning may refuse it.

import (
	"encoding/json"
)

// responsesTurn builds a stateless Responses request.
func responsesTurn(p Profile, msgs []Message, tools []ToolSpec, require string) map[string]any {
	input := make([]any, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case roleTool:
			input = append(input, map[string]any{"type": "function_call_output", "call_id": m.CallID, "output": m.Text})
		case roleAssistant:
			input = append(input, assistantItems(m)...)
		default:
			parts := []any{map[string]any{"type": "input_text", "text": m.Text}}
			for _, jpeg := range m.Images {
				parts = append(parts, map[string]any{"type": "input_image", keyImageURL: imageURL(jpeg)})
			}
			input = append(input, map[string]any{"role": m.Role, keyContent: parts})
		}
	}
	request := map[string]any{keyModel: p.Model, "store": false, "input": input, "max_output_tokens": p.OutputLimit}
	if p.Temperature != nil {
		request["temperature"] = *p.Temperature
	}
	if p.Reasoning != "" {
		request["reasoning"] = map[string]string{"effort": p.Reasoning}
		request["include"] = []string{"reasoning.encrypted_content"}
	}
	if len(tools) == 0 {
		return request
	}
	list := make([]any, len(tools))
	for i, tool := range tools {
		list[i] = map[string]any{"type": keyFunction, "name": tool.Name, keyDescription: tool.Description, "parameters": tool.Parameters}
	}
	request["tools"] = list
	request["tool_choice"] = "auto"
	if require != "" {
		request["tool_choice"] = map[string]any{"type": keyFunction, "name": require}
	}
	return request
}

// assistantItems replays what the provider returned, in place of a rebuilt
// message. A turn from the other wire format has nothing to replay.
func assistantItems(m Message) []any {
	var items []any
	if len(m.Opaque) > 0 {
		for _, item := range m.Opaque {
			if replayable(item) {
				items = append(items, item)
			}
		}
		return items
	}
	if m.Text != "" {
		items = append(items, map[string]any{"role": roleAssistant, keyContent: []any{map[string]any{"type": "output_text", "text": m.Text}}})
	}
	for _, call := range m.Calls {
		items = append(items, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": string(call.Arguments)})
	}
	return items
}

// A reasoning item without encrypted content is only an ID, which a
// provider that stored nothing cannot resolve.
func replayable(item json.RawMessage) bool {
	var head struct {
		Type      string `json:"type"`
		Encrypted string `json:"encrypted_content"`
	}
	return json.Unmarshal(item, &head) == nil && (head.Type != "reasoning" || head.Encrypted != "")
}

// responsesReply keeps every output item for the next turn and reads the
// text and function calls out of them.
func responsesReply(raw []byte) (Turn, error) {
	var reply struct {
		Status string            `json:"status"`
		Output []json.RawMessage `json:"output"`
	}
	if json.Unmarshal(raw, &reply) != nil || reply.Status != "completed" {
		return Turn{}, errProtocol
	}
	turn := Turn{Opaque: reply.Output}
	seen := map[string]bool{}
	for _, item := range reply.Output {
		var head struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(item, &head) != nil {
			return Turn{}, errProtocol
		}
		switch head.Type {
		case "message":
			for _, part := range head.Content {
				if part.Type != "output_text" {
					return Turn{}, errProtocol
				}
				turn.Text += part.Text
			}
		case "function_call":
			arguments, ok := toolArguments(head.Arguments)
			if !ok || head.CallID == "" || seen[head.CallID] || !toolName.MatchString(head.Name) {
				return Turn{}, errProtocol
			}
			seen[head.CallID] = true
			turn.Calls = append(turn.Calls, ToolCall{ID: head.CallID, Name: head.Name, Arguments: arguments})
		}
	}
	if turn.Text == "" && len(turn.Calls) == 0 {
		return Turn{}, errProtocol
	}
	return turn, nil
}
