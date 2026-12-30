package ai

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// testClock is a time that a test moves while a store reads it.
type testClock struct{ nanos atomic.Int64 }

func (c *testClock) get() time.Time      { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *testClock) set(now time.Time)   { c.nanos.Store(now.UnixNano()) }
func (c *testClock) add(d time.Duration) { c.set(c.get().Add(d)) }
func (c *testClock) day() string         { return c.get().Format(time.DateOnly) }

// ledgerStore is a store with a clock the test moves.
func ledgerStore(t *testing.T, driver string) (*Store, Scope, *testClock) {
	t.Helper()
	db := fixtureDB(t, driver)
	scope := addScope(t, db)
	s := NewStore(db, Options{TestTargets: []Target{testTarget()}})
	now := &testClock{}
	now.set(time.Date(2026, 12, 30, 23, 59, 59, 0, time.UTC))
	s.now = now.get
	s.retry = func(int) time.Duration { return 5 * time.Millisecond }
	_, err := s.SaveDraft(t.Context(), scope, 0, testDraft())
	require.NoError(t, err)
	return s, scope, now
}

// failSettlements makes every cost recording fail until the returned
// function is called. It fails before anything is written.
func failSettlements(t *testing.T, db *sql.DB) (heal func()) {
	t.Helper()
	name := "fail_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err := db.Exec("CREATE TRIGGER " + name + " BEFORE INSERT ON ai_settlements BEGIN SELECT RAISE(ABORT,'fault'); END")
	require.NoError(t, err)
	var once atomic.Bool
	heal = func() {
		if once.CompareAndSwap(false, true) {
			_, err := db.Exec("DROP TRIGGER " + name)
			require.NoError(t, err)
		}
	}
	// A store that still owes a cost keeps trying after the test.
	t.Cleanup(heal)
	return heal
}

func settled(t *testing.T, s *Store, gid uuid.UUID) {
	t.Helper()
	require.Eventually(t, func() bool { return !s.owing(gid) }, 5*time.Second, 5*time.Millisecond)
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.QueryRow(query, args...).Scan(&n))
	return n
}

// Issue 1613: only a configured daily limit is a used-up allowance. A day
// that changed, a reservation used twice and a lost usage row are not.
func TestReservationFailuresAreNotAllowances(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			s, scope, now := ledgerStore(t, driver)
			ctx := t.Context()
			unlimited := Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1"}

			r, err := s.Reserve(ctx, unlimited, 1)
			require.NoError(t, err)
			now.add(2 * time.Second)
			err = r.Attempt(ctx, false)
			require.ErrorIs(t, err, ErrReservation)
			require.NotErrorIs(t, err, ErrQuota)
			require.Equal(t, reservationRollover, reservationReason(err))
			require.Equal(t, "rollover", failureCode(err))
			require.EqualValues(t, 1, r.remaining.Load(), "a reservation refused for its day is unused")

			r, err = s.Reserve(ctx, unlimited, 1)
			require.NoError(t, err)
			require.NoError(t, r.Attempt(ctx, false))
			err = r.Attempt(ctx, true)
			require.ErrorIs(t, err, ErrReservation)
			require.NotErrorIs(t, err, ErrQuota)
			require.Equal(t, reservationExhausted, reservationReason(err))
			require.NoError(t, r.Finish(ctx, time.Millisecond, false, 1, 0, bill{}))

			r, err = s.Reserve(ctx, unlimited, 1)
			require.NoError(t, err)
			_, err = s.db.Exec("DELETE FROM ai_usage WHERE group_id=$1", scope.Group)
			require.NoError(t, err)
			err = r.Attempt(ctx, false)
			require.NotErrorIs(t, err, ErrQuota)
			require.Equal(t, reservationMismatch, reservationReason(err))
			require.Equal(t, "reservation", failureCode(err))
			require.EqualValues(t, 1, r.remaining.Load())

			require.Zero(t, count(t, s.db, "SELECT COUNT(*) FROM ai_allowances"), "a request without limits counts against none")
		})
	}
}

func TestQuotaNamesItsLimit(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			s, scope, _ := ledgerStore(t, driver)
			ctx := t.Context()
			for limit, a := range map[string]Allowance{
				limitServer:     {GlobalLimit: 1, GroupLimit: 5, PrincipalLimit: 5, ProfileLimit: 5},
				limitCollection: {GlobalLimit: 5, GroupLimit: 1, PrincipalLimit: 5, ProfileLimit: 5},
				limitMember:     {GlobalLimit: 5, GroupLimit: 5, PrincipalLimit: 1, ProfileLimit: 5},
				limitProfile:    {ProfileLimit: 1},
			} {
				// Each case counts against limits of its own.
				a.Scope, a.Feature, a.Profile = Scope{Group: scope.Group, Actor: uuid.New()}, limit, limit
				_, err := s.Reserve(ctx, a, 1)
				require.NoError(t, err, limit)
				_, err = s.Reserve(ctx, a, 1)
				require.ErrorIs(t, err, ErrQuota, limit)
				require.Equal(t, limit, QuotaLimit(err))
				require.Equal(t, "daily_"+limit, failureCode(err))
			}
			require.Empty(t, QuotaLimit(ErrQuota))
			require.Equal(t, "daily", failureCode(ErrQuota))
		})
	}
}

// A request that waited across midnight UTC is counted once, also against a
// monthly limit with room for exactly one request.
func TestRenewCountsOnce(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			s, scope, now := ledgerStore(t, driver)
			ctx := t.Context()
			fee := int64(100)
			a := Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1", ProfileLimit: 3, MonthlyMicros: 100, Price: Price{Request: &fee}}
			spent := func() int64 {
				amount, err := s.MonthSpend(ctx, scope.Group)
				require.NoError(t, err)
				return amount
			}
			reserved := func(day time.Time) int64 {
				return count(t, s.db, "SELECT COALESCE(SUM(reserved),0) FROM ai_usage WHERE group_id=$1 AND day=$2", scope.Group, day.Format(time.DateOnly))
			}

			first := now.get()
			stale, err := s.Reserve(ctx, a, 1)
			require.NoError(t, err)
			require.EqualValues(t, 100, spent())
			now.add(2 * time.Second)
			require.Equal(t, reservationRollover, reservationReason(stale.Attempt(ctx, false)))
			fresh, err := stale.renew(ctx)
			require.NoError(t, err, "the old charge is given back in the same transaction")
			require.EqualValues(t, 100, spent())
			require.Zero(t, reserved(first))
			require.EqualValues(t, 1, reserved(now.get()))
			require.Zero(t, count(t, s.db, "SELECT COALESCE(SUM(amount),0) FROM ai_allowances WHERE period=$1", first.Format(time.DateOnly)))
			require.EqualValues(t, 1, count(t, s.db, "SELECT amount FROM ai_allowances WHERE period=$1", now.day()))
			_, err = stale.renew(ctx)
			require.Equal(t, reservationMismatch, reservationReason(err), "a renewed reservation is spent")
			require.NoError(t, fresh.Attempt(ctx, false))
			_, err = fresh.renew(ctx)
			require.Equal(t, reservationMismatch, reservationReason(err), "a used reservation is not renewed")
			require.NoError(t, fresh.Finish(ctx, time.Millisecond, false, 1, 0, bill{100, true, costManual}))
			_, err = s.Reserve(ctx, a, 1)
			require.ErrorIs(t, err, ErrBudget)

			// Across a month the charge moves to the new month.
			now.set(time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC))
			last := now.get()
			a.MonthlyMicros = 200
			stale, err = s.Reserve(ctx, a, 1)
			require.NoError(t, err)
			now.add(time.Second)
			require.Equal(t, "2027-01", now.get().Format("2006-01"))
			_, err = stale.renew(ctx)
			require.NoError(t, err)
			require.EqualValues(t, 100, spent())
			require.EqualValues(t, 100, count(t, s.db, "SELECT amount FROM ai_allowances WHERE period=$1", last.Format("2006-01")))

			many, err := s.Reserve(ctx, Allowance{Scope: scope, Feature: FeatureTags, Profile: "p1"}, 2)
			require.NoError(t, err)
			_, err = many.renew(ctx)
			require.Equal(t, reservationMismatch, reservationReason(err), "a caller's reservation for several requests is its own")
		})
	}
}

// Recording a cost again, after a commit whose outcome was not known, adds
// nothing. Its marker outlives every retry, on any replica.
func TestSettlementAppliesOnce(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			a, scope, now := ledgerStore(t, driver)
			b := NewStore(a.db, a.options)
			b.now = a.now
			ctx := t.Context()
			r, err := a.Reserve(ctx, Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1"}, 1)
			require.NoError(t, err)
			require.NoError(t, r.Attempt(ctx, false))
			st, err := r.settle(time.Millisecond, false, 7, 0, bill{27, true, costProvider})
			require.NoError(t, err)
			require.NoError(t, a.apply(ctx, st))
			check := func() {
				t.Helper()
				usage, err := a.Usage(ctx, scope.Group, uuid.Nil, st.at, st.at)
				require.NoError(t, err)
				require.Len(t, usage, 1)
				require.EqualValues(t, 27, usage[0].Cost)
				require.EqualValues(t, 7, usage[0].Input)
				require.Zero(t, usage[0].Unsettled)
				spent, err := a.MonthSpend(ctx, scope.Group)
				require.NoError(t, err)
				require.EqualValues(t, 27, spent)
			}
			check()
			require.NoError(t, a.apply(ctx, st))
			check()
			// Another replica's maintenance keeps the marker for as long as
			// the first could still retry.
			now.set(st.at.Add(settleGiveUp))
			b.expire(ctx)
			require.NoError(t, a.apply(ctx, st))
			require.EqualValues(t, 1, count(t, a.db, "SELECT COUNT(*) FROM ai_settlements"))
			now.set(st.at.Add(settleRetention + time.Hour))
			b.expire(ctx)
			require.Zero(t, count(t, a.db, "SELECT COUNT(*) FROM ai_settlements"))
		})
	}
}

// A cost above the reservation that could not be recorded is not there for
// another request to spend. It is recorded later, exactly once.
func TestUnrecordedCostHoldsTheCollection(t *testing.T) {
	s, scope, now := ledgerStore(t, config.DriverSqlite3)
	ctx := t.Context()
	fee := int64(40)
	a := Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1", MonthlyMicros: 100, Price: Price{Request: &fee}}
	spent := func() int64 {
		amount, err := s.MonthSpend(ctx, scope.Group)
		require.NoError(t, err)
		return amount
	}
	r, err := s.Reserve(ctx, a, 1)
	require.NoError(t, err)
	require.NoError(t, r.Attempt(ctx, false))
	st, err := r.settle(time.Millisecond, false, 1, 1, bill{90, true, costProvider})
	require.NoError(t, err)
	heal := failSettlements(t, s.db)
	s.record(ctx, st)
	require.True(t, s.owing(scope.Group))
	require.False(t, s.owing(uuid.New()), "other collections are not held")
	require.EqualValues(t, 40, spent())

	_, err = s.Reserve(ctx, a, 1)
	require.ErrorIs(t, err, ErrAccounting)
	require.NotErrorIs(t, err, ErrQuota)
	require.Equal(t, "unrecorded", failureCode(err))
	require.True(t, embed.HaltsIndexing(err))
	many, err := NewStore(s.db, s.options).Reserve(ctx, Allowance{Scope: scope, Feature: FeatureTags, Profile: "p1"}, 2)
	require.NoError(t, err)
	many.store = s
	require.ErrorIs(t, many.Attempt(ctx, false), ErrAccounting, "a reservation made earlier is held too")
	require.EqualValues(t, 2, many.remaining.Load())

	// One waiter that gives up makes the rest fail at once.
	started := time.Now()
	require.ErrorIs(t, s.awaitSettled(ctx, scope.Group, 30*time.Millisecond), ErrAccounting)
	require.ErrorIs(t, s.awaitSettled(ctx, scope.Group, time.Hour), ErrAccounting)
	require.Less(t, time.Since(started), 5*time.Second)

	// Time alone never reopens the collection.
	now.add(time.Hour)
	time.Sleep(50 * time.Millisecond)
	require.True(t, s.owing(scope.Group))

	heal()
	settled(t, s, scope.Group)
	require.EqualValues(t, 90, spent())
	require.EqualValues(t, 1, count(t, s.db, "SELECT settled FROM ai_usage WHERE group_id=$1 AND feature=$2", scope.Group, FeatureSearch))
	require.NoError(t, s.awaitSettled(ctx, scope.Group, time.Hour))
	_, err = s.Reserve(ctx, a, 1)
	require.ErrorIs(t, err, ErrBudget, "the recorded cost leaves no room for 40 more")
}

// A cost too old to retry safely is given up, and the collection stays held.
func TestExpiredSettlementStaysHeld(t *testing.T) {
	s, scope, now := ledgerStore(t, config.DriverSqlite3)
	ctx := t.Context()
	r, err := s.Reserve(ctx, Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1"}, 1)
	require.NoError(t, err)
	require.NoError(t, r.Attempt(ctx, false))
	st, err := r.settle(time.Millisecond, false, 1, 1, bill{9, true, costProvider})
	require.NoError(t, err)
	heal := failSettlements(t, s.db)
	now.add(settleGiveUp + time.Hour)
	s.record(ctx, st)
	require.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.reconciling
	}, 5*time.Second, 5*time.Millisecond)
	heal()
	time.Sleep(50 * time.Millisecond)
	require.True(t, s.owing(scope.Group))
	require.ErrorIs(t, s.awaitSettled(ctx, scope.Group, time.Hour), ErrAccounting)
	require.Zero(t, count(t, s.db, "SELECT COUNT(*) FROM ai_settlements"), "a retry after its marker may be gone never runs")
}

func TestAccountingFailureCodes(t *testing.T) {
	s, scope, _ := ledgerStore(t, config.DriverSqlite3)
	a := Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1"}
	busy := s.unrecorded(t.Context(), opReserve, a, &pgconn.PgError{Code: "40001", Message: "secret text"})
	require.ErrorIs(t, busy, ErrAccounting)
	require.Equal(t, "contention", failureCode(busy))
	require.NotContains(t, busy.Error(), "secret")
	require.False(t, embed.HaltsIndexing(busy))
	require.Equal(t, "pg:40001", driverCode(&pgconn.PgError{Code: "40001"}))
	require.Equal(t, "deadline", driverCode(context.DeadlineExceeded))
	require.Equal(t, "other", driverCode(sql.ErrConnDone))
	require.Equal(t, "accounting", failureCode(s.unrecorded(t.Context(), opAttempt, a, sql.ErrConnDone)))
	require.Equal(t, "accounting", failureCode(ErrAccounting))
	// A limit and a caller that gave up keep their own errors.
	require.ErrorIs(t, s.unrecorded(t.Context(), opReserve, a, quotaError(limitProfile)), ErrQuota)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, s.unrecorded(gone, opReserve, a, sql.ErrConnDone), context.Canceled)
}

// ledgerRoute sends plain requests for one feature to a counting provider.
func ledgerRoute(t *testing.T, status int) (route, *atomic.Int32) {
	t.Helper()
	calls := &atomic.Int32{}
	r := admissionRoute(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte("{}"))
	})
	r.runtime.retry = func(int) time.Duration { return 5 * time.Millisecond }
	r.runtime.gateWait = 100 * time.Millisecond
	return r, calls
}

func (r route) plain(ctx context.Context, res *Reservation) error {
	_, err := r.request(ctx, outbound{endpoint: r.target.Endpoint, limit: 1024}, res)
	return err
}

// Search, photo and region requests have no server or member limit, so a
// profile without a daily limit of its own is never refused for one.
func TestUnlimitedIndexFeatures(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	r.runtime.deployment.TagLimit, r.runtime.deployment.GarageLimit = 60, 60
	for _, feature := range []string{FeatureSearch, FeaturePhotos, FeatureRegions, FeatureRerank} {
		r.feature = feature
		a := r.allowance()
		require.Zero(t, a.GlobalLimit+a.GroupLimit+a.PrincipalLimit+a.ProfileLimit, feature)
	}
	r.feature = FeatureSearch
	for range 5 {
		require.NoError(t, r.plain(t.Context(), nil))
	}
	require.EqualValues(t, 5, calls.Load())
	require.Zero(t, count(t, r.runtime.db, "SELECT COUNT(*) FROM ai_allowances"))
}

// The request that waits its turn across midnight UTC is sent, once.
func TestRequestAcrossMidnight(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	day := time.Date(2026, 12, 30, 23, 59, 59, 0, time.UTC)
	var asked atomic.Int32
	// The day changes right after the request reserved.
	r.runtime.now = func() time.Time {
		if asked.Add(1) == 1 {
			return day
		}
		return day.Add(time.Second)
	}
	require.NoError(t, r.plain(t.Context(), nil))
	require.EqualValues(t, 1, calls.Load())
	db := r.runtime.db
	require.Zero(t, count(t, db, "SELECT reserved FROM ai_usage WHERE day=$1", day.Format(time.DateOnly)))
	require.EqualValues(t, 1, count(t, db, "SELECT COUNT(*) FROM ai_usage WHERE day=$1 AND reserved=1 AND attempts=1 AND settled=1", day.Add(time.Second).Format(time.DateOnly)))
}

// Issue 1613: the provider answered and its cost could not be recorded. The
// answer is used, nothing is sent again, and no allowance is reported.
func TestUnrecordedCostKeepsTheAnswer(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	rt, ctx := r.runtime, t.Context()
	heal := failSettlements(t, rt.db)
	require.NoError(t, r.plain(ctx, nil))
	require.EqualValues(t, 1, calls.Load())
	require.True(t, rt.owing(r.scope.Group))
	require.EqualValues(t, 1, count(t, rt.db, "SELECT attempts-settled FROM ai_usage"))

	// The next request waits, gives up, and is not sent.
	err := r.plain(ctx, nil)
	require.ErrorIs(t, err, ErrAccounting)
	require.NotErrorIs(t, err, ErrQuota)
	require.Equal(t, "unrecorded", failureCode(err))
	require.EqualValues(t, 1, calls.Load())

	heal()
	settled(t, rt.Store, r.scope.Group)
	require.Zero(t, count(t, rt.db, "SELECT attempts-settled FROM ai_usage"))
	require.EqualValues(t, 1, count(t, rt.db, "SELECT COUNT(*) FROM ai_settlements"))
	require.NoError(t, r.plain(ctx, nil))
	require.EqualValues(t, 2, calls.Load())
}

func TestUnrecordedCostKeepsTheProviderError(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusBadRequest)
	failSettlements(t, r.runtime.db)
	err := r.plain(t.Context(), nil)
	require.ErrorIs(t, err, ErrProvider)
	require.NotErrorIs(t, err, ErrQuota)
	require.NotErrorIs(t, err, ErrAccounting)
	require.EqualValues(t, 1, calls.Load())
}

// A request that waited for the records is checked again before it is sent:
// what it was allowed to do may have changed meanwhile.
func TestWaitingRequestIsCheckedAgain(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	rt, ctx := r.runtime, t.Context()
	rt.gateWait = time.Minute
	heal := failSettlements(t, rt.db)
	require.NoError(t, r.plain(ctx, nil))

	proceeds := make(chan error, 1)
	go func() { proceeds <- r.plain(ctx, nil) }()
	time.Sleep(50 * time.Millisecond)
	require.EqualValues(t, 1, calls.Load(), "nothing is sent while a cost is unconfirmed")
	select {
	case err := <-proceeds:
		t.Fatalf("the request did not wait: %v", err)
	default:
	}
	heal()
	require.NoError(t, <-proceeds)
	require.EqualValues(t, 2, calls.Load())

	// Settings that changed during the wait stop the request.
	heal = failSettlements(t, rt.db)
	require.NoError(t, r.plain(ctx, nil))
	done := make(chan error, 1)
	go func() { done <- r.plain(ctx, nil) }()
	time.Sleep(50 * time.Millisecond)
	_, err := rt.SaveDraft(ctx, r.scope, r.revision, testDraft())
	require.NoError(t, err)
	heal()
	require.ErrorIs(t, <-done, ErrConflict)
	require.EqualValues(t, 3, calls.Load())
}

// A caller that reserved several requests does not send the next one while
// the cost of the last is unconfirmed.
func TestReservedBatchesWaitForTheRecords(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	rt, ctx := r.runtime, t.Context()
	res, err := rt.Reserve(ctx, r.allowance(), 2)
	require.NoError(t, err)
	heal := failSettlements(t, rt.db)
	require.NoError(t, r.plain(ctx, res))
	err = r.plain(ctx, res)
	require.ErrorIs(t, err, ErrAccounting)
	require.EqualValues(t, 1, calls.Load())
	require.EqualValues(t, 1, res.remaining.Load(), "the unsent request keeps its place")
	heal()
	settled(t, rt.Store, r.scope.Group)
	require.NoError(t, r.plain(ctx, res))
	require.EqualValues(t, 2, calls.Load())
}

// Usage that cannot be written before a request stops it unsent, and is not
// a used-up allowance.
func TestUnwrittenReservationSendsNothing(t *testing.T) {
	r, calls := ledgerRoute(t, http.StatusOK)
	_, err := r.runtime.db.Exec("CREATE TRIGGER fail_usage BEFORE INSERT ON ai_usage BEGIN SELECT RAISE(ABORT,'fault'); END")
	require.NoError(t, err)
	err = r.plain(t.Context(), nil)
	require.ErrorIs(t, err, ErrAccounting)
	require.NotErrorIs(t, err, ErrQuota)
	require.Equal(t, "accounting", failureCode(err))
	require.False(t, embed.HaltsIndexing(err))
	require.Zero(t, calls.Load())
	require.False(t, r.runtime.owing(r.scope.Group))
}

// An answer whose cost took longer to record than the request may take is
// still the caller's.
func TestSlowRecordingKeepsTheAnswer(t *testing.T) {
	var rt *Runtime
	calls := &atomic.Int32{}
	r := admissionRoute(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		// Hold the database's write lock past the request's own time.
		conn, err := rt.db.Conn(context.Background())
		if err == nil {
			_, err = conn.ExecContext(context.Background(), "BEGIN IMMEDIATE")
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		go func() {
			time.Sleep(700 * time.Millisecond)
			_, _ = conn.ExecContext(context.Background(), "COMMIT")
			_ = conn.Close()
		}()
		_, _ = w.Write([]byte("{}"))
	})
	rt = r.runtime
	rt.unit = time.Millisecond
	r.connection.Timeout = 300
	require.NoError(t, r.plain(t.Context(), nil))
	require.EqualValues(t, 1, calls.Load())
	require.Zero(t, count(t, rt.db, "SELECT attempts-settled FROM ai_usage"))
}

// A turn that cost more than its reservation suspends its profile. When that
// could not be recorded at once, nothing else uses the profile meanwhile, and
// a waiting turn finds it suspended.
func TestUnrecordedOverrunStillSuspends(t *testing.T) {
	f := newEnrichFixture(t, config.DriverSqlite3, func(g *Target, _ *Settings) {
		g.Prices = map[string]Price{agentModel: {InputPerMillion: testRate(1000000), OutputPerMillion: testRate(1000000)}}
	}).ready(t)
	f.rt.retry = func(int) time.Duration { return 5 * time.Millisecond }
	f.rt.gateWait = time.Minute
	ctx := t.Context()
	f.provider.respond = func(body []byte) (string, <-chan struct{}) {
		if bytes.Contains(body, []byte("overrun")) {
			return chatText("done", 100, 90000), nil
		}
		return agent(body)
	}
	b, err := f.lookup(t, FeatureEnrichRecord, "")
	require.NoError(t, err)
	before := f.provider.count()
	heal := failSettlements(t, f.rt.db)
	_, err = b.Converse(ctx, []Message{{Role: roleUser, Text: "overrun"}}, nil, "")
	require.ErrorIs(t, err, ErrUsage)
	require.True(t, f.rt.owing(f.scope.Group))

	waiting := make(chan error, 1)
	go func() {
		_, err := b.Converse(ctx, []Message{{Role: roleUser, Text: "again"}}, nil, "")
		waiting <- err
	}()
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, before+1, f.provider.count(), "the profile is not used while its suspension is unrecorded")
	heal()
	require.ErrorIs(t, <-waiting, ErrProbe)
	require.Equal(t, before+1, f.provider.count())
	spent, err := f.rt.MonthSpend(ctx, f.scope.Group)
	require.NoError(t, err)
	require.GreaterOrEqual(t, spent, int64(90100), "the overrun is settled in full")
}
