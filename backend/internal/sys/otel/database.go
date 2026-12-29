package otel

import (
	"database/sql"
	"fmt"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/XSAM/otelsql"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
)

// OpenDatabase opens a database connection with optional OpenTelemetry instrumentation.
// This wraps the standard sql.Open with tracing if enabled.
func (p *Provider) OpenDatabase(driverName, dataSourceName string) (*sql.DB, error) {
	return p.openDatabase(driverName, dataSourceName, p.DatabaseTracingEnabled())
}

func (p *Provider) openDatabase(driverName, dataSourceName string, traced bool) (*sql.DB, error) {
	if !traced {
		return sql.Open(driverName, dataSourceName)
	}

	_, dbSystem := databaseDriverInfo(driverName)
	var meter metric.MeterProvider = noop.NewMeterProvider()
	metricsEnabled := p.cfg.EnableMetrics && p.mp != nil
	if metricsEnabled {
		meter = p.mp
	}

	// Open the database with otelsql instrumentation
	db, err := otelsql.Open(driverName, dataSourceName,
		otelsql.WithAttributes(
			semconv.DBSystemKey.String(dbSystem),
			semconv.ServiceName(p.cfg.ServiceName),
		),
		otelsql.WithTracerProvider(p.TracerProvider()),
		otelsql.WithMeterProvider(meter),
		otelsql.WithSQLCommenter(true),
		otelsql.WithSpanOptions(otelsql.SpanOptions{
			DisableQuery: false, // Include SQL queries in spans
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to open instrumented database: %w", err)
	}

	if metricsEnabled {
		// DB stats metrics are best-effort; startup should proceed even if registration fails.
		registration, metricsErr := otelsql.RegisterDBStatsMetrics(db,
			otelsql.WithAttributes(
				semconv.DBSystemKey.String(dbSystem),
			),
			otelsql.WithMeterProvider(meter),
		)
		if metricsErr == nil {
			metricsErr = p.registerDatabaseMetrics(registration)
		}
		if metricsErr != nil {
			log.Warn().Err(metricsErr).Str("driver", driverName).Msg("failed to register database stats metrics")
		}
	}

	return db, nil
}

func (p *Provider) registerDatabaseMetrics(registration metric.Registration) error {
	p.databaseMetricsMu.Lock()
	if p.databaseMetricsStopped {
		p.databaseMetricsMu.Unlock()
		return registration.Unregister()
	}
	p.databaseMetrics = append(p.databaseMetrics, registration)
	p.databaseMetricsMu.Unlock()
	return nil
}

// OpenEntDriver opens an Ent SQL driver with optional OpenTelemetry instrumentation.
func (p *Provider) OpenEntDriver(driverName, dataSourceName string) (*entsql.Driver, error) {
	return p.NewDBDriver(DBDriverConfig{Driver: driverName, DataSourceName: dataSourceName, EnableTracing: true})
}

// databaseDriverInfo maps a driver name to Ent and telemetry metadata. The
// registered database/sql name itself is always passed through unchanged.
func databaseDriverInfo(driverName string) (entDialect, dbSystem string) {
	switch strings.ToLower(strings.TrimSpace(driverName)) {
	case "sqlite", "sqlite3":
		return dialect.SQLite, "sqlite"
	case "postgres", "postgresql", "pgx", "pgx/v5":
		return dialect.Postgres, "postgresql"
	case "mysql":
		return dialect.MySQL, "mysql"
	default:
		return driverName, driverName
	}
}

// DatabaseTracingEnabled returns true if database tracing is enabled.
func (p *Provider) DatabaseTracingEnabled() bool {
	return p != nil && p.IsEnabled() && p.cfg != nil && p.cfg.EnableDatabaseTracing
}

// DBDriverConfig holds configuration for creating a traced database driver.
type DBDriverConfig struct {
	Driver         string
	DataSourceName string
	EnableTracing  bool
}

// NewDBDriver creates a new database driver with optional tracing.
func (p *Provider) NewDBDriver(cfg DBDriverConfig) (*entsql.Driver, error) {
	db, err := p.openDatabase(cfg.Driver, cfg.DataSourceName, cfg.EnableTracing && p.DatabaseTracingEnabled())
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	entDialect, _ := databaseDriverInfo(cfg.Driver)
	return entsql.OpenDB(entDialect, db), nil
}
