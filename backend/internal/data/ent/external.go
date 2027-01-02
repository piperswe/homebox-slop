package ent

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"

	"entgo.io/ent/dialect"

	entsql "entgo.io/ent/dialect/sql"
)

// Sql exposes the underlying database connection in the ent client
// so that we can use it to perform custom queries.
func (c *Client) Sql() *sql.DB {
	driver := c.driver
	for {
		switch d := driver.(type) {
		case *entsql.Driver:
			return d.DB()
		case *dialect.DebugDriver:
			driver = d.Driver
		default:
			panic(fmt.Sprintf("ent: driver %T has no underlying SQL database", driver))
		}
	}
}

// IsTx reports whether queries use an open transaction rather than the pool.
func (c *Client) IsTx() bool {
	driver := c.driver
	for {
		if debug, ok := driver.(*dialect.DebugDriver); ok {
			driver = debug.Driver
			continue
		}
		_, ok := driver.(*txDriver)
		return ok
	}
}

func isDebugDriver(driver dialect.Driver) bool {
	_, ok := driver.(*dialect.DebugDriver)
	return ok
}

func nilReflectValue(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Dialect returns the dialect name of the underlying database driver
// (dialect.SQLite or dialect.Postgres).
func (c *Client) Dialect() string {
	return c.driver.Dialect()
}

// Exec executes a statement on the current Ent transaction.
func (tx *Tx) Exec(ctx context.Context, query string, args ...any) error {
	return tx.config.driver.Exec(ctx, query, args, nil)
}

// queryPath retains a live source for traversals until a caller clones one.
type queryPath struct {
	resolve  func(context.Context) (*entsql.Selector, error)
	snapshot func() queryPath
}

func (path queryPath) clone() queryPath {
	if path.snapshot != nil {
		return path.snapshot()
	}
	return path
}

func bindQueryPath[Q interface{ Clone() Q }](source Q, resolve func(Q, context.Context) (*entsql.Selector, error)) queryPath {
	return queryPath{
		resolve:  func(ctx context.Context) (*entsql.Selector, error) { return resolve(source, ctx) },
		snapshot: func() queryPath { return bindQueryPath(source.Clone(), resolve) },
	}
}

// ExecResult preserves the affected row count of a conditional write.
func (tx *Tx) ExecResult(ctx context.Context, query string, args ...any) (sql.Result, error) {
	var result sql.Result
	err := tx.config.driver.Exec(ctx, query, args, &result)
	return result, err
}

// QueryRowScan reads from this transaction, including its uncommitted writes.
func (tx *Tx) QueryRowScan(ctx context.Context, query string, args []any, dest ...any) error {
	var rows entsql.Rows
	if err := tx.config.driver.Query(ctx, query, args, &rows); err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return rows.Scan(dest...)
}

// FenceTx adapts an Ent transaction to the AI publication fence.
type FenceTx struct{ *Tx }

func (tx FenceTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return tx.ExecResult(ctx, query, args...)
}
