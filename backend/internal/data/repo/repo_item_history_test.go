package repo

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActor_DefaultsToSystem(t *testing.T) {
	assert.Equal(t, Actor{Kind: ActorSystem, Origin: OriginSystem}, ActorFrom(context.Background()))
	assert.Equal(t, OriginAPI, ActorFrom(WithActor(context.Background(), Actor{Kind: ActorAPIKey})).Origin)
	assert.Equal(t, ActorSystem, ActorFrom(WithActor(context.Background(), Actor{})).Kind)
	assert.False(t, historyDisabled(context.Background()))
	assert.True(t, historyDisabled(WithoutHistory(context.Background())))
}

func TestActor_JSONOmitsUnsetIDs(t *testing.T) {
	raw, err := json.Marshal(Actor{Kind: ActorUser, Origin: OriginWeb, Label: "Ada"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"kind":"user","origin":"web","label":"Ada"}`, string(raw))
}

// quietEntity is an item with no history of its own, so a test sees only
// the rows it inserts.
func quietEntity(t *testing.T) EntityOut {
	t.Helper()
	itemType := useItemEntityType(t)
	e, err := tRepos.Entities.Create(WithoutHistory(context.Background()), tGroup.ID, EntityCreate{
		Name: fk.Str(10), EntityTypeID: itemType.ID,
	})
	require.NoError(t, err)
	return e
}

// insertHistoryRows writes n rows for one item, one second apart, oldest first.
func insertHistoryRows(t *testing.T, entityID uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	base := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	ids := make([]uuid.UUID, n)
	for i := range n {
		row, err := tClient.ItemHistory.Create().
			SetGroupID(tGroup.ID).SetEntityID(entityID).SetChangeSet(uuid.New()).
			SetActorKind(ActorUser).SetActorOrigin(OriginWeb).SetActorUserID(tUser.ID).SetActorLabel("Ada").
			SetKind("field").SetField("manufacturer").
			SetOldValue(`""`).SetNewValue(`"Maker ` + string(rune('A'+i)) + `"`).
			SetCreatedAt(base.Add(time.Duration(i) * time.Second)).
			Save(context.Background())
		require.NoError(t, err)
		ids[i] = row.ID
	}
	return ids
}

func TestItemHistory_ListPagesNewestFirst(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	ids := insertHistoryRows(t, e.ID, 3)

	first, err := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "", 2)
	require.NoError(t, err)
	require.Len(t, first.Changes, 2)
	assert.Equal(t, ids[2], first.Changes[0].ID)
	assert.Equal(t, ids[1], first.Changes[1].ID)
	require.NotEmpty(t, first.NextCursor)
	assert.Equal(t, Actor{Kind: ActorUser, Origin: OriginWeb, UserID: tUser.ID, Label: "Ada"}, first.Changes[0].Actor)
	assert.JSONEq(t, `"Maker C"`, string(first.Changes[0].New))
	assert.Equal(t, e.ID, first.Changes[0].EntityID)

	second, err := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, first.NextCursor, 2)
	require.NoError(t, err)
	require.Len(t, second.Changes, 1)
	assert.Equal(t, ids[0], second.Changes[0].ID)
	assert.Empty(t, second.NextCursor)
}

func TestItemHistory_ListSameInstantPagesByID(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	at := time.Now().UTC().Truncate(time.Microsecond)
	want := map[uuid.UUID]bool{}
	for range 5 {
		row, err := tClient.ItemHistory.Create().
			SetGroupID(tGroup.ID).SetEntityID(e.ID).SetChangeSet(uuid.New()).
			SetActorKind(ActorSystem).SetKind("field").SetField("name").SetCreatedAt(at).
			Save(ctx)
		require.NoError(t, err)
		want[row.ID] = true
	}
	got := map[uuid.UUID]bool{}
	cursor := ""
	for range 5 {
		page, err := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, cursor, 2)
		require.NoError(t, err)
		for _, c := range page.Changes {
			assert.False(t, got[c.ID], "row returned twice")
			got[c.ID] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	assert.Equal(t, want, got)
}

func TestItemHistory_ListRejectsOtherGroup(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	insertHistoryRows(t, e.ID, 1)
	other, err := tRepos.Groups.GroupCreate(ctx, "history-other", tUser.ID)
	require.NoError(t, err)

	page, err := tRepos.ItemHistory.List(ctx, other.ID, e.ID, "", 50)
	require.NoError(t, err)
	assert.Empty(t, page.Changes)
	assert.Empty(t, page.NextCursor)
}

func TestItemHistory_ListClampsLimitAndRejectsBadCursor(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	insertHistoryRows(t, e.ID, 3)

	page, err := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "", 0)
	require.NoError(t, err)
	assert.Len(t, page.Changes, 3)
	page, err = tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "", -4)
	require.NoError(t, err)
	assert.Len(t, page.Changes, 3)

	_, err = tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "not a cursor", 10)
	require.Error(t, err)
}

func TestItemHistory_ByRun(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	run := uuid.New()
	_, err := tClient.ItemHistory.Create().
		SetGroupID(tGroup.ID).SetEntityID(e.ID).SetChangeSet(uuid.New()).
		SetActorKind(ActorEnrichment).SetActorOrigin(OriginEnrichment).SetRunID(run).
		SetKind("field").SetField("manufacturer").SetNewValue(`"Northwind"`).
		Save(ctx)
	require.NoError(t, err)
	insertHistoryRows(t, e.ID, 1)

	rows, err := tRepos.ItemHistory.ByRun(ctx, tGroup.ID, run)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, run, rows[0].Actor.RunID)
	other, err := tRepos.ItemHistory.ByRun(ctx, uuid.New(), run)
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestItemHistory_DeletedWithItemAndGroup(t *testing.T) {
	ctx := context.Background()
	e := quietEntity(t)
	insertHistoryRows(t, e.ID, 2)
	require.NoError(t, tRepos.Entities.Delete(ctx, e.ID))
	page, err := tRepos.ItemHistory.List(ctx, tGroup.ID, e.ID, "", 50)
	require.NoError(t, err)
	assert.Empty(t, page.Changes)
}
