package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Store keeps all mutable state in the shared database. No process-local
// active pointer may outlive publication or revocation by another replica.
type Store struct {
	db      *sql.DB
	options Options
	now     func() time.Time

	// Costs of answered requests that are not recorded yet, by collection.
	// This is the one thing a process knows that the database does not.
	mu          sync.Mutex
	debts       map[uuid.UUID]*debt
	reconciling bool
	// gateWait and retry replace how long work waits for them and the pause
	// between rounds of recording them. Tests set both.
	gateWait time.Duration
	retry    func(round int) time.Duration
}

// NewStore requires the migrated application database.
func NewStore(db *sql.DB, options Options) *Store {
	return &Store{db: db, options: options, now: time.Now}
}

// Scope must come from the authenticated session, never the request body.
type Scope struct {
	Group uuid.UUID
	Actor uuid.UUID
}

// State is the redacted administrative view. Version is a compare-and-swap
// token for draft operations and independent of the published revision.
type State struct {
	Version          int64    `json:"version"`
	ActiveRevision   int64    `json:"activeRevision"`
	PreviousRevision int64    `json:"previousRevision"`
	PreviousUntil    int64    `json:"previousUntil"`
	PendingRevision  int64    `json:"pendingRevision"`
	Draft            Settings `json:"draft"`
	Active           Settings `json:"active"`
	Disabled         []string `json:"disabled"`
}

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func revision(ctx context.Context, q reader, gid uuid.UUID, n int64) (Settings, error) {
	var result Settings
	if n == 0 {
		return result, nil
	}
	var raw string
	if err := q.QueryRowContext(ctx, "SELECT config FROM ai_revisions WHERE group_id=$1 AND revision=$2", gid, n).Scan(&raw); err != nil {
		return result, err
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return Settings{}, ErrInvalid
	}
	return result, nil
}

func (s *Store) state(ctx context.Context, q reader, gid uuid.UUID) (State, error) {
	var st State
	if gid == uuid.Nil {
		return State{}, ErrPolicy
	}
	var raw, disabled string
	err := q.QueryRowContext(ctx, `SELECT version,active_revision,previous_revision,previous_until,pending_revision,draft,disabled
 FROM ai_settings WHERE group_id=$1`, gid).Scan(&st.Version, &st.ActiveRevision, &st.PreviousRevision, &st.PreviousUntil, &st.PendingRevision, &raw, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return State{}, err
	}
	if json.Unmarshal([]byte(raw), &st.Draft) != nil || json.Unmarshal([]byte(disabled), &st.Disabled) != nil {
		return State{}, ErrInvalid
	}
	// An obsolete file-backed draft cannot authorize a new connection.
	if slices.ContainsFunc(st.Draft.Connections, func(c Connection) bool { return c.Provider == "" }) {
		st.Draft = Settings{}
	}
	for _, a := range st.Draft.Assignments {
		if a.Mode == "inherited" {
			st.Draft = Settings{}
			break
		}
	}
	st.Draft.pruneRetiredGrants()
	st.Active, err = revision(ctx, q, gid, st.ActiveRevision)
	return st, err
}

// Read has no side effects and does not opt a group into management.
func (s *Store) Read(ctx context.Context, gid uuid.UUID) (State, error) {
	return s.state(ctx, s.db, gid)
}

type change func(*sql.Tx, *State) error

// edit takes the write lock before reading dependent rows. This also avoids
// upgrading a stale SQLite read transaction when two owners publish at once.
func (s *Store) edit(ctx context.Context, scope Scope, expected int64, action string, fields []string, apply change) (version int64, result error) {
	if scope.Group == uuid.Nil || scope.Actor == uuid.Nil || expected < 0 {
		return 0, ErrPolicy
	}
	// Log rejected mutations only after the write transaction has rolled
	// back. Never retain unvalidated identifiers, request data or raw errors.
	defer func() {
		if result == nil {
			return
		}
		audit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		code := failureCode(result)
		if errors.Is(result, ErrConflict) {
			code = "conflict"
		} else if errors.Is(result, ErrInvalid) {
			code = "invalid"
		}
		_, _ = s.db.ExecContext(audit, `INSERT INTO ai_audit(group_id,id,actor,occurred_at,revision,action,changes,result)
 SELECT group_id,$1,$2,$3,version,$4,'[]',$5 FROM ai_settings WHERE group_id=$6`, uuid.New(), scope.Actor, s.now().Unix(), action, code, scope.Group)
	}()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if expected == 0 {
		if _, err = tx.ExecContext(ctx, "INSERT INTO ai_settings(group_id) VALUES($1) ON CONFLICT(group_id) DO NOTHING", scope.Group); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE ai_settings SET version=version+1 WHERE group_id=$1 AND version=$2", scope.Group, expected)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return 0, ErrConflict
	}
	st, err := s.state(ctx, tx, scope.Group)
	if err != nil {
		return 0, err
	}
	if err = apply(tx, &st); err != nil {
		return 0, err
	}
	if err = saveState(ctx, tx, scope.Group, st); err != nil {
		return 0, err
	}
	changed, err := json.Marshal(fields)
	if err != nil {
		return 0, ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_audit(group_id,id,actor,occurred_at,revision,action,changes,result)
 VALUES($1,$2,$3,$4,$5,$6,$7,'ok')`, scope.Group, uuid.New(), scope.Actor, s.now().Unix(), st.Version, action, string(changed))
	if err != nil {
		return 0, err
	}
	return st.Version, tx.Commit()
}

func saveState(ctx context.Context, tx *sql.Tx, gid uuid.UUID, st State) error {
	raw, err := json.Marshal(st.Draft)
	if err != nil || len(raw) > 1<<20 {
		return ErrInvalid
	}
	disabled, err := json.Marshal(st.Disabled)
	if err != nil {
		return ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `UPDATE ai_settings SET draft=$1,active_revision=$2,previous_revision=$3,previous_until=$4,pending_revision=$5,disabled=$6 WHERE group_id=$7`,
		string(raw), st.ActiveRevision, st.PreviousRevision, st.PreviousUntil, st.PendingRevision, string(disabled), gid)
	return err
}

// SaveDraft does not perform discovery, inference or index work.
func (s *Store) SaveDraft(ctx context.Context, scope Scope, expected int64, draft Settings) (int64, error) {
	// API callers and the settings page agree on what a missing stage means.
	assignments := maps.Clone(draft.Assignments)
	if assignments == nil {
		assignments = map[string]Assignment{}
	}
	for _, stage := range EnrichFeatures() {
		if _, ok := assignments[stage]; !ok {
			assignments[stage] = Assignment{Mode: ModeDefault, Data: []string{}}
		}
	}
	draft.Assignments = assignments
	draft.pruneRetiredGrants()
	return s.edit(ctx, scope, expected, "draft", []string{"connections", "profiles", "assignments", "limits"}, func(tx *sql.Tx, st *State) error {
		if err := s.options.validateConnections(scope.Group, draft, st.Draft); err != nil {
			return err
		}
		if err := s.options.validateProfiles(scope.Group, draft); err != nil {
			return err
		}
		if err := s.checkDependencies(ctx, tx, scope.Group, st, draft); err != nil {
			return err
		}
		draft.Reactivate = nil
		draft.Overrides = st.Draft.Overrides
		for id := range draft.Overrides {
			if _, ok := draft.profile(id); !ok {
				delete(draft.Overrides, id)
			}
		}
		draft.Approvals, draft.Spaces, draft.Destinations = nil, nil, nil
		st.Draft = draft
		return nil
	})
}

func (s *Store) checkDependencies(ctx context.Context, tx *sql.Tx, gid uuid.UUID, st *State, draft Settings) error {
	for _, c := range st.Draft.Connections {
		if _, exists := draft.connection(c.ID); exists {
			continue
		}
		// After registration reopens, a local connection can no longer pass
		// validation. Let owners remove it once Disable has revoked every revision.
		if c.Local && !s.options.Local && slices.Contains(st.Disabled, c.ID) {
			continue
		}
		for i, n := range []int64{st.ActiveRevision, st.PendingRevision, st.PreviousRevision} {
			if n == 0 || i == 2 && s.now().Unix() >= st.PreviousUntil {
				continue
			}
			cfg, err := revision(ctx, tx, gid, n)
			if err != nil {
				return err
			}
			for _, p := range cfg.Profiles {
				if p.Connection == c.ID {
					return problem(ErrConflict, "connection.in_use", "", "reason", []string{"published", "pending", "previous"}[i])
				}
			}
		}
	}
	return nil
}

// Disable immediately fences all revisions. Re-enabling requires a new plan.
func (s *Store) Disable(ctx context.Context, scope Scope, expected int64, id string) (int64, error) {
	return s.edit(ctx, scope, expected, "disable", []string{id}, func(tx *sql.Tx, st *State) error {
		_, inDraft := st.Draft.connection(id)
		_, inActive := st.Active.connection(id)
		if st.PendingRevision != 0 {
			pending, err := revision(ctx, tx, scope.Group, st.PendingRevision)
			if err != nil {
				return err
			}
			if _, found := pending.connection(id); found {
				if _, err = tx.ExecContext(ctx, "UPDATE ai_index_jobs SET status='cancelled',lease='',lease_until=0 WHERE group_id=$1 AND revision=$2", scope.Group, st.PendingRevision); err != nil {
					return err
				}
				st.PendingRevision = 0
				inDraft = true
			}
		}
		if !inDraft && !inActive {
			return ErrMissing
		}
		if !slices.Contains(st.Disabled, id) {
			st.Disabled = append(st.Disabled, id)
		}
		for i, c := range st.Draft.Connections {
			if c.ID == id {
				st.Draft.Connections[i].Enabled = false
				st.Draft.Connections[i].CredentialVersion = 0
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM ai_secrets WHERE group_id=$1 AND connection_id=$2", scope.Group, id)
		return err
	})
}
