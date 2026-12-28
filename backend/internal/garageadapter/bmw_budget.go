package garageadapter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	bmwRequestLimit = 50
	bmwBudgetPeriod = 24 * time.Hour
)

var ErrBMWBudget = errors.New("local BMW request budget is unavailable")

type BMWThrottle struct{ RetryAt time.Time }

func (e *BMWThrottle) Error() string {
	return "BMW request limit reached. Retry at or after " + e.RetryAt.UTC().Format(time.RFC3339)
}

// BMWBudget shares the rolling request limit and any provider backoff across
// adapter invocations for the current local OS user. It stores timestamps only.
type BMWBudget struct{ db *sql.DB }

func OpenBMWBudget(ctx context.Context) (*BMWBudget, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, ErrBMWBudget
	}
	return openBMWBudget(ctx, filepath.Join(config, "homebox", "garage-adapter"))
}

func openBMWBudget(ctx context.Context, dir string) (*BMWBudget, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, ErrBMWBudget
	}
	file, err := os.OpenFile(filepath.Join(dir, "bmw-budget.sqlite"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, ErrBMWBudget
	}
	info, err := file.Stat()
	if closeErr := file.Close(); err != nil || closeErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, ErrBMWBudget
	}
	filename, err := filepath.Abs(file.Name())
	if err != nil {
		return nil, ErrBMWBudget
	}
	sqlitePath := filepath.ToSlash(filename)
	if !strings.HasPrefix(sqlitePath, "/") {
		sqlitePath = "/" + sqlitePath
	}
	dsn := url.URL{Scheme: "file", Path: sqlitePath, RawQuery: "_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, ErrBMWBudget
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS bmw_requests (sent_at integer NOT NULL);
CREATE TABLE IF NOT EXISTS bmw_backoff (id integer PRIMARY KEY CHECK (id = 1), until_at integer NOT NULL);`); err != nil {
		_ = db.Close()
		return nil, ErrBMWBudget
	}
	return &BMWBudget{db: db}, nil
}

func (b *BMWBudget) Close() error { return b.db.Close() }

func (b *BMWBudget) reserve(ctx context.Context, now time.Time) error {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrBMWBudget
	}
	defer func() { _ = tx.Rollback() }()
	var until int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(until_at), 0) FROM bmw_backoff").Scan(&until); err != nil {
		return ErrBMWBudget
	}
	if until > now.UnixNano() {
		return &BMWThrottle{RetryAt: time.Unix(0, until)}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM bmw_requests WHERE sent_at <= ?", now.Add(-bmwBudgetPeriod).UnixNano()); err != nil {
		return ErrBMWBudget
	}
	var count int
	var oldest int64
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(MIN(sent_at), 0) FROM bmw_requests").Scan(&count, &oldest); err != nil {
		return ErrBMWBudget
	}
	if count >= bmwRequestLimit {
		return &BMWThrottle{RetryAt: time.Unix(0, oldest).Add(bmwBudgetPeriod)}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO bmw_requests (sent_at) VALUES (?)", now.UnixNano()); err != nil {
		return ErrBMWBudget
	}
	if err := tx.Commit(); err != nil {
		return ErrBMWBudget
	}
	return nil
}

func (b *BMWBudget) throttle(ctx context.Context, retryAfter string, now time.Time) error {
	until := bmwRetryAt(retryAfter, now)
	var stored int64
	if err := b.db.QueryRowContext(ctx, `INSERT INTO bmw_backoff (id, until_at) VALUES (1, ?)
ON CONFLICT(id) DO UPDATE SET until_at = MAX(bmw_backoff.until_at, excluded.until_at)
RETURNING until_at`, until.UnixNano()).Scan(&stored); err != nil {
		return fmt.Errorf("provider throttled the request: %w", ErrBMWBudget)
	}
	return &BMWThrottle{RetryAt: time.Unix(0, stored)}
}

func bmwRetryAt(retryAfter string, now time.Time) time.Time {
	value := strings.TrimSpace(retryAfter)
	if delay, err := strconv.ParseUint(value, 10, 32); err == nil && delay > 0 {
		return now.Add(time.Duration(delay) * time.Second)
	}
	if date, err := http.ParseTime(value); err == nil && date.After(now) && date.Year() <= 2261 {
		return date
	}
	return now.Add(bmwBudgetPeriod)
}
