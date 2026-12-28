package otel

import (
	"context"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	_ "github.com/sysadminsmedia/homebox/backend/pkgs/cgofreesqlite"
	otelapi "go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestUntracedSQLDriversUseEntDialects(t *testing.T) {
	var provider *Provider
	for _, tc := range []struct{ name, dsn, dialect string }{
		{"sqlite", ":memory:", dialect.SQLite},
		{"sqlite3", ":memory:", dialect.SQLite},
		{"pgx", "postgres://localhost/test", dialect.Postgres},
		{"pgx/v5", "postgres://localhost/test", dialect.Postgres},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver, err := provider.NewDBDriver(DBDriverConfig{Driver: tc.name, DataSourceName: tc.dsn})
			require.NoError(t, err)
			defer func() { require.NoError(t, driver.Close()) }()
			require.Equal(t, tc.dialect, driver.Dialect())
			if tc.dialect == dialect.SQLite {
				require.NoError(t, driver.DB().PingContext(t.Context()))
			}
		})
	}
}

func collectedDatabaseMetrics(t *testing.T, reader *sdkmetric.ManualReader) []string {
	t.Helper()
	var collected metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &collected))
	var result []string
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			result = append(result, item.Name)
		}
	}
	return result
}

func TestDatabaseInstrumentationUsesProviderMetricsAndUnregistersStats(t *testing.T) {
	ctx := t.Context()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { require.NoError(t, mp.Shutdown(context.Background())) })
	p := &Provider{cfg: &config.OTelConfig{Enabled: true, EnableMetrics: true, EnableDatabaseTracing: true}, mp: mp}

	db, err := p.OpenDatabase("sqlite3", ":memory:")
	require.NoError(t, err)
	var value int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT 1").Scan(&value))
	require.Equal(t, 1, value)
	before := collectedDatabaseMetrics(t, reader)
	require.Contains(t, before, "db.client.operation.duration")
	require.Condition(t, func() bool {
		for _, name := range before {
			if strings.HasPrefix(name, "db.sql.connection.") {
				return true
			}
		}
		return false
	})

	require.NoError(t, db.Close())
	require.NoError(t, p.Shutdown(ctx))
	require.NoError(t, p.Shutdown(ctx))
	for _, name := range collectedDatabaseMetrics(t, reader) {
		require.False(t, strings.HasPrefix(name, "db.sql.connection."), name)
	}
}

func TestDatabaseMetricsStayDisabledWithoutAnExplicitMeterProvider(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	global := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	old := otelapi.GetMeterProvider()
	otelapi.SetMeterProvider(global)
	t.Cleanup(func() {
		otelapi.SetMeterProvider(old)
		require.NoError(t, global.Shutdown(context.Background()))
	})
	for _, enabled := range []bool{false, true} {
		p := &Provider{cfg: &config.OTelConfig{Enabled: true, EnableMetrics: enabled, EnableDatabaseTracing: true}}
		if !enabled {
			p.mp = global
		}
		db, err := p.OpenDatabase("sqlite3", ":memory:")
		require.NoError(t, err)
		var value int
		require.NoError(t, db.QueryRowContext(t.Context(), "SELECT 1").Scan(&value))
		require.NoError(t, db.Close())
		require.NoError(t, p.Shutdown(t.Context()))
		require.Empty(t, collectedDatabaseMetrics(t, reader))
	}
}
