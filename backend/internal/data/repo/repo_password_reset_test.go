package repo

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/passwordresettokens"
)

// TestPasswordResetTokens_AtomicClaim_RejectsExpired exercises the
// defense-in-depth expiry predicate on the atomic UPDATE inside MarkUsed and
// ConsumeAndChangePassword. Service callers normally filter expired tokens
// via GetValidByHash before reaching the claim, but if the token expires in
// the gap between the lookup and the claim, the UPDATE must still refuse to
// burn it.
func TestPasswordResetTokens_AtomicClaim_RejectsExpired(t *testing.T) {
	ctx := t.Context()
	user, err := tRepos.Users.Create(ctx, userFactory())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.Users.Delete(context.Background(), user.ID)) })
	tokenHash := uuid.New()

	// Create a token that's already expired by the time we try to claim it.
	tok, err := tRepos.PasswordResetTokens.Create(ctx, user.ID, tokenHash[:], time.Now().Add(-time.Minute))
	require.NoError(t, err)

	err = tRepos.PasswordResetTokens.MarkUsed(ctx, tok.ID, time.Now())
	require.ErrorIs(t, err, ErrPasswordResetTokenAlreadyClaimed,
		"MarkUsed must refuse to burn an expired token even when used_at is still NULL")

	// Sanity: the row still has used_at = NULL, since the conditional UPDATE
	// matched zero rows.
	row, err := tClient.PasswordResetTokens.Query().
		Where(passwordresettokens.ID(tok.ID)).
		Only(ctx)
	require.NoError(t, err)
	assert.Nil(t, row.UsedAt, "used_at must remain NULL when the claim is rejected for expiry")
}

func TestPasswordResetTokens_ConsumeAndChangePassword_RejectsExpired(t *testing.T) {
	ctx := t.Context()
	user, err := tRepos.Users.Create(ctx, userFactory())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.Users.Delete(context.Background(), user.ID)) })
	tokenHash := uuid.New()

	tok, err := tRepos.PasswordResetTokens.Create(ctx, user.ID, tokenHash[:], time.Now().Add(-time.Minute))
	require.NoError(t, err)

	originalHash, err := tRepos.Users.GetOneID(ctx, user.ID)
	require.NoError(t, err)

	err = tRepos.PasswordResetTokens.ConsumeAndChangePassword(ctx, tok.ID, user.ID, "new-hash-should-not-stick")
	require.ErrorIs(t, err, ErrPasswordResetTokenAlreadyClaimed)

	// The user's password must NOT have changed — the whole tx should have
	// rolled back when the conditional UPDATE matched zero rows.
	after, err := tRepos.Users.GetOneID(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, originalHash.PasswordHash, after.PasswordHash,
		"password must be unchanged when the token claim is rejected")
}

// Each format uses an isolated database. The default driver persists Go-style
// timestamps; the production SQLite DSN persists an ISO offset. In both,
// elapsed time, not the timestamp's displayed clock, determines liveness.
func TestPasswordResetTokens_OffsetExpiry(t *testing.T) {
	for _, format := range []string{"sqlite", "legacy"} {
		t.Run(format, func(t *testing.T) {
			ctx := t.Context()
			dsn := "file:" + filepath.Join(t.TempDir(), "reset.db") + "?_fk=1"
			if format == "sqlite" {
				dsn += "&_time_format=sqlite"
			}
			client, err := ent.Open("sqlite3", dsn)
			require.NoError(t, err)
			t.Cleanup(func() { _ = client.Close() })
			require.NoError(t, client.Schema.Create(ctx))
			user, err := client.User.Create().SetName("Reset fixture").SetEmail("fixture@example.invalid").SetPassword("original").Save(ctx)
			require.NoError(t, err)
			r := &PasswordResetTokenRepository{db: client}
			now := time.Now()
			for _, zone := range []*time.Location{time.FixedZone("WST", -12*3600), time.FixedZone("EST", 14*3600)} {
				for _, live := range []bool{true, false} {
					name := zone.String() + "/expired"
					expires := now.Add(-time.Minute).In(zone)
					if live {
						name = zone.String() + "/live"
						expires = now.Add(time.Minute).In(zone)
					}
					t.Run(name, func(t *testing.T) {
						create := func(t *testing.T, name string) PasswordResetToken {
							t.Helper()
							tok, err := r.Create(ctx, user.ID, []byte(name+t.Name()), expires)
							require.NoError(t, err)
							return tok
						}
						t.Run("lookup", func(t *testing.T) {
							tok := create(t, "lookup")
							got, err := r.GetValidByHash(ctx, []byte("lookup"+t.Name()))
							if live {
								require.NoError(t, err)
								require.Equal(t, tok.ID, got.ID)
								require.Equal(t, user.ID, got.UserID)
								require.True(t, expires.Equal(got.ExpiresAt))
							} else {
								require.True(t, ent.IsNotFound(err), "expired token returned: %v", err)
							}
						})
						t.Run("mark", func(t *testing.T) {
							tok := create(t, "mark")
							err := r.MarkUsed(ctx, tok.ID, now)
							if live {
								require.NoError(t, err)
								require.ErrorIs(t, r.MarkUsed(ctx, tok.ID, now), ErrPasswordResetTokenAlreadyClaimed)
							} else {
								require.ErrorIs(t, err, ErrPasswordResetTokenAlreadyClaimed)
							}
							row, err := client.PasswordResetTokens.Get(ctx, tok.ID)
							require.NoError(t, err)
							require.Equal(t, live, row.UsedAt != nil)
						})
						t.Run("consume", func(t *testing.T) {
							tok := create(t, "consume")
							require.NoError(t, client.User.UpdateOneID(user.ID).SetPassword("before").Exec(ctx))
							err := r.ConsumeAndChangePassword(ctx, tok.ID, user.ID, "after")
							want := "before"
							if live {
								require.NoError(t, err)
								want = "after"
								require.ErrorIs(t, r.ConsumeAndChangePassword(ctx, tok.ID, user.ID, "replay"), ErrPasswordResetTokenAlreadyClaimed)
							} else {
								require.ErrorIs(t, err, ErrPasswordResetTokenAlreadyClaimed)
							}
							got, err := client.User.Get(ctx, user.ID)
							require.NoError(t, err)
							require.NotNil(t, got.Password)
							require.Equal(t, want, *got.Password)
							row, err := client.PasswordResetTokens.Get(ctx, tok.ID)
							require.NoError(t, err)
							require.Equal(t, live, row.UsedAt != nil)
						})
						t.Run("purge", func(t *testing.T) {
							tok := create(t, "purge")
							_, err := r.PurgeExpired(ctx)
							require.NoError(t, err)
							exists, err := client.PasswordResetTokens.Query().Where(passwordresettokens.ID(tok.ID)).Exist(ctx)
							require.NoError(t, err)
							require.Equal(t, live, exists)
						})
					})
				}
			}
		})
	}
}

func TestPasswordResetTokens_MarkUsedRejectsStaleClaimTime(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	tok, err := tRepos.PasswordResetTokens.Create(ctx, tUser.ID, []byte(uuid.NewString()), now.Add(-time.Minute))
	require.NoError(t, err)
	require.ErrorIs(t, tRepos.PasswordResetTokens.MarkUsed(ctx, tok.ID, now.Add(-time.Hour)), ErrPasswordResetTokenAlreadyClaimed)
	row, err := tClient.PasswordResetTokens.Get(ctx, tok.ID)
	require.NoError(t, err)
	require.Nil(t, row.UsedAt)
}

func TestPasswordResetTokens_OrphanLookupRejected(t *testing.T) {
	ctx := t.Context()
	// Reproduce a damaged/restored local database with a dangling user ID.
	dsn := "file:" + filepath.Join(t.TempDir(), "orphan.db") + "?_time_format=sqlite"
	client, err := ent.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))
	r := &PasswordResetTokenRepository{db: client}
	// The normal application driver always enforces foreign keys. Use a raw
	// driver connection only to simulate corruption external to Homebox.
	raw, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	now := time.Now().UTC()
	_, err = raw.ExecContext(ctx, "INSERT INTO password_reset_tokens (id, created_at, updated_at, user_id, token, expires_at) VALUES (?, ?, ?, ?, ?, ?)", uuid.New(), now, now, uuid.New(), []byte("orphan"), now.Add(time.Hour))
	require.NoError(t, err)
	_, err = r.GetValidByHash(ctx, []byte("orphan"))
	require.True(t, ent.IsNotFound(err), "orphaned token must behave like an unknown token: %v", err)
}

func TestPasswordResetTokens_PostgresExpiryPredicate(t *testing.T) {
	now := time.Now().In(time.FixedZone("EST", -5*3600))
	for _, expired := range []bool{false, true} {
		b := entsql.Dialect(dialect.Postgres)
		query := b.Select(passwordresettokens.FieldID).From(b.Table(passwordresettokens.Table))
		resetTokenExpiry(now, expired)(query)
		statement, args := query.Query()
		require.NotContains(t, statement, "julianday")
		op := " > "
		if expired {
			op = " <= "
		}
		require.Contains(t, statement, op+"$1")
		require.Equal(t, []any{now}, args)
	}
}

func TestPasswordResetTokens_ConsumeRequiresTokenOwner(t *testing.T) {
	ctx := t.Context()
	other, err := tRepos.Users.Create(ctx, userFactory())
	require.NoError(t, err)
	before, err := tClient.User.Get(ctx, other.ID)
	require.NoError(t, err)
	tok, err := tRepos.PasswordResetTokens.Create(ctx, tUser.ID, []byte(uuid.NewString()), time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.ErrorIs(t, tRepos.PasswordResetTokens.ConsumeAndChangePassword(ctx, tok.ID, other.ID, "wrong-owner"), ErrPasswordResetTokenAlreadyClaimed)
	after, err := tClient.User.Get(ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, before.Password, after.Password)
	row, err := tClient.PasswordResetTokens.Get(ctx, tok.ID)
	require.NoError(t, err)
	require.Nil(t, row.UsedAt)
}
