package enrich

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// ImageInput identifies a model input without copying binary data into history.
type ImageInput struct {
	ID   uuid.UUID `json:"id"`
	Size int       `json:"size"`
}

// Event records a conversation step and its visibility.
type Event struct {
	At         time.Time         `json:"at"`
	Kind       string            `json:"kind"`
	Text       string            `json:"text,omitempty"`
	Call       *ai.ToolCall      `json:"call,omitempty"`
	CallID     string            `json:"callId,omitempty"`
	Result     json.RawMessage   `json:"result,omitempty"`
	Input      int64             `json:"inputTokens,omitempty"`
	Output     int64             `json:"outputTokens,omitempty"`
	Images     []ImageInput      `json:"images,omitempty"`
	Opaque     []json.RawMessage `json:"opaque,omitempty"`
	Restricted bool              `json:"restricted,omitempty"`
}

// Transcript is the private audit record, never replayed into another attempt.
type Transcript struct {
	Stage        Stage   `json:"stage"`
	Profile      string  `json:"profile"`
	Instructions string  `json:"instructions"`
	Inputs       string  `json:"inputs"`
	Events       []Event `json:"events"`
}

func guardedJSON(g Guard, raw []byte) bool {
	if g.Check(string(raw)) != nil {
		return true
	}
	// Check decoded strings too: JSON escapes must not disguise an identifier.
	var v any
	return json.Unmarshal(raw, &v) != nil || guardedValue(g, v)
}

func guardedValue(g Guard, v any) bool {
	switch x := v.(type) {
	case string:
		return g.Check(x) != nil
	case []any:
		for _, item := range x {
			if guardedValue(g, item) {
				return true
			}
		}
	case map[string]any:
		for k, item := range x {
			if g.Check(k) != nil || guardedValue(g, item) {
				return true
			}
		}
	}
	return false
}

func (a *agent) record(e Event) error {
	e.At = time.Now().UTC()
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	rc := a.rc
	e.Restricted = rc.PhaseOne || guardedJSON(rc.Guard, payload)
	a.tr.Events = append(a.tr.Events, e)
	if rc.Repos == nil || rc.Repos.Enrich == nil {
		return nil
	}
	return rc.Repos.Enrich.AppendTranscript(a.audit, rc.GroupID, rc.RunID, rc.Token, rc.AttemptID, repo.EnrichTranscriptEvent{Kind: e.Kind, Payload: payload, Restricted: e.Restricted, CreatedAt: e.At})
}

func (a *agent) message(kind string, m ai.Message, ids []uuid.UUID) error {
	e := Event{Kind: kind, Text: m.Text}
	for i, data := range m.Images {
		if i >= len(ids) || ids[i] == uuid.Nil {
			return ai.ErrInvalid
		}
		e.Images = append(e.Images, ImageInput{ID: ids[i], Size: len(data)})
	}
	if err := a.record(e); err != nil {
		return err
	}
	a.messages = append(a.messages, m)
	return nil
}

func cleanResult(g Guard, r *Result) error {
	if g.Check(r.Reason) != nil {
		r.Reason = "The model could not settle the variant"
		if r.State == StateVerified {
			r.Reason = "The model verified the result"
		}
	}
	for k, v := range r.Notes {
		if g.Check(k) != nil || g.Check(v) != nil {
			delete(r.Notes, k)
		}
	}
	clean := func(s *string) {
		if g.Check(*s) != nil {
			*s = ""
		}
	}
	evidence := func(e *Evidence) { clean(&e.Note); clean(&e.Title) }
	change := func(c *Change) { clean(&c.Note); evidence(&c.Source) }
	for i := range r.Changes {
		change(&r.Changes[i])
	}
	for i := range r.Asks {
		ask := &r.Asks[i]
		clean(&ask.Subject)
		if ask.Change != nil {
			change(ask.Change)
		}
		for j := range ask.Evidence {
			evidence(&ask.Evidence[j])
		}
	}
	for i := range r.Files {
		evidence(&r.Files[i].Source)
	}
	// A protected value may only be proposed in its designated serial field.
	// Reject other contaminated structured data instead of silently changing it.
	check := *r
	check.Changes = nil
	check.Asks = nil
	check.Reason = ""
	raw, err := json.Marshal(check)
	if err != nil || guardedJSON(g, raw) {
		return errPrivateResult
	}
	for _, c := range r.Changes {
		if privateChange(g, c) {
			return errPrivateResult
		}
	}
	for _, ask := range r.Asks {
		if ask.Change != nil && privateChange(g, *ask.Change) {
			return errPrivateResult
		}
		ask.Change = nil
		raw, err = json.Marshal(ask)
		if err != nil || guardedJSON(g, raw) {
			return errPrivateResult
		}
	}
	return nil
}

func privateChange(g Guard, c Change) bool {
	if c.Field == "serialNumber" {
		c.Value = nil
	}
	raw, err := json.Marshal(c)
	return err != nil || guardedJSON(g, raw)
}
