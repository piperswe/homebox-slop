package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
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

// validate names only parameters from our own schema. Validation errors
// from the JSON library can include the complete rejected value or key.
func (t validatedTool) validate(raw json.RawMessage) error {
	var v any
	err := json.Unmarshal(raw, &v)
	if err == nil {
		err = t.schema.Validate(v)
	}
	if err != nil && t.Private {
		return errors.New("Invalid arguments") //nolint:staticcheck // Fixed private-tool protocol response.
	}
	if err == nil || !t.Web {
		return err
	}
	obj, _ := v.(map[string]any)
	schema := t.schema.Schema()
	for _, name := range schema.Required {
		value, ok := obj[name]
		if !ok {
			return fmt.Errorf("invalid parameter %s", name)
		}
		if prop := schema.Properties[name]; prop != nil {
			if check, e := prop.Resolve(nil); e == nil && check.Validate(value) != nil {
				return fmt.Errorf("invalid parameter %s", name)
			}
		}
	}
	return errors.New("invalid tool parameters")
}

func (a *agent) invoke(ctx context.Context, c ai.ToolCall) (ToolOutput, *Result, error) {
	t, ok := a.tools[c.Name]
	if !ok {
		return ToolOutput{}, nil, errors.New("unknown tool")
	}
	if err := t.validate(c.Arguments); err != nil {
		if c.Name == searchTool || c.Name == listingsTool {
			a.rc.Retrieved.RecordSearch(c.Name, false)
		}
		return ToolOutput{}, nil, err
	}
	if c.Name == submit {
		if a.tr.Stage == StageValue && guardedJSON(a.rc.Guard, c.Arguments) {
			return ToolOutput{}, nil, errPrivateResult
		}
		var result Result
		switch {
		case a.tr.Stage == StageRecord && a.rc.Mode == ModePublic:
			if err := json.Unmarshal(c.Arguments, &result); err != nil {
				return ToolOutput{}, nil, err
			}
		case a.rc.PhaseOne:
			result.Observations = &Observations{}
			if err := json.Unmarshal(c.Arguments, result.Observations); err != nil {
				return ToolOutput{}, nil, err
			}
		default:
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
		if errors.Is(err, ErrPrivateOutbound) || stopResearch(c.Name, err) {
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

func (a *agent) execute(ctx context.Context, c ai.ToolCall, replayIndex, callIndex int) (*Result, error) {
	out, result, err := a.invoke(ctx, c)
	if a.tools[c.Name].Web || a.tr.Stage == StageValue {
		refusal, _ := out.Value.(map[string]string)
		if err != nil || refusal["refused"] != "" {
			m := &a.messages[replayIndex]
			m.Calls = slices.Clone(m.Calls)
			m.Calls[callIndex].Arguments = []byte("{}")
			m.Opaque = nil
		}
	}
	kind := "tool_result"
	if err != nil {
		kind = errorEvent
		reason := err.Error()
		if errors.Is(err, ErrPrivateOutbound) {
			reason = "blocked: the text contains a private identifier"
		}
		if stopResearch(c.Name, err) {
			return nil, err
		}
		if a.tr.Stage == StageValue {
			switch c.Name {
			case submit:
				reason = "Invalid result"
			case itemTool:
				reason = "Invalid arguments"
			}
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
	original, err := boundedResult(out.Value)
	if err != nil {
		return nil, err
	}
	if a.rc.Mode == ModePublic && guardedJSON(a.rc.Guard, writerJSON(out.Value)) {
		var decoded any
		if err := json.Unmarshal(writerJSON(out.Value), &decoded); err != nil {
			return nil, err
		}
		out.Value = scrubValue(a.rc.Guard, decoded)
	}
	raw, err := boundedResult(out.Value)
	if err != nil {
		return nil, err
	}
	if err := a.record(Event{Kind: kind, CallID: c.ID, Result: original}); err != nil {
		return nil, err
	}
	a.messages = append(a.messages, ai.Message{Role: "tool", CallID: c.ID, Text: string(raw)})
	return result, ctx.Err()
}

const toolResultLimit = 60000

func boundedResult(value any) (json.RawMessage, error) {
	const limit = toolResultLimit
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

// A listing fan-out must not turn an interruption into an empty answer.
func stopResearch(tool string, err error) bool {
	return fatalTool(err) || tool == listingsTool && (errors.Is(err, sources.ErrBusy) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded))
}

// scrubValue walks decoded JSON, including keys supplied by an outside service.
func scrubValue(g Guard, v any) any {
	switch x := v.(type) {
	case string:
		if g.Check(x) != nil {
			return "[withheld]"
		}
	case []any:
		for i, e := range x {
			x[i] = scrubValue(g, e)
		}
	case map[string]any:
		for k, e := range x {
			if g.Check(k) != nil {
				delete(x, k)
			} else {
				x[k] = scrubValue(g, e)
			}
		}
	}
	return v
}
