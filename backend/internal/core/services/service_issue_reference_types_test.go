package services

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageRestorationReferenceTypesStayRestorable(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, vehicle := usageFixture(t, f)
			createReference := func(name string, isLocation bool) repo.EntityOut {
				t.Helper()
				typ, err := f.repos.EntityTypes.Create(sc, sc.GID, repo.EntityTypeCreate{Name: name + " type", IsLocation: isLocation})
				require.NoError(t, err)
				ref, err := f.repos.Entities.Create(sc, sc.GID, repo.EntityCreate{Name: name, Quantity: 1, EntityTypeID: typ.ID})
				require.NoError(t, err)
				return ref
			}
			part := createReference("Restoration trim", false)
			storage := createReference("Restoration cabinet", true)
			project, err := f.svc.Garage.SaveRestorationProject(sc, vehicle.ID, uuid.Nil, repo.RestorationProjectInput{
				IssueRequest: repo.IssueRequest{RequestKey: "preserve-types"}, Name: "Preserve trim", Status: "active",
			}, usageTestNow)
			require.NoError(t, err)
			_, err = f.svc.Garage.SaveRestorationTask(sc, vehicle.ID, project.ID, uuid.Nil, repo.RestorationTaskInput{
				IssueRequest: repo.IssueRequest{RequestKey: "store-trim"}, Name: "Store trim",
				Position: 1, Phase: "storage", Status: "planned", PartID: &part.ID, LocationID: &storage.ID,
			}, usageTestNow)
			require.NoError(t, err)

			t.Run("part stays an item", func(t *testing.T) {
				checkRestorationReferenceTypeEdits(t, f, sc, part, storage.EntityType.ID)
			})
			t.Run("storage stays a location", func(t *testing.T) {
				checkRestorationReferenceTypeEdits(t, f, sc, storage, part.EntityType.ID)
			})
			for _, source := range []repo.EntityOut{part, storage} {
				target := createReference(source.Name+" duplicate", source.EntityType.IsLocation)
				_, err := f.repos.Entities.Merge(sc, sc.GID, repo.EntityMerge{
					SourceID: source.ID, TargetID: target.ID, SourceDisposition: "delete",
				})
				require.ErrorIs(t, err, repo.ErrGarageMerge)
			}

			dest, err := f.repos.Groups.GroupCreate(sc, "Restored references", sc.UID)
			require.NoError(t, err)
			restored := sc
			restored.GID = dest.ID
			result := importReminderFixture(t, f, restored, exportReminderFixture(t, f, sc))
			require.Equal(t, "completed", result.Status, result.Error)
			restoredVehicle, err := f.client.Entity.Query().
				Where(entity.Name(vehicle.Name), entity.HasGroupWith(group.ID(dest.ID))).Only(restored)
			require.NoError(t, err)
			projects, err := f.svc.Garage.RestorationProjects(restored, restoredVehicle.ID, uuid.Nil, 10)
			require.NoError(t, err)
			require.Len(t, projects.Projects, 1)
			view, err := f.svc.Garage.RestorationProject(restored, restoredVehicle.ID, projects.Projects[0].ID)
			require.NoError(t, err)
			require.Len(t, view.Tasks, 1)
			verifyRestoredReference(t, f, restored, view.Tasks[0].PartID, part)
			verifyRestoredReference(t, f, restored, view.Tasks[0].LocationID, storage)
		})
	}
}

func checkRestorationReferenceTypeEdits(t *testing.T, f garageFixture, sc Context, original repo.EntityOut, oppositeType uuid.UUID) {
	t.Helper()
	typ := original.EntityType
	update, err := original.AsUpdate()
	require.NoError(t, err)
	update.Name, update.Quantity, update.EntityTypeID = "Rejected replacement", 3, oppositeType
	_, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.ErrorIs(t, err, repo.ErrRestorationReferenceType)
	require.ErrorIs(t, f.repos.Entities.Patch(sc, sc.GID, original.ID, repo.EntityPatch{
		EntityTypeID: oppositeType, Quantity: new(float64(4)),
	}), repo.ErrRestorationReferenceType)
	_, err = f.repos.EntityTypes.Update(sc, sc.GID, repo.EntityTypeUpdate{
		ID: typ.ID, Name: "Rejected type edit", IsLocation: !typ.IsLocation,
	})
	require.ErrorIs(t, err, repo.ErrRestorationReferenceType)
	stored, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Name, stored.Name)
	require.InDelta(t, original.Quantity, stored.Quantity, 0)
	require.Equal(t, typ.ID, stored.EntityType.ID)
	require.Equal(t, typ.Name, stored.EntityType.Name)
	require.Equal(t, typ.IsLocation, stored.EntityType.IsLocation)

	update, err = stored.AsUpdate()
	require.NoError(t, err)
	update.EntityTypeID, update.Quantity = uuid.Nil, 2
	stored, err = f.repos.Entities.UpdateByGroup(sc, sc.GID, update)
	require.NoError(t, err)
	require.Equal(t, typ.ID, stored.EntityType.ID)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, original.ID, repo.EntityPatch{Quantity: new(float64(3))}))

	sameKind, err := f.repos.EntityTypes.Create(sc, sc.GID, repo.EntityTypeCreate{
		Name: original.Name + " alternate type", IsLocation: typ.IsLocation,
	})
	require.NoError(t, err)
	require.NoError(t, f.repos.Entities.Patch(sc, sc.GID, original.ID, repo.EntityPatch{EntityTypeID: sameKind.ID}))
	_, err = f.repos.EntityTypes.Update(sc, sc.GID, repo.EntityTypeUpdate{
		ID: sameKind.ID, Name: original.Name + " retitled type", IsLocation: typ.IsLocation,
	})
	require.NoError(t, err)
}

func verifyRestoredReference(t *testing.T, f garageFixture, sc Context, id *uuid.UUID, original repo.EntityOut) {
	t.Helper()
	require.NotNil(t, id)
	require.NotEqual(t, original.ID, *id)
	stored, err := f.repos.Entities.GetOneByGroup(sc, sc.GID, *id)
	require.NoError(t, err)
	require.Equal(t, original.Name, stored.Name)
	require.InDelta(t, 3, stored.Quantity, 0)
	require.Equal(t, original.EntityType.IsLocation, stored.EntityType.IsLocation)
}
