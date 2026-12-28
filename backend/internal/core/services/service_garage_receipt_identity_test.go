package services

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecommandreceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestGarageCommandReceiptGroupIdentityIsImmutable(t *testing.T) {
	for _, dialect := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(dialect, func(t *testing.T) {
			f := newGarageFixture(t, dialect, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			src, err := f.client.Group.Create().SetName("Source fixture").SetGarageEnabled(true).Save(ctx)
			require.NoError(t, err)
			dst, err := f.client.Group.Create().SetName("Destination fixture").SetGarageEnabled(true).Save(ctx)
			require.NoError(t, err)
			now := time.Now().UTC()
			cmd := repo.GarageCommand{Caller: "receipt-test-principal", Name: "receipt-test-command", Key: "same-key", Digest: "same-payload"}
			writes := 0
			apply := func(*ent.Tx) (string, error) { writes++; return uuid.NewString(), nil }
			original, replay, err := f.svc.Garage.Command(ctx, src.ID, now, cmd, apply)
			require.NoError(t, err)
			require.False(t, replay)
			receipt, err := f.client.GarageCommandReceipt.Query().Where(garagecommandreceipt.GroupID(src.ID)).Only(ctx)
			require.NoError(t, err)

			// Even an explicit mutation of the generated low-level field must not
			// persist a different tenant. The public update and inverse add builders
			// must not expose a tenant-moving method either.
			update := f.client.GarageCommandReceipt.UpdateOneID(receipt.ID)
			update.Mutation().SetGroupID(dst.ID)
			_, _ = update.Save(ctx)
			for _, builder := range []any{update, f.client.GarageCommandReceipt.Update()} {
				for _, method := range []string{"SetGroupID", "SetGroup", "SetNillableGroupID", "ClearGroup"} {
					_, exists := reflect.TypeOf(builder).MethodByName(method)
					assert.False(t, exists, "%T exposes %s", builder, method)
				}
			}
			for _, builder := range []any{f.client.Group.Create(), f.client.Group.Update(), f.client.Group.UpdateOneID(dst.ID)} {
				for _, method := range []string{"AddGarageCommandReceiptIDs", "AddGarageCommandReceipts", "RemoveGarageCommandReceiptIDs", "ClearGarageCommandReceipts"} {
					_, exists := reflect.TypeOf(builder).MethodByName(method)
					assert.False(t, exists, "%T exposes %s", builder, method)
				}
			}
			current, err := f.client.GarageCommandReceipt.Get(ctx, receipt.ID)
			require.NoError(t, err)
			require.Equal(t, src.ID, current.GroupID)
			retry, replay, err := f.svc.Garage.Command(ctx, src.ID, now.Add(time.Second), cmd, apply)
			require.NoError(t, err)
			assert.True(t, replay)
			assert.Equal(t, original, retry)
			assert.Equal(t, 1, writes)
			separate, replay, err := f.svc.Garage.Command(ctx, dst.ID, now.Add(time.Second), cmd, apply)
			require.NoError(t, err)
			assert.False(t, replay)
			assert.NotEqual(t, original, separate)
			assert.Equal(t, 2, writes)
			require.NoError(t, f.client.Group.DeleteOneID(src.ID).Exec(ctx))
			_, err = f.client.GarageCommandReceipt.Get(ctx, receipt.ID)
			assert.True(t, ent.IsNotFound(err), "receipt should still cascade with its collection: %v", err)
		})
	}
}
