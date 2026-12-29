package ai

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// SetCredential creates a write-only version for the draft. The current
// revision keeps its credential until publication. The key is stored directly in the database.
func (s *Store) SetCredential(ctx context.Context, scope Scope, expected int64, id, value string) (int64, error) {
	if value == "" || len(value) > 8192 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n\x00") {
		return 0, problem(ErrInvalid, "credential.format", "")
	}
	return s.edit(ctx, scope, expected, "credential", []string{id}, func(tx *sql.Tx, st *State) error {
		for i, c := range st.Draft.Connections {
			if c.ID != id {
				continue
			}
			g, err := s.options.target(scope.Group, c)
			if err != nil || g.Source != sourceSecret {
				return ErrPolicy
			}
			c.CredentialVersion = st.Version
			_, err = tx.ExecContext(ctx, `INSERT INTO ai_secrets(group_id,connection_id,version,destination,credential) VALUES($1,$2,$3,$4,$5)`,
				scope.Group, id, c.CredentialVersion, g.destination(), value)
			if err != nil {
				return err
			}
			st.Draft.Connections[i] = c
			return nil
		}
		return ErrMissing
	})
}

func (s *Store) secret(ctx context.Context, q reader, gid uuid.UUID, c Connection, g Target) (string, error) {
	if g.Source != sourceSecret || c.CredentialVersion <= 0 {
		return "", ErrPolicy
	}
	var value string
	err := q.QueryRowContext(ctx, `SELECT credential FROM ai_secrets
 WHERE group_id=$1 AND connection_id=$2 AND version=$3 AND destination=$4 AND revoked=0`, gid, c.ID, c.CredentialVersion, g.destination()).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPolicy
	}
	if err != nil {
		return "", err
	}
	return value, nil
}
