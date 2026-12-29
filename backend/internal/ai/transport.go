package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// Transport errors are safe to expose without the original upstream body.
var (
	ErrAuth     = errors.New("provider authentication failed")
	ErrProvider = errors.New("provider unavailable")
	ErrCapacity = errors.New("connection at capacity")
)

// Runtime shares admission domains with the active search engine even on
// deployments where search itself does not use a provider.
type Runtime struct {
	*Store
	limits          *embed.InferenceLimits
	mu              sync.Mutex
	pools           map[string]*pool
	jobs            chan catalogJob
	deployment      Deployment
	legacyOnly      bool
	robust          bool
	index           IndexCheck
	legacyEndpoints map[string]string
	// unit is one configured timeout second. Tests shorten it.
	unit time.Duration
}

func (rt *Runtime) seconds(n int) time.Duration {
	if rt.unit > 0 {
		return time.Duration(n) * rt.unit
	}
	return time.Duration(n) * time.Second
}

type pool struct {
	background int
	waiting    chan struct{}
	active     []int
	total      int
	credit     []int
}

// NewRuntime must be constructed before starting either indexing worker.
func NewRuntime(store *Store, limits *embed.InferenceLimits) *Runtime {
	return &Runtime{Store: store, limits: limits, pools: map[string]*pool{}, jobs: make(chan catalogJob, 32)}
}

type route struct {
	runtime    *Runtime
	scope      Scope
	connection Connection
	grant      Grant
	profile    Profile
	feature    string
	revision   int64
	draft      bool
	pending    bool
	reactivate bool
	lease      string
	monthly    int64
	meter      *meter
}

// check fences delayed work against the database, including work admitted on
// a different replica. Never use a draft version to authorize active traffic.
func (r route) check(ctx context.Context) error {
	s := r.runtime.Store
	if !s.policy.Enabled || s.policy.Offline || !r.connection.Enabled || r.revision <= 0 {
		return ErrPolicy
	}
	var active, pending, version int64
	var disabled string
	err := s.db.QueryRowContext(ctx, "SELECT active_revision,pending_revision,version,disabled FROM ai_settings WHERE group_id=$1", r.scope.Group).Scan(&active, &pending, &version, &disabled)
	if err != nil {
		return ErrPolicy
	}
	var ids []string
	if json.Unmarshal([]byte(disabled), &ids) != nil || !r.draft && (!r.pending || !r.reactivate) && slices.Contains(ids, r.connection.ID) {
		return ErrPolicy
	}
	switch {
	case r.draft:
		if version != r.revision {
			return ErrConflict
		}
	case r.pending:
		if pending != r.revision || r.lease == "" {
			return ErrConflict
		}
		var ok bool
		err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_index_jobs WHERE group_id=$1 AND revision=$2 AND lease=$3 AND status='running' AND lease_until>$4)`, r.scope.Group, pending, r.lease, s.now().Unix()).Scan(&ok)
		if err != nil || !ok {
			return ErrConflict
		}
	default:
		if active != r.revision {
			return ErrConflict
		}
	}
	if !r.draft && r.profile.Operation != opList {
		if err := r.verifyEvidence(ctx, s.db); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// selectKey runs under the runtime lock, alongside admission and release.
func (p *pool) selectKey(g Grant, fixed int) int {
	index := fixed
	if index < 0 {
		index = 0
		if len(g.Keys) > 1 {
			// Smooth weighted round robin among the least-loaded keys. A
			// sequential workload must not starve smaller pool members.
			weight := 0
			for j, k := range g.Keys {
				if p.active[j]*g.Keys[index].Weight < p.active[index]*k.Weight {
					index = j
				}
			}
			for j, k := range g.Keys {
				if p.active[j]*g.Keys[index].Weight != p.active[index]*k.Weight {
					continue
				}
				p.credit[j] += k.Weight
				weight += k.Weight
				if p.credit[j] > p.credit[index] {
					index = j
				}
			}
			p.credit[index] -= weight
		}
	}
	return index
}

// acquire balances only credentials within the same operator-locked grant.
// A fixed index is used for per-credential discovery and synthetic tests.
func (r route) acquire(ctx context.Context, fixed int) (string, func(), error) {
	runtime := r.runtime
	g := r.grant
	count := max(1, len(g.Keys))
	if fixed >= count {
		return "", nil, ErrPolicy
	}
	name := r.scope.Group.String() + "/" + r.connection.ID + "/" + g.ID
	runtime.mu.Lock()
	p := runtime.pools[name]
	if p == nil {
		p = &pool{active: make([]int, count), credit: make([]int, count)}
		runtime.pools[name] = p
	}
	capacity := r.connection.Concurrency
	background := embed.BackgroundInference(ctx)
	if background && capacity > 1 {
		capacity--
	}
	if capacity == 1 && !background && p.background == 1 && p.total == 1 && p.waiting == nil {
		// Queue one interactive call behind a single-slot build. Hold its
		// place while it wakes so a new batch cannot jump the queue.
		wait := make(chan struct{}, 1)
		p.waiting = wait
		runtime.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-wait:
		}
		runtime.mu.Lock()
		p.waiting = nil
		if ctx.Err() != nil {
			if p.total == 0 && count == 1 {
				delete(runtime.pools, name)
			}
			runtime.mu.Unlock()
			return "", nil, ctx.Err()
		}
	}
	if p.total >= capacity || p.waiting != nil {
		runtime.mu.Unlock()
		return "", nil, ErrCapacity
	}
	index := p.selectKey(g, fixed)
	p.active[index]++
	p.total++
	if background {
		p.background++
	}
	runtime.mu.Unlock()
	release := func() {
		runtime.mu.Lock()
		p.total--
		p.active[index]--
		if background {
			p.background--
		}
		if p.waiting != nil {
			// Different revisions can share a pool at different limits.
			// A wakeup already queued is sufficient for the single waiter.
			select {
			case p.waiting <- struct{}{}:
			default:
			}
		} else if p.total == 0 && count == 1 {
			delete(runtime.pools, name)
		}
		runtime.mu.Unlock()
	}
	key, err := r.credential(ctx, index)
	if err != nil {
		release()
		return "", nil, err
	}
	return key, release, nil
}

func (r route) credential(ctx context.Context, index int) (string, error) {
	switch r.grant.Source {
	case sourceKeyless:
		return "", nil
	case sourceSecret:
		return r.runtime.secret(ctx, r.runtime.db, r.scope.Group, r.connection, r.grant)
	case sourceHandle:
		if index < 0 || index >= len(r.grant.Keys) {
			return "", ErrPolicy
		}
		secret, err := boundedFile(r.grant.Keys[index].File, 8192)
		if err != nil || len(secret) == 0 || bytes.ContainsAny(secret, "\r\n\x00") {
			return "", ErrKey
		}
		return string(secret), nil
	default:
		return "", ErrPolicy
	}
}

type outbound struct {
	operation string
	endpoint  string
	payload   []byte
	sdk       bool
	keyIndex  int
	limit     int64
	// timeout is set only by tool turns. Zero keeps the connection timeout
	// for the request and the SDK's fixed minute for its relay.
	timeout time.Duration
	// The remaining fields are set only by Converse. textBytes is the
	// payload without inline image data, so one photo is not priced as
	// millions of tokens. Every other caller keeps its existing bound.
	converse  bool
	textBytes int64
	images    int
	// bounded marks a reservation that no conforming provider can exceed.
	bounded bool
}

// deadline is the one duration a request, its client and the SDK relay share.
func (r route) deadline(req outbound) (request, relay time.Duration) {
	request = r.runtime.seconds(r.connection.Timeout)
	if req.timeout <= 0 {
		return request, 60 * time.Second
	}
	request = min(request, req.timeout)
	return request, request
}

func (r route) allowance() Allowance {
	a := Allowance{Scope: r.scope, Feature: r.feature, Profile: r.profile.ID, Grant: r.grant.ID,
		ProfileLimit: r.profile.Daily, GrantLimit: r.grant.Daily, MonthlyMicros: r.monthly, Price: r.grant.Prices[r.profile.Model]}
	switch r.feature {
	case FeatureTags:
		a.GlobalLimit = dailyLimit(r.runtime.deployment.TagLimit)
	case FeatureInvoice, FeatureOdometer:
		a.GlobalLimit = dailyLimit(r.runtime.deployment.GarageLimit)
	}
	if a.GlobalLimit > 0 {
		a.GroupLimit = max(1, a.GlobalLimit/2)
		a.PrincipalLimit = max(1, a.GlobalLimit/4)
	}
	return a
}

func (r route) request(ctx context.Context, req outbound, reserved *Reservation) ([]byte, error) {
	if err := r.check(ctx); err != nil {
		return nil, err
	}
	if req.limit < 1 || req.limit > 16<<20 || len(req.payload) > 32<<20 {
		return nil, ErrInvalid
	}
	if req.endpoint != r.grant.Endpoint && !strings.HasPrefix(req.endpoint, r.grant.Endpoint+"/") {
		return nil, ErrPolicy
	}
	timeout, relay := r.deadline(req)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	key, release, err := r.acquire(ctx, req.keyIndex)
	if err != nil {
		return nil, err
	}
	defer release()
	var result wireResult
	for i := 0; i < r.connection.Attempts; i++ {
		if i > 0 || reserved == nil {
			if reserved, err = r.reserve(ctx, &req); err != nil {
				return nil, err
			}
		}
		send := func(c context.Context) wireResult { return r.send(c, req, key, reserved, i > 0) }
		if req.sdk {
			result = sdkRequest(ctx, req.operation, r.profile.Model, req.payload, relay, send)
		} else {
			result = send(ctx)
		}
		if result.err == nil {
			if err := r.check(ctx); err != nil {
				return nil, err
			}
			return result.body, nil
		}
		if !errors.Is(result.err, ErrProvider) || result.status < 500 || result.status > 599 || embed.IsRateLimited(result.err) || i+1 >= r.connection.Attempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(1<<i) * 250 * time.Millisecond):
		}
	}
	if req.converse && result.err != nil && !errors.Is(result.err, ErrUsage) {
		// A turn stopped because its route was revoked or suspended says so.
		verify, cancelVerify := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancelVerify()
		if err := r.check(verify); err != nil {
			return nil, err
		}
	}
	return nil, result.err
}

// reserve admits one attempt. Retries reserve again.
func (r route) reserve(ctx context.Context, req *outbound) (*Reservation, error) {
	a := r.allowance()
	// A per-request price is required for hard caps on images and other
	// inputs for which an upper token bound cannot be established.
	if r.profile.Operation == opEmbed || r.profile.Operation == opRerank {
		a.MaxInput = int64(len(req.payload))*2 + 4096
	}
	if req.textBytes > 0 || req.images > 0 {
		var err error
		if req.bounded, err = r.bound(ctx, &a, *req); err != nil {
			return nil, err
		}
	}
	return r.runtime.Reserve(ctx, a, 1)
}

// bound turns a tool turn into a priced reservation. A token is at least one
// byte, so text never exceeds textBytes; twice that plus a fixed allowance
// covers framing. Output is capped by the limit the request always carries.
// A photo has no such bound of its own: under a ceiling the operator must
// state one, as a fixed request price or as imageTokens for the model.
func (r route) bound(ctx context.Context, a *Allowance, req outbound) (bool, error) {
	a.MaxInput = req.textBytes*2 + framingTokens
	a.MaxOutput = int64(r.profile.OutputLimit)
	capped := r.runtime.policy.MonthlyMicros > 0 || r.monthly > 0 || underCeiling(ctx)
	if _, priced := a.Price.cost(a.MaxInput, a.MaxOutput); !priced {
		if capped {
			return false, fmt.Errorf("%w: the operator's grant has no price for model %q", ErrBudget, r.profile.Model)
		}
		return false, nil
	}
	if req.images == 0 || a.Price.InputPerMillion == nil || *a.Price.InputPerMillion == 0 {
		return true, nil
	}
	if a.Price.ImageTokens != nil {
		a.MaxInput += int64(req.images) * *a.Price.ImageTokens
		return true, nil
	}
	if capped {
		return false, fmt.Errorf("%w: photos need imageTokens or a fixed request price for model %q in the operator's grant", ErrBudget, r.profile.Model)
	}
	// No ceiling to protect: the real cost is recorded at settlement.
	return false, nil
}

func (r route) send(ctx context.Context, req outbound, key string, res *Reservation, retry bool) wireResult {
	var result wireResult
	result.err = r.runtime.limits.ManagedAttempt(ctx, req.endpoint, key, r.profile.Model, func() error {
		if err := r.check(ctx); err != nil {
			return err
		}
		timeout, _ := r.deadline(req)
		client, err := httputil.DestinationClient(req.endpoint, r.grant.Networks, timeout)
		if err != nil {
			return ErrPolicy
		}
		method := http.MethodPost
		if req.operation == opList {
			method = http.MethodGet
		}
		request, err := http.NewRequestWithContext(ctx, method, req.endpoint, bytes.NewReader(req.payload))
		if err != nil {
			return ErrPolicy
		}
		request.Header.Set("Content-Type", "application/json")
		if key != "" {
			request.Header.Set("Authorization", "Bearer "+key)
		}
		if err = res.Attempt(ctx, retry); err != nil {
			return err
		}
		start := time.Now()
		sendCtx, cancelSend := context.WithCancel(ctx)
		go r.watch(sendCtx, cancelSend)
		result = perform(client, request.WithContext(sendCtx), req.limit)
		cancelSend()
		input, output := tokens(result.body)
		if r.meter != nil {
			r.meter.record(r.allowance().Price, input, output)
		}
		settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := res.Finish(settle, time.Since(start), result.err != nil, input, output); err != nil {
			return ErrQuota
		}
		if req.bounded && res.exceeded(input, output) {
			// Settled in full above. The profile stays out of enrichment
			// until an owner tests it again.
			r.suspend(settle)
			return ErrUsage
		}
		return result.err
	})
	return result
}

func perform(client *http.Client, request *http.Request, limit int64) wireResult {
	resp, err := client.Do(request)
	if err != nil {
		if errors.Is(err, httputil.ErrDestination) {
			return wireResult{err: ErrPolicy}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return wireResult{err: context.DeadlineExceeded}
		}
		return wireResult{err: ErrProvider}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return wireResult{err: errProtocol}
	}
	if resp.StatusCode != http.StatusOK {
		cause := ErrProvider
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			cause = ErrAuth
		case http.StatusTooManyRequests:
			cause = ErrCapacity
		}
		return wireResult{status: resp.StatusCode, err: embed.ManagedFailure(resp, raw, cause)}
	}
	if !json.Valid(raw) {
		return wireResult{err: errProtocol}
	}
	return wireResult{status: resp.StatusCode, body: raw}
}

func tokens(body []byte) (int64, int64) {
	var response struct {
		Usage struct {
			Input      *int64 `json:"input_tokens"`
			Output     *int64 `json:"output_tokens"`
			Prompt     *int64 `json:"prompt_tokens"`
			Completion *int64 `json:"completion_tokens"`
		}
	}
	if json.Unmarshal(body, &response) != nil {
		return -1, -1
	}
	u := response.Usage
	if u.Input == nil {
		u.Input = u.Prompt
	}
	if u.Output == nil {
		u.Output = u.Completion
	}
	in, out := int64(-1), int64(-1)
	if u.Input != nil {
		in = *u.Input
	}
	if u.Output != nil {
		out = *u.Output
	}
	return in, out
}

// Bound the lifetime of in-flight calls after a revocation on another replica.
func (r route) watch(ctx context.Context, cancel context.CancelFunc) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if r.check(ctx) != nil {
				cancel()
				return
			}
		}
	}
}

const suspendedStatus = "suspended"

// suspend withdraws this profile's enrichment evidence, here and on every
// replica. Calls in flight see it through watch; new ones through check.
func (r route) suspend(ctx context.Context) {
	db := r.runtime.db
	log.Warn().Str("group", r.scope.Group.String()).Str("profile", r.profile.ID).Str("feature", r.feature).
		Msg("AI provider reported usage above the reservation; profile suspended for enrichment until tested again")
	for scope, evidence := range r.enrichEvidence(ctx) {
		_, _ = db.ExecContext(ctx, "UPDATE ai_probes SET evidence=$1 WHERE group_id=$2 AND profile_id=$3 AND scope=$4", evidence, r.scope.Group, r.profile.ID, scope)
	}
}

// enrichEvidence returns this profile's supported enrichment evidence, rewritten as suspended.
func (r route) enrichEvidence(ctx context.Context) map[string]string {
	updates := map[string]string{}
	rows, err := r.runtime.db.QueryContext(ctx, "SELECT scope,evidence FROM ai_probes WHERE group_id=$1 AND profile_id=$2", r.scope.Group, r.profile.ID)
	if err != nil {
		return updates
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var scope, raw string
		var e Evidence
		if rows.Scan(&scope, &raw) != nil || json.Unmarshal([]byte(raw), &e) != nil || !enrichFeature(e.Feature) || e.Status != supportedStatus {
			continue
		}
		e.Status = suspendedStatus
		if next, err := json.Marshal(e); err == nil {
			updates[scope] = string(next)
		}
	}
	return updates
}
