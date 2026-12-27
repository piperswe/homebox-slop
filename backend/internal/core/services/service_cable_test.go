package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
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
