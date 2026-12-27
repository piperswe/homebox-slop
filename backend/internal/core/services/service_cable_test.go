package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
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
			job, err := to.repos.Exports.CreateImport(repo.WithCableActor(ctx, owner.ID, repo.CableWrite), dst.ID, key, int64(len(data)), "USD")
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

func TestDisabledCableLifecycle(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := context.Background()
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			g, err := f.repos.Groups.GroupCreate(ctx, "Archive", uuid.Nil)
			require.NoError(t, err)
			create := func(name string, asset repo.AssetID) repo.EntityOut {
				item, err := f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: name, Quantity: 1, AssetID: asset})
				require.NoError(t, err)
				return item
			}
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Owner", Email: "owner@example.test", DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = repo.WithCableActor(ctx, owner.ID, repo.CableWrite)
			cable := create("Cable", 1)
			device := create("Device", 2)
			create("Legacy duplicate", 2)
			p, err := f.client.CableProfile.Create().SetGroupID(g.ID).SetEntityID(cable.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Save(ctx)
			require.NoError(t, err)
			require.ErrorIs(t, f.repos.Entities.Patch(ctx, g.ID, cable.ID, repo.EntityPatch{Quantity: new(2.0)}), repo.ErrCableIdentity)
			_, err = f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Collision", Quantity: 1, AssetID: 1})
			require.ErrorIs(t, err, repo.ErrCableAsset)
			end, err := f.client.CableEndpoint.Create().SetGroupID(g.ID).SetProfileID(p.ID).SetOrdinal(0).SetLabel("A").SetConnectorKey("usb.c").SetTermination("plug").SetSubtype("").SetRole("unknown").SetDetails("").Save(ctx)
			require.NoError(t, err)
			port, err := f.client.CablePort.Create().SetGroupID(g.ID).SetEntityID(device.ID).SetLabel("Power").SetConnectorKey("usb.c").SetTermination("receptacle").SetRole("unknown").SetDetails("").SetRevision(1).Save(ctx)
			require.NoError(t, err)
			connect := func() *ent.CableLinkCreate {
				return f.client.CableLink.Create().SetGroupID(g.ID).SetEndpointID(end.ID).SetPortID(port.ID).SetConnectedAt(time.Now()).SetSnapshot("A to Power").SetRevision(1)
			}
			link, err := connect().Save(ctx)
			require.NoError(t, err)
			require.Error(t, connect().Exec(ctx))
			preview, err := f.repos.Entities.DeletionPreview(ctx, g.ID, device.ID)
			require.NoError(t, err)
			require.NotNil(t, preview.Cables)
			require.ErrorIs(t, f.repos.Entities.DeleteWithGarageConfirmation(ctx, g.ID, device.ID, true), repo.ErrCableLinks)
			require.NoError(t, f.repos.Entities.Patch(ctx, g.ID, cable.ID, repo.EntityPatch{Archived: new(true)}))
			require.NotNil(t, f.client.CableLink.GetX(ctx, link.ID).DisconnectedAt)
			require.NoError(t, f.repos.Entities.Patch(ctx, g.ID, cable.ID, repo.EntityPatch{Archived: new(false)}))
			second, err := connect().Save(ctx)
			require.NoError(t, err)
			require.ErrorIs(t, f.repos.Entities.DeleteWithConfirmation(ctx, g.ID, device.ID, false, preview.Cables.Confirmation), repo.ErrCableLinks)
			current, err := f.repos.Entities.DeletionPreview(ctx, g.ID, device.ID)
			require.NoError(t, err)
			require.NoError(t, f.repos.Entities.DeleteWithConfirmation(ctx, g.ID, device.ID, false, current.Cables.Confirmation))
			history := f.client.CableLink.GetX(ctx, second.ID)
			require.Nil(t, history.PortID)
			require.NotNil(t, history.DisconnectedAt)
			require.Equal(t, "A to Power", history.Snapshot)
			_, err = f.repos.Entities.WipeInventory(ctx, g.ID, true, true, true)
			require.NoError(t, err)
			require.Zero(t, f.client.CableLink.Query().CountX(ctx))
			require.Zero(t, f.client.CableProfile.Query().CountX(ctx))
		})
	}
}

func TestCableCredentialPermissions(t *testing.T) {
	f := newGarageFixture(t, config.DriverSqlite3, "", 0)
	ctx := context.Background()
	g, err := f.repos.Groups.GroupCreate(ctx, "Cable access", uuid.Nil)
	require.NoError(t, err)
	owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Owner", Email: "owner@example.test", DefaultGroupID: g.ID, IsOwner: true})
	require.NoError(t, err)
	member, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Member", Email: "member@example.test", DefaultGroupID: g.ID})
	require.NoError(t, err)
	admin := SetUserCtx(ctx, &owner, "")
	viewer := SetUserCtx(ctx, &member, "")
	require.NoError(t, f.repos.Groups.SetCableViewer(admin, g.ID, member.ID, true))
	require.NoError(t, f.repos.Groups.CableAccess(viewer, g.ID, false))
	require.ErrorIs(t, f.repos.Groups.CableAccess(viewer, g.ID, true), repo.ErrCableAccess)
	require.ErrorIs(t, f.repos.Groups.SetCableViewer(viewer, g.ID, member.ID, false), repo.ErrCableAccess)
	require.ErrorIs(t, f.repos.Groups.CableAccess(admin, uuid.New(), false), repo.ErrCableAccess)
	key := []byte(uuid.NewString())
	_, err = f.repos.APIKeys.Create(ctx, owner.ID, "Legacy", key, nil)
	require.NoError(t, err)
	user, _, err := f.repos.APIKeys.GetUserFromToken(ctx, key)
	require.NoError(t, err)
	restricted := SetUserCtx(ctx, &user, "")
	require.ErrorIs(t, f.repos.Groups.CableAccess(restricted, g.ID, false), repo.ErrCableAccess)
	require.NoError(t, f.repos.Exports.CheckCableExport(restricted, g.ID))
	job, err := f.repos.Exports.Create(ctx, g.ID)
	require.NoError(t, err)
	require.NoError(t, f.repos.Exports.MarkCableArchive(ctx, g.ID, job.ID))
	require.ErrorIs(t, f.repos.Exports.CheckCableExport(restricted, g.ID), repo.ErrCableAccess)
	credential, err := f.repos.FederatedCreds.Create(ctx, owner.ID, repo.FederatedCredentialCreate{Name: "Workload", Issuer: "https://example.test", Subject: "test-workload", Audience: "homebox-test", CableScope: repo.CableRead})
	require.NoError(t, err)
	token := []byte(uuid.NewString())
	require.NoError(t, f.repos.FederatedCreds.CreateToken(ctx, credential.ID, token, time.Now().Add(time.Hour)))
	workload, _, err := f.repos.FederatedCreds.GetUserFromToken(ctx, token)
	require.NoError(t, err)
	delegated := SetUserCtx(ctx, &workload, "")
	require.NoError(t, f.repos.Groups.CableAccess(delegated, g.ID, false))
	require.ErrorIs(t, f.repos.Groups.CableAccess(delegated, g.ID, true), repo.ErrCableAccess)
}

func TestCableCommands(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Cables", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: "Owner", Email: "owner@example.test", DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			e := f.repos.Entities
			item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Lead", Quantity: 1})
			require.NoError(t, err)
			tip, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Modular tip", Quantity: 1})
			require.NoError(t, err)
			a, b, config := uuid.New(), uuid.New(), uuid.New()
			input := repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{
				Kind: "modular_cable", LengthEvidence: "marked", LengthMM: new(int64(1000)),
				Endpoints:      []cables.Endpoint{{ID: a, Label: "A", Connector: "usb.c", Termination: "plug", Role: "input"}, {ID: b, Label: "B", Connector: "modular.tip", Termination: "tip_interface", Role: "output"}},
				Configurations: []cables.Configuration{{ID: config, Label: "USB-C", Tips: []cables.Tip{{ItemID: &tip.ID, InterfaceID: b}}}},
				Paths:          []cables.Path{{ID: uuid.New(), From: a, To: b, Direction: "forward", Kind: "conversion", ConfigurationID: &config, Converter: &cables.Converter{OutputMV: new(int64(5000))}, Channels: []cables.Channel{{Signal: "power"}}}},
			}}
			save := func() (repo.CableDetail, error) { return e.SaveCable(ctx, g.ID, item.ID, input, true) }
			_, err = save()
			require.ErrorIs(t, err, repo.ErrCableDisabled)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			other, err := f.repos.Groups.GroupCreate(ctx, "Foreign", uuid.Nil)
			require.NoError(t, err)
			foreign, err := e.Create(ctx, other.ID, repo.EntityCreate{Name: "Foreign tip", Quantity: 1})
			require.NoError(t, err)
			input.Profile.Configurations[0].Tips[0].ItemID = &foreign.ID
			_, err = save()
			require.Error(t, err)
			require.Zero(t, f.client.CableProfile.Query().CountX(ctx))
			require.Zero(t, f.client.CableReceipt.Query().CountX(ctx))
			input.Profile.Configurations[0].Tips[0].ItemID = &tip.ID
			saved, err := save()
			require.NoError(t, err)
			require.Equal(t, int64(5000), *saved.Profile.Paths[0].Converter.OutputMV)
			require.Equal(t, tip.Name, saved.Profile.Configurations[0].Tips[0].Snapshot)
			require.Equal(t, "power", saved.Profile.Paths[0].Channels[0].Signal)
			replay, err := save()
			require.NoError(t, err)
			require.Equal(t, saved, replay)
			input.Profile.Colors = "blue"
			_, err = save()
			require.ErrorIs(t, err, repo.ErrCableConflict)
			input.RequestKey = uuid.NewString()
			input.ExpectedRevision = 1
			updated, err := save()
			require.NoError(t, err)
			require.Equal(t, int64(2), updated.Revision)
			input.RequestKey = uuid.NewString()
			_, err = save()
			require.ErrorIs(t, err, repo.ErrCableConflict)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(false).Exec(ctx))
			_, err = e.CableProfile(ctx, g.ID, item.ID)
			require.ErrorIs(t, err, repo.ErrCableDisabled)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			got, err := e.CableProfile(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Equal(t, updated, got)
		})
	}
}
