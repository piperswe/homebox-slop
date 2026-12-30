package ai

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog/log"
	sqlitedriver "modernc.org/sqlite"

	"github.com/sysadminsmedia/homebox/backend/internal/data"
)

// Failures of HomeBox's own usage records. Neither means a limit was reached,
// and both are returned only before a request is sent.
var (
	// ErrReservation reports a reservation that can no longer be used.
	ErrReservation = errors.New("AI request reservation is no longer valid")
	// ErrAccounting reports usage that could not be recorded or confirmed.
	ErrAccounting = errors.New("AI usage could not be recorded")
)

// quotaError names the configured daily limit that refused a request.
type quotaError string

func (quotaError) Error() string { return ErrQuota.Error() }
func (quotaError) Unwrap() error { return ErrQuota }

// The daily limits a request can be refused by.
const (
	limitServer     = "server"
	limitCollection = "collection"
	limitMember     = "member"
	limitProfile    = "profile"
)

// QuotaLimit returns server, collection, member or profile for a refusal by
// that daily limit, and the empty string otherwise.
func QuotaLimit(err error) string {
	var limit quotaError
	if errors.As(err, &limit) {
		return string(limit)
	}
	return ""
}

// reservationError says why a reservation was refused.
type reservationError string

func (reservationError) Error() string { return ErrReservation.Error() }
func (reservationError) Unwrap() error { return ErrReservation }

const (
	// The UTC day changed between reserving and sending.
	reservationRollover reservationError = "rollover"
	// More requests were sent than the reservation covers.
	reservationExhausted reservationError = "exhausted"
	// The usage row no longer has the reservation.
	reservationMismatch reservationError = "mismatch"
)

func reservationReason(err error) reservationError {
	var reason reservationError
	errors.As(err, &reason)
	return reason
}

// The steps of recording usage that can fail.
const (
	opReserve = "reserve"
	opAttempt = "attempt"
	opRenew   = "renew"
	opSettle  = "settle"
	// opPending refuses a request while an earlier one's cost is unconfirmed.
	opPending = "pending"
)

// accountingError keeps the driver's error out of what callers can show.
type accountingError struct {
	op        string
	contended bool
}

func (*accountingError) Error() string { return ErrAccounting.Error() }
func (*accountingError) Unwrap() error { return ErrAccounting }

// HaltIndexing stops an index run whose paid work cannot be accounted for.
// Continuing would repeat it. See embed.HaltsIndexing.
func (e *accountingError) HaltIndexing() bool { return e.op == opPending }

var errPending = &accountingError{op: opPending}

// driverCode reduces a database error to a code that holds no statement text
// or data.
func driverCode(err error) string {
	var lite *sqlitedriver.Error
	if errors.As(err, &lite) {
		return "sqlite:" + strconv.Itoa(lite.Code()&255)
	}
	var postgres *pgconn.PgError
	if errors.As(err, &postgres) {
		return "pg:" + postgres.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	return "other"
}

func contended(err error) bool {
	return data.IsContention(err) || errors.Is(err, context.DeadlineExceeded)
}

func (s *Store) logAccounting(op string, sent bool, a Allowance, err error) {
	log.Error().Str("op", op).Bool("sent", sent).Bool("contended", contended(err)).Str("code", driverCode(err)).
		Str("group", a.Scope.Group.String()).Str("feature", a.Feature).Str("profile", a.Profile).
		Msg("AI usage could not be recorded")
}

// unrecorded classifies a failure to write usage before a request is sent.
// A limit that refused the request, and a caller that gave up, keep their
// own errors.
func (s *Store) unrecorded(ctx context.Context, op string, a Allowance, err error) error {
	if errors.Is(err, ErrQuota) || errors.Is(err, ErrBudget) || errors.Is(err, ErrReservation) || errors.Is(err, ErrAccounting) {
		return err
	}
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	s.logAccounting(op, false, a, err)
	return &accountingError{op: op, contended: contended(err)}
}

// settlement is everything one provider attempt adds to the usage records.
// Applying it again changes nothing, so an unclear commit can be retried.
type settlement struct {
	id        string
	at        time.Time
	allowance Allowance
	day       string
	delta     int64
	cost      int64
	estimated int64
	unknown   int
	failures  int
	latency   int64
	input     int64
	output    int64
	suspend   bool
}

// apply records a settlement once.
func (s *Store) apply(ctx context.Context, st settlement) error {
	a := st.allowance
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, "INSERT INTO ai_settlements(id,created_at) VALUES($1,$2) ON CONFLICT(id) DO NOTHING", st.id, s.now().Unix())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return nil
	}
	for _, c := range a.spending() {
		if st.delta == 0 {
			break
		}
		// A request reserved at no cost may have no row for the month yet.
		// Giving back part of a reservation always finds the row it charged.
		query := `INSERT INTO ai_allowances(period,scope,amount) VALUES($1,$2,$3)
 ON CONFLICT(period,scope) DO UPDATE SET amount=ai_allowances.amount+excluded.amount`
		if st.delta < 0 {
			query = `UPDATE ai_allowances SET amount=amount+$3 WHERE period=$1 AND scope=$2`
		}
		if _, err = tx.ExecContext(ctx, query, st.day[:7], c.key, st.delta); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ai_usage SET errors=errors+$1,latency_ms=latency_ms+$2,input_tokens=input_tokens+$3,
 output_tokens=output_tokens+$4,cost_micros=cost_micros+$5,unknown_cost=unknown_cost+$6,estimated_micros=estimated_micros+$12,settled=settled+1
 WHERE group_id=$7 AND day=$8 AND principal=$9 AND feature=$10 AND profile_id=$11`,
		st.failures, st.latency, st.input, st.output, st.cost, st.unknown, a.Scope.Group, st.day, a.Scope.Actor, a.Feature, a.Profile, st.estimated)
	if err != nil {
		return err
	}
	if st.suspend {
		if err := suspend(ctx, tx, a); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// How long a settlement that could not be recorded is retried, and how long
// its marker is kept. A retry never runs after any replica may have pruned
// the marker that makes it safe.
const (
	settleRetention = 90 * 24 * time.Hour
	settleGiveUp    = 60 * 24 * time.Hour
)

// gateBound is how long work waits for a collection's unconfirmed costs
// before it stops. A request with less time of its own waits that long.
func (s *Store) gateBound() time.Duration {
	if s.gateWait > 0 {
		return s.gateWait
	}
	return 2 * time.Minute
}

// PaceAccounting shortens the waits of cost recording. It is for tests of
// other packages and must be called before the store is used.
func (s *Store) PaceAccounting(wait, retry time.Duration) {
	s.gateWait = wait
	s.retry = func(int) time.Duration { return retry }
}

// debt is what one collection still has to record. No request of the
// collection is sent while it exists, so nothing can spend an allowance the
// records do not show yet, or use a profile that is about to be suspended.
type debt struct {
	owed    []settlement
	cleared chan struct{}
	// tripped fails waiters at once after one has waited in vain.
	tripped bool
	// stuck holds a collection whose settlement can no longer be retried
	// safely. Only a restart releases it.
	stuck bool
}

// record applies a settlement after the provider answered. One that cannot
// be recorded in time is retried in the background. The caller continues
// either way: the request was paid for and its result is used.
func (s *Store) record(ctx context.Context, st settlement) {
	var err error
	for try := 0; ; try++ {
		if err = s.apply(ctx, st); err == nil {
			return
		}
		if try == 2 || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(100<<try) * time.Millisecond):
		}
	}
	s.logAccounting(opSettle, true, st.allowance, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	gid := st.allowance.Scope.Group
	d := s.debts[gid]
	if d == nil {
		d = &debt{cleared: make(chan struct{})}
		if s.debts == nil {
			s.debts = map[uuid.UUID]*debt{}
		}
		s.debts[gid] = d
	}
	d.owed = append(d.owed, st)
	if !s.reconciling {
		s.reconciling = true
		go s.reconcile()
	}
}

func (s *Store) retryDelay(round int) time.Duration {
	if s.retry != nil {
		return s.retry(round)
	}
	return min(time.Second<<min(round, 9), 5*time.Minute)
}

// reconcile retries what is owed until it is recorded. It never gives a
// collection back to open admission on its own.
func (s *Store) reconcile() {
	for round := 0; ; round++ {
		time.Sleep(s.retryDelay(round))
		s.mu.Lock()
		var work []settlement
		for _, d := range s.debts {
			work = append(work, d.owed...)
		}
		if len(work) == 0 {
			s.reconciling = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		for _, st := range work {
			expired := s.now().Sub(st.at) > settleGiveUp
			if !expired {
				ctx, cancel := context.WithTimeout(context.Background(), settleWindow)
				err := s.apply(ctx, st)
				cancel()
				if err != nil {
					continue
				}
				round = -1
			}
			s.resolve(st, expired)
		}
	}
}

func (s *Store) resolve(st settlement, expired bool) {
	gid := st.allowance.Scope.Group
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.debts[gid]
	if d == nil {
		return
	}
	for i := range d.owed {
		if d.owed[i].id == st.id {
			d.owed = append(d.owed[:i], d.owed[i+1:]...)
			break
		}
	}
	if expired {
		d.stuck = true
		log.Error().Str("group", gid.String()).Str("feature", st.allowance.Feature).Str("profile", st.allowance.Profile).
			Msg("AI usage of an earlier request was never recorded, requests for this collection stay stopped until restart")
	}
	if len(d.owed) == 0 && !d.stuck {
		close(d.cleared)
		delete(s.debts, gid)
	}
}

// owing reports whether a collection has costs that are not confirmed yet.
func (s *Store) owing(gid uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.debts[gid] != nil
}

// awaitSettled holds a request until its collection's earlier costs are
// recorded. The caller must check the route again afterwards: recording can
// suspend a profile, and settings can change during the wait.
func (s *Store) awaitSettled(ctx context.Context, gid uuid.UUID, bound time.Duration) error {
	s.mu.Lock()
	d := s.debts[gid]
	if d == nil {
		s.mu.Unlock()
		return nil
	}
	if d.tripped || d.stuck {
		s.mu.Unlock()
		return errPending
	}
	cleared := d.cleared
	s.mu.Unlock()
	timer := time.NewTimer(bound)
	defer timer.Stop()
	select {
	case <-cleared:
		return nil
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return errPending
	case <-timer.C:
		// Later requests fail at once until the records catch up.
		s.mu.Lock()
		if s.debts[gid] == d {
			d.tripped = true
		}
		s.mu.Unlock()
		return errPending
	}
}

// release gives back what a single unsent reservation charged.
func (r *Reservation) release(ctx context.Context, tx *sql.Tx) error {
	a := r.allowance
	res, err := tx.ExecContext(ctx, `UPDATE ai_usage SET reserved=reserved-1
 WHERE group_id=$1 AND day=$2 AND principal=$3 AND feature=$4 AND profile_id=$5 AND reserved>attempts`,
		a.Scope.Group, r.day, a.Scope.Actor, a.Feature, a.Profile)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return reservationMismatch
	}
	refund := func(period string, c ceiling, amount int64) error {
		_, err := tx.ExecContext(ctx, "UPDATE ai_allowances SET amount=amount-$1 WHERE period=$2 AND scope=$3 AND amount>=$1", amount, period, c.key)
		return err
	}
	for _, c := range a.requests() {
		if c.max == 0 {
			continue
		}
		if err := refund(r.day, c, 1); err != nil {
			return err
		}
	}
	for _, c := range a.spending() {
		if r.maximum == 0 {
			continue
		}
		if err := refund(r.day[:7], c, r.maximum); err != nil {
			return err
		}
	}
	return nil
}

// renew moves a reservation that was never used to the current UTC day. The
// old charge is given back in the transaction that makes the new one, so a
// request waiting across midnight is counted once.
func (r *Reservation) renew(ctx context.Context) (*Reservation, error) {
	s, a := r.store, r.allowance
	if r.size != 1 || r.remaining.Load() != 1 || r.unsettled.Load() != 0 {
		return nil, reservationMismatch
	}
	if s.owing(a.Scope.Group) {
		return nil, errPending
	}
	next, err := s.reservation(a, 1)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, s.unrecorded(ctx, opRenew, a, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = r.release(ctx, tx); err == nil {
		err = s.reserveTx(ctx, tx, next, 1)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return nil, s.unrecorded(ctx, opRenew, a, err)
	}
	r.remaining.Store(0)
	return next, nil
}
