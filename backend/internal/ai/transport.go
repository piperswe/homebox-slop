package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// Transport errors are safe to expose without the original upstream body.
var (
	ErrAuth     = errors.New("provider authentication failed")
	ErrProvider = errors.New("provider unavailable")
	ErrCapacity = errors.New("connection at capacity")
)

// Bound buffered provider responses across all collections and destinations.
// Background work leaves the last slot available for interactive requests.
const providerSlots = 8

// Runtime shares admission domains with the active search engine even on
// deployments where search itself does not use a provider.
type Runtime struct {
	*Store
	limits          *embed.InferenceLimits
	mu              sync.Mutex
	pools           map[string]*pool
	activeRequests  int
	attempts        *rate.Limiter
	jobs            chan catalogJob
	deployment      Deployment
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

	total int
}

// NewRuntime must be constructed before starting either indexing worker.
func NewRuntime(store *Store, limits *embed.InferenceLimits) *Runtime {
	return &Runtime{
		Store: store, limits: limits, pools: map[string]*pool{}, jobs: make(chan catalogJob, 32),
		attempts: rate.NewLimiter(16, 32),
	}
}

type route struct {
	runtime    *Runtime
	scope      Scope
	connection Connection
	target     Target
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
	if r.connection.Local && !s.options.Local || !r.connection.Enabled || r.revision <= 0 {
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

func (r route) acquire(ctx context.Context) (string, func(), error) {
	runtime := r.runtime
	g := r.target
	name := r.scope.Group.String() + "/" + r.connection.ID + "/" + g.ID
	runtime.mu.Lock()
	p := runtime.pools[name]
	if p == nil {
		p = &pool{}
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
			if p.total == 0 {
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
	if runtime.activeRequests >= providerSlots || (background && runtime.activeRequests >= providerSlots-1) || !runtime.attempts.Allow() {
		if p.total == 0 {
			delete(runtime.pools, name)
		}
		runtime.mu.Unlock()
		return "", nil, ErrCapacity
	}
	runtime.activeRequests++
	p.total++
	if background {
		p.background++
	}
	runtime.mu.Unlock()
	release := func() {
		runtime.mu.Lock()
		runtime.activeRequests--
		p.total--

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
		} else if p.total == 0 {
			delete(runtime.pools, name)
		}
		runtime.mu.Unlock()
	}
	key, err := r.credential(ctx)
	if err != nil {
		release()
		return "", nil, err
	}
	return key, release, nil
}

func (r route) credential(ctx context.Context) (string, error) {
	switch r.target.Source {
	case sourceKeyless:
		return "", nil
	case sourceSecret:
		return r.runtime.secret(ctx, r.runtime.db, r.scope.Group, r.connection, r.target)
	default:
		return "", ErrPolicy
	}
}

type outbound struct {
	operation string
	endpoint  string
	payload   []byte
	sdk       bool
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
	paid      *bill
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
	a := Allowance{Scope: r.scope, Feature: r.feature, Profile: r.profile.ID,
		ProfileLimit: r.profile.Daily, MonthlyMicros: r.monthly, Price: r.target.Prices[r.profile.Model]}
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
	if req.endpoint != r.target.Endpoint && !strings.HasPrefix(req.endpoint, r.target.Endpoint+"/") {
		return nil, ErrPolicy
	}
	timeout, relay := r.deadline(req)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	key, release, err := r.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	var result wireResult
	for i := 0; i < r.connection.Attempts; i++ {
		// acquire charged the initial attempt. Retries keep the slot but
		// consume another token before reserving any additional spend.
		if i > 0 && !r.runtime.attempts.Allow() {
			return nil, ErrCapacity
		}
		if i > 0 || reserved == nil {
			if reserved, err = r.reserve(ctx, req); err != nil {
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
func (r route) reserve(ctx context.Context, req outbound) (*Reservation, error) {
	a := r.allowance()
	// A per-request price is required for hard caps on images and other
	// inputs for which an upper token bound cannot be established.
	if r.profile.Operation == opEmbed || r.profile.Operation == opRerank {
		a.MaxInput = int64(len(req.payload))*2 + 4096
	}
	if req.converse {
		var err error
		if a.boundedTurn, err = r.bound(ctx, &a, req); err != nil {
			return nil, err
		}
	}
	return r.runtime.Reserve(ctx, a, 1)
}

// bound turns a tool turn into a priced reservation. A token is at least one
// byte, so text never exceeds textBytes; twice that plus a fixed allowance
// covers framing. Output is capped by the limit the request always carries.
// A photo has no such bound of its own: under a ceiling the owner must
// state one, as a fixed request price or as imageTokens for the model.
func (r route) bound(ctx context.Context, a *Allowance, req outbound) (bool, error) {
	a.MaxInput = req.textBytes*2 + framingTokens
	a.MaxOutput = int64(r.profile.OutputLimit)
	capped := r.monthly > 0 || underCeiling(ctx)
	if _, priced := a.Price.cost(a.MaxInput, a.MaxOutput); !priced {
		if capped {
			return false, fmt.Errorf("%w: the connection has no price for model %q", ErrBudget, r.profile.Model)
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
		return false, fmt.Errorf("%w: photos need imageTokens or a fixed request price for model %q in the connection", ErrBudget, r.profile.Model)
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
		client, err := httputil.DestinationClient(req.endpoint, r.target.Networks, timeout)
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
		m := measure(result.body, contracts[r.target.Provider].cost)
		paid := r.bill(ctx, m, req.payload, result.err != nil)
		if r.meter != nil {
			r.meter.record(paid, m, r.profile.Model)
			r.meter.outcome(result)
		}
		settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := res.Finish(settle, time.Since(start), result.err != nil, m.input, m.output, paid); err != nil {
			return ErrQuota
		}
		if res.overrun(paid) {
			return ErrUsage
		}
		if req.paid != nil {
			*req.paid = paid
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
		return wireResult{status: resp.StatusCode, err: embed.ManagedFailure(resp, raw, cause), detail: diagnose(resp.StatusCode, raw)}
	}
	if !json.Valid(raw) {
		return wireResult{err: errProtocol}
	}
	return wireResult{status: resp.StatusCode, body: raw}
}

// The words a failed attempt is described with. No text the provider wrote
// leaves the transport.
const (
	detailModel      = "model_not_found"
	detailRequest    = "invalid_request"
	detailSize       = "too_large"
	detailTimeout    = "timeout"
	detailLimit      = "limit"
	detailDeprecated = "deprecated"
	detailAccess     = "access"
	detailOther      = "http_error"
	detailReply      = "invalid_response"
)

// refusals maps the numeric error codes of a provider's error envelope.
var refusals = map[int]string{
	5007: detailModel, 3042: detailModel,
	5004: detailRequest, 3003: detailRequest,
	3006: detailSize,
	3007: detailTimeout, 3008: detailTimeout,
	3036: detailLimit, 3040: detailLimit,
	5028: detailDeprecated,
	5035: detailAccess, 5016: detailAccess, 3023: detailAccess, 5018: detailAccess, 3041: detailAccess,
}

var statuses = map[int]string{
	http.StatusBadRequest: detailRequest, http.StatusUnprocessableEntity: detailRequest,
	http.StatusUnauthorized: detailAccess, http.StatusForbidden: detailAccess,
	http.StatusNotFound:       detailModel,
	http.StatusRequestTimeout: detailTimeout, http.StatusGatewayTimeout: detailTimeout,
	http.StatusGone:                  detailDeprecated,
	http.StatusRequestEntityTooLarge: detailSize,
	http.StatusTooManyRequests:       detailLimit,
}

// diagnose prefers the provider's error code to the HTTP status.
func diagnose(status int, raw []byte) string {
	var envelope struct{ Errors []struct{ Code int } }
	if json.Unmarshal(raw, &envelope) == nil {
		for _, e := range envelope.Errors {
			if word, ok := refusals[e.Code]; ok {
				return word
			}
		}
	}
	if word, ok := statuses[status]; ok {
		return word
	}
	return detailOther
}

// measured is what one reply says about its own size and price. A count
// that is absent is -1.
type measured struct {
	input, output int64
	// total and units are read only where a provider bills by them.
	total, units int64
	// cost is in millionths of a US dollar. It is set only with hasCost.
	cost    int64
	hasCost bool
	// model is the model that answered, which may be what an alias names.
	model string
}

func measure(body []byte, reported bool) measured {
	m := measured{input: -1, output: -1, total: -1, units: -1}
	var response struct {
		Model json.RawMessage
		Usage struct {
			Input      *int64          `json:"input_tokens"`
			Output     *int64          `json:"output_tokens"`
			Prompt     *int64          `json:"prompt_tokens"`
			Completion *int64          `json:"completion_tokens"`
			Total      json.RawMessage `json:"total_tokens"`
			Units      json.RawMessage `json:"search_units"`
			Cost       json.RawMessage
			BYOK       json.RawMessage `json:"is_byok"`
			Details    json.RawMessage `json:"cost_details"`
		}
	}
	if json.Unmarshal(body, &response) != nil {
		return m
	}
	u := response.Usage
	if u.Input == nil {
		u.Input = u.Prompt
	}
	if u.Output == nil {
		u.Output = u.Completion
	}
	if u.Input != nil {
		m.input = *u.Input
	}
	if u.Output != nil {
		m.output = *u.Output
	}
	for raw, count := range map[*json.RawMessage]*int64{&u.Total: &m.total, &u.Units: &m.units} {
		if n, ok := decimal(*raw, 1); ok {
			*count = n
		}
	}
	var model string
	if json.Unmarshal(response.Model, &model) == nil && len(model) <= 256 && validName(model) {
		m.model = model
	}
	if !reported {
		return m
	}
	cost, ok := decimal(u.Cost, 1000000)
	if !ok {
		return m
	}
	// With the owner's own provider key, cost is only the router's fee. The
	// provider's charge is separate, and without it the total is not known.
	if string(u.BYOK) != "" && string(u.BYOK) != "false" {
		var details struct {
			Upstream json.RawMessage `json:"upstream_inference_cost"`
		}
		upstream, known := int64(0), false
		if json.Unmarshal(u.Details, &details) == nil {
			upstream, known = decimal(details.Upstream, 1000000)
		}
		if !known {
			return m
		}
		cost += upstream
	}
	m.cost, m.hasCost = cost, true
	return m
}

// decimal reads a JSON number exactly and scales it, rounding up. Anything
// that is not a plain number from zero to a thousand units is refused.
func decimal(raw json.RawMessage, scale int64) (int64, bool) {
	text := string(raw)
	if len(text) == 0 || len(text) > 64 || !plainNumber.MatchString(text) {
		return 0, false
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok || value.Sign() < 0 {
		return 0, false
	}
	value.Mul(value, big.NewRat(scale, 1))
	whole := new(big.Int).Quo(value.Num(), value.Denom())
	if !value.IsInt() {
		whole.Add(whole, big.NewInt(1))
	}
	if !whole.IsInt64() || whole.Int64() > 1000000000 {
		return 0, false
	}
	return whole.Int64(), true
}

// A small exponent keeps the exact conversion cheap.
var plainNumber = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]{1,2})?$`)

// Where a recorded cost came from. Only a provider's own figure is actual.
const (
	costProvider   = "provider"
	costManual     = "manual"
	costDiscovered = "discovered"
)

// bill is the cost of one attempt, if it can be established.
type bill struct {
	cost   int64
	known  bool
	source string
}

// bill prefers what the provider charged to the owner's price, and that to
// the price in the provider's catalog. The owner's price replaces the
// catalog's entirely, also when it cannot price this request. A failed
// request has no reply to measure, so the catalog cannot price it.
func (r route) bill(ctx context.Context, m measured, payload []byte, failed bool) bill {
	if m.hasCost {
		return bill{m.cost, true, costProvider}
	}
	if price, manual := r.target.Prices[r.profile.Model]; manual {
		cost, ok := price.cost(m.input, m.output)
		return bill{cost, ok, costManual}
	}
	if failed || r.profile.Model == "" || !contracts[r.target.Provider].cost {
		return bill{}
	}
	if listed, ok := r.discovered(ctx, m.model); ok {
		if cost, ok := estimate(r.profile.Operation, listed, m, pictured(payload)); ok {
			return bill{cost, true, costDiscovered}
		}
	}
	return bill{}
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
