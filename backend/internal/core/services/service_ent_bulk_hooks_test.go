package services

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func restorationHookFixture(t *testing.T, driver string) (garageFixture, func(string, int) *ent.GarageRestorationTaskCreate) {
	t.Helper()
	f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
	ctx, item := garageOwnershipFixture(t, f)
	project, err := f.svc.Garage.SaveRestorationProject(ctx, item.ID, uuid.Nil, repo.RestorationProjectInput{
		Name: "Synthetic bulk hook fixture", Status: "planned",
		IssueRequest: repo.IssueRequest{RequestKey: "bulk-hook-fixture"},
	}, usageTestNow)
	require.NoError(t, err)
	return f, func(name string, pos int) *ent.GarageRestorationTaskCreate {
		return f.client.GarageRestorationTask.Create().SetProjectID(project.ID).
			SetName(name).SetPosition(pos).SetPhase("work").SetStatus("active").SetProgress(25)
	}
}

func TestGarageRestorationTaskCreateBulkValidatesReplacementMutation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f, task := restorationHookFixture(t, driver)
			ctx := t.Context()
			f.client.GarageRestorationTask.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
					m := mutation.(*ent.GarageRestorationTaskMutation)
					name, _ := m.Name()
					replacement := *m
					switch name {
					case "replace invalid name":
						replacement.SetName("")
					case "replace missing project":
						replacement.ResetProject()
					case "replace valid":
						replacement.SetProgress(25)
					default:
						return next.Mutate(ctx, m)
					}
					return next.Mutate(ctx, &replacement)
				})
			})
			for _, name := range []string{"replace invalid name", "replace missing project"} {
				t.Run(name, func(t *testing.T) {
					_, err := f.client.GarageRestorationTask.CreateBulk(task("valid first", 0), task(name, 1)).Save(ctx)
					require.True(t, ent.IsValidationError(err), "replacement must fail builder validation, not reach SQL: %v", err)
					require.Zero(t, f.client.GarageRestorationTask.Query().CountX(ctx), "neither row may commit")
				})
			}
			saved, err := f.client.GarageRestorationTask.CreateBulk(
				task("replace valid", 0).SetProgress(-1), task("valid second", 1),
			).Save(ctx)
			require.NoError(t, err, "the replacement is valid, even if the original is not")
			require.Len(t, saved, 2)
			require.Equal(t, 25, saved[0].Progress)
			require.Equal(t, 2, f.client.GarageRestorationTask.Query().CountX(ctx))
		})
	}
}

type bulkHookMarker struct{}

func TestGarageRestorationTaskCreateBulkPreservesHookCancellation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f, task := restorationHookFixture(t, driver)
			ctx := t.Context()
			f.client.GarageRestorationTask.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
					m := mutation.(*ent.GarageRestorationTaskMutation)
					name, _ := m.Name()
					if name == "cancel first" {
						canceled, cancel := context.WithCancel(ctx)
						cancel()
						return next.Mutate(canceled, mutation)
					}
					return next.Mutate(ctx, mutation)
				})
			})
			_, err := f.client.GarageRestorationTask.CreateBulk(task("cancel first", 0), task("second", 1)).Save(ctx)
			require.ErrorIs(t, err, context.Canceled)
			require.Zero(t, f.client.GarageRestorationTask.Query().CountX(ctx), "canceled batch must not commit either row")
		})
	}
}

func TestGarageRestorationTaskCreateBulkPropagatesHookContext(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f, task := restorationHookFixture(t, driver)
			ctx := t.Context()
			f.client.GarageRestorationTask.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
					name, _ := mutation.(*ent.GarageRestorationTaskMutation).Name()
					switch name {
					case "first":
						ctx = context.WithValue(ctx, bulkHookMarker{}, "upstream hook")
					case "second":
						require.Equal(t, "upstream hook", ctx.Value(bulkHookMarker{}))
					}
					return next.Mutate(ctx, mutation)
				})
			})
			saved, err := f.client.GarageRestorationTask.CreateBulk(task("first", 0), task("second", 1)).Save(ctx)
			require.NoError(t, err)
			require.Len(t, saved, 2)
			require.Equal(t, 2, f.client.GarageRestorationTask.Query().CountX(ctx))
		})
	}
}

func TestTagCreateBulkPreservesHookOrderAndValidation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := t.Context()
			group, err := f.repos.Groups.GroupCreate(ctx, "Synthetic tag bulk fixture", uuid.Nil)
			require.NoError(t, err)
			var order []string
			f.client.Tag.Use(
				func(next ent.Mutator) ent.Mutator {
					return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
						m := mutation.(*ent.TagMutation)
						name, _ := m.Name()
						order = append(order, "outer before "+name)
						if name == "first" {
							ctx = context.WithValue(ctx, bulkHookMarker{}, "tag batch")
						}
						value, err := next.Mutate(ctx, mutation)
						order = append(order, "outer after "+name)
						return value, err
					})
				},
				func(next ent.Mutator) ent.Mutator {
					return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
						m := mutation.(*ent.TagMutation)
						name, _ := m.Name()
						order = append(order, "inner before "+name)
						require.Equal(t, "tag batch", ctx.Value(bulkHookMarker{}))
						replacement := *m
						switch name {
						case "second":
							replacement.SetName("normalized tag")
						case "invalid":
							replacement.SetName("")
						}
						value, err := next.Mutate(ctx, &replacement)
						order = append(order, "inner after "+name)
						return value, err
					})
				},
			)
			tag := func(name string) *ent.TagCreate {
				return f.client.Tag.Create().SetGroupID(group.ID).SetName(name)
			}
			_, err = f.client.Tag.CreateBulk(tag("first"), tag("invalid")).Save(repo.FixtureCtx(ctx))
			require.True(t, ent.IsValidationError(err), "invalid replacement must fail validation: %v", err)
			require.Zero(t, f.client.Tag.Query().CountX(ctx))
			order = nil
			saved, err := f.client.Tag.CreateBulk(tag("first"), tag("second")).Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			require.Len(t, saved, 2)
			require.Equal(t, "first", saved[0].Name)
			require.Equal(t, "normalized tag", saved[1].Name)
			require.Equal(t, []string{
				"outer before first", "inner before first",
				"outer before second", "inner before second",
				"inner after second", "outer after second",
				"inner after first", "outer after first",
			}, order)
			require.Equal(t, 2, f.client.Tag.Query().CountX(ctx))
		})
	}
}

func TestGarageRestorationBulkReturnsEachHookResult(t *testing.T) {
	f, task := restorationHookFixture(t, config.DriverSqlite3)
	f.client.GarageRestorationTask.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, mutation ent.Mutation) (ent.Value, error) {
			result, err := next.Mutate(ctx, mutation)
			if err != nil {
				return nil, err
			}
			replacement := *result.(*ent.GarageRestorationTask)
			replacement.Name += " returned"
			return &replacement, nil
		})
	})
	ctx := t.Context()
	rows, err := f.client.GarageRestorationTask.CreateBulk(task("First", 0), task("Second", 1)).Save(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "First returned", rows[0].Name)
	require.Equal(t, "Second returned", rows[1].Name)
	for _, row := range rows {
		stored, err := f.client.GarageRestorationTask.Get(ctx, row.ID)
		require.NoError(t, err)
		require.NotEqual(t, row.Name, stored.Name)
	}
}
