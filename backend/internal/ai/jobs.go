package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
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

// JobCommand changes exactly one group's build.
type JobCommand struct {
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Key     string `json:"key"`
}

// Job reports the latest generation without disclosing endpoint or profile information.
func (rt *Runtime) Job(ctx context.Context, gid uuid.UUID) (JobProgress, error) {
	var p JobProgress
	if rt == nil || rt.legacyOnly {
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

// Fence locks the settings row before committing a batch. A paused worker
// may finish a provider call but can no longer persist its result.
func (s Snapshot) Fence(ctx context.Context, tx *sql.Tx) error {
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
	st, err := s.rt.state(ctx, tx, s.scope.Group)
	if err != nil {
		return err
	}
	for _, a := range s.Settings.Assignments {
		if p, ok := s.Settings.profile(a.Profile); ok && slices.Contains(st.Disabled, p.Connection) {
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
	return Snapshot{Managed: true, Revision: rev, Settings: target, rt: rt, scope: Scope{Group: gid}, disabled: st.Disabled, pending: true, lease: token}, epoch, err
}

// Build runs the existing indexing paths for one immutable generation.
type Build func(context.Context, Snapshot) (JobProgress, error)

// RunBuilds recovers queued work and expired leases after a restart.
func (rt *Runtime) RunBuilds(ctx context.Context, build Build) {
	if rt == nil || !rt.policy.Enabled || rt.policy.Offline || rt.index == nil {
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
	status, reason, delay := "retrying", failureCode(err), int64(60)
	if errors.Is(err, ErrConflict) || err == nil {
		delay, reason = 2, "reconciling"
	}
	if errors.Is(err, ErrPolicy) || errors.Is(err, ErrBudget) || errors.Is(err, ErrProbe) || errors.Is(err, ErrKey) || errors.Is(err, ErrQuota) {
		status = "paused"
		delay = 0
	}
	raw, _ := json.Marshal(progress)
	_, _ = rt.db.ExecContext(ctx, `UPDATE ai_index_jobs SET status=$1,failure=$2,retry_at=$3,progress=$4,lease='',lease_until=0
 WHERE group_id=$5 AND revision=$6 AND lease=$7`, status, reason, rt.now().Unix()+delay, string(raw), s.scope.Group, s.Revision, s.lease)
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

func (rt *Runtime) activateBuild(ctx context.Context, s Snapshot, epoch int64, progress JobProgress) error {
	tx, err := rt.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.Fence(ctx, tx); err != nil {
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
	for f, a := range s.Settings.Assignments {
		if a.Mode != ModeAssigned {
			continue
		}
		for _, id := range append([]string{a.Profile}, a.Alternatives...) {
			b, err := rt.binding(s.scope, s.Settings, s.Revision, f, id)
			if err != nil || !rt.available(f) || s.Settings.Approvals[f+"/"+id] != b.FlowID() || b.ready(ctx, tx) != nil {
				return ErrPolicy
			}
		}
	}
	if err := purgeRestricted(ctx, tx, gid, st.Active, s.Settings); err != nil {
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

func purgeRestricted(ctx context.Context, tx *sql.Tx, gid uuid.UUID, old, next Settings) error {
	for f, a := range old.Assignments {
		changed := next.Assignments[f]
		if changed.Mode != ModeAssigned || !slices.ContainsFunc(a.Data, func(k string) bool { return !slices.Contains(changed.Data, k) }) {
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
