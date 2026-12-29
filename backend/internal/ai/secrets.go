package ai

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

func (s *Store) aead() (cipher.AEAD, error) {
	if len(s.policy.key) != 32 {
		return nil, ErrKey
	}
	block, err := aes.NewCipher(s.policy.key)
	if err != nil {
		return nil, ErrKey
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func associatedData(gid uuid.UUID, c Connection, g Grant) []byte {
	return []byte(fmt.Sprintf("homebox-ai/v1/%s/%s/%d/%s/%s", gid, c.ID, c.CredentialVersion, c.Grant, g.destination()))
}

// SetCredential creates a write-only version for the draft. The current
// revision keeps its credential until publication. No plaintext in SQL.
func (s *Store) SetCredential(ctx context.Context, scope Scope, expected int64, id, value string) (int64, error) {
	if value == "" || len(value) > 8192 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n\x00") {
		return 0, ErrInvalid
	}
	aead, err := s.aead()
	if err != nil {
		return 0, err
	}
	return s.edit(ctx, scope, expected, "credential", []string{id}, func(tx *sql.Tx, st *State) error {
		for i, c := range st.Draft.Connections {
			if c.ID != id {
				continue
			}
			g, err := s.policy.grant(scope.Group, c.Grant)
			if err != nil || g.Source != sourceSecret {
				return ErrPolicy
			}
			c.CredentialVersion = st.Version
			raw := aead.Seal(nil, nil, []byte(value), associatedData(scope.Group, c, g))
			_, err = tx.ExecContext(ctx, `INSERT INTO ai_secrets(group_id,connection_id,version,destination,ciphertext) VALUES($1,$2,$3,$4,$5)`,
				scope.Group, id, c.CredentialVersion, g.destination(), base64.StdEncoding.EncodeToString(raw))
			if err != nil {
				return err
			}
			st.Draft.Connections[i] = c
			return nil
		}
		return ErrMissing
	})
}

func (s *Store) secret(ctx context.Context, q reader, gid uuid.UUID, c Connection, g Grant) (string, error) {
	if g.Source != sourceSecret || c.CredentialVersion <= 0 {
		return "", ErrPolicy
	}
	var encrypted string
	err := q.QueryRowContext(ctx, `SELECT ciphertext FROM ai_secrets
 WHERE group_id=$1 AND connection_id=$2 AND version=$3 AND destination=$4 AND revoked=0`, gid, c.ID, c.CredentialVersion, g.destination()).Scan(&encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPolicy
	}
	if err != nil {
		return "", err
	}
	aead, err := s.aead()
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", ErrKey
	}
	value, err := aead.Open(nil, nil, data, associatedData(gid, c, g))
	if err != nil {
		return "", ErrKey
	}
	return string(value), nil
}

// sealContext separates sealed values from stored connection credentials.
const sealContext = "homebox-ai/seal/v1/"

// Seal encrypts with the policy key. aad binds the value to its owner, so a
// value sealed for one owner cannot be opened as another's.
func (rt *Runtime) Seal(aad, plaintext []byte) ([]byte, error) {
	aead, err := rt.aead()
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plaintext, append([]byte(sealContext), aad...)), nil
}

// Unseal returns ErrKey when the policy has no key, the key or owner differ,
// or the value was altered.
func (rt *Runtime) Unseal(aad, sealed []byte) ([]byte, error) {
	aead, err := rt.aead()
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, nil, sealed, append([]byte(sealContext), aad...))
	if err != nil {
		return nil, ErrKey
	}
	return plaintext, nil
}
