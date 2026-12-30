package ai

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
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

// ErrKey means that no usable sealing key is configured or authentication failed.
var ErrKey = errors.New("AI encryption key unavailable or incorrect")

func (s *Store) aead() (cipher.AEAD, error) {
	if len(s.options.sealKey) != 32 {
		return nil, ErrKey
	}
	block, err := aes.NewCipher(s.options.sealKey)
	if err != nil {
		return nil, ErrKey
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// sealContext separates sealed values from stored connection credentials.
const sealContext = "homebox-ai/seal/v1/"

// Seal encrypts with the instance sealing key. aad binds the value to its owner, so a
// value sealed for one owner cannot be opened as another's.
func (rt *Runtime) Seal(aad, plaintext []byte) ([]byte, error) {
	aead, err := rt.aead()
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plaintext, append([]byte(sealContext), aad...)), nil
}

// Unseal returns ErrKey when the instance has no key, the key or owner differ,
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

// plainPrefix marks a value stored without the sealing key, as connection
// credentials are.
const plainPrefix = "plain:v1:"

// Protect seals with the instance key when one is configured. Without a key it
// stores the value as it is, so a source credential needs no more setup than a
// connection credential does.
func (rt *Runtime) Protect(aad, plaintext []byte) ([]byte, error) {
	if rt != nil {
		sealed, err := rt.Seal(aad, plaintext)
		if !errors.Is(err, ErrKey) {
			return sealed, err
		}
	}
	return append([]byte(plainPrefix), plaintext...), nil
}

// Reveal opens a value Protect stored, whichever form it took.
func (rt *Runtime) Reveal(aad, stored []byte) ([]byte, error) {
	if plain, ok := bytes.CutPrefix(stored, []byte(plainPrefix)); ok {
		return bytes.Clone(plain), nil
	}
	if rt == nil {
		return nil, ErrKey
	}
	return rt.Unseal(aad, stored)
}
