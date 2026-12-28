package repo

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func userFactory() UserCreate {
	return UserCreate{
		Name:           fk.Str(10),
		Email:          fk.Email(),
		Password:       new(fk.Str(10)),
		IsSuperuser:    fk.Bool(),
		DefaultGroupID: tGroup.ID,
	}
}

func useTestUser(t *testing.T, create UserCreate) UserOut {
	t.Helper()
	user, err := tRepos.Users.Create(t.Context(), create)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tRepos.Users.Delete(context.Background(), user.ID)) })
	return user
}

func TestUserRepo_GetOneEmail(t *testing.T) {
	assert := assert.New(t)
	user := userFactory()
	ctx := context.Background()

	useTestUser(t, user)

	foundUser, err := tRepos.Users.GetOneEmail(ctx, user.Email)

	assert.NotNil(foundUser)
	require.NoError(t, err)
	// Emails are canonicalized (lowercased/trimmed) on storage to keep the
	// case-sensitive DB unique constraint effective; compare against that form.
	assert.Equal(normalizeEmail(user.Email), foundUser.Email)
	assert.Equal(user.Name, foundUser.Name)
}

func TestUserRepo_GetOneId(t *testing.T) {
	assert := assert.New(t)
	user := userFactory()
	ctx := context.Background()

	userOut := useTestUser(t, user)
	foundUser, err := tRepos.Users.GetOneID(ctx, userOut.ID)

	assert.NotNil(foundUser)
	require.NoError(t, err)
	assert.Equal(normalizeEmail(user.Email), foundUser.Email)
	assert.Equal(user.Name, foundUser.Name)
}

func TestUserRepo_GetAll(t *testing.T) {
	ctx := t.Context()
	created := make(map[uuid.UUID]UserOut)
	for range 4 {
		user := useTestUser(t, userFactory())
		created[user.ID] = user
	}
	allUsers, err := tRepos.Users.GetAll(ctx)
	require.NoError(t, err)
	for _, user := range allUsers {
		if want, ok := created[user.ID]; ok {
			assert.Equal(t, want.Email, user.Email)
			assert.NotEqual(t, uuid.Nil, user.DefaultGroupID)
			assert.NotEmpty(t, user.GroupIDs)
			delete(created, user.ID)
		}
	}
	require.Empty(t, created, "all fixture users should be returned")
}

func TestUserRepo_Update(t *testing.T) {
	user := useTestUser(t, userFactory())

	updateData := UserUpdate{
		Name:  fk.Str(10),
		Email: fk.Email(),
	}

	// Update
	err := tRepos.Users.Update(context.Background(), user.ID, updateData)
	require.NoError(t, err)

	// Validate
	updated, err := tRepos.Users.GetOneID(context.Background(), user.ID)
	require.NoError(t, err)
	assert.NotEqual(t, user.Name, updated.Name)
	assert.NotEqual(t, user.Email, updated.Email)
}

func TestUserRepo_Delete(t *testing.T) {
	ctx := t.Context()
	client, err := ent.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "users.db")+"?_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	require.NoError(t, client.Schema.Create(ctx))
	repo := &UserRepository{db: client}
	for range 3 {
		user := userFactory()
		require.NoError(t, client.User.Create().SetName(user.Name).SetEmail(user.Email).Exec(ctx))
	}
	count, err := client.User.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 3, count)
	require.NoError(t, repo.DeleteAll(ctx))
	count, err = client.User.Query().Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, count)
}

func TestUserRepo_GetSuperusers(t *testing.T) {
	create := userFactory()
	create.IsSuperuser = false
	ordinary := useTestUser(t, create)
	create = userFactory()
	create.IsSuperuser = true
	superuser := useTestUser(t, create)

	superUsers, err := tRepos.Users.GetSuperusers(t.Context())
	require.NoError(t, err)
	ids := make([]uuid.UUID, 0, len(superUsers))
	for _, usr := range superUsers {
		assert.True(t, usr.IsSuperuser)
		ids = append(ids, usr.ID)
	}
	assert.Contains(t, ids, superuser.ID)
	assert.NotContains(t, ids, ordinary.ID)
}
