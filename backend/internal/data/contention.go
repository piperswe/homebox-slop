package data

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	sqlitedriver "modernc.org/sqlite"
	sqlite "modernc.org/sqlite/lib"
)

// IsContention recognizes database errors for which a rolled-back operation can be retried.
func IsContention(err error) bool {
	var sqliteErr *sqlitedriver.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code() & 255
		return code == sqlite.SQLITE_BUSY || code == sqlite.SQLITE_LOCKED || code == sqlite.SQLITE_PROTOCOL
	}
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) {
		switch postgresErr.Code {
		case "40001", "40P01", "55P03":
			return true
		}
	}
	return false
}
