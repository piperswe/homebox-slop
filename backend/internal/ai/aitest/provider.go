// Package aitest serves scripted OpenAI-compatible replies on a local HTTP server.
package aitest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai/probeimage"
)

// Step is one wire attempt. CostMicros distinguishes an explicit zero from
// an absent cost. Delay is in nanoseconds in JSON. Raw bypasses encoding.
type Step struct {
	Text, Tool, Arguments string
	Input, Output         int64
	CostMicros            *int64
	Status                int
	Delay                 time.Duration
	Raw                   string
	Hold                  <-chan struct{} `json:"-"`
}

// Provider records requests in arrival order. A system message starting
// "Stage: identify" selects Stages["identify"]. Otherwise the model name
// (optionally prefixed with enrich.) selects a stage. Sequence is the
// fallback. Each script repeats its final step. Probes consume no steps.
// Configure before serving. Respond overrides scripting for raw fixtures.
type Provider struct {
	Sequence []Step
	Stages   map[string][]Step
	Respond  func(index int, body []byte) Step `json:"-"`

	mu     sync.Mutex
	bodies [][]byte
	next   map[string]int
}

// Count includes probe requests and retries.
func (p *Provider) Count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.bodies)
}

// Body returns the request at zero-based index i.
func (p *Provider) Body(i int) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bodies[i]
}

func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	step, model, index := p.take(raw)
	if p.Respond != nil {
		step = p.Respond(index, raw)
	}
	if step.Hold != nil {
		select {
		case <-step.Hold:
		case <-r.Context().Done():
			return
		}
	}
	if step.Delay > 0 {
		select {
		case <-time.After(step.Delay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if step.Status != 0 {
		w.WriteHeader(step.Status)
	}
	if step.Raw != "" {
		_, _ = io.WriteString(w, step.Raw)
		return
	}
	_ = json.NewEncoder(w).Encode(step.reply(model, index, strings.HasSuffix(r.URL.Path, "/responses")))
}

type message struct {
	Role, Type string
	Content    json.RawMessage
}

func (m message) text() string {
	var text string
	if json.Unmarshal(m.Content, &text) == nil {
		return text
	}
	var parts []struct{ Text string }
	if json.Unmarshal(m.Content, &parts) == nil && len(parts) > 0 {
		return parts[0].Text
	}
	return ""
}

func (p *Provider) take(raw []byte) (Step, string, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := len(p.bodies)
	p.bodies = append(p.bodies, raw)
	if p.Respond != nil {
		return Step{}, "", i
	}
	var req struct {
		Model           string
		Messages, Input []message
	}
	if json.Unmarshal(raw, &req) != nil {
		return Step{Status: http.StatusBadRequest}, "", i
	}
	msgs := req.Messages
	if len(msgs) == 0 {
		msgs = req.Input
	}
	stage := strings.TrimPrefix(req.Model, "enrich.")
	if len(msgs) > 0 {
		first := msgs[0]
		if first.Role == "system" && strings.Contains(first.text(), "Read the six digits in the image") && len(msgs) > 1 {
			return receiptProbe(msgs[1]), req.Model, i
		}
		if first.Role == "user" && strings.HasPrefix(first.text(), `Call the echo tool with the value "white square".`) {
			last := msgs[len(msgs)-1]
			if last.Role == "tool" || last.Type == "function_call_output" {
				return Step{Text: "white square", Input: 40, Output: 4}, req.Model, i
			}
			return Step{Tool: "echo", Arguments: `{"value":"white square"}`, Input: 30, Output: 8}, req.Model, i
		}
		stage = stageName(first, stage)
	}
	steps := p.Stages[stage]
	if len(steps) == 0 {
		stage, steps = "", p.Sequence
	}
	if len(steps) == 0 {
		return Step{Text: "done", Input: 10, Output: 2}, req.Model, i
	}
	if p.next == nil {
		p.next = make(map[string]int)
	}
	n := p.next[stage]
	p.next[stage]++
	step := steps[min(n, len(steps)-1)]
	// Use only the IDs the fixture actually received from receipt_search.
	if stage == "purchase" && strings.Contains(step.Arguments, "{{receiptLines}}") {
		ids := []string{}
		for _, m := range msgs {
			var page struct{ Lines []struct{ LineID string } }
			if m.Role == "tool" && json.Unmarshal([]byte(m.text()), &page) == nil {
				for _, line := range page.Lines {
					ids = append(ids, line.LineID)
				}
			}
		}
		rawIDs, _ := json.Marshal(ids)
		step.Arguments = strings.ReplaceAll(step.Arguments, "{{receiptLines}}", string(rawIDs))
	}
	// Record sends the projected item as one JSON line after "Item record".
	if (stage == "record" || stage == "record.decision") && len(msgs) > 1 && strings.Contains(step.Arguments, "{{itemName}}") {
		_, rest, _ := strings.Cut(msgs[1].text(), "\n")
		line, _, _ := strings.Cut(rest, "\n")
		var item struct{ Name string }
		if json.Unmarshal([]byte(line), &item) == nil {
			value, _ := json.Marshal(item.Name)
			step.Arguments = strings.ReplaceAll(step.Arguments, "{{itemName}}", string(value[1:len(value)-1]))
		}
	}
	return step, req.Model, i
}

func (s Step) reply(model string, index int, responses bool) map[string]any {
	usage := map[string]any{"total_tokens": s.Input + s.Output}
	if responses {
		usage["input_tokens"], usage["output_tokens"] = s.Input, s.Output
	} else {
		usage["prompt_tokens"], usage["completion_tokens"] = s.Input, s.Output
	}
	if s.CostMicros != nil {
		usage["cost"] = json.Number(fmt.Sprintf("%de-6", *s.CostMicros))
	}
	result := map[string]any{"model": model, "usage": usage}
	if s.Status != 0 && s.Status != http.StatusOK {
		result["error"] = map[string]string{"message": "scripted failure"}
		return result
	}
	id := fmt.Sprintf("call_%d", index)
	if responses {
		item := map[string]any{"type": "message", "role": "assistant", "status": "completed", "id": "msg_" + id, "content": []any{map[string]any{"type": "output_text", "text": s.Text, "annotations": []any{}}}}
		if s.Tool != "" {
			item = map[string]any{"type": "function_call", "id": "fc_" + id, "call_id": id, "name": s.Tool, "arguments": s.Arguments, "status": "completed"}
		}
		result["id"], result["object"], result["status"], result["output"] = "resp_"+id, "response", "completed", []any{item}
	} else {
		msg := map[string]any{"role": "assistant", "content": s.Text}
		finish := "stop"
		if s.Tool != "" {
			finish = "tool_calls"
			msg["tool_calls"] = []any{map[string]any{"id": id, "type": "function", "function": map[string]string{"name": s.Tool, "arguments": s.Arguments}}}
		}
		result["id"], result["object"] = "chatcmpl-"+id, "chat.completion"
		result["choices"] = []any{map[string]any{"index": 0, "finish_reason": finish, "message": msg}}
	}
	return result
}

// Stage identifies a scripted enrichment request in either wire format.
func Stage(raw []byte) string {
	var req struct {
		Model           string
		Messages, Input []message
	}
	if json.Unmarshal(raw, &req) != nil {
		return ""
	}
	msgs := req.Messages
	if len(msgs) == 0 {
		msgs = req.Input
	}
	if len(msgs) == 0 {
		return ""
	}
	return stageName(msgs[0], strings.TrimPrefix(req.Model, "enrich."))
}

func stageName(first message, stage string) string {
	if first.Role == "system" {
		line, _, _ := strings.Cut(first.text(), "\n")
		if name, ok := strings.CutPrefix(line, "Stage: "); ok {
			stage = strings.TrimSpace(name)
		} else if strings.HasPrefix(line, "Establish the exact product") {
			stage = "identify"
		} else if strings.HasPrefix(line, "Use the established identity") {
			stage = "record"
		}
	}
	return stage
}

func receiptProbe(m message) Step {
	var parts []struct {
		URL json.RawMessage `json:"image_url"`
	}
	if json.Unmarshal(m.Content, &parts) == nil {
		for _, part := range parts {
			var link string
			if json.Unmarshal(part.URL, &link) != nil {
				var obj struct{ URL string }
				_ = json.Unmarshal(part.URL, &obj)
				link = obj.URL
			}
			if encoded, ok := strings.CutPrefix(link, "data:image/jpeg;base64,"); ok {
				data, err := base64.StdEncoding.DecodeString(encoded)
				if code, ok := probeimage.Read(data); ok && err == nil {
					return Step{Text: fmt.Sprintf(`{"code":"%s"}`, code), Input: 40, Output: 8}
				}
			}
		}
	}
	return Step{Status: http.StatusBadRequest}
}
