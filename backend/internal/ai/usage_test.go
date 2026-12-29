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
			policy := Policy{Enabled: true, RequestsPerDay: 100, Grants: []Grant{testGrant()}}
			a, b := NewStore(db, policy), NewStore(db, policy)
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
			require.ErrorIs(t, r.Attempt(ctx, true), ErrQuota)
			require.NoError(t, r.Finish(ctx, time.Millisecond, false, 40, 10))
			require.ErrorIs(t, r.Finish(ctx, time.Millisecond, false, 0, 0), ErrConflict)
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
			require.Equal(t, int64(1), usage[0].UnknownCost)
			usage, err = b.Usage(ctx, uuid.New(), uuid.Nil, now, now)
			require.NoError(t, err)
			require.Empty(t, usage)
		})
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
					err = r.Finish(ctx, time.Millisecond, true, -1, -1)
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
