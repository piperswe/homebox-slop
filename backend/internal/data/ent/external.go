package ent

import (
	"context"
	"database/sql"
	"fmt"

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

// Dialect returns the dialect name of the underlying database driver
// (dialect.SQLite or dialect.Postgres).
func (c *Client) Dialect() string {
	return c.driver.Dialect()
}

// Exec executes a statement on the current Ent transaction.
func (tx *Tx) Exec(ctx context.Context, query string, args ...any) error {
	return tx.config.driver.Exec(ctx, query, args, nil)
}
