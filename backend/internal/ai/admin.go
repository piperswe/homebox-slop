package ai

import (
	"context"
	"slices"
	"time"
)

// Destination omits credential locations, other groups and network internals.
type Destination struct {
	ID          string                       `json:"id"`
	Provider    string                       `json:"provider"`
	Endpoint    string                       `json:"endpoint"`
	Source      string                       `json:"source"`
	Account     string                       `json:"account"`
	Keys        int                          `json:"keys"`
	Features    []string                     `json:"features"`
	Data        []string                     `json:"data"`
	Models      []string                     `json:"models"`
	Deny        []string                     `json:"deny"`
	Timeout     int                          `json:"timeout"`
	Attempts    int                          `json:"attempts"`
	Concurrency int                          `json:"concurrency"`
	Daily       int                          `json:"daily"`
	Extensions  map[string]map[string]string `json:"extensions"`
	Prices      map[string]Price             `json:"prices"`
}

// Setup is the collection-filtered form schema.
type Setup struct {
	Manifest     ProviderManifest `json:"manifest"`
	Destinations []Destination    `json:"destinations"`
	Requirements []Requirement    `json:"requirements"`
	Unavailable  []string         `json:"unavailable"`
	ManualOnly   bool             `json:"manualOnly"`
	Offline      bool             `json:"offline"`
	Daily        int              `json:"daily"`
	Monthly      int64            `json:"monthlyMicros"`
}

// Setup makes the operator's grants visible without exposing the policy file.
func (rt *Runtime) Setup(scope Scope) Setup {
	p := rt.policy
	out := Setup{Manifest: ProviderDescriptors(), Destinations: []Destination{}, Requirements: Requirements(), Unavailable: []string{}, ManualOnly: p.ManualOnly, Offline: p.Offline, Daily: p.RequestsPerDay, Monthly: p.MonthlyMicros}
	granted := map[string]bool{}
	for _, g := range p.Grants {
		if _, err := p.grant(scope.Group, g.ID); err != nil {
			continue
		}
		granted[g.Provider] = true
		out.Destinations = append(out.Destinations, Destination{g.ID, g.Provider, g.Endpoint, g.Source, g.Account, max(1, len(g.Keys)), g.Features, g.Data, g.Models, g.Deny, g.Timeout, g.Attempts, g.Concurrency, g.Daily, g.Extensions, g.Prices})
	}
	for _, list := range [][]Descriptor{out.Manifest.Providers, out.Manifest.Protocols} {
		for i, d := range list {
			if d.Ready && !granted[d.ID] {
				list[i].Ready = false
				list[i].Reason = "not_granted"
				list[i].Fields = []Field{}
			}
		}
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
	Spend      int64                            `json:"spendMicros"`
	Warning    bool                             `json:"warning"`
	History    []Audit                          `json:"history"`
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
	out := Administration{State: st, Legacy: rt.deployment, History: []Audit{}}
	if st.PendingRevision == 0 && len(st.Active.Spaces) > 0 && rt.index != nil && rt.policy.Enabled && !rt.policy.Offline {
		current := st.Active
		current.Reactivate = nil
		out.CanRebuild = rt.buildReady(ctx, rt.db, scope, current, st.ActiveRevision, st.Disabled) == nil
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
		value string
		at    *time.Time
	}{{start, &from}, {end, &to}} {
		if date.value != "" {
			t, err := time.Parse(time.DateOnly, date.value)
			if err != nil {
				return nil, ErrInvalid
			}
			*date.at = t
		}
	}
	return rt.Usage(ctx, scope.Group, scope.Actor, from, to)
}

// OrderedData is a copy of the approved field list.
func (b Binding) OrderedData() []string { return slices.Clone(b.data) }
