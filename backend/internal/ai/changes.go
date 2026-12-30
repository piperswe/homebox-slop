package ai

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Sections and kinds of a Change.
const (
	sectionConnection = "connection"
	sectionProfile    = "profile"
	sectionAssignment = "assignment"
	sectionLimits     = "limits"
	kindAdded         = "added"
	kindChanged       = "changed"
	kindRemoved       = "removed"
)

// Change tells the owner what a publication alters. It never carries a value,
// only the names of the fields that differ.
type Change struct {
	Section string   `json:"section"`
	Kind    string   `json:"kind"`
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Fields  []string `json:"fields"`
}

func fieldsOf(v any) map[string]json.RawMessage {
	raw, _ := json.Marshal(v)
	out := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func empty(v json.RawMessage) bool {
	s := string(bytes.TrimSpace(v))
	return s == "" || s == "null" || s == "[]" || s == "{}"
}

// differing compares what the fields hold, so a nil and an empty list and
// two pointers to equal numbers are the same.
func differing(a, b any) []string {
	left, right := fieldsOf(a), fieldsOf(b)
	out := []string{}
	for k, v := range left {
		if w, ok := right[k]; (!ok && !empty(v)) || ok && !bytes.Equal(v, w) && (!empty(v) || !empty(w)) {
			out = append(out, k)
		}
	}
	for k, w := range right {
		if _, ok := left[k]; !ok && !empty(w) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// changes lists what differs between the published settings and a target.
// Generated data (approvals, destinations, spaces, reactivation) is ignored,
// and the order is fixed so that an Impact digest stays stable.
func changes(active, target Settings) []Change {
	out := []Change{}
	section := func(name string, before, after map[string]any, names map[string]string, extra func(id string) []string) {
		part := []Change{}
		for id, v := range after {
			old, ok := before[id]
			if !ok {
				part = append(part, Change{name, kindAdded, id, names[id], []string{}})
				continue
			}
			fields := differing(old, v)
			if extra != nil {
				fields = append(fields, extra(id)...)
			}
			if len(fields) > 0 {
				part = append(part, Change{name, kindChanged, id, names[id], fields})
			}
		}
		for id := range before {
			if _, ok := after[id]; !ok {
				part = append(part, Change{name, kindRemoved, id, names[id], []string{}})
			}
		}
		slices.SortFunc(part, func(a, b Change) int {
			if c := strings.Compare(a.Name, b.Name); c != 0 {
				return c
			}
			return strings.Compare(a.ID, b.ID)
		})
		out = append(out, part...)
	}

	before, after, names := map[string]any{}, map[string]any{}, map[string]string{}
	for _, c := range active.Connections {
		before[c.ID], names[c.ID] = c, c.Name
	}
	for _, c := range target.Connections {
		after[c.ID], names[c.ID] = c, c.Name
	}
	section(sectionConnection, before, after, names, nil)

	before, after, names = map[string]any{}, map[string]any{}, map[string]string{}
	for _, p := range active.Profiles {
		before[p.ID], names[p.ID] = p, p.Name
	}
	for _, p := range target.Profiles {
		after[p.ID], names[p.ID] = p, p.Name
	}
	section(sectionProfile, before, after, names, func(id string) []string {
		if len(differing(active.Overrides[id], target.Overrides[id])) > 0 {
			return []string{"overrides"}
		}
		return nil
	})

	for _, r := range Requirements() {
		old, cur := active.Assignments[r.Feature], target.Assignments[r.Feature]
		on, was := target.effective(r.Feature), active.effective(r.Feature)
		switch {
		case on && !was:
			out = append(out, Change{sectionAssignment, kindAdded, r.Feature, r.Feature, []string{}})
		case was && !on:
			out = append(out, Change{sectionAssignment, kindRemoved, r.Feature, r.Feature, []string{}})
		case on:
			a, b := old, cur
			a.Data, b.Data = slices.Clone(effectiveGrants(r.Feature, a.Data)), slices.Clone(effectiveGrants(r.Feature, b.Data))
			slices.Sort(a.Data)
			slices.Sort(b.Data)
			if fields := differing(a, b); len(fields) > 0 {
				out = append(out, Change{sectionAssignment, kindChanged, r.Feature, r.Feature, fields})
			}
		}
	}

	limits := []string{}
	if active.MonthlyMicros != target.MonthlyMicros {
		limits = append(limits, "monthlyMicros")
	}
	if active.WarningMicros != target.WarningMicros {
		limits = append(limits, "warningMicros")
	}
	if len(limits) > 0 {
		out = append(out, Change{sectionLimits, kindChanged, "", "", limits})
	}
	return out
}
