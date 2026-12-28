package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestUserRepo_GetOneEmail(t *testing.T) {
	assert := assert.New(t)
	user := userFactory()
	ctx := context.Background()

	_, err := tRepos.Users.Create(ctx, user)
	require.NoError(t, err)

	foundUser, err := tRepos.Users.GetOneEmail(ctx, user.Email)

	assert.NotNil(foundUser)
	require.NoError(t, err)
	// Emails are canonicalized (lowercased/trimmed) on storage to keep the
	// case-sensitive DB unique constraint effective; compare against that form.
	assert.Equal(normalizeEmail(user.Email), foundUser.Email)
	assert.Equal(user.Name, foundUser.Name)

	// Cleanup
	err = tRepos.Users.DeleteAll(ctx)
	require.NoError(t, err)
}

func TestUserRepo_GetOneId(t *testing.T) {
	assert := assert.New(t)
	user := userFactory()
	ctx := context.Background()

	userOut, _ := tRepos.Users.Create(ctx, user)
	foundUser, err := tRepos.Users.GetOneID(ctx, userOut.ID)

	assert.NotNil(foundUser)
	require.NoError(t, err)
	assert.Equal(normalizeEmail(user.Email), foundUser.Email)
	assert.Equal(user.Name, foundUser.Name)

	// Cleanup
	err = tRepos.Users.DeleteAll(ctx)
	require.NoError(t, err)
}

func TestUserRepo_GetAll(t *testing.T) {
	ctx := t.Context()
	created := make(map[uuid.UUID]UserOut)
	for range 4 {
		user, err := tRepos.Users.Create(ctx, userFactory())
		require.NoError(t, err)
		created[user.ID] = user
		t.Cleanup(func() { require.NoError(t, tRepos.Users.Delete(context.Background(), user.ID)) })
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
	user, err := tRepos.Users.Create(context.Background(), userFactory())
	require.NoError(t, err)

	updateData := UserUpdate{
		Name:  fk.Str(10),
		Email: fk.Email(),
	}

	// Update
	err = tRepos.Users.Update(context.Background(), user.ID, updateData)
	require.NoError(t, err)

	// Validate
	updated, err := tRepos.Users.GetOneID(context.Background(), user.ID)
	require.NoError(t, err)
	assert.NotEqual(t, user.Name, updated.Name)
	assert.NotEqual(t, user.Email, updated.Email)
}

func TestUserRepo_Delete(t *testing.T) {
	// Create 10 Users
	for i := 0; i < 10; i++ {
		user := userFactory()
		ctx := context.Background()
		_, _ = tRepos.Users.Create(ctx, user)
	}

	// Delete all
	ctx := context.Background()
	allUsers, _ := tRepos.Users.GetAll(ctx)

	assert.NotEmpty(t, allUsers)
	err := tRepos.Users.DeleteAll(ctx)
	require.NoError(t, err)

	allUsers, _ = tRepos.Users.GetAll(ctx)
	assert.Empty(t, allUsers)
}

func TestUserRepo_GetSuperusers(t *testing.T) {
	// Create 10 Users
	superuser := 0
	users := 0

	for i := 0; i < 10; i++ {
		user := userFactory()
		ctx := context.Background()
		_, _ = tRepos.Users.Create(ctx, user)

		if user.IsSuperuser {
			superuser++
		} else {
			users++
		}
	}

	// Delete all
	ctx := context.Background()

	superUsers, err := tRepos.Users.GetSuperusers(ctx)
	require.NoError(t, err)

	for _, usr := range superUsers {
		assert.True(t, usr.IsSuperuser)
	}

	// Cleanup
	err = tRepos.Users.DeleteAll(ctx)
	require.NoError(t, err)
}
