package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// Allowance is derived from the trusted assignment, not accepted by the API.
// The reserved amount covers one dispatch for every batch, including those
// that may not be reached if the caller stops early.
type Allowance struct {
	Scope   Scope
	Feature string
	Profile string

	GlobalLimit    int
	GroupLimit     int
	PrincipalLimit int
	ProfileLimit   int

	MonthlyMicros int64
	Price         Price
	MaxInput      int64
	MaxOutput     int64
	boundedTurn   bool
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

// Usage reports aggregated metadata only. UnknownCost counts requests whose
// cost could not be established. Estimated is the part of Cost that comes
// from a price and not from the provider. Unsettled counts attempts whose
// outcome was never recorded, so their cost is unknown too.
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
	Estimated   int64  `json:"estimatedMicros"`
	Unsettled   int64  `json:"unsettled"`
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

func (a Allowance) requests() []ceiling {
	group := a.Scope.Group.String()
	actor := a.Scope.Actor.String()
	feature := a.Feature
	if feature == FeatureInvoice || feature == FeatureOdometer {
		feature = "garage"
	}
	return []ceiling{
		{"feature/" + feature, int64(a.GlobalLimit)},
		{"tenant/" + feature + "/" + group, int64(a.GroupLimit)},
		{"principal/" + feature + "/" + actor, int64(a.PrincipalLimit)},
		{"profile/" + group + "/" + a.Profile, int64(a.ProfileLimit)},
	}
}

func (a Allowance) spending() []ceiling {
	return []ceiling{{"collection/" + a.Scope.Group.String(), a.MonthlyMicros}}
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
	if a.Scope.Group == uuid.Nil || a.Feature == "" || n < 1 || n > 1000 {
		return nil, ErrPolicy
	}
	r := &Reservation{store: s, allowance: a, day: s.now().UTC().Format(time.DateOnly)}
	r.remaining.Store(int64(n))
	r.maximum, r.priced = a.Price.cost(a.MaxInput, a.MaxOutput)
	if a.Price.InputPerMillion != nil && a.MaxInput <= 0 {
		r.priced = false
		r.maximum = 0
	}
	if !r.priced && a.MonthlyMicros > 0 {
		return nil, errUnpriced
	}
	if r.maximum > math.MaxInt64/int64(n) {
		return nil, monthlyCap
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range a.requests() {
		if err = charge(ctx, tx, r.day, c, int64(n), ErrQuota); err != nil {
			return nil, err
		}
	}
	for _, c := range a.spending() {
		if c.max == 0 {
			c.max = math.MaxInt64
		}
		if err = charge(ctx, tx, r.day[:7], c, int64(n)*r.maximum, monthlyCap); err != nil {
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

// Finish settles one attempt at its established cost. An unknown cost leaves
// the conservative spend reservation charged, even when a response failed.
//
// Only a provider's own figure, or the owner's price on a reservation made
// at that price, can give part of a reservation back. Any other known cost
// is added to the month, so the limit counter is never short.
func (r *Reservation) Finish(ctx context.Context, elapsed time.Duration, failed bool, input, output int64, paid bill) error {
	a := r.allowance
	if r.unsettled.Add(-1) < 0 {
		r.unsettled.Add(1)
		return ErrConflict
	}
	var unknown, failures int
	var estimated, delta int64
	if failed {
		failures = 1
	}
	switch {
	case !paid.known:
		unknown, paid.cost = 1, 0
	case r.priced && paid.source != costDiscovered:
		delta = paid.cost - r.maximum
	case !r.priced:
		delta = paid.cost
	}
	if paid.source != costProvider {
		estimated = paid.cost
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
	for _, c := range a.spending() {
		if delta == 0 {
			break
		}
		// A request reserved at no cost may have no row for the month yet.
		// Giving back part of a reservation always finds the row it charged.
		query := `INSERT INTO ai_allowances(period,scope,amount) VALUES($1,$2,$3)
 ON CONFLICT(period,scope) DO UPDATE SET amount=ai_allowances.amount+excluded.amount`
		if delta < 0 {
			query = `UPDATE ai_allowances SET amount=amount+$3 WHERE period=$1 AND scope=$2`
		}
		_, err = tx.ExecContext(ctx, query, r.day[:7], c.key, delta)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ai_usage SET errors=errors+$1,latency_ms=latency_ms+$2,input_tokens=input_tokens+$3,
 output_tokens=output_tokens+$4,cost_micros=cost_micros+$5,unknown_cost=unknown_cost+$6,estimated_micros=estimated_micros+$12,settled=settled+1
 WHERE group_id=$7 AND day=$8 AND principal=$9 AND feature=$10 AND profile_id=$11`,
		failures, max(0, elapsed.Milliseconds()), input, output, paid.cost, unknown, a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile, estimated)
	if err != nil {
		return err
	}
	if r.overrun(paid) {
		if err := r.suspend(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Reservation) overrun(paid bill) bool {
	return r.allowance.boundedTurn && r.priced && paid.known && paid.cost > r.maximum
}

const suspendedStatus = "suspended"

// Withdraw enrichment evidence in the settlement transaction. Other replicas
// see the change on dispatch and through the in-flight revocation watcher.
func (r *Reservation) suspend(ctx context.Context, tx *sql.Tx) error {
	a := r.allowance
	log.Warn().Str("group", a.Scope.Group.String()).Str("profile", a.Profile).Str("feature", a.Feature).Msg("AI provider exceeded its reservation, suspending enrichment until retested")
	rows, err := tx.QueryContext(ctx, "SELECT scope,evidence FROM ai_probes WHERE group_id=$1 AND profile_id=$2", a.Scope.Group, a.Profile)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	updates := map[string]string{}
	for rows.Next() {
		var scope, raw string
		if err := rows.Scan(&scope, &raw); err != nil {
			return err
		}
		var e Evidence
		if json.Unmarshal([]byte(raw), &e) != nil || !enrichFeature(e.Feature) || e.Status != supportedStatus {
			continue
		}
		e.Status = suspendedStatus
		next, err := json.Marshal(e)
		if err != nil {
			return err
		}
		updates[scope] = string(next)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for scope, evidence := range updates {
		if _, err := tx.ExecContext(ctx, "UPDATE ai_probes SET evidence=$1 WHERE group_id=$2 AND profile_id=$3 AND scope=$4", evidence, a.Scope.Group, a.Profile, scope); err != nil {
			return err
		}
	}
	return nil
}

// Usage returns at most ninety UTC days. An empty principal aggregates all
// callers including jobs; only interactive owners can request this report.
func (s *Store) Usage(ctx context.Context, gid, principal uuid.UUID, from, to time.Time) ([]Usage, error) {
	if gid == uuid.Nil {
		return nil, ErrInvalid
	}
	if to.Before(from) {
		return nil, problem(ErrInvalid, "usage.range", "from")
	}
	if to.Sub(from) >= 90*24*time.Hour {
		return nil, problem(ErrInvalid, "usage.span", "to", "max", "90")
	}
	query := `SELECT day,feature,profile_id,sum(reserved),sum(attempts),sum(retries),sum(errors),sum(latency_ms),
 sum(input_tokens),sum(output_tokens),sum(cost_micros),sum(unknown_cost),sum(estimated_micros),` + unsettledSum + `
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
		if err = rows.Scan(&u.Day, &u.Feature, &u.Profile, &u.Reserved, &u.Attempts, &u.Retries, &u.Errors, &u.Latency, &u.Input, &u.Output, &u.Cost, &u.UnknownCost, &u.Estimated, &u.Unsettled); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if len(out) > 10000 {
		return nil, ErrInvalid
	}
	return out, rows.Err()
}

// An attempt is counted before it is sent. One that was never settled,
// because the process stopped or it is still running, has an unknown cost.
const unsettledSum = "COALESCE(sum(CASE WHEN attempts>settled THEN attempts-settled ELSE 0 END),0)"

// MonthUsage is what settled requests of this UTC month are known to have
// cost, the part of it that is estimated, and how many requests it leaves out
// because their cost is unknown.
func (s *Store) MonthUsage(ctx context.Context, gid uuid.UUID) (cost, estimated, unknown int64, err error) {
	month := s.now().UTC().Format("2006-01")
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(sum(cost_micros),0),COALESCE(sum(estimated_micros),0),COALESCE(sum(unknown_cost),0)+`+unsettledSum+`
 FROM ai_usage WHERE group_id=$1 AND day>=$2 AND day<=$3`, gid, month+"-01", month+"-31").Scan(&cost, &estimated, &unknown)
	return cost, estimated, unknown, err
}

// MonthSpend is the amount counted against the monthly limit. It includes
// unsettled reservations.
func (s *Store) MonthSpend(ctx context.Context, gid uuid.UUID) (int64, error) {
	var amount int64
	err := s.db.QueryRowContext(ctx, "SELECT amount FROM ai_allowances WHERE period=$1 AND scope=$2", s.now().UTC().Format("2006-01"), "collection/"+gid.String()).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return amount, err
}
