package ai

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Destination omits credential locations, other groups and network internals.
type Destination struct {
	ID          string   `json:"id"`
	Provider    string   `json:"provider"`
	Endpoint    string   `json:"endpoint"`
	Source      string   `json:"source"`
	Features    []string `json:"features"`
	Data        []string `json:"data"`
	Timeout     int      `json:"timeout"`
	Attempts    int      `json:"attempts"`
	Concurrency int      `json:"concurrency"`
}

// Setup describes the available adapters and instance capabilities.
type Setup struct {
	Manifest     ProviderManifest `json:"manifest"`
	Destinations []Destination    `json:"destinations"`
	Requirements []Requirement    `json:"requirements"`
	Unavailable  []string         `json:"unavailable"`
	Local        bool             `json:"local"`
}

// Setup lists reviewed adapters independently of saved connections.
func (rt *Runtime) Setup(_ Scope) Setup {
	out := Setup{Manifest: ProviderDescriptors(), Requirements: Requirements(), Unavailable: []string{}, Local: rt.options.Local}
	for _, d := range out.Manifest.Providers {
		if !d.Ready {
			continue
		}
		g := template(d.ID)
		out.Destinations = append(out.Destinations, Destination{ID: g.ID, Provider: g.Provider, Endpoint: g.Endpoint, Source: g.Source, Features: g.Features, Data: g.Data, Timeout: g.Timeout, Attempts: g.Attempts, Concurrency: g.Concurrency})
	}
	for _, r := range out.Requirements {
		if !rt.available(r.Feature) {
			out.Unavailable = append(out.Unavailable, r.Feature)
		}
	}
	return out
}

// Administration is an owner-only view.
type Administration struct {
	CanRebuild bool                             `json:"canRebuild"`
	State      State                            `json:"state"`
	Legacy     Deployment                       `json:"legacy"`
	Migration  Settings                         `json:"migration"`
	Blocked    []string                         `json:"blocked"`
	Evidence   []Evidence                       `json:"evidence"`
	Facts      map[string]map[string]Annotation `json:"facts"`
	// Spend is counted against the monthly limit and includes reservations.
	Spend int64 `json:"spendMicros"`
	// Cost is what settled requests of this month are known to have cost.
	// Estimated is the part of it that no provider stated. UnknownCost
	// counts the requests Cost leaves out.
	Cost        int64   `json:"costMicros"`
	Estimated   int64   `json:"estimatedMicros"`
	UnknownCost int64   `json:"unknownCostRequests"`
	Warning     bool    `json:"warning"`
	History     []Audit `json:"history"`
	// RollbackBlocked says why the previous revision cannot be restored, when
	// there is one to restore. The page then explains instead of offering it.
	RollbackBlocked *Refusal `json:"rollbackBlocked,omitempty"`
	// Unpublished counts the differences between the saved draft and the
	// published settings. It words the status line and gates nothing.
	Unpublished int `json:"unpublished"`
}

// Refusal is a Problem as the page receives it outside an error response.
type Refusal struct {
	Code   string            `json:"code"`
	Field  string            `json:"field"`
	Params map[string]string `json:"params"`
}

// Audit records administrative changes without request or response bodies.
type Audit struct {
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	At       int64  `json:"at"`
	Revision int64  `json:"revision"`
	Changes  string `json:"changes"`
	Result   string `json:"result"`
}

// Administration has no remote side effects.
func (rt *Runtime) Administration(ctx context.Context, scope Scope) (Administration, error) {
	st, err := rt.Read(ctx, scope.Group)
	if err != nil {
		return Administration{}, err
	}
	out := Administration{State: st, Legacy: rt.deployment, History: []Audit{}, Unpublished: len(changes(st.Active, st.Draft))}
	if st.PendingRevision == 0 && len(st.Active.Spaces) > 0 && rt.index != nil {
		current := st.Active
		current.Reactivate = nil
		out.CanRebuild = rt.buildReady(ctx, rt.db, scope, current, st.ActiveRevision, st.Disabled) == nil
	}
	if st.PreviousRevision > 0 && st.PreviousUntil > rt.now().Unix() {
		var p *Problem
		if _, err := rt.target(ctx, rt.db, scope, st, true); errors.As(err, &p) {
			out.RollbackBlocked = &Refusal{Code: p.Code, Field: p.Path, Params: p.Params}
		}
	}
	out.Migration, out.Blocked = rt.Migration(scope)
	out.Evidence, err = rt.EvidenceFor(ctx, scope, st.Draft)
	if err != nil {
		return Administration{}, err
	}
	out.Facts, err = rt.ModelFacts(ctx, scope, st.Draft, out.Evidence)
	if err != nil {
		return Administration{}, err
	}
	out.Spend, err = rt.MonthSpend(ctx, scope.Group)
	if err != nil {
		return Administration{}, err
	}
	out.Warning = st.Active.WarningMicros > 0 && out.Spend >= st.Active.WarningMicros
	out.Cost, out.Estimated, out.UnknownCost, err = rt.MonthUsage(ctx, scope.Group)
	if err != nil {
		return Administration{}, err
	}
	rows, err := rt.db.QueryContext(ctx, "SELECT actor,action,occurred_at,revision,changes,result FROM ai_audit WHERE group_id=$1 ORDER BY occurred_at DESC,revision DESC LIMIT 50", scope.Group)
	if err != nil {
		return Administration{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a Audit
		if err := rows.Scan(&a.Actor, &a.Action, &a.At, &a.Revision, &a.Changes, &a.Result); err != nil {
			return Administration{}, err
		}
		out.History = append(out.History, a)
	}
	return out, rows.Err()
}

// UsageRange defaults to the current UTC month.
func (rt *Runtime) UsageRange(ctx context.Context, scope Scope, start, end string) ([]Usage, error) {
	to := rt.now().UTC()
	from := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, date := range []struct {
		name  string
		value string
		at    *time.Time
	}{{"from", start, &from}, {"to", end, &to}} {
		if date.value != "" {
			t, err := time.Parse(time.DateOnly, date.value)
			if err != nil {
				return nil, problem(ErrInvalid, "usage.date", date.name)
			}
			*date.at = t
		}
	}
	return rt.Usage(ctx, scope.Group, scope.Actor, from, to)
}

// OrderedData is a copy of the approved field list.
func (b Binding) OrderedData() []string { return slices.Clone(b.data) }
