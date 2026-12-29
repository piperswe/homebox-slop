package services

import (
	"errors"
	"os"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedcredential"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/federatedtoken"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func federatedEntFixture(t *testing.T, db *ent.Client, uid uuid.UUID, name string) (*ent.FederatedCredential, *ent.FederatedToken) {
	t.Helper()
	ctx := t.Context()
	credential := db.FederatedCredential.Create().SetUserID(uid).SetName(name).
		SetIssuer("https://fixture.example.test").SetAudience("fixture").SetSubject(name).SaveX(ctx)
	token := db.FederatedToken.Create().SetCredentialID(credential.ID).
		SetToken([]byte(uuid.NewString())).SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	return credential, token
}

func TestFederatedTokenTraversalCloneIncludesAssociatedSteps(t *testing.T) {
	ctx := t.Context()
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	firstUser := f.client.User.Create().SetName("First").SetEmail("ent-first@example.test").SaveX(ctx)
	secondUser := f.client.User.Create().SetName("Second").SetEmail("ent-second@example.test").SaveX(ctx)
	firstCredential, firstToken := federatedEntFixture(t, f.client, firstUser.ID, "First")
	_, secondToken := federatedEntFixture(t, f.client, secondUser.ID, "Second")

	users := f.client.User.Query().Where(user.IDIn(firstUser.ID, secondUser.ID))
	credentials := users.QueryFederatedCredentials()
	tokens := credentials.QueryTokens()
	snapshot := tokens.Clone()
	users.Where(user.ID(firstUser.ID))
	credentials.Where(federatedcredential.ID(firstCredential.ID))
	narrowSnapshot := tokens.Clone()
	users.Where(user.ID(secondUser.ID))
	cloneOfClone := snapshot.Clone()
	snapshot.Where(federatedtoken.ID(secondToken.ID))
	expected := []struct {
		query *ent.FederatedTokenQuery
		ids   []uuid.UUID
	}{
		{tokens, nil},
		{snapshot, []uuid.UUID{secondToken.ID}},
		{narrowSnapshot, []uuid.UUID{firstToken.ID}},
		{cloneOfClone, []uuid.UUID{firstToken.ID, secondToken.ID}},
		{f.client.User.QueryFederatedCredentials(firstUser).QueryTokens().Clone(), []uuid.UUID{firstToken.ID}},
	}
	for _, test := range expected {
		ids, err := test.query.IDs(ctx)
		require.NoError(t, err)
		require.ElementsMatch(t, test.ids, ids)
	}

	failure := errors.New("parent selector fixture failure")
	broken := f.client.User.Query().Where(func(sel *entsql.Selector) { sel.AddError(failure) })
	failed := broken.QueryFederatedCredentials().QueryTokens().Clone()
	_, err := failed.First(ctx)
	require.EqualError(t, err, failure.Error())
	_, err = failed.FirstID(ctx)
	require.EqualError(t, err, failure.Error())
}

func TestFederatedTokenUpdateClassifiesRequiredCredential(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			ctx := t.Context()
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			owner := f.client.User.Create().SetName("Fixture").SetEmail("ent-federated@example.test").SaveX(ctx)
			first, token := federatedEntFixture(t, f.client, owner.ID, "First")
			second, _ := federatedEntFixture(t, f.client, owner.ID, "Second")
			tx, err := f.client.Tx(ctx)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()

			stored, err := tx.FederatedToken.Get(ctx, token.ID)
			require.NoError(t, err)
			expires := stored.ExpiresAt.Add(time.Hour)
			err = tx.FederatedToken.Update().Where(federatedtoken.ID(token.ID)).ClearCredential().SetExpiresAt(expires).Exec(ctx)
			require.True(t, ent.IsConstraintError(err), "%v", err)
			err = tx.FederatedToken.UpdateOneID(token.ID).ClearCredential().SetExpiresAt(expires).Exec(ctx)
			require.True(t, ent.IsConstraintError(err), "%v", err)
			after, err := tx.FederatedToken.Get(ctx, token.ID)
			require.NoError(t, err, "a rejected clear must leave the transaction usable")
			require.Equal(t, first.ID, after.CredentialID)
			require.True(t, stored.ExpiresAt.Equal(after.ExpiresAt))

			require.NoError(t, tx.FederatedToken.Update().Where(federatedtoken.ID(token.ID)).
				ClearCredential().SetCredentialID(second.ID).Exec(ctx))
			after, err = tx.FederatedToken.Get(ctx, token.ID)
			require.NoError(t, err)
			require.Equal(t, second.ID, after.CredentialID)
			require.NoError(t, tx.FederatedToken.UpdateOneID(token.ID).ClearCredential().SetCredentialID(first.ID).Exec(ctx))
			require.NoError(t, tx.Commit())
			err = f.client.FederatedToken.UpdateOneID(token.ID).SetCredentialID(uuid.New()).Exec(ctx)
			require.True(t, ent.IsConstraintError(err), "%v", err)
		})
	}
}
