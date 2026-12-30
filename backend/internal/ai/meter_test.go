package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type reading struct {
	amount int64
	known  bool
}
type recordingMeter struct {
	begins, settlements []reading
	refusal             error
	settlementErr       error
}

func (m *recordingMeter) Begin(_ context.Context, bound int64, priced bool) (Settle, error) {
	m.begins = append(m.begins, reading{bound, priced})
	if m.refusal != nil {
		return nil, m.refusal
	}
	return func(ctx context.Context, cost int64, known bool) {
		m.settlementErr = ctx.Err()
		m.settlements = append(m.settlements, reading{cost, known})
	}, nil
}

func TestConverseMeter(t *testing.T) {
	msgs := []Message{{Role: roleUser, Text: "hello"}}
	for _, op := range []string{opChat, opResponses} {
		t.Run(op, func(t *testing.T) {
			fixture := func(t *testing.T, p *aitest.Provider) (*Runtime, Binding) {
				t.Helper()
				return providerFixture(t, op, FeatureEnrichIdentify, p.ServeHTTP, func(g *Target, d *Settings) { tokenPrice(g, 1000000, 1000000); visionProfile(g, d) })
			}
			t.Run("retry", func(t *testing.T) {
				p := &aitest.Provider{Sequence: []aitest.Step{{Status: 503, Input: 7, Output: 1}, {Text: "done", Input: 9, Output: 2}}}
				rt, b := fixture(t, p)
				b.connection.Attempts = 2
				m := new(recordingMeter)
				turn, err := b.Converse(WithMeter(t.Context(), m), msgs, nil, "")
				require.NoError(t, err)
				require.EqualValues(t, 19, turn.CostMicros) // both attempts
				require.Equal(t, 2, p.Count())
				require.Len(t, m.begins, 2)
				require.True(t, m.begins[0].known)
				require.Greater(t, m.begins[0].amount, int64(4096))
				require.Equal(t, m.begins[0], m.begins[1])
				require.Equal(t, []reading{{8, true}, {11, true}}, m.settlements)
				spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
				require.NoError(t, err)
				require.EqualValues(t, 19, spent)
			})
			t.Run("overrun", func(t *testing.T) {
				p := &aitest.Provider{Sequence: []aitest.Step{{Text: "done", Input: 100000, Output: 5}}}
				_, b := fixture(t, p)
				m := new(recordingMeter)
				_, err := b.Converse(WithMeter(t.Context(), m), msgs, nil, "")
				require.ErrorIs(t, err, ErrUsage)
				require.Equal(t, []reading{{100005, true}}, m.settlements)
			})
			t.Run("unbounded image", func(t *testing.T) {
				p := &aitest.Provider{Sequence: []aitest.Step{{Text: "done", Input: 50, Output: 5}}}
				_, b := fixture(t, p)
				m := new(recordingMeter)
				_, err := b.Converse(WithMeter(t.Context(), m), []Message{{Role: roleUser, Text: "u", Images: [][]byte{picture(t, 8, 8)}}}, nil, "")
				require.NoError(t, err)
				require.Equal(t, []reading{{0, false}}, m.begins)
				require.Equal(t, []reading{{55, true}}, m.settlements)
			})
			t.Run("refusal", func(t *testing.T) {
				p := new(aitest.Provider)
				rt, b := fixture(t, p)
				b.profile.Daily = 10
				m := &recordingMeter{refusal: errors.New("no room")}
				_, err := b.Converse(WithMeter(t.Context(), m), msgs, nil, "")
				require.Same(t, m.refusal, err)
				require.Len(t, m.begins, 1)
				require.Empty(t, m.settlements)
				require.Zero(t, p.Count())
				var rows int
				require.NoError(t, rt.db.QueryRow("SELECT (SELECT count(*) FROM ai_allowances)+(SELECT count(*) FROM ai_usage)").Scan(&rows))
				require.Zero(t, rows)
			})
			t.Run("budget", func(t *testing.T) {
				p := new(aitest.Provider)
				_, b := fixture(t, p)
				b.monthly = 1
				m := new(recordingMeter)
				_, err := b.Converse(WithMeter(t.Context(), m), msgs, nil, "")
				require.ErrorIs(t, err, ErrBudget)
				require.Equal(t, "monthly_cap", BudgetReason(fmt.Errorf("wrapped: %w", err)))
				require.Len(t, m.begins, 1)
				require.Equal(t, []reading{{0, true}}, m.settlements)
				_, err = b.Converse(WithCeiling(t.Context()), []Message{{Role: roleUser, Text: "u", Images: [][]byte{picture(t, 8, 8)}}}, nil, "")
				require.ErrorIs(t, err, ErrBudget)
				require.Equal(t, "missing_image_bound", BudgetReason(err))
				b.target.Prices = nil
				_, err = b.Converse(WithCeiling(t.Context()), msgs, nil, "")
				require.ErrorIs(t, err, ErrBudget)
				require.Equal(t, "missing_price", BudgetReason(err))
				require.Empty(t, BudgetReason(ErrQuota))
				require.Zero(t, p.Count())
			})
			for _, tc := range []struct {
				name    string
				status  int
				catalog bool
				want    int64
			}{
				{"unpriced", 200, false, 27}, {"charged failure", 400, false, 27}, {"catalog failure", 400, true, 12},
			} {
				t.Run(tc.name, func(t *testing.T) {
					step := aitest.Step{Status: tc.status, Text: "done", Input: 10, Output: 2}
					if !tc.catalog {
						step.CostMicros = testRate(tc.want)
					}
					p := &aitest.Provider{Sequence: []aitest.Step{step}}
					rt, b := fixture(t, p)
					b.target.Provider = providerRouter
					if tc.catalog {
						setMeterCatalog(t, rt, &b)
					}
					b.target.Prices = nil
					m := new(recordingMeter)
					_, err := b.Converse(WithMeter(t.Context(), m), msgs, nil, "")
					if tc.status == 200 {
						require.NoError(t, err)
					} else {
						require.ErrorIs(t, err, ErrProvider)
					}
					require.Equal(t, []reading{{0, false}}, m.begins)
					require.Equal(t, []reading{{tc.want, true}}, m.settlements)
					spent, err := rt.MonthSpend(t.Context(), b.scope.Group)
					require.NoError(t, err)
					require.Equal(t, tc.want, spent)
				})
			}
			for _, before := range []bool{true, false} {
				t.Run(fmt.Sprintf("cancel before bill %t", before), func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					m := new(recordingMeter)
					p := &aitest.Provider{Sequence: []aitest.Step{{Text: "done", Input: 5, Output: 2}}}
					want := reading{7, true}
					if before {
						want = reading{}
						p.Respond = func(_ int, _ []byte) aitest.Step { cancel(); return aitest.Step{Delay: 100 * time.Millisecond} }
					}
					rt, b := fixture(t, p)
					if !before {
						b.target.Provider = providerRouter
						setMeterCatalog(t, rt, &b)
						// The first clock read after dispatch checks catalog freshness
						// after decoding the response usage, before either settlement.
						rt.now = func() time.Time {
							if p.Count() > 0 {
								cancel()
							}
							return time.Now()
						}
					}
					_, err := b.Converse(WithMeter(ctx, m), msgs, nil, "")
					require.Error(t, err)
					require.Equal(t, 1, p.Count())
					require.NoError(t, m.settlementErr)
					require.Equal(t, []reading{want}, m.settlements)
				})
			}
		})
	}
}

func setMeterCatalog(t *testing.T, rt *Runtime, b *Binding) {
	t.Helper()
	raw, err := json.Marshal([]CatalogEntry{{ID: "m", Available: true, Price: &Rates{Price: b.target.Prices[b.profile.Model]}}})
	require.NoError(t, err)
	b.target.Prices = nil
	_, err = rt.db.Exec(`INSERT INTO ai_catalogs(group_id,connection_id,scope,snapshot,status,last_success) VALUES($1,$2,$3,$4,'complete',$5)`, b.scope.Group, b.connection.ID, catalogAccess(b.scope, b.connection, b.target), string(raw), rt.now().Unix())
	require.NoError(t, err)
}

type threeAttempts struct {
	admitted atomic.Int32
	settled  atomic.Int32
	refusal  error
}

func (m *threeAttempts) Begin(_ context.Context, _ int64, _ bool) (Settle, error) {
	if m.admitted.Add(1) > 3 {
		return nil, m.refusal
	}
	return func(context.Context, int64, bool) { m.settled.Add(1) }, nil
}

func TestMeterConcurrentAllowance(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newEnrichFixture(t, driver, func(g *Target, d *Settings) {
				g.Prices = map[string]Price{agentModel: {Request: testRate(7)}}
				d.Profiles[0].Daily = 20
			})
			f.provider.respond = func([]byte) (string, <-chan struct{}) { return chatText("done", 2, 1), nil }
			b := draftBinding(t, f.rt, f.scope, f.version, FeatureEnrichRecord, "fast")
			m := &threeAttempts{refusal: errors.New("ceiling")}
			ctx := WithMeter(f.rt.limits.Context(t.Context(), true), m)
			results := make(chan error, 20)
			for range 20 {
				go func() {
					_, err := b.Converse(ctx, []Message{{Role: roleUser, Text: "hello"}}, nil, "")
					results <- err
				}()
			}
			for range 20 {
				if err := <-results; err != nil {
					require.ErrorIs(t, err, m.refusal)
				}
			}
			require.Equal(t, 3, f.provider.count())
			require.EqualValues(t, 3, m.settled.Load())
			spent, err := f.rt.MonthSpend(ctx, b.scope.Group)
			require.NoError(t, err)
			require.EqualValues(t, 21, spent)
			var daily int
			require.NoError(t, f.rt.db.QueryRowContext(ctx, "SELECT amount FROM ai_allowances WHERE scope LIKE 'profile/%'").Scan(&daily))
			require.Equal(t, 3, daily)
		})
	}
}
