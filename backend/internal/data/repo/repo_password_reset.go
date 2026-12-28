package repo

import (
	"context"
	"errors"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passwordresettokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type PasswordResetTokenRepository struct {
	db *ent.Client
}

type PasswordResetToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ExpiresAt time.Time
}

// Create persists a hashed reset token for the given user.
func (r *PasswordResetTokenRepository) Create(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) (PasswordResetToken, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasswordResetTokenRepository.Create",
		trace.WithAttributes(
			attribute.String("user.id", userID.String()),
			attribute.String("token.expires_at", expiresAt.Format(time.RFC3339)),
		))
	defer span.End()

	row, err := r.db.PasswordResetTokens.Create().
		SetUserID(userID).
		SetToken(tokenHash).
		SetExpiresAt(expiresAt).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return PasswordResetToken{}, err
	}

	return PasswordResetToken{
		ID:        row.ID,
		UserID:    userID,
		ExpiresAt: row.ExpiresAt,
	}, nil
}

// GetValidByHash returns the token row matching the given hash if it has not
// expired and has not been used. Returns ent.NotFound otherwise so callers
// can't distinguish "wrong token" from "expired" from "used" — all three look
// the same from the outside, which is what we want.
func (r *PasswordResetTokenRepository) GetValidByHash(ctx context.Context, tokenHash []byte) (PasswordResetToken, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasswordResetTokenRepository.GetValidByHash",
		trace.WithAttributes(attribute.Int("token.hash.length", len(tokenHash))))
	defer span.End()

	row, err := r.db.PasswordResetTokens.Query().
		Where(
			passwordresettokens.Token(tokenHash),
			passwordresettokens.UsedAtIsNil(),
			resetTokenExpiry(time.Now(), false),
			// Verify the referenced user in the same query. The generated
			// HasUser alone checks only the foreign-key column for M2O edges.
			passwordresettokens.HasUserWith(user.IDNEQ(uuid.Nil)),
		).
		Only(ctx)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("token.found", false),
			attribute.Bool("token.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return PasswordResetToken{}, err
	}

	span.SetAttributes(attribute.Bool("token.found", true))
	return PasswordResetToken{
		ID:        row.ID,
		UserID:    row.UserID,
		ExpiresAt: row.ExpiresAt,
	}, nil
}

// ErrPasswordResetTokenAlreadyClaimed is returned by MarkUsed when no
// unclaimed row matched the predicate — i.e. the token was used by a
// concurrent request. Callers must treat this as the same kind of failure as
// "token not found" so a race doesn't let two resets succeed against the
// same token.
var ErrPasswordResetTokenAlreadyClaimed = errors.New("password reset token was already claimed")

// MarkUsed atomically sets used_at on the token, succeeding only if used_at
// was previously NULL AND the token has not yet expired. Returns
// ErrPasswordResetTokenAlreadyClaimed if a concurrent caller won the race or
// if the token expired between GetValidByHash and this call. Callers should
// claim BEFORE running any side effects (changing the password, etc.) so the
// token can be used at most once even under contention. The caller-supplied
// at is the recorded use time, not the clock used to validate expiration.
func (r *PasswordResetTokenRepository) MarkUsed(ctx context.Context, id uuid.UUID, at time.Time) error {
	ctx, span := entityTracer().Start(ctx, "repo.PasswordResetTokenRepository.MarkUsed",
		trace.WithAttributes(attribute.String("token.id", id.String())))
	defer span.End()

	affected, err := r.db.PasswordResetTokens.Update().
		Where(
			passwordresettokens.ID(id),
			passwordresettokens.UsedAtIsNil(),
			resetTokenExpiry(time.Now(), false),
		).
		SetUsedAt(at).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	span.SetAttributes(attribute.Int("tokens.claimed.count", affected))
	if affected == 0 {
		return ErrPasswordResetTokenAlreadyClaimed
	}
	return nil
}

// lockAuthUser establishes a shared lock order for credential mutations:
// user before reset tokens or session rows. PostgreSQL's FOR UPDATE also
// serializes foreign-key checks on newly issued credentials. SQLite needs
// a write lock before reading, to prevent stale snapshot upgrades.
func lockAuthUser(ctx context.Context, tx *ent.Tx, dbDialect string, uid uuid.UUID) error {
	if dbDialect == dialect.Postgres {
		return tx.Exec(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", uid)
	}
	return tx.Exec(ctx, "UPDATE users SET updated_at = updated_at WHERE id = ?", uid.String())
}

// ConsumeAndChangePassword atomically claims a live token, invalidates the
// user's other outstanding reset tokens, changes the password, and revokes
// all their session/attachment credentials. A failure rolls everything back.
// Locking the user first serializes concurrent resets using different links.
func (r *PasswordResetTokenRepository) ConsumeAndChangePassword(ctx context.Context, tokenID, userID uuid.UUID, hashedPassword string) error {
	ctx, span := entityTracer().Start(ctx, "repo.PasswordResetTokenRepository.ConsumeAndChangePassword",
		trace.WithAttributes(
			attribute.String("token.id", tokenID.String()),
			attribute.String("user.id", userID.String()),
		))
	defer span.End()

	tx, err := r.db.Tx(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAuthUser(ctx, tx, r.db.Dialect(), userID); err != nil {
		recordSpanError(span, err)
		return err
	}
	now := time.Now()
	affected, err := tx.PasswordResetTokens.Update().
		Where(
			passwordresettokens.ID(tokenID),
			passwordresettokens.UsedAtIsNil(),
			resetTokenExpiry(now, false),
			passwordresettokens.UserID(userID),
		).
		SetUsedAt(now).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if affected == 0 {
		span.SetAttributes(attribute.Int("tokens.claimed.count", 0))
		return ErrPasswordResetTokenAlreadyClaimed
	}
	if err := tx.User.UpdateOneID(userID).SetPassword(hashedPassword).Exec(ctx); err != nil {
		recordSpanError(span, err)
		return err
	}
	invalidated, err := tx.PasswordResetTokens.Update().
		Where(passwordresettokens.UserID(userID), passwordresettokens.UsedAtIsNil()).
		SetUsedAt(now).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	revoked, err := tx.AuthTokens.Delete().Where(authtokens.HasUserWith(user.ID(userID))).Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	if err := tx.Commit(); err != nil {
		recordSpanError(span, err)
		return err
	}
	span.SetAttributes(
		attribute.Int("tokens.claimed.count", 1),
		attribute.Int("tokens.invalidated.count", invalidated),
		attribute.Int("sessions.revoked.count", revoked),
	)
	return nil
}

// PurgeExpired deletes expired and already-used tokens. Run periodically.
func (r *PasswordResetTokenRepository) PurgeExpired(ctx context.Context) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.PasswordResetTokenRepository.PurgeExpired")
	defer span.End()

	deleted, err := r.db.PasswordResetTokens.Delete().
		Where(passwordresettokens.Or(
			resetTokenExpiry(time.Now(), true),
			passwordresettokens.UsedAtNotNil(),
		)).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("tokens.deleted.count", deleted))
	return deleted, nil
}

// resetTokenExpiry compares instants, rather than SQLite's textual DATETIME
// representations. Reuse the legacy-compatible SQLite time expression so
// tokens written with different offsets or DSN formats obey the same lifetime.
// PostgreSQL already compares typed timestamptz columns correctly. A malformed
// SQLite timestamp produces NULL and therefore cannot satisfy the live filter.
func resetTokenExpiry(now time.Time, expired bool) predicate.PasswordResetTokens {
	return func(s *sql.Selector) {
		if s.Dialect() != dialect.SQLite {
			if expired {
				passwordresettokens.ExpiresAtLTE(now)(s)
			} else {
				passwordresettokens.ExpiresAtGT(now)(s)
			}
			return
		}
		op := " > "
		if expired {
			op = " <= "
		}
		column := statsTimeExpr(s.Dialect(), s.C(passwordresettokens.FieldExpiresAt))
		s.Where(sql.ExprP(column+op+"julianday(?)", statsTimeArg(s.Dialect(), now)))
	}
}
