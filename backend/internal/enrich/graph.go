package enrich

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

// Stage and state names are the persisted spec constants.
const (
	StageIdentify        = spec.StageIdentify
	StageRecord          = spec.StageRecord
	StageDocuments       = spec.StageDocuments
	StageDrivers         = spec.StageDrivers
	StagePurchase        = spec.StagePurchase
	StageWarranty        = spec.StageWarranty
	StageValue           = spec.StageValue
	StageCable           = spec.StageCable
	StageGarage          = spec.StageGarage
	StageVerify          = spec.StageVerify
	StateQueued          = spec.StateQueued
	StateRunning         = spec.StateRunning
	StateWaiting         = spec.StateWaiting
	StateBlocked         = spec.StateBlocked
	StateVerified        = spec.StateVerified
	StateNotApplicable   = spec.StateNotApplicable
	StateUnresolved      = spec.StateUnresolved
	StateSearchExhausted = spec.StateSearchExhausted
	StateRetry           = spec.StateRetry
)

// Definition binds a stage implementation to its fixed graph position.
type Definition struct {
	Settle func(*RunContext, Result, *FilePlan)
	Files  func([]repo.EnrichAttachment, repo.EnrichSettings) json.RawMessage
	// Identify owns the private observation format and its memory skip rule.
	Restore func(*RunContext, []byte) error
	Skip    func(*RunContext, repo.EnrichMemory, Inputs, string, bool, time.Time) bool
	// Converse coordinates stages that require more than one isolated conversation.
	Converse     func(context.Context, Model, Definition, *RunContext, Inputs) (Result, Transcript, Usage, error)
	Stage        Stage
	Feature      string
	DependsOn    []Stage
	Owns, Tools  []string
	Limits       Limits
	Schema       json.RawMessage
	Instructions string
	FamilyRule   func(Identity) (bool, string)
	Inputs       func(context.Context, *RunContext) (Inputs, error)
	Run          func(context.Context, *RunContext) (Result, error)
}

func (d Definition) clone() Definition {
	d.DependsOn = slices.Clone(d.DependsOn)
	d.Owns = slices.Clone(d.Owns)
	d.Tools = slices.Clone(d.Tools)
	d.Schema = slices.Clone(d.Schema)
	return d
}

type stageRegistry struct {
	sync.RWMutex
	stages map[Stage]Definition
	tools  map[string]Tool
}

func newRegistry() *stageRegistry {
	return &stageRegistry{stages: make(map[Stage]Definition), tools: make(map[string]Tool)}
}

var registry = newRegistry()

// RegisterTool declares a tool before stage registration at startup.
func RegisterTool(t Tool) {
	registry.Lock()
	defer registry.Unlock()
	name := t.Spec.Name
	if _, ok := registry.tools[name]; ok || name == "" {
		panic("invalid or duplicate enrichment tool: " + name)
	}
	t.Spec.Parameters = slices.Clone(t.Spec.Parameters)
	registry.tools[name] = t
}

func stageRequirement(s Stage) ai.Requirement {
	for _, r := range ai.Requirements() {
		if r.Feature == "enrich."+string(s) && r.Feature != ai.FeatureEnrichDefault {
			return r
		}
	}
	return ai.Requirement{}
}

func overlaps(a, b string) bool {
	return a == b || strings.HasSuffix(a, ":*") && strings.HasPrefix(b, strings.TrimSuffix(a, "*")) ||
		strings.HasSuffix(b, ":*") && strings.HasPrefix(a, strings.TrimSuffix(b, "*"))
}

// Register validates definitions before any worker can use them. The graph
// belongs to spec, so a definition cannot silently replace its dependencies.
func Register(d Definition) {
	registry.Lock()
	defer registry.Unlock()
	if _, ok := registry.stages[d.Stage]; ok || !slices.Contains(spec.Stages(), d.Stage) {
		panic("unknown or duplicate stage: " + string(d.Stage))
	}
	deps := spec.Dependencies(d.Stage)
	if d.DependsOn != nil && !slices.Equal(d.DependsOn, deps) {
		panic("invalid dependencies: " + string(d.Stage))
	}
	d.DependsOn = deps
	req := stageRequirement(d.Stage)
	if d.Feature != "" && d.Feature != req.Feature {
		panic("wrong feature: " + d.Feature)
	}
	d.Feature = req.Feature
	for _, name := range d.Tools {
		tool, ok := registry.tools[name]
		if !ok {
			panic("unknown tool: " + name)
		}
		if tool.Web && (slices.Contains(req.Data, "documents") || slices.Contains(req.Data, "receipts")) {
			panic("web tool on private stage: " + name)
		}
	}
	for _, field := range d.Owns {
		for _, other := range registry.stages {
			for _, owned := range other.Owns {
				if overlaps(field, owned) {
					panic("duplicate field owner: " + field)
				}
			}
		}
	}
	if d.Limits.MaxTurns == 0 {
		d.Limits.MaxTurns = 24
	}
	if d.Limits.Timeout == 0 {
		d.Limits.Timeout = 10 * time.Minute
	}
	if d.Inputs == nil {
		d.Inputs = func(_ context.Context, rc *RunContext) (Inputs, error) { return rc.Item, nil }
	}
	registry.stages[d.Stage] = d.clone()
}

// Lookup returns a copy of a registered definition.
func Lookup(s Stage) (Definition, bool) {
	registry.RLock()
	defer registry.RUnlock()
	d, ok := registry.stages[s]
	return d.clone(), ok
}

// Definitions returns registered implementations in graph order.
func Definitions() []Definition {
	registry.RLock()
	defer registry.RUnlock()
	var defs []Definition
	for _, s := range spec.Stages() {
		if d, ok := registry.stages[s]; ok {
			defs = append(defs, d.clone())
		}
	}
	return defs
}

// Next applies optional stage restrictions after the shared scheduling rules.
func Next(states map[Stage]State, id *Identity, disabled, only []Stage) ([]Stage, map[Stage]string) {
	run, blocked := spec.Next(states, id, disabled, only)
	if id != nil && id.Level == "family" {
		run = slices.DeleteFunc(run, func(s Stage) bool {
			d, _ := Lookup(s)
			if d.FamilyRule == nil {
				return false
			}
			ok, reason := d.FamilyRule(*id)
			if !ok {
				blocked[s] = reason
			}
			return !ok
		})
	}
	return run, blocked
}

// Terminal reports whether the stage finished for this run.
func Terminal(s State) bool { return spec.Terminal(s) }
