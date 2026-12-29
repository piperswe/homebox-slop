package services

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEnsureDefaultEntityTypesDoesNotLeavePartialDefaults(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			sc, _ := usageFixture(t, f)
			member, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Member", Email: "seed-member@example.test", DefaultGroupID: sc.GID})
			require.NoError(t, err)
			failure := errors.New("location default rejected")
			type injectKey struct{}
			failing := context.WithValue(ctx, injectKey{}, true)
			f.client.EntityType.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
					if create, ok := m.(*ent.EntityTypeMutation); ok && m.Op().Is(ent.OpCreate) && ctx.Value(injectKey{}) == true {
						if location, _ := create.IsLocation(); location {
							return nil, failure
						}
					}
					return next.Mutate(ctx, m)
				})
			})
			counts := func() [4]int {
				return [4]int{f.client.Group.Query().CountX(ctx), f.client.User.Query().CountX(ctx),
					f.client.UserGroup.Query().CountX(ctx), f.client.EntityType.Query().CountX(ctx)}
			}
			requireDefaults := func(gid uuid.UUID) {
				t.Helper()
				names, err := f.client.EntityType.Query().Where(entitytype.HasGroupWith(group.ID(gid))).Select(entitytype.FieldName).Strings(ctx)
				require.NoError(t, err)
				require.ElementsMatch(t, []string{"Item", "Location"}, names)
			}
			before := counts()
			_, err = f.repos.Groups.GroupCreate(failing, "Extra collection", sc.UID)
			require.ErrorIs(t, err, failure)
			require.Equal(t, before, counts())
			created, err := f.repos.Groups.GroupCreate(ctx, "Extra collection", sc.UID)
			require.NoError(t, err)
			requireDefaults(created.ID)

			before = counts()
			input := repo.UserCreate{Name: "New user", Email: "seed-new-user@example.test"}
			seed := repo.PersonalCollectionSeed{Name: "Personal collection"}
			_, err = f.repos.Users.CreatePersonal(failing, input, seed)
			require.ErrorIs(t, err, failure)
			require.Equal(t, before, counts())
			person, err := f.repos.Users.CreatePersonal(ctx, input, seed)
			require.NoError(t, err)
			requireDefaults(person.DefaultGroupID)

			before = counts()
			_, err = f.repos.Groups.RemoveMember(failing, sc.GID, member.ID, sc.UID)
			require.ErrorIs(t, err, failure)
			require.Equal(t, before, counts())
			require.True(t, f.client.UserGroup.Query().Where(usergroup.UserID(member.ID), usergroup.GroupID(sc.GID)).ExistX(ctx))
			_, err = f.repos.Groups.RemoveMember(ctx, sc.GID, member.ID, sc.UID)
			require.NoError(t, err)
			reassigned, err := f.repos.Users.GetOneID(ctx, member.ID)
			require.NoError(t, err)
			require.NotEqual(t, sc.GID, reassigned.DefaultGroupID)
			requireDefaults(reassigned.DefaultGroupID)
		})
	}
}

func TestDeleteSelf_FinalMemberRemovesCollectionAndInventory(t *testing.T) {
	ctx := context.Background()
	usr, err := tSvc.User.RegisterUser(ctx, UserRegistration{Name: fk.Str(10), Email: fk.Email(), Password: fk.Str(12)})
	require.NoError(t, err)
	item, err := tRepos.Entities.Create(ctx, usr.DefaultGroupID, repo.EntityCreate{Name: "Private test item", Quantity: 1})
	require.NoError(t, err)

	require.NoError(t, tSvc.User.DeleteSelf(ctx, usr.ID))
	_, err = tRepos.Users.GetOneID(ctx, usr.ID)
	require.True(t, ent.IsNotFound(err), "%v", err)
	_, err = tRepos.Groups.GroupByID(ctx, usr.DefaultGroupID)
	require.True(t, ent.IsNotFound(err), "%v", err)
	_, err = tRepos.Entities.GetOneByGroup(ctx, usr.DefaultGroupID, item.ID)
	require.True(t, ent.IsNotFound(err), "%v", err)
}

func TestDeleteSelf_RejectsSoleOwnerWithoutPartialDeletion(t *testing.T) {
	f := newOwnershipFixture(t)
	personal, err := tRepos.Groups.GroupCreate(f.ownerCtx, "Personal collection", f.ownerCtx.UID)
	require.NoError(t, err)
	require.ErrorIs(t, tSvc.User.DeleteSelf(f.ownerCtx, f.ownerCtx.UID), repo.ErrCollectionNeedsOwner)
	_, err = tRepos.Groups.GroupByID(f.ownerCtx, personal.ID)
	require.NoError(t, err)
	require.True(t, mustRemainOwner(t, f.ownerCtx, f.ownerCtx.UID, f.group.ID))

	// An ordinary member can delete their own account without deleting shared data.
	require.NoError(t, tSvc.User.DeleteSelf(f.memberCtx, f.memberCtx.UID))
	_, err = tRepos.Groups.GroupByID(f.ownerCtx, f.group.ID)
	require.NoError(t, err)
	require.True(t, mustRemainOwner(t, f.ownerCtx, f.ownerCtx.UID, f.group.ID))
}

func mustRemainOwner(t *testing.T, ctx context.Context, uid, gid uuid.UUID) bool {
	t.Helper()
	owner, err := tRepos.Groups.IsOwnerOf(ctx, uid, gid)
	require.NoError(t, err)
	return owner
}

func TestConcurrentCollectionMemberRemovalRetainsOwner(t *testing.T) {
	f := newOwnershipFixture(t)
	_, err := tClient.UserGroup.Update().Where(
		usergroup.UserID(f.memberCtx.UID), usergroup.GroupID(f.group.ID),
	).SetRole(usergroup.RoleOwner).Save(f.ownerCtx)
	require.NoError(t, err)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, pair := range []struct {
		actor  Context
		target uuid.UUID
	}{
		{f.ownerCtx, f.memberCtx.UID},
		{f.memberCtx, f.ownerCtx.UID},
	} {
		wg.Go(func() {
			<-start
			_ = tSvc.Group.RemoveMember(pair.actor, pair.target)
		})
	}
	close(start)
	wg.Wait()

	count, err := tClient.UserGroup.Query().Where(usergroup.GroupID(f.group.ID), usergroup.RoleEQ(usergroup.RoleOwner)).Count(f.ownerCtx)
	require.NoError(t, err)
	require.Positive(t, count, "concurrent removals cannot leave a collection without an owner")
}

func TestRegistrationAndCollectionSeedingIsAtomic(t *testing.T) {
	ctx := context.Background()
	reg := UserRegistration{Name: fk.Str(10), Email: fk.Email(), Password: fk.Str(12)}
	usr, err := tSvc.User.RegisterUser(ctx, reg)
	require.NoError(t, err)

	groups, err := tClient.Group.Query().Count(ctx)
	require.NoError(t, err)
	users, err := tClient.User.Query().Count(ctx)
	require.NoError(t, err)
	memberships, err := tClient.UserGroup.Query().Count(ctx)
	require.NoError(t, err)

	_, err = tSvc.User.RegisterUser(ctx, reg)
	require.Error(t, err)
	// Failure even after group/user creation must also roll back everything.
	_, err = tRepos.Users.CreatePersonal(ctx, repo.UserCreate{Name: fk.Str(10), Email: fk.Email()}, repo.PersonalCollectionSeed{
		Name: "Invalid starter fixture", Locations: []repo.EntityCreate{{Name: ""}},
	})
	require.Error(t, err)
	actualGroups, err := tClient.Group.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, groups, actualGroups)
	actualUsers, err := tClient.User.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, users, actualUsers)
	actualMemberships, err := tClient.UserGroup.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, memberships, actualMemberships)

	created, err := tSvc.Group.CreateGroup(Context{Context: ctx, UID: usr.ID}, "Additional collection")
	require.NoError(t, err)
	types, err := tClient.EntityType.Query().Where(entitytype.HasGroupWith(group.ID(created.ID))).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, types)
}
