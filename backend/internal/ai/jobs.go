package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

// JobProgress contains only group-local counts. Failure is a sanitized code.
type JobProgress struct {
	Revision  int64  `json:"revision"`
	Status    string `json:"status"`
	Failure   string `json:"failure"`
	RetryAt   int64  `json:"retryAt"`
	Processed int    `json:"processed"`
	Remaining int    `json:"remaining"`
}

// What a build that stopped does next: start again by itself, or wait for
// the owner.
const (
	jobRetrying = "retrying"
	jobPaused   = "paused"
)

// JobCommand changes exactly one group's build.
type JobCommand struct {
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Key     string `json:"key"`
}

// Job reports the latest generation without disclosing endpoint or profile information.
func (rt *Runtime) Job(ctx context.Context, gid uuid.UUID) (JobProgress, error) {
	var p JobProgress
	if rt == nil {
		return p, nil
	}
	var raw string
	err := rt.db.QueryRowContext(ctx, "SELECT revision,status,failure,retry_at,progress FROM ai_index_jobs WHERE group_id=$1 ORDER BY revision DESC LIMIT 1", gid).Scan(&p.Revision, &p.Status, &p.Failure, &p.RetryAt, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	var counts JobProgress
	if json.Unmarshal([]byte(raw), &counts) != nil {
		return p, ErrInvalid
	}
	p.Processed, p.Remaining = counts.Processed, counts.Remaining
	// Nothing starts a paused job again, whatever time an older version stored.
	if p.Status == jobPaused {
		p.RetryAt = 0
	}
	return p, nil
}

// Command handles duplicate retries before checking the owner's draft version.
func (rt *Runtime) Command(ctx context.Context, scope Scope, in JobCommand) (int64, error) {
	if !identifier.MatchString(in.Key) || scope.Actor == uuid.Nil {
		return 0, ErrInvalid
	}
	var previous string
	var version int64
	err := rt.db.QueryRowContext(ctx, "SELECT command,version FROM ai_job_commands WHERE group_id=$1 AND request_key=$2", scope.Group, in.Key).Scan(&previous, &version)
	if err == nil {
		if previous != in.Action {
			return 0, ErrConflict
		}
		return version, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return rt.edit(ctx, scope, in.Version, "index", []string{in.Action}, func(tx *sql.Tx, st *State) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ai_job_commands(group_id,request_key,command,version) VALUES($1,$2,$3,$4)", scope.Group, in.Key, in.Action, st.Version)
		if err != nil {
			return err
		}
		if in.Action == "rebuild" || in.Action == "repair" {
			return rt.rebuild(ctx, tx, scope, st, in)
		}
		if st.PendingRevision == 0 {
			return ErrConflict
		}
		status := "queued"
		switch in.Action {
		case "pause":
			status = "paused"
		case "cancel":
			status = "cancelled"
		case "retry", "resume":
		default:
			return ErrInvalid
		}
		_, err = tx.ExecContext(ctx, "UPDATE ai_index_jobs SET status=$1,lease='',lease_until=0,retry_at=0,failure='' WHERE group_id=$2 AND revision=$3", status, scope.Group, st.PendingRevision)
		if in.Action == "cancel" {
			st.PendingRevision = 0
		}
		return err
	})
}

func (rt *Runtime) rebuild(ctx context.Context, tx *sql.Tx, scope Scope, st *State, in JobCommand) error {
	if rt.index == nil || st.PendingRevision > 0 || len(st.Active.Spaces) == 0 {
		return ErrConflict
	}
	s := st.Active
	s.Reactivate = nil
	if err := rt.buildReady(ctx, tx, scope, s, st.ActiveRevision, st.Disabled); err != nil {
		return err
	}
	if in.Action == "rebuild" {
		for k, v := range s.Spaces {
			v.Generation = st.Version
			s.Spaces[k] = v
		}
	}
	if err := rt.index(ctx, tx, scope.Group, s); err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ai_revisions(group_id,revision,published_at,config) VALUES($1,$2,$3,$4)", scope.Group, st.Version, rt.now().Unix(), string(raw)); err != nil {
		return err
	}
	st.PendingRevision = st.Version
	_, err = tx.ExecContext(ctx, "INSERT INTO ai_index_jobs(group_id,revision,request_key,status) VALUES($1,$2,$3,'queued')", scope.Group, st.Version, in.Key)
	return err
}

// Group is the authenticated collection of a resolved snapshot.
func (s Snapshot) Group() uuid.UUID { return s.scope.Group }

// FenceTx is the transaction surface shared by SQL and Ent writers.
type FenceTx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowScan(context.Context, string, []any, ...any) error
}

// SQLFenceTx wraps the search index writer’s transaction.
type SQLFenceTx struct{ *sql.Tx }

// QueryRowScan reads one row under the same lock as the conditional update.
func (t SQLFenceTx) QueryRowScan(ctx context.Context, q string, args []any, dest ...any) error {
	return t.QueryRowContext(ctx, q, args...).Scan(dest...)
}

// Fence locks the settings row before committing a batch. A paused worker
// may finish a provider call but can no longer persist its result.
func (s Snapshot) Fence(ctx context.Context, tx FenceTx, features ...string) error {
	if !s.Managed {
		return nil
	}
	var res sql.Result
	var err error
	if s.pending {
		res, err = tx.ExecContext(ctx, `UPDATE ai_settings SET version=version WHERE group_id=$1 AND pending_revision=$2
 AND EXISTS (SELECT 1 FROM ai_index_jobs WHERE group_id=$1 AND revision=$2 AND lease=$3 AND status='running' AND lease_until>$4)`, s.scope.Group, s.Revision, s.lease, s.rt.now().Unix())
	} else {
		res, err = tx.ExecContext(ctx, "UPDATE ai_settings SET version=version WHERE group_id=$1 AND active_revision=$2", s.scope.Group, s.Revision)
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	var raw string
	if err = tx.QueryRowScan(ctx, "SELECT disabled FROM ai_settings WHERE group_id=$1", []any{s.scope.Group}, &raw); err != nil {
		return err
	}
	var disabled []string
	if json.Unmarshal([]byte(raw), &disabled) != nil {
		return ErrInvalid
	}
	return s.Settings.checkIndexConnections(disabled, s.pending, features...)
}

func (s Settings) checkIndexConnections(disabled []string, pending bool, features ...string) error {
	for _, f := range features {
		a := s.Assignments[f]
		if p, ok := s.profile(a.Profile); ok && a.Mode == ModeAssigned && slices.Contains(disabled, p.Connection) && (!pending || !slices.Contains(s.Reactivate, p.Connection)) {
			return ErrPolicy
		}
	}
	return nil
}

func (rt *Runtime) claimBuild(ctx context.Context) (Snapshot, int64, error) {
	now := rt.now().Unix()
	var gid uuid.UUID
	var rev int64
	var epoch int64
	err := rt.db.QueryRowContext(ctx, `SELECT j.group_id,j.revision,s.mutation_epoch FROM ai_index_jobs j
 JOIN ai_settings s ON s.group_id=j.group_id AND s.pending_revision=j.revision
 WHERE j.status IN ('queued','running','retrying') AND j.retry_at<=$1 AND j.lease_until<=$1
 ORDER BY j.retry_at,j.revision LIMIT 1`, now).Scan(&gid, &rev, &epoch)
	if err != nil {
		return Snapshot{}, 0, err
	}
	token := uuid.NewString()
	res, err := rt.db.ExecContext(ctx, `UPDATE ai_index_jobs SET status='running',lease=$1,lease_until=$2
 WHERE group_id=$3 AND revision=$4 AND status IN ('queued','running','retrying') AND lease_until<=$5`, token, now+90, gid, rev, now)
	if err != nil {
		return Snapshot{}, 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return Snapshot{}, 0, ErrConflict
	}
	target, err := revision(ctx, rt.db, gid, rev)
	if err != nil {
		return Snapshot{}, 0, err
	}
	st, err := rt.state(ctx, rt.db, gid)
	if err != nil {
		return Snapshot{}, 0, err
	}
	if st.PendingRevision != rev {
		return Snapshot{}, 0, ErrConflict
	}
	return Snapshot{Managed: true, Revision: rev, Settings: target, rt: rt, disabled: st.Disabled, scope: Scope{Group: gid}, pending: true, lease: token}, epoch, err
}

// Build runs the existing indexing paths for one immutable generation.
type Build func(context.Context, Snapshot) (JobProgress, error)

// RunBuilds recovers queued work and expired leases after a restart.
func (rt *Runtime) RunBuilds(ctx context.Context, build Build) {
	if rt == nil || rt.index == nil {
		return
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		snap, epoch, err := rt.claimBuild(ctx)
		if err == nil {
			rt.runBuild(ctx, snap, epoch, build)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (rt *Runtime) runBuild(ctx context.Context, s Snapshot, epoch int64, build Build) {
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	go rt.renew(work, s, cancel)
	progress, err := build(work, s)
	if err == nil && progress.Remaining == 0 {
		if err = rt.activateBuild(work, s, epoch, progress); err == nil {
			rt.scheduleGroup(ctx, s.scope.Group)
			return
		}
	}
	status, reason, delay := jobRetrying, failureCode(err), int64(60)
	if errors.Is(err, ErrConflict) || err == nil || reservationReason(err) == reservationRollover {
		delay = 2
	}
	if errors.Is(err, ErrConflict) || err == nil {
		reason = "reconciling"
	}
	retryAt := rt.now().Unix() + delay
	// A limit that was reached, and a cost that could not be confirmed, need
	// the owner. Other failures of HomeBox's own records are tried again.
	if errors.Is(err, ErrPolicy) || errors.Is(err, ErrBudget) || errors.Is(err, ErrProbe) || errors.Is(err, ErrQuota) || embed.HaltsIndexing(err) {
		status, retryAt = jobPaused, 0
	}
	log.Warn().Str("group", s.scope.Group.String()).Int64("revision", s.Revision).Str("status", status).Str("failure", reason).Msg("AI index build stopped")
	raw, _ := json.Marshal(progress)
	// An unwritten outcome leaves the job running until its lease ends.
	for try := 0; ; try++ {
		res, err := rt.db.ExecContext(ctx, `UPDATE ai_index_jobs SET status=$1,failure=$2,retry_at=$3,progress=$4,lease='',lease_until=0
 WHERE group_id=$5 AND revision=$6 AND lease=$7`, status, reason, retryAt, string(raw), s.scope.Group, s.Revision, s.lease)
		var n int64
		if err == nil {
			n, err = res.RowsAffected()
		}
		if err == nil {
			if n != 1 {
				log.Debug().Str("group", s.scope.Group.String()).Int64("revision", s.Revision).Msg("AI index build outcome not stored, the job is no longer this worker's")
			}
			return
		}
		if try == 2 || ctx.Err() != nil {
			log.Error().Str("group", s.scope.Group.String()).Int64("revision", s.Revision).Str("code", driverCode(err)).Msg("AI index build outcome not stored")
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(200<<try) * time.Millisecond):
		}
	}
}

func (rt *Runtime) renew(ctx context.Context, s Snapshot, cancel context.CancelFunc) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := rt.now().Unix()
			res, err := rt.db.ExecContext(ctx, "UPDATE ai_index_jobs SET lease_until=$1 WHERE group_id=$2 AND revision=$3 AND lease=$4 AND lease_until>$5", now+90, s.scope.Group, s.Revision, s.lease, now)
			if err != nil {
				cancel()
				return
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				cancel()
				return
			}
		}
	}
}

// A maintenance build republishes the whole revision. Reject an unready
// assignment before incurring work and recheck it inside activation.
func (rt *Runtime) buildReady(ctx context.Context, q reader, scope Scope, target Settings, rev int64, disabled []string) error {
	for f, a := range target.Assignments {
		if a.Mode != ModeAssigned {
			continue
		}
		for _, id := range append([]string{a.Profile}, a.Alternatives...) {
			b, err := rt.binding(scope, target, rev, f, id)
			if err != nil || !rt.available(f) || target.Approvals[f+"/"+id] != b.FlowID() {
				return ErrPolicy
			}
			if slices.Contains(disabled, b.connection.ID) && !slices.Contains(target.Reactivate, b.connection.ID) {
				return ErrPolicy
			}
			b.data = effectiveGrants(f, b.data)
			if b.ready(ctx, q) != nil {
				return ErrPolicy
			}
		}
	}
	return nil
}

func (rt *Runtime) activateBuild(ctx context.Context, s Snapshot, epoch int64, progress JobProgress) error {
	tx, err := rt.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.Fence(ctx, SQLFenceTx{tx}, FeatureSearch, FeaturePhotos, FeatureRegions); err != nil {
		return err
	}
	gid := s.scope.Group
	var current int64
	if err = tx.QueryRowContext(ctx, "SELECT mutation_epoch FROM ai_settings WHERE group_id=$1", gid).Scan(&current); err != nil {
		return err
	}
	if epoch != current || progress.Remaining != 0 {
		return ErrConflict
	}
	st, err := rt.state(ctx, tx, gid)
	if err != nil {
		return err
	}
	if err = rt.buildReady(ctx, tx, s.scope, s.Settings, s.Revision, st.Disabled); err != nil {
		return err
	}
	if err := rt.purgeRestricted(ctx, tx, gid, st, s.Settings); err != nil {
		return err
	}
	activate(&st, s.Settings, s.Revision, rt.now())
	if _, err = tx.ExecContext(ctx, "UPDATE ai_settings SET version=version+1 WHERE group_id=$1", gid); err != nil {
		return err
	}
	if err = saveState(ctx, tx, gid, st); err != nil {
		return err
	}
	raw, _ := json.Marshal(progress)
	res, err := tx.ExecContext(ctx, `UPDATE ai_index_jobs SET status='complete',failure='',retry_at=0,progress=$1,lease='',lease_until=0
 WHERE group_id=$2 AND revision=$3 AND lease=$4 AND lease_until>$5`, string(raw), gid, s.Revision, s.lease, rt.now().Unix())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

func (rt *Runtime) purgeRestricted(ctx context.Context, tx *sql.Tx, gid uuid.UUID, st State, next Settings) error {
	// Disabling a feature stops work but preserves its stored vectors.
	// A subsequent assignment has to clear any unverified old data.
	for _, f := range []string{FeatureSearch, FeaturePhotos, FeatureRegions} {
		a, changed := st.Active.Assignments[f], next.Assignments[f]
		if changed.Mode != ModeAssigned {
			continue
		}
		if a.Mode != ModeAssigned {
			if f == FeatureRegions {
				continue
			}
			if rt.hasLegacy(f) {
				query := "DELETE FROM entity_embeddings WHERE group_id=$1"
				if f == FeaturePhotos {
					query = "DELETE FROM grounded_photo_vectors WHERE group_id=$1"
				}
				if _, err := tx.ExecContext(ctx, query, gid); err != nil {
					return err
				}
			}
		} else if !slices.ContainsFunc(a.Data, func(k string) bool { return !slices.Contains(changed.Data, k) }) {
			continue
		}
		switch f {
		case FeatureSearch:
			if _, err := tx.ExecContext(ctx, "DELETE FROM ai_text_vectors WHERE group_id=$1 AND generation<>$2", gid, next.Spaces[f].Generation); err != nil {
				return err
			}
		case FeaturePhotos, FeatureRegions:
			if _, err := tx.ExecContext(ctx, "DELETE FROM ai_photo_vectors WHERE group_id=$1 AND generation<>$2", gid, PhotoGeneration(next)); err != nil {
				return err
			}
		}
	}
	return nil
}

// PhotoGeneration includes detector-only changes.
func PhotoGeneration(s Settings) int64 {
	return max(s.Spaces[FeaturePhotos].Generation, s.Spaces[FeatureRegions].Generation)
}

// Read the generation pointers under the same row lock as publication and
// batch writes. Canceled jobs and expired rollbacks can share active spaces.
func (s *Store) retireGenerations(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, "SELECT group_id FROM ai_settings")
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if rows.Err() != nil {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		_ = s.retireGroup(ctx, id)
	}
}

func (s *Store) retireGroup(ctx context.Context, id uuid.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, "UPDATE ai_settings SET version=version WHERE group_id=$1", id); err != nil {
		return err
	}
	st, err := s.state(ctx, tx, id)
	if err != nil {
		return err
	}
	if st.PreviousUntil <= s.now().Unix() {
		st.PreviousRevision = 0
	}
	previous, err := revision(ctx, tx, id, st.PreviousRevision)
	if err != nil {
		return err
	}
	pending, err := revision(ctx, tx, id, st.PendingRevision)
	if err != nil {
		return err
	}
	// Credential versions are unique per group (the settings CAS version).
	// Keep only those reachable from a live draft, build or rollback.
	keep := map[int64]bool{}
	for _, config := range []Settings{st.Draft, st.Active, previous, pending} {
		for _, c := range config.Connections {
			keep[c.CredentialVersion] = true
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT version FROM ai_secrets WHERE group_id=$1", id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var stale []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return err
		}
		if !keep[v] {
			stale = append(stale, v)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range stale {
		if _, err = tx.ExecContext(ctx, "DELETE FROM ai_secrets WHERE group_id=$1 AND version=$2", id, v); err != nil {
			return err
		}
	}
	if st.ActiveRevision == 0 || st.Active.Assignments[FeatureSearch].Mode == ModeAssigned {
		if _, err = tx.ExecContext(ctx, "DELETE FROM ai_text_vectors WHERE group_id=$1 AND generation NOT IN ($2,$3,$4)", id, st.Active.Spaces[FeatureSearch].Generation, previous.Spaces[FeatureSearch].Generation, pending.Spaces[FeatureSearch].Generation); err != nil {
			return err
		}
	}
	if st.ActiveRevision == 0 || st.Active.Assignments[FeaturePhotos].Mode == ModeAssigned {
		if _, err = tx.ExecContext(ctx, "DELETE FROM ai_photo_vectors WHERE group_id=$1 AND generation NOT IN ($2,$3,$4)", id, PhotoGeneration(st.Active), PhotoGeneration(previous), PhotoGeneration(pending)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Report updates counts while a worker owns the job. Lost leases cannot
// replace another worker's measurements or change its status.
func (s Snapshot) Report(ctx context.Context, progress JobProgress) {
	if !s.pending || s.lease == "" {
		return
	}
	raw, err := json.Marshal(progress)
	if err != nil {
		return
	}
	_, _ = s.rt.db.ExecContext(ctx, `UPDATE ai_index_jobs SET progress=$1
 WHERE group_id=$2 AND revision=$3 AND status='running' AND lease=$4 AND lease_until>$5`, string(raw), s.scope.Group, s.Revision, s.lease, s.rt.now().Unix())
}
