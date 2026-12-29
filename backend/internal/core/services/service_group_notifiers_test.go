package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func newNotifier(t *testing.T, ctx Context, name string) repo.NotifierOut {
	t.Helper()
	n, err := tRepos.Notifiers.Create(ctx, ctx.GID, ctx.UID, repo.NotifierCreate{
		Name:     name,
		URL:      "generic://example.com",
		IsActive: true,
	})
	require.NoError(t, err)
	return n
}

func TestGroupService_RemoveMember_RevokesTheirNotifiersPreservingHistory(t *testing.T) {
	f := newOwnershipFixture(t)

	ownerNotifier := newNotifier(t, f.ownerCtx, "owner")
	memberNotifier := newNotifier(t, f.memberCtx, "member")

	// A notifier the member has in a different collection is none of the owner's business.
	other, err := tRepos.Groups.GroupCreate(f.ownerCtx, fk.Str(10), f.memberCtx.UID)
	require.NoError(t, err)
	elsewhere := newNotifier(t, Context{Context: f.memberCtx.Context, GID: other.ID, UID: f.memberCtx.UID}, "elsewhere")

	require.NoError(t, tSvc.Group.RemoveMember(f.ownerCtx, f.memberCtx.UID))

	active, err := tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, f.group.ID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, ownerNotifier.ID, active[0].ID)

	exists, err := tClient.Notifier.Query().Where(notifier.ID(memberNotifier.ID)).Exist(f.ownerCtx)
	require.NoError(t, err)
	assert.True(t, exists, "preserve historical delivery evidence referencing the removed member's notifier")
	_, err = tRepos.Notifiers.GetActiveDestination(f.ownerCtx, f.group.ID, memberNotifier.ID)
	require.True(t, ent.IsNotFound(err), "former member destination must not be dispatchable")

	active, err = tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, other.ID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, elsewhere.ID, active[0].ID)
}

// Legacy orphan rows and retained historical destinations must both stay inert.
func TestNotifiers_OrphanedByEarlierRemovalAreInert(t *testing.T) {
	f := newOwnershipFixture(t)

	require.NoError(t, tSvc.Group.RemoveMember(f.ownerCtx, f.memberCtx.UID))
	// Simulate a legacy row directly in the isolated test database. The modern
	// repository intentionally refuses to create a notifier for a nonmember.
	orphan, err := tClient.Notifier.Create().
		SetGroupID(f.group.ID).SetUserID(f.memberCtx.UID).
		SetName("orphan").SetIsActive(true).SetURL("generic://example.com").Save(f.memberCtx)
	require.NoError(t, err)

	active, err := tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, f.group.ID)
	require.NoError(t, err)
	assert.Empty(t, active, "a former member must not receive the group's notifications")

	url := "generic://attacker.example"
	_, err = tRepos.Notifiers.Update(f.memberCtx, f.memberCtx.UID, orphan.ID, repo.NotifierUpdate{
		Name: "orphan", IsActive: true, URL: &url,
	})
	require.Error(t, err)
	assert.True(t, ent.IsNotFound(err), "a former member must not repoint the notifier, got %v", err)
}
