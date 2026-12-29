package ai

import (
	"encoding/json"
)

// chatTurn builds a Chat Completions request. The profile's output limit is
// always sent, because the spend reservation depends on it.
func chatTurn(p Profile, msgs []Message, tools []ToolSpec, require string) map[string]any {
	messages := make([]any, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case roleTool:
			messages = append(messages, map[string]any{"role": roleTool, "tool_call_id": m.CallID, keyContent: m.Text})
		case roleAssistant:
			message := map[string]any{"role": roleAssistant, keyContent: nil}
			if m.Text != "" {
				message[keyContent] = m.Text
			}
			if len(m.Calls) > 0 {
				calls := make([]any, len(m.Calls))
				for i, call := range m.Calls {
					calls[i] = map[string]any{"id": call.ID, "type": keyFunction, keyFunction: map[string]any{"name": call.Name, "arguments": string(call.Arguments)}}
				}
				message["tool_calls"] = calls
			}
			messages = append(messages, message)
		default:
			if len(m.Images) == 0 {
				messages = append(messages, map[string]any{"role": m.Role, keyContent: m.Text})
				continue
			}
			parts := []any{map[string]any{"type": "text", "text": m.Text}}
			for _, jpeg := range m.Images {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": imageURL(jpeg)}})
			}
			messages = append(messages, map[string]any{"role": m.Role, keyContent: parts})
		}
	}
	request := map[string]any{keyModel: p.Model, "messages": messages, "max_tokens": p.OutputLimit}
	if p.Temperature != nil {
		request["temperature"] = *p.Temperature
	}
	if p.Reasoning != "" {
		request["reasoning_effort"] = p.Reasoning
	}
	if len(tools) == 0 {
		return request
	}
	list := make([]any, len(tools))
	for i, tool := range tools {
		list[i] = map[string]any{"type": keyFunction, keyFunction: map[string]any{"name": tool.Name, keyDescription: tool.Description, "parameters": tool.Parameters}}
	}
	request["tools"] = list
	request["tool_choice"] = "auto"
	if require != "" {
		request["tool_choice"] = map[string]any{"type": keyFunction, keyFunction: map[string]any{"name": require}}
	}
	return request
}

// chatReply reads the first choice. A reply cut off by the output limit or a
// filter is not a turn the caller can act on.
func chatReply(raw []byte) (Turn, error) {
	var reply struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply.Choices) == 0 {
		return Turn{}, errProtocol
	}
	choice := reply.Choices[0]
	if choice.FinishReason == "length" || choice.FinishReason == "content_filter" {
		return Turn{}, errProtocol
	}
	var turn Turn
	if choice.Message.Content != nil {
		turn.Text = *choice.Message.Content
	}
	seen := map[string]bool{}
	for _, call := range choice.Message.ToolCalls {
		arguments, ok := toolArguments(call.Function.Arguments)
		if !ok || call.ID == "" || seen[call.ID] || !toolName.MatchString(call.Function.Name) {
			return Turn{}, errProtocol
		}
		seen[call.ID] = true
		turn.Calls = append(turn.Calls, ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: arguments})
	}
	if turn.Text == "" && len(turn.Calls) == 0 {
		return Turn{}, errProtocol
	}
	return turn, nil
}
