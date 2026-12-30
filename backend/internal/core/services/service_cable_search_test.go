package services

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestCableLibrarySearch(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			var db *sql.DB
			f := newGarageFixtureWithDB(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0, nil, func(driver, dsn string) (*sql.DB, error) {
				var err error
				db, err = sql.Open(driver, dsn)
				return db, err
			})
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Library", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			first, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Ordinary", Quantity: 1})
			require.NoError(t, err)
			kind, err := f.client.Entity.GetX(ctx, first.ID).QueryEntityType().OnlyID(ctx)
			require.NoError(t, err)
			count, profileCount := 100, 30
			bench := os.Getenv("HOMEBOX_CABLE_BENCHMARK") == "1"
			if bench {
				count, profileCount = 10000, 3000
			}
			seedCableSearch(t, f.client, g.ID, kind, count, profileCount)
			q := repo.CableQuery{Limit: 10, RankText: "optional ranking", Specification: cables.Specification{From: cables.EndFilter{Connector: fixtureUSBC}, To: cables.EndFilter{Connector: fixtureUSBC}, Requirements: []cables.Requirement{{Property: "usb.rate", Unit: "bit/s", NumberValue: new(int64(40000000000)), Comparator: "gte", Evidence: cables.Marker}}}}
			search := func() repo.CablePage {
				page, err := f.repos.Entities.SearchCables(ctx, g.ID, q)
				require.NoError(t, err)
				return page
			}
			counts, err := f.repos.Entities.CableCounts(ctx, g.ID)
			require.NoError(t, err)
			require.Equal(t, profileCount, counts.Profiles)
			require.Zero(t, counts.Installed)
			page := search()
			require.False(t, page.Ranked)
			require.Equal(t, profileCount/2, page.Total)
			require.Len(t, page.Items, 10)
			q.Offset = 10
			next := search()
			seen := map[uuid.UUID]bool{}
			for _, r := range append(page.Items, next.Items...) {
				require.False(t, seen[r.Item.ID])
				seen[r.Item.ID] = true
			}
			q.Offset = 0
			q.Requirements[0].Evidence = cables.Verified
			require.Zero(t, search().Total)
			if !bench {
				parent, err := f.repos.Entities.CreateContainer(ctx, g.ID, repo.EntityCreate{Name: "Parent", Quantity: 1})
				require.NoError(t, err)
				physical, err := f.repos.Entities.CreateContainer(ctx, g.ID, repo.EntityCreate{Name: "Physical", Quantity: 1})
				require.NoError(t, err)
				lead := page.Items[0].Item.ID
				require.NoError(t, f.client.Entity.UpdateOneID(lead).SetParentID(parent.ID).SetLocationID(physical.ID).Exec(repo.FixtureCtx(ctx)))
				q.Requirements[0].Evidence = cables.Marker
				for _, nested := range []bool{false, true} {
					q.Subtree = nested
					q.LocationID = &parent.ID
					require.Zero(t, search().Total)
					q.LocationID = &physical.ID
					require.Equal(t, 1, search().Total)
				}
				require.NoError(t, f.client.Entity.UpdateOneID(lead).ClearLocation().Exec(repo.FixtureCtx(ctx)))
				q.LocationID = &parent.ID
				q.Subtree = false
				require.Equal(t, 1, search().Total)
				return
			}
			q.Requirements[0].Evidence = cables.Marker
			q.Limit = 50
			q.RankText = ""
			_, err = db.ExecContext(ctx, "ANALYZE")
			require.NoError(t, err)
			prefix := "EXPLAIN "
			if driver == config.DriverSqlite3 {
				prefix = "EXPLAIN QUERY PLAN "
			}
			plan, err := db.QueryContext(ctx, rebindPlaceholders(prefix+"SELECT p.id FROM cable_profiles p WHERE p.group_id=? AND EXISTS (SELECT 1 FROM cable_assertions a WHERE a.profile_id=p.id AND a.group_id=? AND a.property_key='usb.rate' AND a.is_current=true AND a.number_value>=40000000000) ORDER BY p.id LIMIT 500", driver), g.ID, g.ID)
			require.NoError(t, err)
			defer func() { require.NoError(t, plan.Close()) }()
			for plan.Next() {
				var line string
				if driver == config.DriverSqlite3 {
					var a, b, c int
					err = plan.Scan(&a, &b, &c, &line)
				} else {
					err = plan.Scan(&line)
				}
				require.NoError(t, err)
				t.Log(line)
			}
			require.NoError(t, plan.Err())

			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			var durations []time.Duration
			for range 20 {
				start := time.Now()
				result := search()
				durations = append(durations, time.Since(start))
				require.Equal(t, 1500, result.Total)
			}
			runtime.ReadMemStats(&after)
			slices.Sort(durations)
			t.Logf("10k/3k p95=%s allocated=%d bytes/search", durations[18], (after.TotalAlloc-before.TotalAlloc)/20)
		})
	}
}

func seedCableSearch(t *testing.T, db *ent.Client, gid, kind uuid.UUID, count, profiles int) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	for start := 1; start < count; start += 100 {
		var items []*ent.EntityCreate
		var leads []*ent.CableProfileCreate
		var ends []*ent.CableEndpointCreate
		var evidence []*ent.CableEvidenceCreate
		var facts []*ent.CableAssertionCreate
		for i := start; i < min(count, start+100); i++ {
			id := uuid.New()
			items = append(items, db.Entity.Create().SetID(id).SetGroupID(gid).SetEntityTypeID(kind).SetQuantity(1).SetName(fmt.Sprintf("Lead %05d", i)).SetAssetID(int64(i+10)))
			if i > profiles {
				continue
			}
			pid, ev := uuid.New(), uuid.New()
			leads = append(leads, db.CableProfile.Create().SetID(pid).SetGroupID(gid).SetEntityID(id).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthMm(1000).SetLengthEvidence("marked").SetColors("").SetConstruction("").SetShielding("").SetJacket("").SetEnvironmentRating("").SetReserved(false))
			for j, label := range []string{"A", "B"} {
				ends = append(ends, db.CableEndpoint.Create().SetGroupID(gid).SetProfileID(pid).SetOrdinal(int64(j)).SetLabel(label).SetConnectorKey(fixtureUSBC).SetRole("unknown").SetTermination("plug").SetSubtype("").SetDetails(""))
			}
			evidence = append(evidence, db.CableEvidence.Create().SetID(ev).SetGroupID(gid).SetProfileID(pid).SetSourceClass("marker").SetObservedAt(now).SetOutcome("pass").SetCitation("").SetNotes(""))
			facts = append(facts, db.CableAssertion.Create().SetGroupID(gid).SetProfileID(pid).SetEvidenceID(ev).SetPropertyKey("usb.rate").SetFamily("usb").SetVersion(1).SetStatus("supported").SetValueKind("number").SetNumberValue(int64(20000000000*(1+i%2))).SetUnit("bit/s").SetObservedAt(now).SetIsCurrent(true))
		}
		require.NoError(t, db.Entity.CreateBulk(items...).Exec(repo.FixtureCtx(ctx)))
		if len(leads) == 0 {
			continue
		}
		require.NoError(t, db.CableProfile.CreateBulk(leads...).Exec(repo.FixtureCtx(ctx)))
		require.NoError(t, db.CableEndpoint.CreateBulk(ends...).Exec(ctx))
		require.NoError(t, db.CableEvidence.CreateBulk(evidence...).Exec(ctx))
		require.NoError(t, db.CableAssertion.CreateBulk(facts...).Exec(ctx))
	}
}
