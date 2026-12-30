package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
)

type validatedTool struct {
	Tool
	schema *jsonschema.Resolved
}

func (a *agent) register(def Definition) error {
	a.tools = map[string]validatedTool{}
	tools := append(ToolsFor(def, a.rc), Tool{Spec: ai.ToolSpec{Name: submit, Description: "Submit your final result.", Parameters: def.Schema}})
	for _, t := range tools {
		var schema jsonschema.Schema
		if err := json.Unmarshal(t.Spec.Parameters, &schema); err != nil {
			return err
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			return err
		}
		a.tools[t.Spec.Name] = validatedTool{Tool: t, schema: resolved}
		a.specs = append(a.specs, t.Spec)
	}
	return nil
}

func (a *agent) invoke(ctx context.Context, c ai.ToolCall) (ToolOutput, *Result, error) {
	t, ok := a.tools[c.Name]
	if !ok {
		return ToolOutput{}, nil, errors.New("unknown tool")
	}
	var v any
	if err := json.Unmarshal(c.Arguments, &v); err != nil {
		return ToolOutput{}, nil, err
	}
	if err := t.schema.Validate(v); err != nil {
		return ToolOutput{}, nil, err
	}
	if c.Name == submit {
		var result Result
		if a.rc.PhaseOne {
			result.Observations = &Observations{}
			if err := json.Unmarshal(c.Arguments, result.Observations); err != nil {
				return ToolOutput{}, nil, err
			}
		} else {
			if err := json.Unmarshal(c.Arguments, &result); err != nil {
				return ToolOutput{}, nil, err
			}
			if err := cleanResult(a.rc.Guard, &result); err != nil {
				return ToolOutput{}, nil, err
			}
		}
		return ToolOutput{Value: "accepted"}, &result, nil
	}
	if c.Name == photoTool && a.full {
		return ToolOutput{}, nil, errors.New("the limit is one full photo per conversation")
	}
	out, err := t.Run(ctx, a.rc, c.Arguments)
	if err != nil {
		if errors.Is(err, ErrPrivateOutbound) || fatalTool(err) {
			return ToolOutput{}, nil, err
		}
		return ToolOutput{}, nil, fmt.Errorf("%s failed", c.Name)
	}
	if len(out.Images) > 0 {
		if c.Name != photoTool || len(out.Images) != 1 || len(out.ImageIDs) != 1 {
			return ToolOutput{}, nil, ai.ErrInvalid
		}
		a.full = true
		a.pending = ai.Message{Role: "user", Images: out.Images}
		a.ids = out.ImageIDs
	}
	return out, nil, nil
}

func (a *agent) execute(ctx context.Context, c ai.ToolCall) (*Result, error) {
	out, result, err := a.invoke(ctx, c)
	kind := "tool_result"
	if err != nil {
		kind = errorEvent
		reason := err.Error()
		if errors.Is(err, ErrPrivateOutbound) {
			reason = "blocked: the text contains a private identifier"
		}
		if fatalTool(err) {
			return nil, err
		}
		if c.Name == submit {
			a.invalid++
			if a.invalid > 2 {
				r := retry(noResult)
				return &r, a.record(Event{Kind: errorEvent, CallID: c.ID, Text: "Invalid result limit reached"})
			}
		}
		out.Value = map[string]string{"error": reason}
	}
	raw, err := boundedResult(out.Value)
	if err != nil {
		return nil, err
	}
	if err := a.record(Event{Kind: kind, CallID: c.ID, Result: raw}); err != nil {
		return nil, err
	}
	a.messages = append(a.messages, ai.Message{Role: "tool", CallID: c.ID, Text: string(raw)})
	return result, ctx.Err()
}

func boundedResult(value any) (json.RawMessage, error) {
	const limit = 60000
	raw, err := json.Marshal(value)
	if err != nil || len(raw) <= limit {
		return raw, err
	}
	// A JSON prefix encoded as a string may need escaping again.
	for n := limit - 40; n > 0; {
		for !utf8.RuneStart(raw[n]) {
			n--
		}
		data, err := json.Marshal(map[string]any{"truncated": true, "prefix": string(raw[:n])})
		if err != nil || len(data) <= limit {
			return data, err
		}
		n = n * (limit - 40) / len(data)
	}
	return json.RawMessage(`{"truncated":true}`), nil
}
