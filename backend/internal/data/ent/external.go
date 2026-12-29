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
