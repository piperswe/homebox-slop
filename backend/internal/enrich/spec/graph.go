package spec

import (
	"slices"
	"strings"
)

// State describes the progress or result of one stage.
type State string

// A stage starts queued and ends with a result or a dependency blocker.
const (
	StateQueued          State = "queued"
	StateRunning         State = "running"
	StateWaiting         State = "waiting"
	StateBlocked         State = "blocked"
	StateVerified        State = "verified"
	StateNotApplicable   State = "not_applicable"
	StateUnresolved      State = "unresolved"
	StateSearchExhausted State = "search_exhausted"
	StateRetry           State = "retry"
)

// Terminal reports whether a stage has returned a final result for this run.
func Terminal(s State) bool {
	switch s {
	case StateVerified, StateNotApplicable, StateUnresolved, StateSearchExhausted, StateRetry:
		return true
	default:
		return false
	}
}

// Dependencies returns immediate predecessors in graph order.
func Dependencies(s Stage) []Stage {
	switch s {
	case StageIdentify:
		return nil
	case StageWarranty:
		return []Stage{StageIdentify, StagePurchase}
	case StageVerify:
		all := Stages()
		return all[:len(all)-1]
	default:
		return []Stage{StageIdentify}
	}
}

func readyForVerify(states map[Stage]State) bool {
	for _, s := range Dependencies(StageVerify) {
		v := states[s]
		if !Terminal(v) && v != StateWaiting && v != StateBlocked {
			return false
		}
	}
	return true
}

// Settled allows a waiting run to finish once Verify has run.
func Settled(states map[Stage]State) bool {
	return Terminal(states[StageVerify]) && readyForVerify(states)
}

// Next returns runnable stages and reasons for stages that cannot start.
// stage_off and not_selected are exclusions to record as not_applicable.
func Next(states map[Stage]State, id *Identity, disabled, only []Stage) ([]Stage, map[Stage]string) {
	var run []Stage
	blocked := map[Stage]string{}
	for _, s := range Stages() {
		if states[s] != "" && states[s] != StateQueued {
			continue
		}
		switch {
		case s == StageVerify:
			if readyForVerify(states) {
				run = append(run, s)
			}
			continue
		case slices.Contains(disabled, s):
			blocked[s] = "stage_off"
			continue
		case len(only) > 0 && s != StageIdentify && !slices.Contains(only, s):
			blocked[s] = "not_selected"
			continue
		}
		if !dependenciesReady(s, states, id, blocked) {
			continue
		}
		if id != nil && id.Level == "family" && (s == StageDocuments || s == StageDrivers && !id.FamilySharesDrivers) {
			blocked[s] = "Variant not established: " + id.SettlingMarking
			continue
		}
		if (s == StageDocuments || s == StageDrivers) && !fileIdentity(s, id) {
			blocked[s] = "The brand and model are needed"
			continue
		}
		run = append(run, s)
	}
	return run, blocked
}

func fileIdentity(s Stage, id *Identity) bool {
	return id != nil && strings.TrimSpace(id.Brand) != "" && strings.TrimSpace(id.Model) != "" && (id.Level == "exact" || s == StageDrivers && id.Level == "family" && id.FamilySharesDrivers)
}

func dependenciesReady(s Stage, states map[Stage]State, id *Identity, blocked map[Stage]string) bool {
	for _, dep := range Dependencies(s) {
		excluded := blocked[dep] == "stage_off" || blocked[dep] == "not_selected"
		if !excluded && !Terminal(states[dep]) {
			if states[dep] == StateWaiting || states[dep] == StateBlocked {
				blocked[s] = "waiting:" + string(dep)
			}
			return false
		}
		if dep == StageIdentify && (id == nil || excluded) {
			blocked[s] = "Identify did not establish what the item is"
			return false
		}
	}
	return true
}
