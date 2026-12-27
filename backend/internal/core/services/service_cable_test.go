package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

func TestCableFoundation(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := context.Background()
			var group *ent.Group
			var item repo.EntityOut
			f := newGarageFixtureFrom(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000020, func(prior garageFixture) {
				var err error
				group, err = prior.client.Group.Create().SetName("Existing collection").Save(ctx)
				require.NoError(t, err)
				item, err = prior.repos.Entities.Create(ctx, group.ID, repo.EntityCreate{Name: "Original", Quantity: 1})
				require.NoError(t, err)
			})
			db := f.client
			g, err := db.Group.Get(ctx, group.ID)
			require.NoError(t, err)
			require.False(t, g.CablesEnabled)
			require.Zero(t, db.CableProfile.Query().CountX(ctx))
			got, err := f.repos.Entities.GetOneByGroup(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Equal(t, item.Name, got.Name)
			profile := func() *ent.CableProfileCreate {
				return db.CableProfile.Create().SetGroupID(g.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false)
			}
			p, err := profile().Save(ctx)
			require.NoError(t, err)
			require.Error(t, profile().Exec(ctx))
			evidence, err := db.CableEvidence.Create().SetProfileID(p.ID).SetGroupID(g.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetCitation("").SetNotes("").Save(ctx)
			require.NoError(t, err)
			observation := func(status string) *ent.CableAssertionCreate {
				return db.CableAssertion.Create().SetGroupID(g.ID).SetProfileID(p.ID).SetEvidenceID(evidence.ID).SetPropertyKey("usb.rate").SetFamily("usb").SetVersion(1).SetStatus(status).SetValueKind("number").SetUnit("bit/s").SetObservedAt(time.Now()).SetIsCurrent(true)
			}
			require.NoError(t, observation("unreadable").Exec(ctx))
			require.Error(t, observation("unreadable").SetNumberValue(0).Exec(ctx))
			require.Error(t, observation("known").Exec(ctx))
			require.Error(t, observation("known").SetBoolValue(true).Exec(ctx))
			require.NoError(t, observation("known").SetNumberValue(40_000_000_000).Exec(ctx))
		})
	}
}

func TestCableArchive(t *testing.T) {
	for _, pair := range [][2]string{{config.DriverSqlite3, config.DriverSqlite3}, {config.DriverSqlite3, config.DriverPostgres}, {config.DriverPostgres, config.DriverSqlite3}} {
		t.Run(pair[0]+"-"+pair[1], func(t *testing.T) {
			ctx := context.Background()
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			from := newGarageFixture(t, pair[0], dsn, 0)
			to := newGarageFixture(t, pair[1], dsn, 0)
			src, err := from.repos.Groups.GroupCreate(ctx, "Source", uuid.Nil)
			require.NoError(t, err)
			require.NoError(t, from.client.Group.UpdateOneID(src.ID).SetCablesEnabled(true).Exec(ctx))
			item, err := from.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Cable", Quantity: 1})
			require.NoError(t, err)
			p, err := from.client.CableProfile.Create().SetGroupID(src.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Save(ctx)
			require.NoError(t, err)
			ev, err := from.client.CableEvidence.Create().SetGroupID(src.ID).SetProfileID(p.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetCitation("").SetNotes("").Save(ctx)
			require.NoError(t, err)
			require.NoError(t, from.client.CableAssertion.Create().SetProfileID(p.ID).SetEvidenceID(ev.ID).SetGroupID(src.ID).SetPropertyKey("future.rate").SetFamily("usb").SetVersion(2).SetStatus("supported").SetValueKind("number").SetNumberValue(40_000_000_000).SetUnit("bit/s").SetObservedAt(time.Now()).SetIsCurrent(true).Exec(ctx))
			exp, err := from.repos.Exports.Create(ctx, src.ID)
			require.NoError(t, err)
			path, _, err := from.svc.Exports.buildArtifact(ctx, exp.ID, src.ID)
			require.NoError(t, err)
			bucket, err := blob.OpenBucket(ctx, from.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = bucket.Close() }()
			data, err := bucket.ReadAll(ctx, from.repos.Attachments.GetFullPath(path))
			require.NoError(t, err)
			dst, err := to.repos.Groups.GroupCreate(ctx, "Target", uuid.Nil)
			require.NoError(t, err)
			owner, err := to.repos.Users.Create(ctx, repo.UserCreate{Name: "Owner", Email: "owner@example.test", DefaultGroupID: dst.ID, IsOwner: true})
			require.NoError(t, err)
			target, err := blob.OpenBucket(ctx, to.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = target.Close() }()
			key := dst.ID.String() + "/imports/" + uuid.NewString() + ".zip"
			require.NoError(t, target.WriteAll(ctx, to.repos.Attachments.GetFullPath(key), data, nil))
			job, err := to.repos.Exports.CreateImport(ctx, dst.ID, key, int64(len(data)), "USD")
			require.NoError(t, err)
			to.svc.Exports.RunImport(ctx, dst.ID, owner.ID, job.ID)
			out, err := to.repos.Exports.Get(ctx, dst.ID, job.ID)
			require.NoError(t, err)
			require.Equal(t, "completed", out.Status, out.Error)
			require.True(t, to.client.Group.GetX(ctx, dst.ID).CablesEnabled)
			restored := to.client.CableProfile.Query().OnlyX(ctx)
			require.Equal(t, dst.ID, restored.GroupID)
			require.NotEqual(t, item.ID, restored.EntityID)
			value := to.client.CableAssertion.Query().OnlyX(ctx)
			require.Equal(t, restored.ID, value.ProfileID)
			require.Equal(t, to.client.CableEvidence.Query().OnlyX(ctx).ID, value.EvidenceID)
			require.Equal(t, "future.rate", value.PropertyKey)
			require.Equal(t, int64(40_000_000_000), *value.NumberValue)
		})
	}
}
