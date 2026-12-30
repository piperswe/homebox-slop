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
	size      int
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
	// name is the limit as QuotaLimit reports it.
	name string
}

func (a Allowance) requests() []ceiling {
	group := a.Scope.Group.String()
	actor := a.Scope.Actor.String()
	feature := a.Feature
	if feature == FeatureInvoice || feature == FeatureOdometer {
		feature = "garage"
	}
	return []ceiling{
		{"feature/" + feature, int64(a.GlobalLimit), limitServer},
		{"tenant/" + feature + "/" + group, int64(a.GroupLimit), limitCollection},
		{"principal/" + feature + "/" + actor, int64(a.PrincipalLimit), limitMember},
		{"profile/" + group + "/" + a.Profile, int64(a.ProfileLimit), limitProfile},
	}
}

func (a Allowance) spending() []ceiling {
	return []ceiling{{key: "collection/" + a.Scope.Group.String(), max: a.MonthlyMicros}}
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
//
// ErrQuota is returned only when a configured daily limit refuses the run.
// A failure to write the records is ErrAccounting.
func (s *Store) Reserve(ctx context.Context, a Allowance, n int) (*Reservation, error) {
	if a.Scope.Group == uuid.Nil || a.Feature == "" || n < 1 || n > 1000 {
		return nil, ErrPolicy
	}
	if s.owing(a.Scope.Group) {
		return nil, errPending
	}
	r, err := s.reservation(a, n)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, s.unrecorded(ctx, opReserve, a, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = s.reserveTx(ctx, tx, r, n); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return nil, s.unrecorded(ctx, opReserve, a, err)
	}
	return r, nil
}

// reservation prices a run for the current UTC day without recording it.
func (s *Store) reservation(a Allowance, n int) (*Reservation, error) {
	r := &Reservation{store: s, allowance: a, day: s.now().UTC().Format(time.DateOnly), size: n}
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
	return r, nil
}

// reserveTx charges every limit and counts the reservation.
func (s *Store) reserveTx(ctx context.Context, tx *sql.Tx, r *Reservation, n int) error {
	a := r.allowance
	for _, c := range a.requests() {
		if err := charge(ctx, tx, r.day, c, int64(n), quotaError(c.name)); err != nil {
			return err
		}
	}
	for _, c := range a.spending() {
		if c.max == 0 {
			c.max = math.MaxInt64
		}
		if err := charge(ctx, tx, r.day[:7], c, int64(n)*r.maximum, monthlyCap); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO ai_usage(group_id,day,principal,feature,profile_id,reserved) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(group_id,day,principal,feature,profile_id) DO UPDATE SET reserved=ai_usage.reserved+excluded.reserved`,
		a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile, n)
	return err
}

// Attempt records one actual outbound request before dispatch, independently
// from reservation. A crashed process therefore never frees a paid attempt.
//
// Every error means that nothing was sent and the reservation is unused.
func (r *Reservation) Attempt(ctx context.Context, retry bool) error {
	a := r.allowance
	if r.store.owing(a.Scope.Group) {
		return errPending
	}
	// The day is checked first, so a reservation refused for it is known to
	// be unused and can be renewed.
	if r.store.now().UTC().Format(time.DateOnly) != r.day {
		return reservationRollover
	}
	if r.remaining.Add(-1) < 0 {
		r.remaining.Add(1)
		return reservationExhausted
	}
	var extra int
	if retry {
		extra = 1
	}
	res, err := r.store.db.ExecContext(ctx, `UPDATE ai_usage SET attempts=attempts+1,retries=retries+$1
 WHERE group_id=$2 AND day=$3 AND principal=$4 AND feature=$5 AND profile_id=$6 AND attempts<reserved`,
		extra, a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err != nil {
		r.remaining.Add(1)
		return r.store.unrecorded(ctx, opAttempt, a, err)
	}
	if n != 1 {
		r.remaining.Add(1)
		return reservationMismatch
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
	st, err := r.settle(elapsed, failed, input, output, paid)
	if err != nil {
		return err
	}
	return r.store.apply(ctx, st)
}

// settle works out what one attempt adds to the records. Each attempt can be
// settled once.
func (r *Reservation) settle(elapsed time.Duration, failed bool, input, output int64, paid bill) (settlement, error) {
	if r.unsettled.Add(-1) < 0 {
		r.unsettled.Add(1)
		return settlement{}, ErrConflict
	}
	st := settlement{id: uuid.NewString(), at: r.store.now(), allowance: r.allowance, day: r.day,
		latency: max(0, elapsed.Milliseconds()), suspend: r.overrun(paid)}
	if failed {
		st.failures = 1
	}
	switch {
	case !paid.known:
		st.unknown, paid.cost = 1, 0
	case r.priced && paid.source != costDiscovered:
		st.delta = paid.cost - r.maximum
	case !r.priced:
		st.delta = paid.cost
	}
	st.cost = paid.cost
	if paid.source != costProvider {
		st.estimated = paid.cost
	}
	if input >= 0 && input <= 1<<30 {
		st.input = input
	}
	if output >= 0 && output <= 1<<30 {
		st.output = output
	}
	return st, nil
}

func (r *Reservation) overrun(paid bill) bool {
	return r.allowance.boundedTurn && r.priced && paid.known && paid.cost > r.maximum
}

const suspendedStatus = "suspended"

// Withdraw enrichment evidence in the settlement transaction. Other replicas
// see the change on dispatch and through the in-flight revocation watcher.
func suspend(ctx context.Context, tx *sql.Tx, a Allowance) error {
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
