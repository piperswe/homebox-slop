package ai

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"
)

// Annotation is display evidence, never a price authorization or a probe.
type Annotation struct {
	Value    string `json:"value"`
	Source   string `json:"source"`
	At       int64  `json:"at"`
	Upstream string `json:"upstream,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Scope    string `json:"scope,omitempty"`
}

// factProvider marks a fact read from the provider's own model list.
const factProvider = "provider"

func validFact(k, v string) bool {
	switch k {
	case "inputLimit", "outputLimit", "contextLength", "inputPerMillionMicros", "outputPerMillionMicros", "requestMicros":
		n, err := strconv.ParseUint(v, 10, 40)
		return err == nil && n <= 1<<39
	case "effectiveDate":
		_, err := time.Parse(time.DateOnly, v)
		return err == nil
	case "reasoning", "tools", "structuredOutput", "deprecated", "vision", "binary", "scores", "extraction", "document", fieldQuery, opImage, opCrossModal, opJoint, opRegions, "unmeteredPricing":
		return slices.Contains([]string{supportedStatus, "unsupported", "unknown"}, v)
	}
	return false
}

// factKind names what validFact expects. Unknown fields get no hint.
func factKind(k string) string {
	switch {
	case validFact(k, "1"):
		return "number"
	case validFact(k, "2026-01-01"):
		return "date"
	case validFact(k, "unknown"):
		return "capability"
	}
	return "field"
}

// expire removes history past its retention.
func (s *Store) expire(ctx context.Context) {
	now := s.now().UTC()
	cutoff := now.AddDate(0, 0, -90)
	_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_usage WHERE day<$1", cutoff.Format(time.DateOnly))
	_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_allowances WHERE period<$1", cutoff.Format("2006-01"))
	_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_settlements WHERE created_at<$1", now.Add(-settleRetention).Unix())
	_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_audit WHERE occurred_at<$1", cutoff.Unix())
	_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_metadata WHERE version NOT IN (SELECT version FROM ai_metadata ORDER BY fetched_at DESC LIMIT 2)")
}

// Maintain expires aggregate history and old revisions.
func (s *Store) Maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		s.retireGenerations(ctx)
		s.expire(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SetOverride changes exactly one draft field, keeping the reason and upstream
// observation independent. Empty value resets to the current upstream fact.
func (s *Store) SetOverride(ctx context.Context, scope Scope, version int64, id, field, value, reason string) (int64, error) {
	if !validName(reason) {
		return 0, problem(ErrInvalid, "override.reason", "reason")
	}
	if value != "" && !validFact(field, value) {
		return 0, problem(ErrInvalid, "override.value", "value", "expects", factKind(field))
	}
	action := "override"
	if value == "" {
		action = "override_reset"
	}
	return s.edit(ctx, scope, version, action, []string{id, field, reason}, func(_ *sql.Tx, st *State) error {
		p, ok := st.Draft.profile(id)
		if !ok {
			return ErrMissing
		}
		c, _ := st.Draft.connection(p.Connection)
		g, err := s.options.target(scope.Group, c)
		if err != nil {
			return err
		}
		if st.Draft.Overrides == nil {
			st.Draft.Overrides = map[string]map[string]Annotation{}
		}
		if st.Draft.Overrides[id] == nil {
			st.Draft.Overrides[id] = map[string]Annotation{}
		}
		if value == "" {
			delete(st.Draft.Overrides[id], field)
			return nil
		}
		st.Draft.Overrides[id][field] = Annotation{Value: value, At: s.now().Unix(), Source: "override", Reason: reason, Scope: factScope(g, c, p)}
		return nil
	})
}

func factScope(g Target, c Connection, p Profile) string {
	return digest([]any{g.destination(), g.Version, c.CredentialVersion, p.Connection, p.Model, p.Operation})
}

// ModelFacts evaluates evidence without performing discovery or inference.
func (rt *Runtime) ModelFacts(ctx context.Context, scope Scope, s Settings, evidence []Evidence) (map[string]map[string]Annotation, error) {
	out := map[string]map[string]Annotation{}
	catalogs := map[string]Catalog{}
	for _, p := range s.Profiles {
		c, _ := s.connection(p.Connection)
		g, err := rt.options.target(scope.Group, c)
		if err != nil {
			continue
		}
		fields := map[string]Annotation{}
		out[p.ID] = fields
		if _, found := catalogs[c.ID]; !found {
			r, err := rt.catalogRoute(ctx, scope, c.ID, true)
			if err == nil {
				catalogs[c.ID], _ = r.read(ctx)
			}
		}
		for _, entry := range catalogs[c.ID].Models {
			if entry.ID != p.Model {
				continue
			}
			// A missing ID is only meaningful when this exact credential
			// previously saw it in a complete listing. Manual IDs stay unknown.
			if !entry.Available {
				fields["listing"] = Annotation{Value: "unlisted", At: catalogs[c.ID].LastSuccess, Source: factProvider}
			} else if entry.ContextLength > 0 {
				fields["contextLength"] = Annotation{Value: strconv.Itoa(entry.ContextLength), At: entry.LastSeen, Source: factProvider}
			}
			break
		}
		// Catalog prices are shown for reference. A cost stated by the
		// provider or a price typed by the owner is used before them.
		if price, ok := listed(catalogs[c.ID].Models, p.Model); ok {
			at := catalogs[c.ID].LastSuccess
			for key, rate := range map[string]*int64{"inputPerMillionMicros": price.InputPerMillion, "outputPerMillionMicros": price.OutputPerMillion, "requestMicros": price.Request} {
				if rate != nil {
					fields[key] = Annotation{Value: strconv.FormatInt(*rate, 10), At: at, Source: factProvider}
				}
			}
			if price.Unmetered() {
				fields["unmeteredPricing"] = Annotation{Value: supportedStatus, At: at, Source: factProvider}
			}
		}
		for _, e := range evidence {
			if e.Profile == p.ID && e.Status == supportedStatus {
				for _, k := range e.Signals {
					fields[k] = Annotation{Value: e.Status, At: e.TestedAt, Source: "probe"}
				}
			}
		}
		for k, v := range s.Overrides[p.ID] {
			if v.Scope == factScope(g, c, p) {
				v.Upstream = fields[k].Value
				fields[k] = v
			}
		}
	}
	return out, nil
}
