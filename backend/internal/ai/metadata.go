package ai

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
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

// FactSet describes only an exact model and operation.
type FactSet struct {
	Provider  string            `json:"provider"`
	Model     string            `json:"model"`
	Operation string            `json:"operation"`
	Fields    map[string]string `json:"fields"`
}

type datasheet struct {
	Version int       `json:"version"`
	Models  []FactSet `json:"models"`
}

func validFact(k, v string) bool {
	switch k {
	case "inputLimit", "outputLimit", "contextLength", "inputPerMillionMicros", "outputPerMillionMicros", "requestMicros":
		n, err := strconv.ParseUint(v, 10, 40)
		return err == nil && n <= 1<<39
	case "effectiveDate":
		_, err := time.Parse(time.DateOnly, v)
		return err == nil
	case "reasoning", "tools", "structuredOutput", "deprecated", "vision", "binary", "scores", "extraction", "document", fieldQuery, opImage, opCrossModal, opJoint, opRegions:
		return slices.Contains([]string{supportedStatus, "unsupported", "unknown"}, v)
	}
	return false
}

func (s *Store) importMetadata(ctx context.Context, raw []byte) error {
	if len(raw) > 4<<20 {
		return ErrInvalid
	}
	var data datasheet
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&data) != nil || dec.Decode(new(any)) != io.EOF || data.Version != 1 || len(data.Models) < 1 || len(data.Models) > 10000 {
		return ErrInvalid
	}
	seen := map[[3]string]bool{}
	for _, m := range data.Models {
		id := [3]string{m.Provider, m.Model, m.Operation}
		if seen[id] || !validName(m.Provider) || !validName(m.Model) || !validName(m.Operation) || len(m.Fields) == 0 {
			return ErrInvalid
		}
		seen[id] = true
		for k, v := range m.Fields {
			if !validFact(k, v) {
				return ErrInvalid
			}
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO ai_metadata(version,fetched_at,snapshot) VALUES($1,$2,$3)
 ON CONFLICT(version) DO UPDATE SET fetched_at=excluded.fetched_at,snapshot=excluded.snapshot`, digest(data), s.now().Unix(), string(raw))
	return err
}

func (s *Store) syncMetadata(ctx context.Context) error {
	if s.policy.MetadataFile != "" {
		raw, err := boundedFile(s.policy.MetadataFile, 4<<20)
		if err != nil {
			return err
		}
		return s.importMetadata(ctx, raw)
	}
	if s.policy.Offline || s.policy.MetadataURL == "" {
		return nil
	}
	client, err := httputil.DestinationClient(s.policy.MetadataURL, nil, 20*time.Second)
	if err != nil {
		return ErrPolicy
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.policy.MetadataURL, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.RawQuery != "" {
		return ErrPolicy
	}
	result := perform(client, req, 4<<20)
	if result.err != nil {
		return result.err
	}
	return s.importMetadata(ctx, result.body)
}

// Maintain refreshes operator-approved shared metadata and expires aggregate
// history. There is no request per model, profile or collection.
func (s *Store) Maintain(ctx context.Context) {
	if !s.policy.Enabled {
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	var next time.Time
	for {
		now := s.now().UTC()
		if !now.Before(next) {
			next = now.Add(24 * time.Hour)
			var last sql.NullInt64
			if err := s.db.QueryRowContext(ctx, "SELECT MAX(fetched_at) FROM ai_metadata").Scan(&last); err == nil && (!last.Valid || last.Int64 <= now.Add(-24*time.Hour).Unix()) {
				_ = s.syncMetadata(ctx)
			} else if last.Valid {
				next = time.Unix(last.Int64, 0).Add(24 * time.Hour)
			}
		}
		s.retireGenerations(ctx)
		cutoff := now.AddDate(0, 0, -90)
		_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_usage WHERE day<$1", cutoff.Format(time.DateOnly))
		_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_allowances WHERE period<$1", cutoff.Format("2006-01"))
		_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_audit WHERE occurred_at<$1", cutoff.Unix())
		_, _ = s.db.ExecContext(ctx, "DELETE FROM ai_metadata WHERE version NOT IN (SELECT version FROM ai_metadata ORDER BY fetched_at DESC LIMIT 2)")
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
	if !validName(reason) || value != "" && !validFact(field, value) {
		return 0, ErrInvalid
	}
	return s.edit(ctx, scope, version, "override", []string{id, field, reason}, func(_ *sql.Tx, st *State) error {
		p, ok := st.Draft.profile(id)
		if !ok {
			return ErrMissing
		}
		c, _ := st.Draft.connection(p.Connection)
		g, err := s.policy.grant(scope.Group, c.Grant)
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

func factScope(g Grant, c Connection, p Profile) string {
	return digest([]any{g.destination(), g.Version, c.CredentialVersion, p.Connection, p.Model, p.Operation})
}

// ModelFacts evaluates evidence without performing discovery or inference.
func (rt *Runtime) ModelFacts(ctx context.Context, scope Scope, s Settings, evidence []Evidence) (map[string]map[string]Annotation, error) {
	out := map[string]map[string]Annotation{}
	var raw string
	var at int64
	var feed datasheet
	err := rt.db.QueryRowContext(ctx, "SELECT snapshot,fetched_at FROM ai_metadata ORDER BY fetched_at DESC LIMIT 1").Scan(&raw, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil && json.Unmarshal([]byte(raw), &feed) != nil {
		return nil, ErrInvalid
	}
	catalogs := map[string]Catalog{}
	for _, p := range s.Profiles {
		c, _ := s.connection(p.Connection)
		g, err := rt.policy.grant(scope.Group, c.Grant)
		if err != nil {
			continue
		}
		fields := map[string]Annotation{}
		out[p.ID] = fields
		for _, m := range feed.Models {
			if m.Provider == g.Provider && m.Model == p.Model && m.Operation == p.Operation {
				for k, v := range m.Fields {
					fields[k] = Annotation{Value: v, At: at, Source: "datasheet"}
				}
			}
		}
		if _, found := catalogs[c.ID]; !found {
			r, err := rt.catalogRoute(ctx, scope, c.ID, true, 0)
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
				fields["listing"] = Annotation{Value: "unlisted", At: catalogs[c.ID].LastSuccess, Source: "provider"}
			} else if entry.ContextLength > 0 {
				fields["contextLength"] = Annotation{Value: strconv.Itoa(entry.ContextLength), At: entry.LastSeen, Source: "provider"}
			}
			break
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
