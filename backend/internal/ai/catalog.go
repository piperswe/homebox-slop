package ai

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

// CatalogEntry preserves exact provider casing and namespace. Unlisted entries
// are historical evidence only and never authorize a dispatch.
type CatalogEntry struct {
	ID            string `json:"id"`
	FirstSeen     int64  `json:"firstSeen"`
	LastSeen      int64  `json:"lastSeen"`
	Available     bool   `json:"available"`
	ContextLength int    `json:"contextLength,omitempty"`
}

// Catalog holds the last complete result for one credential scope.
type Catalog struct {
	Models      []CatalogEntry `json:"models"`
	Total       int            `json:"total"`
	Status      string         `json:"status"`
	LastSuccess int64          `json:"lastSuccess"`
	RefreshAt   int64          `json:"refreshAt"`
	RetryAt     int64          `json:"retryAt"`
	Stale       bool           `json:"stale"`
	Running     bool           `json:"running"`
}

type catalogRoute struct {
	route
	access string
	key    int
}

func (rt *Runtime) catalogRoute(ctx context.Context, scope Scope, id string, draft bool, index int) (catalogRoute, error) {
	st, err := rt.state(ctx, rt.db, scope.Group)
	if err != nil {
		return catalogRoute{}, err
	}
	settings, rev := st.Active, st.ActiveRevision
	if draft {
		settings, rev = st.Draft, st.Version
	}
	c, ok := settings.connection(id)
	if !ok || rev == 0 {
		return catalogRoute{}, ErrMissing
	}
	g, err := rt.policy.grant(scope.Group, c.Grant)
	if err != nil || validateConnection(c, g) != nil || !draft && slices.Contains(st.Disabled, id) {
		return catalogRoute{}, ErrPolicy
	}
	if !draft && settings.Destinations[id] != g.destination() {
		return catalogRoute{}, ErrPolicy
	}
	if index < 0 || index >= max(1, len(g.Keys)) {
		return catalogRoute{}, ErrInvalid
	}
	// Changing key scope must make the previous private catalog unreachable,
	// including from a still-open selector.
	access := digest([]any{scope.Group, c.ID, c.CredentialVersion, g, index, c.Allow, c.Deny})
	r := route{runtime: rt, scope: scope, connection: c, grant: g, feature: "catalog", profile: Profile{ID: c.ID, Operation: opList}, revision: rev, draft: draft, monthly: st.Active.MonthlyMicros}
	return catalogRoute{route: r, access: access, key: index}, nil
}

func (r catalogRoute) read(ctx context.Context) (Catalog, error) {
	var out Catalog
	var raw string
	var until int64
	err := r.runtime.db.QueryRowContext(ctx, `SELECT snapshot,status,last_success,refresh_at,retry_at,lease_until FROM ai_catalogs
 WHERE group_id=$1 AND connection_id=$2 AND scope=$3`, r.scope.Group, r.connection.ID, r.access).Scan(&raw, &out.Status, &out.LastSuccess, &out.RefreshAt, &out.RetryAt, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return Catalog{Models: []CatalogEntry{}, Stale: true}, nil
	}
	if err != nil {
		return Catalog{}, err
	}
	if json.Unmarshal([]byte(raw), &out.Models) != nil {
		return Catalog{}, errProtocol
	}
	now := r.runtime.now().Unix()
	out.Total = len(out.Models)
	out.Running = until > now
	out.Stale = out.RefreshAt <= now || out.Status != "complete"
	return out, nil
}

// Models is a local-only read. It never schedules a refresh.
func (rt *Runtime) Models(ctx context.Context, scope Scope, id string, draft bool, key, offset, limit int) (Catalog, error) {
	if offset < 0 || limit < 1 || limit > 200 {
		return Catalog{}, ErrInvalid
	}
	r, err := rt.catalogRoute(ctx, scope, id, draft, key)
	if err != nil {
		return Catalog{}, err
	}
	catalog, err := r.read(ctx)
	if err != nil {
		return Catalog{}, err
	}
	start := min(offset, catalog.Total)
	catalog.Models = catalog.Models[start:min(start+limit, catalog.Total)]
	return catalog, nil
}

func (r catalogRoute) claim(ctx context.Context, force bool) (string, error) {
	if err := r.check(ctx); err != nil {
		return "", err
	}
	if !slices.Contains(reviewedContracts()[r.grant.Provider].operations, opList) {
		return "", ErrPolicy
	}
	now := r.runtime.now().Unix()
	token := uuid.NewString()
	cutoff := now
	if force {
		cutoff = 1 << 62
	}
	res, err := r.runtime.db.ExecContext(ctx, `INSERT INTO ai_catalogs(group_id,connection_id,scope,lease,lease_until)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT(group_id,connection_id,scope)
 DO UPDATE SET lease=excluded.lease,lease_until=excluded.lease_until
 WHERE ai_catalogs.lease_until<=$6 AND ai_catalogs.retry_at<=$6 AND ai_catalogs.refresh_at<=$7`,
		r.scope.Group, r.connection.ID, r.access, token, now+90, now, cutoff)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return "", err
	}
	return token, nil
}

func (r catalogRoute) refresh(ctx context.Context, lease string) error {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	before, err := r.read(ctx)
	if err != nil {
		return err
	}
	entries, err := r.list(ctx, before.Models)
	// Only publish a whole, fenced snapshot. A failed or abandoned refresh
	// never becomes a successful empty catalog.
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if currentErr := r.check(finish); currentErr != nil {
		_, _ = r.runtime.db.ExecContext(finish, "UPDATE ai_catalogs SET lease='',lease_until=0 WHERE group_id=$1 AND connection_id=$2 AND scope=$3 AND lease=$4", r.scope.Group, r.connection.ID, r.access, lease)
		return currentErr
	}
	if err != nil {
		_, saveErr := r.runtime.db.ExecContext(finish, `UPDATE ai_catalogs SET status=$1,retry_at=$2,lease='',lease_until=0
 WHERE group_id=$3 AND connection_id=$4 AND scope=$5 AND lease=$6`, failureCode(err), r.runtime.now().Unix()+300, r.scope.Group, r.connection.ID, r.access, lease)
		if saveErr != nil {
			return saveErr
		}
		return err
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return errProtocol
	}
	now := r.runtime.now().Unix()
	period := int64(max(1, r.runtime.policy.RefreshMinutes)) * 60
	next := now + period - period/20 + rand.Int64N(period/10+1)
	result, err := r.runtime.db.ExecContext(finish, `UPDATE ai_catalogs SET snapshot=$1,status='complete',last_success=$2,refresh_at=$3,retry_at=0,lease='',lease_until=0
 WHERE group_id=$4 AND connection_id=$5 AND scope=$6 AND lease=$7 AND lease_until>$2`, string(raw), now, next, r.scope.Group, r.connection.ID, r.access, lease)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}

func failureCode(err error) string {
	switch {
	case errors.Is(err, ErrProbe):
		return "probe"
	case errors.Is(err, ErrConnectionTimeout):
		return "connection_timeout"
	case errors.Is(err, ErrAuth):
		return "authentication"
	case errors.Is(err, ErrPolicy), errors.Is(err, ErrKey):
		return "policy"
	case errors.Is(err, ErrQuota), errors.Is(err, ErrBudget), errors.Is(err, ErrCapacity), embed.IsRateLimited(err):
		return "quota"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errProtocol):
		return "protocol"
	default:
		return "unavailable"
	}
}

type listing struct {
	Data *[]struct {
		ID            string `json:"id"`
		ContextLength int    `json:"context_length"`
	} `json:"data"`
	HasMore bool   `json:"has_more"`
	Next    string `json:"next_page_token"`
	Last    string `json:"last_id"`
}

func (r catalogRoute) list(ctx context.Context, prior []CatalogEntry) ([]CatalogEntry, error) {
	models := map[string]CatalogEntry{}
	for _, e := range prior {
		e.Available = false
		models[e.ID] = e
	}
	endpoint := r.grant.Endpoint + "/models"
	target := endpoint
	now := r.runtime.now().Unix()
	remaining := int64(4 << 20)
	for page := 0; page < 20; page++ {
		body, err := r.request(ctx, outbound{operation: opList, endpoint: target, sdk: true, keyIndex: r.key, limit: remaining}, nil)
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(body))
		var data listing
		if json.Unmarshal(body, &data) != nil || data.Data == nil {
			return nil, errProtocol
		}
		for _, item := range *data.Data {
			if !validName(item.ID) {
				return nil, errProtocol
			}
			if !r.connection.permits(r.grant, item.ID) {
				continue
			}
			e := models[item.ID]
			if e.Available {
				return nil, errProtocol
			}
			if e.ID == "" {
				e.ID = item.ID
				e.FirstSeen = now
			}
			e.Available, e.LastSeen, e.ContextLength = true, now, max(0, item.ContextLength)
			models[item.ID] = e
			if len(models) > 10000 {
				return nil, errProtocol
			}
		}
		switch {
		case data.Next != "":
			target = endpoint + "?page_token=" + url.QueryEscape(data.Next)
		case data.HasMore && data.Last != "":
			target = endpoint + "?after=" + url.QueryEscape(data.Last)
		case data.HasMore:
			return nil, errProtocol
		default:
			result := make([]CatalogEntry, 0, len(models))
			for _, e := range models {
				result = append(result, e)
			}
			slices.SortFunc(result, func(a, b CatalogEntry) int { return cmp.Compare(a.ID, b.ID) })
			return result, nil
		}
		if remaining <= 0 || len(target) > 8192 {
			return nil, errProtocol
		}
	}
	return nil, errProtocol
}

type catalogJob struct {
	route catalogRoute
	lease string
}

// RefreshModels queues a bounded job. Only explicit owner requests may
// discover a draft connection, including when the operator selects manual mode.
func (rt *Runtime) RefreshModels(ctx context.Context, scope Scope, id string, draft bool, key int, force bool) (bool, error) {
	if (draft || force) && scope.Actor == uuid.Nil || !force && (draft || rt.policy.ManualOnly) {
		return false, ErrPolicy
	}
	r, err := rt.catalogRoute(ctx, scope, id, draft, key)
	if err != nil {
		return false, err
	}
	lease, err := r.claim(ctx, force)
	if err != nil || lease == "" {
		return false, err
	}
	select {
	case rt.jobs <- catalogJob{r, lease}:
		return true, nil
	default:
		_, err = rt.db.ExecContext(ctx, "UPDATE ai_catalogs SET lease='',lease_until=0 WHERE group_id=$1 AND connection_id=$2 AND scope=$3 AND lease=$4", scope.Group, id, r.access, lease)
		if err != nil {
			return false, err
		}
		return false, ErrCapacity
	}
}

// RunCatalogs is started once for the lifetime of the application. Expired
// leases are reclaimed on the next tick without delaying search startup.
func (rt *Runtime) RunCatalogs(ctx context.Context) {
	if !rt.policy.Enabled || rt.policy.Offline {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	rt.scheduleCatalogs(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-rt.jobs:
			_ = job.route.refresh(rt.limits.Context(ctx, true), job.lease)
		case <-ticker.C:
			rt.scheduleCatalogs(ctx)
		}
	}
}

func (rt *Runtime) scheduleCatalogs(ctx context.Context) {
	if rt.policy.ManualOnly {
		return
	}
	rows, err := rt.db.QueryContext(ctx, "SELECT group_id FROM ai_settings WHERE active_revision>0")
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var groups []uuid.UUID
	for rows.Next() {
		var gid uuid.UUID
		if err := rows.Scan(&gid); err == nil {
			groups = append(groups, gid)
		}
	}
	if rows.Err() != nil {
		return
	}
	for _, gid := range groups {
		if ctx.Err() != nil || len(rt.jobs) >= cap(rt.jobs) {
			return
		}
		rt.scheduleGroup(ctx, gid)
	}
}

func (rt *Runtime) scheduleGroup(ctx context.Context, gid uuid.UUID) {
	if rt.policy.ManualOnly || rt.policy.Offline {
		return
	}
	st, err := rt.state(ctx, rt.db, gid)
	if err != nil {
		return
	}
	for _, c := range st.Active.Connections {
		g, err := rt.policy.grant(gid, c.Grant)
		if err != nil || !c.Enabled {
			continue
		}
		for index := 0; index < max(1, len(g.Keys)); index++ {
			if len(rt.jobs) >= cap(rt.jobs) {
				return
			}
			_, _ = rt.RefreshModels(ctx, Scope{Group: gid}, c.ID, false, index, false)
		}
	}
}
