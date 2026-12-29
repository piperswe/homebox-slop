package repo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authroles"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/authtokens"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
	"github.com/sysadminsmedia/homebox/backend/pkgs/set"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type TokenRepository struct {
	db *ent.Client
}

type (
	UserAuthTokenCreate struct {
		TokenHash []byte    `json:"token"`
		UserID    uuid.UUID `json:"userId"`
		ExpiresAt time.Time `json:"expiresAt"`
	}

	UserAuthToken struct {
		UserAuthTokenCreate
		CreatedAt time.Time `json:"createdAt"`
	}
)

func (u UserAuthToken) IsExpired() bool {
	return u.ExpiresAt.Before(time.Now())
}

// GetUserFromToken get's a user from a token
func (r *TokenRepository) GetUserFromToken(ctx context.Context, token []byte) (UserOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.GetUserFromToken",
		trace.WithAttributes(attribute.Int("token.hash.length", len(token))))
	defer span.End()

	user, err := r.db.AuthTokens.Query().
		Where(authtokens.Token(token)).
		Where(authtokens.ExpiresAtGTE(time.Now())).
		WithUser().
		QueryUser().
		WithGroups().
		Only(ctx)
	if err != nil {
		span.SetAttributes(
			attribute.Bool("user.found", false),
			attribute.Bool("token.lookup.not_found", ent.IsNotFound(err)),
		)
		if !ent.IsNotFound(err) {
			recordSpanError(span, err)
		}
		return UserOut{}, err
	}

	out := mapUserOut(user)
	span.SetAttributes(attribute.Bool("user.found", true))
	span.SetAttributes(userSpanAttrs(out)...)
	return out, nil
}

// GetUserFromSessionToken resolves a live full-session credential. The role
// and expiry are checked in the same lookup as the owner, rather than treating
// a successful attachment-token lookup as evidence of an account session.
func (r *TokenRepository) GetUserFromSessionToken(ctx context.Context, token []byte) (UserOut, error) {
	return mapUserOutErr(r.db.AuthTokens.Query().Where(
		authtokens.Token(token),
		authtokens.ExpiresAtGTE(time.Now()),
		authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleUser)),
	).QueryUser().WithGroups().Only(ctx))
}

// GetSessionToken returns the owner and lifetime of a live full-session token.
func (r *TokenRepository) GetSessionToken(ctx context.Context, hash []byte) (UserAuthToken, error) {
	token, err := r.db.AuthTokens.Query().Where(
		authtokens.Token(hash),
		authtokens.ExpiresAtGTE(time.Now()),
		authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleUser)),
	).WithUser(func(q *ent.UserQuery) { q.Select(user.FieldID) }).Only(ctx)
	if err != nil {
		return UserAuthToken{}, err
	}
	owner, err := token.Edges.UserOrErr()
	if err != nil {
		return UserAuthToken{}, err
	}
	return UserAuthToken{
		UserAuthTokenCreate: UserAuthTokenCreate{
			TokenHash: token.Token,
			UserID:    owner.ID,
			ExpiresAt: token.ExpiresAt,
		},
		CreatedAt: token.CreatedAt,
	}, nil
}

// GetUserFromAttachmentToken requires a live user-role session for the same
// user as the attachment credential. This remains true even if a session
// is removed directly rather than through the paired logout path.
func (r *TokenRepository) GetUserFromAttachmentToken(ctx context.Context, attachmentHash, parentHash []byte) (UserOut, error) {
	now := time.Now()
	return mapUserOutErr(r.db.AuthTokens.Query().Where(
		authtokens.Token(attachmentHash),
		authtokens.ExpiresAtGTE(now),
		authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleAttachments)),
		authtokens.HasUserWith(user.HasAuthTokensWith(
			authtokens.Token(parentHash),
			authtokens.ExpiresAtGTE(now),
			authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleUser)),
		)),
	).QueryUser().WithGroups().Only(ctx))
}

func (r *TokenRepository) GetRoles(ctx context.Context, token string) (*set.Set[string], error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.GetRoles",
		trace.WithAttributes(attribute.Int("token.length", len(token))))
	defer span.End()

	tokenHash := hasher.HashToken(token)

	roles, err := r.db.AuthRoles.
		Query().
		Where(authroles.HasTokenWith(
			authtokens.Token(tokenHash),
			authtokens.ExpiresAtGTE(time.Now()),
		)).
		All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	roleStrings := lo.Map(roles, func(role *ent.AuthRoles, _ int) string {
		return role.Role.String()
	})

	span.SetAttributes(attribute.Int("roles.count", len(roleStrings)))
	return new(set.New(roleStrings...)), nil
}

// CreateToken Creates a token for a user
func (r *TokenRepository) CreateToken(ctx context.Context, createToken UserAuthTokenCreate, roles ...authroles.Role) (UserAuthToken, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return UserAuthToken{}, err
	}
	defer func() { _ = tx.Rollback() }()
	out, err := createTokenTx(ctx, tx, createToken, roles...)
	if err != nil {
		return UserAuthToken{}, err
	}
	if err := tx.Commit(); err != nil {
		return UserAuthToken{}, err
	}
	return out, nil
}

func createTokenTx(ctx context.Context, tx *ent.Tx, createToken UserAuthTokenCreate, roles ...authroles.Role) (UserAuthToken, error) {
	dbToken, err := tx.AuthTokens.Create().
		SetToken(createToken.TokenHash).
		SetUserID(createToken.UserID).
		SetExpiresAt(createToken.ExpiresAt).
		Save(ctx)
	if err != nil {
		return UserAuthToken{}, err
	}
	for _, role := range lo.Uniq(roles) {
		if err := tx.AuthRoles.Create().SetRole(role).SetToken(dbToken).Exec(ctx); err != nil {
			return UserAuthToken{}, err
		}
	}
	return UserAuthToken{
		UserAuthTokenCreate: UserAuthTokenCreate{
			TokenHash: dbToken.Token,
			UserID:    createToken.UserID,
			ExpiresAt: dbToken.ExpiresAt,
		},
		CreatedAt: dbToken.CreatedAt,
	}, nil
}

// CreateSessionPair issues both credentials atomically. For refresh, the old
// live session and its attachment credential are removed in the same
// transaction; if issuance fails, both old credentials remain valid.
func (r *TokenRepository) CreateSessionPair(ctx context.Context, session, attachment UserAuthTokenCreate, priorHash, priorAttachmentHash []byte) error {
	return r.createSessionPair(ctx, session, attachment, priorHash, priorAttachmentHash, nil)
}

// ErrPasswordChangedSinceAuthentication indicates the password verified by a
// login request was concurrently rotated before session issuance.
var ErrPasswordChangedSinceAuthentication = errors.New("password changed before session issuance")

type passwordSessionCheck struct {
	verifiedHash    string
	replacementHash string
}

// CreatePasswordSessionPair rechecks the verified password under the same user
// lock as reset. Optional rehashing and credential issuance commit together,
// so an old password verification cannot overwrite a newer reset.
func (r *TokenRepository) CreatePasswordSessionPair(ctx context.Context, session, attachment UserAuthTokenCreate, verifiedHash, replacementHash string) error {
	if verifiedHash == "" {
		return ErrPasswordChangedSinceAuthentication
	}
	return r.createSessionPair(ctx, session, attachment, nil, nil, &passwordSessionCheck{verifiedHash, replacementHash})
}

func (r *TokenRepository) createSessionPair(ctx context.Context, session, attachment UserAuthTokenCreate, priorHash, priorAttachmentHash []byte, password *passwordSessionCheck) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Match password-reset lock order, including refresh (which deletes the
	// previous token before issuing new ones).
	if err := lockAuthUser(ctx, tx, r.db.Dialect(), session.UserID); err != nil {
		return err
	}
	if password != nil {
		usr, err := tx.User.Get(ctx, session.UserID)
		if err != nil {
			return err
		}
		if usr.Password == nil || *usr.Password != password.verifiedHash {
			return ErrPasswordChangedSinceAuthentication
		}
		if password.replacementHash != "" {
			if err := tx.User.UpdateOneID(session.UserID).SetPassword(password.replacementHash).Exec(ctx); err != nil {
				return err
			}
		}
	}

	if priorHash != nil {
		removed, err := tx.AuthTokens.Delete().Where(
			authtokens.Token(priorHash), authtokens.ExpiresAtGTE(time.Now()),
			authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleUser)),
			authtokens.HasUserWith(user.ID(session.UserID)),
		).Exec(ctx)
		if err != nil {
			return err
		}
		if removed != 1 {
			return &ent.NotFoundError{}
		}
		if _, err := tx.AuthTokens.Delete().Where(authtokens.Token(priorAttachmentHash)).Exec(ctx); err != nil {
			return err
		}
	}
	if _, err := createTokenTx(ctx, tx, session, authroles.RoleUser); err != nil {
		return err
	}
	if _, err := createTokenTx(ctx, tx, attachment, authroles.RoleAttachments); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateGrantSession issues a delegated session only while its full parent
// session is still valid. Serialize with password reset so a stale parent
// authorization cannot mint a new surviving grant.
func (r *TokenRepository) CreateGrantSession(ctx context.Context, grant UserAuthTokenCreate, parentHash []byte) error {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAuthUser(ctx, tx, r.db.Dialect(), grant.UserID); err != nil {
		return err
	}
	live, err := tx.AuthTokens.Query().Where(
		authtokens.Token(parentHash), authtokens.ExpiresAtGTE(time.Now()),
		authtokens.HasRolesWith(authroles.RoleEQ(authroles.RoleUser)),
		authtokens.HasUserWith(user.ID(grant.UserID)),
	).Exist(ctx)
	if err != nil {
		return err
	}
	if !live {
		return &ent.NotFoundError{}
	}
	if _, err := createTokenTx(ctx, tx, grant, authroles.RoleUser); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *TokenRepository) DeleteSessionPair(ctx context.Context, sessionHash, attachmentHash []byte) error {
	_, err := r.db.AuthTokens.Delete().Where(authtokens.TokenIn(sessionHash, attachmentHash)).Exec(ctx)
	return err
}

// ExtendToken moves the expiry of a live token, reporting false when it has
// expired or been revoked. It never creates or revives a token.
func (r *TokenRepository) ExtendToken(ctx context.Context, token []byte, expiresAt time.Time) (bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.ExtendToken",
		trace.WithAttributes(attribute.Int("token.hash.length", len(token))))
	defer span.End()

	updated, err := r.db.AuthTokens.Update().
		Where(authtokens.Token(token), authtokens.ExpiresAtGTE(time.Now())).
		SetExpiresAt(expiresAt).
		Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return false, err
	}
	return updated > 0, nil
}

// DeleteAllByUser revokes every session token for the given user. Called after
// a password reset so any session held by the attacker (or by the user on a
// shared device) is killed at the same moment the password changes.
func (r *TokenRepository) DeleteAllByUser(ctx context.Context, userID uuid.UUID) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.DeleteAllByUser",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	deleted, err := r.db.AuthTokens.Delete().
		Where(authtokens.HasUserWith(user.ID(userID))).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("tokens.deleted.count", deleted))
	return deleted, nil
}

// DeleteAllByUserExceptTokens revokes every token for userID except the
// hashes belonging to the retained session. Used by the self-service ChangePassword flow
// so the caller's current session keeps working while every other session
// (laptop, phone, attacker-held cookie) is invalidated immediately.
func (r *TokenRepository) DeleteAllByUserExceptTokens(ctx context.Context, userID uuid.UUID, exceptHashes ...[]byte) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.DeleteAllByUserExceptTokens",
		trace.WithAttributes(attribute.String("user.id", userID.String())))
	defer span.End()

	deleted, err := r.db.AuthTokens.Delete().
		Where(
			authtokens.HasUserWith(user.ID(userID)),
			authtokens.TokenNotIn(exceptHashes...),
		).
		Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("tokens.deleted.count", deleted))
	return deleted, nil
}

// DeleteToken remove a single token from the database - equivalent to revoke or logout
func (r *TokenRepository) DeleteToken(ctx context.Context, token []byte) error {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.DeleteToken",
		trace.WithAttributes(attribute.Int("token.hash.length", len(token))))
	defer span.End()

	deleted, err := r.db.AuthTokens.Delete().Where(authtokens.Token(token)).Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	span.SetAttributes(attribute.Int("tokens.deleted.count", deleted))
	return nil
}

// PurgeExpiredTokens removes all expired tokens from the database
func (r *TokenRepository) PurgeExpiredTokens(ctx context.Context) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.PurgeExpiredTokens")
	defer span.End()

	tokensDeleted, err := r.db.AuthTokens.Delete().Where(authtokens.ExpiresAtLTE(time.Now())).Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}

	span.SetAttributes(attribute.Int("tokens.deleted.count", tokensDeleted))
	return tokensDeleted, nil
}

func (r *TokenRepository) DeleteAll(ctx context.Context) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.TokenRepository.DeleteAll")
	defer span.End()

	amount, err := r.db.AuthTokens.Delete().Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return 0, err
	}
	span.SetAttributes(attribute.Int("tokens.deleted.count", amount))
	return amount, nil
}
