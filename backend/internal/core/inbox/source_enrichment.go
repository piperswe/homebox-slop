package inbox

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// Question accepts only the caller's projected question. Never fall back to
// the stored change when the current and proposed values were withheld.
func Question(q repo.EnrichQuestion) (Entry, error) {
	e := Entry{
		ID: "enrichment:" + q.ID.String(), Source: "enrichment",
		ItemID: &q.EntityID, ItemName: q.EntityName,
		Statement: q.Prompt, At: q.CreatedAt, Evidence: []Evidence{},
		RequiresNote: q.Kind == spec.QuestionValueNote,
	}
	// These decisions need the complete side-by-side comparison.
	if q.Kind == spec.QuestionReceiptChoice || q.Stage == string(spec.StageWarranty) && q.Subject == "warranty" {
		e.Actions = []Action{{ID: "open", Label: "inbox.actions.open", Kind: "open", Href: "/item/" + q.EntityID.String() + "#enrichment"}}
		return e, nil
	}
	if len(q.Current) > 0 || len(q.Proposed) > 0 {
		e.Detail = value(q.Current) + " → " + value(q.Proposed)
	}
	if q.Kind == spec.QuestionProfile && len(q.Proposed) > 0 {
		var current, proposed map[string]json.RawMessage
		if err := json.Unmarshal(q.Proposed, &proposed); err != nil {
			return Entry{}, err
		}
		if len(q.Current) > 0 {
			if err := json.Unmarshal(q.Current, &current); err != nil {
				return Entry{}, err
			}
		}
		var lines []string
		for key, v := range proposed {
			_, name, _ := strings.Cut(key, ":")
			var parts []string
			after := value(v)
			if json.Unmarshal(v, &parts) == nil {
				after = strings.Join(parts, " + ")
			}
			lines = append(lines, name+" · "+value(current[key])+" → "+after)
		}
		sort.Strings(lines)
		e.Detail = strings.Join(lines, " / ")
	}
	if q.Stage == string(spec.StageValue) && len(q.Proposed) > 0 {
		var v struct {
			Amount                  float64
			Currency, Justification string
		}
		if err := json.Unmarshal(q.Proposed, &v); err != nil {
			return Entry{}, err
		}
		e.Detail = repo.HistoryValue(v.Amount) + " " + v.Currency + " · " + v.Justification
	}
	var evidence []spec.Evidence
	if len(q.Evidence) > 0 {
		if err := json.Unmarshal(q.Evidence, &evidence); err != nil {
			return Entry{}, err
		}
	}
	for _, ev := range evidence {
		label := ev.Title
		if label == "" {
			label = ev.Field
		}
		if label == "" {
			label = ev.Kind
		}
		e.Evidence = append(e.Evidence, Evidence{Label: label, URL: ev.URL, AttachmentID: ev.AttachmentID})
	}
	var choices []enrich.Choice
	if err := json.Unmarshal(q.Choices, &choices); err != nil {
		return Entry{}, err
	}
	if len(choices) == 0 || len(choices) > 5 {
		return Entry{}, errors.New("invalid Inbox choice count")
	}
	// A withheld identifier cannot be decided unseen. The item page offers to
	// show identifiers and takes the answer there.
	if strings.SplitN(q.Subject, ":", 2)[0] == repo.HistoryFieldSerialNumber && (len(q.Change) == 0 || string(q.Change) == "null") {
		e.Actions = []Action{{ID: "open", Label: "inbox.actions.open", Kind: "open", Href: "/item/" + q.EntityID.String()}}
		return e, nil
	}
	for _, choice := range choices {
		e.Actions = append(e.Actions, Action{ID: choice.ID, Label: "inbox.actions." + choice.ID, Kind: "answer"})
	}
	return e, nil
}

func value(v json.RawMessage) string {
	if len(v) == 0 || string(v) == "null" {
		return "—"
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	return string(v)
}

// Failure omits a cable-only failure for a caller without cable access.
func Failure(run repo.EnrichRun, cables bool) (Entry, bool) {
	if run.EntityID == nil {
		return Entry{}, false
	}
	at := run.CreatedAt
	if run.FinishedAt != nil {
		at = *run.FinishedAt
	}
	statement := "Enrichment failed"
	if len(run.Stages) > 0 {
		statement = ""
		for _, row := range run.Stages {
			if row.Stage == string(spec.StageCable) && !cables {
				continue
			}
			reason := row.Reason
			if reason == "" {
				reason = "Enrichment failed"
			}
			statement = row.Stage + ": " + reason
			break
		}
		if statement == "" {
			return Entry{}, false
		}
	}
	return Entry{
		ID: "enrichment_failed:" + run.ID.String(), Source: "enrichment_failed",
		ItemID: run.EntityID, ItemName: run.EntityName,
		At: at, Statement: statement, Evidence: []Evidence{},
		Actions: []Action{
			{ID: "rerun", Kind: "rerun", Label: "inbox.actions.rerun"},
			{ID: "dismiss", Kind: "dismiss", Label: "inbox.actions.dismiss"},
		},
	}, true
}

// Duplicate offers comparison without exposing either serial number.
func Duplicate(r repo.SerialTwin) Entry {
	low, high := open("/item/"+r.LowID.String()), open("/item/"+r.HighID.String())
	low.ID, high.ID = "open_low", "open_high"
	low.Label, high.Label = "inbox.actions.open_first", "inbox.actions.open_second"
	dismiss := button("dismiss")
	dismiss.Label = "inbox.actions.distinct"
	return Entry{
		ID: "duplicate:" + strings.ReplaceAll(r.LowID.String(), "-", "") + ":" + strings.ReplaceAll(r.HighID.String(), "-", "") + ":" + r.Key, Source: "enrichment",
		ItemID: &r.LowID, ItemName: r.LowName,
		Statement: "Possible duplicate", Detail: r.LowName + " · " + r.HighName,
		Evidence: []Evidence{},
		Actions:  []Action{low, high, dismiss},
	}
}
