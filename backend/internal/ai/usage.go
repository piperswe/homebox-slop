package ai

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Allowance is derived from the trusted assignment, not accepted by the API.
// The reserved amount covers one dispatch for every batch, including those
// that may not be reached if the caller stops early.
type Allowance struct {
	Scope          Scope
	Feature        string
	Profile        string
	Grant          string
	GlobalLimit    int
	GroupLimit     int
	PrincipalLimit int
	ProfileLimit   int
	GrantLimit     int
	MonthlyMicros  int64
	Price          Price
	MaxInput       int64
	MaxOutput      int64
}

// Reservation binds metering and settlement to the original UTC period.
type Reservation struct {
	store     *Store
	allowance Allowance
	day       string
	maximum   int64
	priced    bool
	remaining atomic.Int64
	unsettled atomic.Int64
}

// Usage reports aggregated metadata only. UnknownCost counts unpriced requests.
type Usage struct {
	Day         string `json:"day"`
	Feature     string `json:"feature"`
	Profile     string `json:"profile"`
	Reserved    int64  `json:"reserved"`
	Attempts    int64  `json:"attempts"`
	Retries     int64  `json:"retries"`
	Errors      int64  `json:"errors"`
	Latency     int64  `json:"latencyMs"`
	Input       int64  `json:"inputTokens"`
	Output      int64  `json:"outputTokens"`
	Cost        int64  `json:"costMicros"`
	UnknownCost int64  `json:"unknownCost"`
}

func unitCost(rate *int64, units int64) (int64, bool) {
	if rate == nil || *rate < 0 || units < 0 || units > 1<<30 || *rate > 1000000000 {
		return 0, false
	}
	return (*rate*units + 999999) / 1000000, true
}

func (p Price) cost(input, output int64) (int64, bool) {
	var total int64
	if p.Request != nil {
		if *p.Request < 0 || *p.Request > 1000000000 {
			return 0, false
		}
		total = *p.Request
	} else if p.InputPerMillion == nil && p.OutputPerMillion == nil {
		return 0, false
	}
	if p.InputPerMillion != nil || p.OutputPerMillion != nil {
		in, ok := unitCost(p.InputPerMillion, input)
		if !ok {
			return 0, false
		}
		out, ok := unitCost(p.OutputPerMillion, output)
		if !ok {
			return 0, false
		}
		total += in + out
	}
	return total, true
}

type ceiling struct {
	key string
	max int64
}

func (a Allowance) requests(policy Policy) []ceiling {
	group := a.Scope.Group.String()
	actor := a.Scope.Actor.String()
	feature := a.Feature
	if feature == FeatureInvoice || feature == FeatureOdometer {
		feature = "garage"
	}
	return []ceiling{
		{"all", int64(policy.RequestsPerDay)},
		{"group/" + group, int64(policy.RequestsPerDay)},
		{"user/" + actor, int64(policy.RequestsPerDay)},
		{"grant/" + a.Grant, int64(a.GrantLimit)},
		{"feature/" + feature, int64(a.GlobalLimit)},
		{"tenant/" + feature + "/" + group, int64(a.GroupLimit)},
		{"principal/" + feature + "/" + actor, int64(a.PrincipalLimit)},
		{"profile/" + group + "/" + a.Profile, int64(a.ProfileLimit)},
	}
}

func (a Allowance) spending(policy Policy) []ceiling {
	return []ceiling{{"deployment", policy.MonthlyMicros}, {"collection/" + a.Scope.Group.String(), a.MonthlyMicros}}
}

// charge performs the comparison in the upsert, serializing competitors for
// the last allowance on PostgreSQL as well as SQLite.
func charge(ctx context.Context, tx *sql.Tx, period string, c ceiling, amount int64, denied error) error {
	if c.max == 0 || amount == 0 {
		return nil
	}
	if amount > c.max || amount < 0 {
		return denied
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ai_allowances(period,scope,amount) VALUES($1,$2,$3)
 ON CONFLICT(period,scope) DO UPDATE SET amount=ai_allowances.amount+excluded.amount
 WHERE ai_allowances.amount <= $4`, period, c.key, amount, c.max-amount)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return denied
	}
	return nil
}

// Reserve admits an entire run or none of it. Retries require a fresh
// reservation. No database lock is held across a provider call.
func (s *Store) Reserve(ctx context.Context, a Allowance, n int) (*Reservation, error) {
	if !s.policy.Enabled || s.policy.Offline || a.Scope.Group == uuid.Nil || a.Feature == "" || n < 1 || n > 1000 {
		return nil, ErrPolicy
	}
	r := &Reservation{store: s, allowance: a, day: s.now().UTC().Format(time.DateOnly)}
	r.remaining.Store(int64(n))
	r.maximum, r.priced = a.Price.cost(a.MaxInput, a.MaxOutput)
	if a.Price.InputPerMillion != nil && a.MaxInput <= 0 {
		r.priced = false
		r.maximum = 0
	}
	if (!r.priced && (s.policy.MonthlyMicros > 0 || a.MonthlyMicros > 0)) || r.maximum > math.MaxInt64/int64(n) {
		return nil, ErrBudget
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range a.requests(s.policy) {
		if err = charge(ctx, tx, r.day, c, int64(n), ErrQuota); err != nil {
			return nil, err
		}
	}
	for _, c := range a.spending(s.policy) {
		if c.max == 0 {
			c.max = math.MaxInt64
		}
		if err = charge(ctx, tx, r.day[:7], c, int64(n)*r.maximum, ErrBudget); err != nil {
			return nil, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_usage(group_id,day,principal,feature,profile_id,reserved) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(group_id,day,principal,feature,profile_id) DO UPDATE SET reserved=ai_usage.reserved+excluded.reserved`,
		a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile, n)
	if err != nil {
		return nil, err
	}
	return r, tx.Commit()
}

// Attempt records one actual outbound request before dispatch, independently
// from reservation. A crashed process therefore never frees a paid attempt.
func (r *Reservation) Attempt(ctx context.Context, retry bool) error {
	if r.remaining.Add(-1) < 0 || r.store.now().UTC().Format(time.DateOnly) != r.day {
		return ErrQuota
	}
	a := r.allowance
	var extra int
	if retry {
		extra = 1
	}
	res, err := r.store.db.ExecContext(ctx, `UPDATE ai_usage SET attempts=attempts+1,retries=retries+$1
 WHERE group_id=$2 AND day=$3 AND principal=$4 AND feature=$5 AND profile_id=$6 AND attempts<reserved`,
		extra, a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrQuota
	}
	r.unsettled.Add(1)
	return nil
}

// Finish settles only known measured units. Missing or invalid usage leaves
// the conservative spend reservation charged, even when a response failed.
func (r *Reservation) Finish(ctx context.Context, elapsed time.Duration, failed bool, input, output int64) error {
	a := r.allowance
	if r.unsettled.Add(-1) < 0 {
		r.unsettled.Add(1)
		return ErrConflict
	}
	cost, known := a.Price.cost(input, output)
	var unknown, failures int
	if failed {
		failures = 1
	}
	if !known {
		unknown = 1
	}
	if input < 0 || input > 1<<30 {
		input = 0
	}
	if output < 0 || output > 1<<30 {
		output = 0
	}
	tx, err := r.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if known && r.priced {
		for _, c := range a.spending(r.store.policy) {
			// A cost above the reservation is recorded in full, also when
			// this is the period's first charge and no row exists yet.
			query := `UPDATE ai_allowances SET amount=amount+$1 WHERE period=$2 AND scope=$3`
			if cost > r.maximum {
				query = `INSERT INTO ai_allowances(amount,period,scope) VALUES($1,$2,$3)
 ON CONFLICT(period,scope) DO UPDATE SET amount=ai_allowances.amount+excluded.amount`
			}
			if _, err = tx.ExecContext(ctx, query, cost-r.maximum, r.day[:7], c.key); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ai_usage SET errors=errors+$1,latency_ms=latency_ms+$2,input_tokens=input_tokens+$3,
 output_tokens=output_tokens+$4,cost_micros=cost_micros+$5,unknown_cost=unknown_cost+$6
 WHERE group_id=$7 AND day=$8 AND principal=$9 AND feature=$10 AND profile_id=$11`,
		failures, max(0, elapsed.Milliseconds()), input, output, cost, unknown, a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// exceeded reports measured usage that costs more than was reserved.
func (r *Reservation) exceeded(input, output int64) bool {
	cost, known := r.allowance.Price.cost(input, output)
	return known && r.priced && cost > r.maximum
}

// Usage returns at most ninety UTC days. An empty principal aggregates all
// callers including jobs; only interactive owners can request this report.
func (s *Store) Usage(ctx context.Context, gid, principal uuid.UUID, from, to time.Time) ([]Usage, error) {
	if gid == uuid.Nil || to.Before(from) || to.Sub(from) >= 90*24*time.Hour {
		return nil, ErrInvalid
	}
	query := `SELECT day,feature,profile_id,sum(reserved),sum(attempts),sum(retries),sum(errors),sum(latency_ms),
 sum(input_tokens),sum(output_tokens),sum(cost_micros),sum(unknown_cost)
 FROM ai_usage WHERE group_id=$1 AND day>=$2 AND day<=$3`
	args := []any{gid, from.UTC().Format(time.DateOnly), to.UTC().Format(time.DateOnly)}
	if principal != uuid.Nil {
		query += " AND principal=$4"
		args = append(args, principal)
	}
	rows, err := s.db.QueryContext(ctx, query+" GROUP BY day,feature,profile_id ORDER BY day DESC,feature,profile_id LIMIT 10001", args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Usage{}
	for rows.Next() {
		var u Usage
		if err = rows.Scan(&u.Day, &u.Feature, &u.Profile, &u.Reserved, &u.Attempts, &u.Retries, &u.Errors, &u.Latency, &u.Input, &u.Output, &u.Cost, &u.UnknownCost); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if len(out) > 10000 {
		return nil, ErrInvalid
	}
	return out, rows.Err()
}

// MonthSpend includes unsettled reservations.
func (s *Store) MonthSpend(ctx context.Context, gid uuid.UUID) (int64, error) {
	var amount int64
	err := s.db.QueryRowContext(ctx, "SELECT amount FROM ai_allowances WHERE period=$1 AND scope=$2", s.now().UTC().Format("2006-01"), "collection/"+gid.String()).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return amount, err
}
