package ai

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestDurableReservations(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := fixtureDB(t, driver)
			scope := addScope(t, db)
			options := Options{TestTargets: []Target{testTarget()}}
			a, b := NewStore(db, options), NewStore(db, options)
			now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
			clock := func() time.Time { return now }
			a.now, b.now = clock, clock
			ctx := t.Context()
			_, err := a.SaveDraft(ctx, scope, 0, testDraft())
			require.NoError(t, err)
			allowance := Allowance{Scope: scope, Feature: FeatureTags, Profile: "p1", PrincipalLimit: 1}
			_, err = a.Reserve(ctx, allowance, 2)
			require.ErrorIs(t, err, ErrQuota)
			raceFinal(t, a, b, allowance, ErrQuota)
			usage, err := a.Usage(ctx, scope.Group, scope.Actor, now, now)
			require.NoError(t, err)
			require.Len(t, usage, 1)
			require.Equal(t, int64(1), usage[0].Reserved)
			require.Equal(t, int64(1), usage[0].Attempts)
			require.Equal(t, int64(1), usage[0].UnknownCost)
			require.Equal(t, int64(1), usage[0].Errors)
			now = now.Add(time.Second)
			allowance.MonthlyMicros = 100
			_, err = a.Reserve(ctx, allowance, 1)
			require.ErrorIs(t, err, ErrBudget)
			allowance.PrincipalLimit = 10
			rate := int64(1000000)
			allowance.Price = Price{InputPerMillion: &rate, OutputPerMillion: &rate}
			allowance.MaxInput, allowance.MaxOutput = 80, 20
			r, err := a.Reserve(ctx, allowance, 1)
			require.NoError(t, err)
			require.NoError(t, r.Attempt(ctx, false))
			require.ErrorIs(t, r.Attempt(ctx, true), ErrReservation)
			require.NoError(t, r.Finish(ctx, time.Millisecond, false, 40, 10, priced(allowance.Price, 40, 10)))
			require.ErrorIs(t, r.Finish(ctx, time.Millisecond, false, 0, 0, bill{}), ErrConflict)
			spent, err := b.MonthSpend(ctx, scope.Group)
			require.NoError(t, err)
			require.Equal(t, int64(50), spent)
			allowance.MaxInput = 30
			raceFinal(t, a, b, allowance, ErrBudget)
			spent, err = b.MonthSpend(ctx, scope.Group)
			require.NoError(t, err)
			require.Equal(t, int64(100), spent)
			usage, err = a.Usage(ctx, scope.Group, uuid.Nil, now, now)
			require.NoError(t, err)
			require.Len(t, usage, 1)
			require.Equal(t, int64(2), usage[0].Reserved)
			require.Equal(t, int64(50), usage[0].Cost)
			require.Equal(t, int64(50), usage[0].Estimated)
			require.Zero(t, usage[0].Unsettled)
			require.Equal(t, int64(1), usage[0].UnknownCost)
			usage, err = b.Usage(ctx, uuid.New(), uuid.Nil, now, now)
			require.NoError(t, err)
			require.Empty(t, usage)
		})
	}
}

// priced is the cost of measured units at the owner's price.
func priced(p Price, input, output int64) bill {
	cost, ok := p.cost(input, output)
	if !ok {
		return bill{}
	}
	return bill{cost, true, costManual}
}

// Costs settle by where they came from. Only an actual cost, or the owner's
// price on a reservation made at that price, gives a reservation back.
func TestCostSettlement(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			db := fixtureDB(t, driver)
			scope := addScope(t, db)
			options := Options{TestTargets: []Target{testTarget()}}
			a, b := NewStore(db, options), NewStore(db, options)
			now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
			clock := func() time.Time { return now }
			a.now, b.now = clock, clock
			ctx := t.Context()
			_, err := a.SaveDraft(ctx, scope, 0, testDraft())
			require.NoError(t, err)
			request := int64(100)
			free := Allowance{Scope: scope, Feature: FeatureSearch, Profile: "p1"}
			capped := free
			capped.MonthlyMicros, capped.Price = 10000, Price{Request: &request}
			settle := func(s *Store, allowance Allowance, paid bill) {
				r, err := s.Reserve(ctx, allowance, 1)
				require.NoError(t, err)
				require.NoError(t, r.Attempt(ctx, false))
				require.NoError(t, r.Finish(ctx, time.Millisecond, false, 7, 0, paid))
			}
			spent := func() int64 {
				amount, err := b.MonthSpend(ctx, scope.Group)
				require.NoError(t, err)
				return amount
			}
			// A request with no price still counts once its cost is known.
			settle(a, free, bill{27, true, costProvider})
			require.EqualValues(t, 27, spent())
			settle(a, free, bill{5, true, costDiscovered})
			require.EqualValues(t, 32, spent())
			settle(a, free, bill{})
			require.EqualValues(t, 32, spent())
			// The provider's figure replaces a reservation, up or down.
			settle(a, capped, bill{40, true, costProvider})
			require.EqualValues(t, 72, spent())
			settle(a, capped, bill{130, true, costProvider})
			require.EqualValues(t, 202, spent())
			settle(a, capped, bill{100, true, costManual})
			require.EqualValues(t, 302, spent())
			// A catalog price never gives a reservation back, and neither
			// does an unknown cost.
			settle(a, capped, bill{1, true, costDiscovered})
			require.EqualValues(t, 402, spent())
			settle(a, capped, bill{})
			require.EqualValues(t, 502, spent())
			// A limit still needs the owner's price before anything is sent.
			unpriced := free
			unpriced.MonthlyMicros = 10000
			_, err = a.Reserve(ctx, unpriced, 1)
			require.ErrorIs(t, err, ErrBudget)

			const each = 8
			done := make(chan struct{})
			for _, s := range []*Store{a, b} {
				go func() {
					defer func() { done <- struct{}{} }()
					for range each {
						settle(s, free, bill{3, true, costProvider})
					}
				}()
			}
			<-done
			<-done
			require.EqualValues(t, 502+2*each*3, spent())

			// An attempt that was never settled has an unknown cost.
			r, err := a.Reserve(ctx, free, 2)
			require.NoError(t, err)
			require.NoError(t, r.Attempt(ctx, false))
			cost, estimated, unknown, err := b.MonthUsage(ctx, scope.Group)
			require.NoError(t, err)
			require.EqualValues(t, 27+5+40+130+100+1+2*each*3, cost)
			require.EqualValues(t, 5+100+1, estimated)
			require.EqualValues(t, 3, unknown)
			usage, err := a.Usage(ctx, scope.Group, uuid.Nil, now, now)
			require.NoError(t, err)
			require.Len(t, usage, 1)
			require.Equal(t, cost, usage[0].Cost)
			require.Equal(t, estimated, usage[0].Estimated)
			require.EqualValues(t, 2, usage[0].UnknownCost)
			require.EqualValues(t, 1, usage[0].Unsettled)
			// Another month and another collection start from nothing.
			now = now.AddDate(0, 1, 0)
			cost, estimated, unknown, err = b.MonthUsage(ctx, scope.Group)
			require.NoError(t, err)
			require.Zero(t, cost+estimated+unknown)
		})
	}
}

func TestMeasure(t *testing.T) {
	for _, c := range []struct {
		body     string
		reported bool
		want     measured
	}{
		{`{"model":"vendor/x-4","usage":{"prompt_tokens":9,"completion_tokens":3,"cost":0.00002601}}`, true, measured{9, 3, -1, -1, 27, true, "vendor/x-4"}},
		{`{"usage":{"input_tokens":9,"output_tokens":3,"cost":2.601e-5}}`, true, measured{9, 3, -1, -1, 27, true, ""}},
		{`{"usage":{"prompt_tokens":9,"cost":0}}`, true, measured{9, -1, -1, -1, 0, true, ""}},
		{`{"usage":{"prompt_tokens":9}}`, true, measured{9, -1, -1, -1, 0, false, ""}},
		// Another provider's cost field has no reviewed meaning.
		{`{"usage":{"prompt_tokens":9,"cost":0.5}}`, false, measured{9, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":-0.1}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":"0.1"}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":1e99}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":1e999999999}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":1001}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":null}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		// With the owner's own provider key, cost is only the router's fee.
		{`{"usage":{"cost":0.000001,"is_byok":true,"cost_details":{"upstream_inference_cost":0.00005}}}`, true, measured{-1, -1, -1, -1, 51, true, ""}},
		{`{"usage":{"cost":0,"is_byok":true}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":0,"is_byok":true,"cost_details":{"upstream_inference_cost":null}}}`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{`{"usage":{"cost":0.000002,"is_byok":false}}`, true, measured{-1, -1, -1, -1, 2, true, ""}},
		{`{"model":"cohere/rerank","usage":{"total_tokens":12,"search_units":1,"cost":0.002}}`, true, measured{-1, -1, 12, 1, 2000, true, "cohere/rerank"}},
		// A count that is not whole rounds up, which can only raise an estimate.
		{`{"model":7,"usage":{"total_tokens":1.5,"search_units":"1"}}`, true, measured{-1, -1, 2, -1, 0, false, ""}},
		{`not json`, true, measured{-1, -1, -1, -1, 0, false, ""}},
		{``, true, measured{-1, -1, -1, -1, 0, false, ""}},
	} {
		require.Equal(t, c.want, measure([]byte(c.body), c.reported), c.body)
	}
}

func raceFinal(t *testing.T, a, b *Store, allowance Allowance, denied error) {
	t.Helper()
	start := make(chan struct{})
	done := make(chan error, 2)
	ctx := t.Context()
	for _, s := range []*Store{a, b} {
		go func() {
			<-start
			r, err := s.Reserve(ctx, allowance, 1)
			if err == nil {
				if err = r.Attempt(ctx, false); err == nil {
					err = r.Finish(ctx, time.Millisecond, true, -1, -1, priced(allowance.Price, -1, -1))
				}
			}
			done <- err
		}()
	}
	close(start)
	first, second := <-done, <-done
	if second == nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, denied)
}
