package searchfold

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const foldStartupLock = 884277034

// RepairPostgres repairs rows invalidated by an older writer before the server
// begins serving search. The same process also handles compatibility rollbacks.
func RepairPostgres(ctx context.Context, db *sql.DB) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", foldStartupLock); err != nil {
		return 0, err
	}
	count, err := RebuildPostgres(ctx, tx)
	if err != nil {
		return 0, err
	}
	return count, tx.Commit()
}

// RebuildPostgres fills missing derived values without loading entire tables into memory.
func RebuildPostgres(ctx context.Context, tx *sql.Tx) (int, error) {
	repaired := 0
	for _, table := range Tables {
		count, err := repairTable(ctx, tx, table.Name, table.Sources)
		if err != nil {
			return 0, fmt.Errorf("repair folded search values for %s: %w", table.Name, err)
		}
		repaired += count
	}
	return repaired, nil
}

func repairTable(ctx context.Context, tx *sql.Tx, table string, sources []string) (int, error) {
	mismatches := make([]string, 0, len(sources))
	setters := make([]string, 0, len(sources)+1)
	for index, source := range sources {
		folded := Column(source)
		mismatches = append(mismatches, fmt.Sprintf("(%s IS NULL) <> (%s IS NULL)", source, folded))
		setters = append(setters, fmt.Sprintf("%s = $%d", folded, index+2))
	}
	setters = append(setters, fmt.Sprintf("%s = $%d", WriteMarker, len(sources)+2))
	selectBatch := fmt.Sprintf("SELECT id, %s FROM %s WHERE ($1::uuid IS NULL OR id > $1) AND (%s) ORDER BY id LIMIT 250 FOR UPDATE",
		strings.Join(sources, ", "), table, strings.Join(mismatches, " OR "))
	update := fmt.Sprintf("UPDATE %s SET %s WHERE id = $1", table, strings.Join(setters, ", "))
	var last uuid.NullUUID
	repaired := 0
	for {
		batch, err := readBatch(ctx, tx, selectBatch, last, len(sources))
		if err != nil {
			return 0, err
		}
		if len(batch) == 0 {
			return repaired, nil
		}
		for _, record := range batch {
			args := make([]any, 0, len(sources)+2)
			args = append(args, record.id)
			for _, source := range record.values {
				if source.Valid {
					args = append(args, FoldBytes(source.String))
				} else {
					args = append(args, nil)
				}
			}
			args = append(args, uuid.NewString())
			if _, err := tx.ExecContext(ctx, update, args...); err != nil {
				return 0, err
			}
			last = uuid.NullUUID{UUID: record.id, Valid: true}
		}
		repaired += len(batch)
	}
}

type sourceRecord struct {
	id     uuid.UUID
	values []sql.NullString
}

func readBatch(ctx context.Context, tx *sql.Tx, query string, last uuid.NullUUID, fields int) ([]sourceRecord, error) {
	rows, err := tx.QueryContext(ctx, query, last)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var batch []sourceRecord
	for rows.Next() {
		record := sourceRecord{values: make([]sql.NullString, fields)}
		destinations := make([]any, fields+1)
		destinations[0] = &record.id
		for index := range record.values {
			destinations[index+1] = &record.values[index]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		batch = append(batch, record)
	}
	return batch, rows.Err()
}
