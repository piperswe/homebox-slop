package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestAtomicDetailEdit(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			svc := f.svc.Garage
			now := time.Now().UTC().Truncate(time.Microsecond)
			key := []byte(uuid.NewString())
			get := func() repo.DetailDraft {
				draft, err := svc.DetailDraft(sc, item.ID, key)
				require.NoError(t, err)
				return draft
			}
			save := func(edit repo.DetailEdit) (repo.DetailResult, error) {
				return svc.SaveDetail(sc, item.ID, edit, key, now)
			}
			before := get()
			fields, err := item.AsUpdate()
			require.NoError(t, err)
			fields.Name = "Family car"
			fields.SerialNumber = "old-serial"
			edit := repo.DetailEdit{FieldToken: before.FieldToken, Item: &fields, ChangeSerial: true, RequestKey: uuid.NewString(), ChangeVIN: true,
				Vehicle: &repo.VehicleUpdate{Kind: catalogAutomobile, VIN: fixtureVIN}}
			// A profile failure after the inventory update rolls back both.
			_, err = save(edit)
			require.ErrorIs(t, err, repo.ErrVehicleReview)
			require.Equal(t, before.FieldToken, get().FieldToken)
			require.Zero(t, f.client.ItemEditReceipt.Query().CountX(sc))
			edit.Vehicle.ReviewIdentifiers = true
			require.NoError(t, f.repos.Entities.TouchUpdatedAt(sc, sc.GID, item.ID))
			require.Equal(t, before.FieldToken, get().FieldToken)
			result, err := save(edit)
			require.NoError(t, err)
			require.Equal(t, 1, result.VehicleRevision)
			retry, err := save(edit)
			require.NoError(t, err)
			require.True(t, result.UpdatedAt.Equal(retry.UpdatedAt))
			require.Equal(t, 1, f.client.ItemEditReceipt.Query().CountX(sc))
			receipt := f.client.ItemEditReceipt.Query().OnlyX(sc)
			require.False(t, receipt.Pending)
			require.NotContains(t, receipt.ResultRef, fixtureVIN)
			fields.Name = "Changed payload"
			_, err = save(edit)
			require.ErrorIs(t, err, repo.ErrOptimisticConflict)
			edit.RequestKey = uuid.NewString()
			_, err = save(edit)
			require.ErrorIs(t, err, repo.ErrOptimisticConflict)
			after := get()
			require.Equal(t, "Family car", after.Item.Name)
			require.Nil(t, after.Item.SerialNumber)
			encoded, err := json.Marshal(after)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), fixtureVIN)
			require.NotContains(t, string(encoded), "old-serial")
			// A stale profile edit invalidates an inventory-only draft too.
			update := repo.VehicleUpdate{Kind: catalogAutomobile, Capabilities: &after.Vehicle.Capabilities, ExpectedRevision: 1}
			update.Trim = "Sport"
			_, err = save(repo.DetailEdit{FieldToken: after.FieldToken, Vehicle: &update, RequestKey: uuid.NewString()})
			require.NoError(t, err)
			fields.SerialNumber = ""
			inventory := repo.DetailEdit{FieldToken: after.FieldToken, Item: &fields, RequestKey: uuid.NewString()}
			_, err = save(inventory)
			require.ErrorIs(t, err, repo.ErrOptimisticConflict)
			inventory.FieldToken = get().FieldToken
			_, err = svc.SaveDetail(sc, item.ID, inventory, []byte(uuid.NewString()), now)
			require.ErrorIs(t, err, repo.ErrOptimisticConflict)
			require.NoError(t, f.client.Group.UpdateOneID(sc.GID).SetGarageEnabled(false).Exec(sc))
			_, err = save(inventory)
			require.NoError(t, err)
			vehicle, err := svc.Vehicle(sc, item.ID, true, true)
			require.NoError(t, err)
			require.Equal(t, fixtureVIN, vehicle.Profile.Identifiers.VIN)
			require.Equal(t, "old-serial", vehicle.Profile.Identifiers.ItemSerial)
			require.Equal(t, "Sport", vehicle.Profile.Trim)
			require.Equal(t, 2, vehicle.Profile.Revision)
			_, err = save(edit)
			require.ErrorIs(t, err, repo.ErrGarageDisabled)
			require.NoError(t, f.repos.Entities.RecoverDetailEdits(sc, now.Add(31*24*time.Hour)))
			require.Zero(t, f.client.ItemEditReceipt.Query().CountX(sc))
		})
	}
}

func TestAtomicCableDetailEdit(t *testing.T) {
	const markedLength = "marked"
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			sc.Context = repo.WithCableActor(sc, sc.UID, repo.CableWrite)
			require.NoError(t, f.client.Group.UpdateOneID(sc.GID).SetCablesEnabled(true).Exec(sc))
			key := []byte(uuid.NewString())
			draft, err := f.svc.Garage.DetailDraft(sc, item.ID, key)
			require.NoError(t, err)
			fields, err := item.AsUpdate()
			require.NoError(t, err)
			fields.Name = "Workshop wire"
			edit := repo.DetailEdit{FieldToken: draft.FieldToken, RequestKey: uuid.NewString(), Item: &fields,
				Cable: &repo.CableSave{Profile: cables.Profile{Kind: cables.Spool, LengthMM: new(int64(30480)), LengthEvidence: markedLength}}}
			now := time.Now()
			readOnly := sc
			readOnly.Context = repo.WithCableActor(sc, sc.UID, repo.CableRead)
			_, err = f.svc.Garage.SaveDetail(readOnly, item.ID, edit, key, now)
			require.ErrorIs(t, err, repo.ErrCableAccess)
			result, err := f.svc.Garage.SaveDetail(sc, item.ID, edit, key, now)
			require.NoError(t, err)
			require.Equal(t, int64(1), result.CableRevision)
			after, err := f.svc.Garage.DetailDraft(sc, item.ID, key)
			require.NoError(t, err)
			require.Equal(t, fields.Name, after.Item.Name)
			require.Equal(t, cables.Spool, after.Cable.Profile.Kind)
			_, err = f.svc.Garage.SaveDetail(readOnly, item.ID, edit, key, now)
			require.ErrorIs(t, err, repo.ErrCableAccess)
		})
	}
}

// Inject errors after SQL writes up to and including receipt insertion.
func TestAtomicDetailFaults(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			key := []byte(uuid.NewString())
			get := func() repo.DetailDraft {
				d, err := f.svc.Garage.DetailDraft(sc, item.ID, key)
				require.NoError(t, err)
				return d
			}
			draft := get()
			fields, err := item.AsUpdate()
			require.NoError(t, err)
			fields.Name = "After upgrade"
			edit := repo.DetailEdit{FieldToken: draft.FieldToken, RequestKey: uuid.NewString(), Item: &fields, Vehicle: &repo.VehicleUpdate{Kind: catalogAutomobile}}
			fault := errors.New("injected after write")
			var step, stop int
			var receipt bool
			f.client.Use(func(next ent.Mutator) ent.Mutator {
				return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
					v, err := next.Mutate(ctx, m)
					if err == nil && stop > 0 {
						step++
						if step == stop {
							_, receipt = m.(*ent.ItemEditReceiptMutation)
							return nil, fault
						}
					}
					return v, err
				})
			})
			now := time.Now()
			for stop = 1; !receipt && stop < 40; stop++ {
				step = 0
				_, err = f.svc.Garage.SaveDetail(sc, item.ID, edit, key, now)
				require.ErrorIs(t, err, fault, "write %d", stop)
				require.Equal(t, draft.FieldToken, get().FieldToken)
				require.Zero(t, f.client.ItemEditReceipt.Query().CountX(sc))
			}
			require.True(t, receipt)
			stop = 0
			_, err = f.svc.Garage.SaveDetail(sc, item.ID, edit, key, now)
			require.NoError(t, err)
			row := f.client.ItemEditReceipt.Query().OnlyX(sc)
			require.NoError(t, row.Update().SetPending(true).Exec(sc))
			require.NoError(t, f.repos.Entities.RecoverDetailEdits(sc, now))
			require.False(t, f.client.ItemEditReceipt.Query().OnlyX(sc).Pending)
			db := f.client.Sql()
			require.NoError(t, goose.DownTo(db, driver, 20261231000038))
			// Read only the name: the downgraded schema lacks entity columns added by later migrations.
			require.Equal(t, fields.Name, f.client.Entity.Query().Where(entity.ID(item.ID)).Select(entity.FieldName).StringX(sc))
			require.NoError(t, goose.Up(db, driver))
			require.Zero(t, f.client.ItemEditReceipt.Query().CountX(sc))
			require.Equal(t, 1, get().Vehicle.Revision)
		})
	}
}

func TestAtomicDetailConcurrentEditors(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			sc, item := usageFixture(t, f)
			key := []byte(uuid.NewString())
			d, err := f.svc.Garage.DetailDraft(sc, item.ID, key)
			require.NoError(t, err)
			fields, err := item.AsUpdate()
			require.NoError(t, err)
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, name := range []string{"Silver", "Blue"} {
				go func() {
					input := fields
					input.Name = name
					<-start
					_, err := f.svc.Garage.SaveDetail(sc, item.ID, repo.DetailEdit{Item: &input, FieldToken: d.FieldToken, RequestKey: uuid.NewString()}, key, time.Now())
					results <- err
				}()
			}
			close(start)
			first, second := <-results, <-results
			if first != nil {
				first, second = second, first
			}
			require.NoError(t, first)
			require.ErrorIs(t, second, repo.ErrOptimisticConflict)
			require.Equal(t, 1, f.client.ItemEditReceipt.Query().CountX(sc))
		})
	}
}
