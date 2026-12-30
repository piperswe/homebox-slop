package services

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"strings"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablerun"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"gocloud.dev/blob"
)

const cableOwnerName = "Cable owner"
const fixtureUSBC = "usb.c"
const savePort = "save_port"
const fixtureInput = "input"
const fixtureOutput = "output"
const cableOwnerEmail = "owner@example.test"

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
			p, err := profile().Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			require.Error(t, profile().Exec(repo.FixtureCtx(ctx)))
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
	const (
		cleanArchive     = "clean"
		legacyArchive    = "legacy"
		ambiguousArchive = "ambiguous"
		strictArchive    = "strict-v20"
	)
	for _, tc := range []struct{ source, target, variant string }{
		{config.DriverSqlite3, config.DriverSqlite3, cleanArchive},
		{config.DriverSqlite3, config.DriverPostgres, cleanArchive},
		{config.DriverPostgres, config.DriverSqlite3, cleanArchive},
		{config.DriverPostgres, config.DriverPostgres, cleanArchive},
		{config.DriverSqlite3, config.DriverPostgres, legacyArchive},
		{config.DriverPostgres, config.DriverSqlite3, legacyArchive},
		{config.DriverSqlite3, config.DriverSqlite3, ambiguousArchive},
		{config.DriverPostgres, config.DriverPostgres, ambiguousArchive},
		{config.DriverSqlite3, config.DriverPostgres, strictArchive},
		{config.DriverPostgres, config.DriverSqlite3, strictArchive},
	} {
		t.Run(tc.source+"-"+tc.target+"-"+tc.variant, func(t *testing.T) {
			ctx := context.Background()
			dsn := os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN")
			from := newGarageFixture(t, tc.source, dsn, 0)
			to := newGarageFixture(t, tc.target, dsn, 0)
			src, err := from.repos.Groups.GroupCreate(ctx, "Source", uuid.Nil)
			require.NoError(t, err)
			require.NoError(t, from.client.Group.UpdateOneID(src.ID).SetCablesEnabled(true).Exec(ctx))
			item, err := from.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Cable", Quantity: 1})
			require.NoError(t, err)
			p, err := from.client.CableProfile.Create().SetGroupID(src.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			run, err := from.client.CableRun.Create().SetGroupID(src.ID).SetProfileID(p.ID).SetObservedAt(time.Now()).SetMethod("E-marker reader").SetOperatorLabel("Operator").SetConditions("Bench").SetOutcome("pass").SetRawText("40 Gbit/s").SetTesterSnapshot("Reader").Save(ctx)
			require.NoError(t, err)
			ev, err := from.client.CableEvidence.Create().SetRunID(run.ID).SetOutcome("pass").SetGroupID(src.ID).SetProfileID(p.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetCitation("").SetNotes("").Save(ctx)
			require.NoError(t, err)
			require.NoError(t, from.client.CableAssertion.Create().SetProfileID(p.ID).SetEvidenceID(ev.ID).SetGroupID(src.ID).SetPropertyKey("future.rate").SetFamily("usb").SetVersion(2).SetStatus("supported").SetValueKind("number").SetNumberValue(40_000_000_000).SetUnit("bit/s").SetObservedAt(time.Now()).SetIsCurrent(true).Exec(ctx))
			spool, err := from.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Coil", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, from.client.CableProfile.Create().SetGroupID(src.ID).SetEntityID(spool.ID).SetDefinitionVersion(1).SetRevision(5).SetKind(cables.Spool).SetLengthEvidence(cables.Unknown).SetColors("").SetConstruction(cables.Unknown).SetShielding(cables.Unknown).SetJacket("").SetEnvironmentRating("").SetReserved(false).Exec(repo.FixtureCtx(ctx)))
			sameTime := time.Now().UTC().Truncate(time.Second)
			entry := func(sequence int64) *ent.CableStockMovementCreate {
				return from.client.CableStockMovement.Create().SetGroupID(src.ID).SetSpoolID(spool.ID).SetSequenceNo(sequence).SetOccurredAt(sameTime).SetSnapshot("Coil").SetWasteMm(0).SetAmountMinor(0).SetCurrency("usd")
			}
			require.NoError(t, entry(1).SetOperation("measurement").SetRemainingMm(10000).Exec(ctx))
			require.NoError(t, entry(2).SetOperation("cut").SetDeltaMm(-2050).SetWasteMm(50).SetRemainingMm(7950).SetLeadID(item.ID).Exec(ctx))
			measurement := entry(3).SetOperation("measurement").SetDeltaMm(-50).SetRemainingMm(7900).SaveX(ctx)
			correction := entry(4).SetOperation("correction").SetCorrectsID(measurement.ID).SetDeltaMm(-100).SetRemainingMm(7800).SaveX(ctx)
			sourceOwner, err := from.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: src.ID, IsOwner: true})
			require.NoError(t, err)
			sourceCtx := SetUserCtx(ctx, &sourceOwner, "")
			createItem := func(name string) uuid.UUID {
				unit, createErr := from.repos.Entities.Create(sourceCtx, src.ID, repo.EntityCreate{Name: name, Quantity: 1})
				require.NoError(t, createErr)
				return unit.ID
			}
			tipID, leadID, deviceID := createItem("Tip"), createItem("Modular"), createItem("Host")
			command := modularCableFixture(tipID)
			saved, err := from.repos.Entities.SaveCable(sourceCtx, src.ID, leadID, command, true)
			require.NoError(t, err)
			routeBefore := saved.Profile.Paths[0]
			test := repo.CableTestInput{RequestKey: uuid.NewString(), ExpectedRevision: saved.Revision, ObservedAt: time.Now().UTC(), TestContext: repo.TestContext{Method: "bench", Conditions: "Tip attached"}, Measurements: []cables.Observation{
				{Scope: cables.Scope{ConfigurationID: routeBefore.ConfigurationID, PathID: &routeBefore.ID, ChannelID: routeBefore.Channels[0].ID}, Source: "load", Status: "supported", Property: "power.sustained", NumberValue: new(int64(55000)), Unit: "mW", Outcome: "pass"},
			}}
			original, err := from.repos.Entities.RecordCableTest(sourceCtx, src.ID, leadID, test)
			require.NoError(t, err)
			test.CorrectsID = original.Results[0].RunID
			test.Measurements[0].Replaces = &original.Results[0].ID
			test.Measurements[0].NumberValue = new(int64(50000))
			test.RequestKey = uuid.NewString()
			test.ExpectedRevision = original.Revision
			revised, err := from.repos.Entities.RecordCableTest(sourceCtx, src.ID, leadID, test)
			require.NoError(t, err)
			// Simulate the reciprocal links written by old releases.
			if tc.variant != cleanArchive {
				require.NoError(t, measurement.Update().SetCorrectsID(correction.ID).Exec(ctx))
				require.Len(t, revised.Results, 2)
				for _, r := range revised.Results {
					if r.SupersedesID == nil {
						continue
					}
					require.NoError(t, from.client.CableAssertion.UpdateOneID(*r.SupersedesID).SetSupersedesID(r.ID).Exec(ctx))
					require.NoError(t, from.client.CableRun.UpdateOneID(*test.CorrectsID).SetCorrectsID(*r.RunID).Exec(ctx))
					if tc.variant == ambiguousArchive {
						require.NoError(t, from.client.CableAssertion.UpdateOneID(r.ID).SetIsCurrent(false).Exec(ctx))
					}
				}
			}
			port := repo.DevicePort{ID: uuid.New(), Label: "USB", Connector: fixtureUSBC, Termination: "receptacle", Role: "device"}
			_, err = from.repos.Entities.ChangeConnection(sourceCtx, src.ID, deviceID, repo.ConnectionCommand{Action: savePort, RequestKey: uuid.NewString(), Port: &port})
			require.NoError(t, err)
			_, err = from.repos.Entities.ChangeConnection(sourceCtx, src.ID, deviceID, repo.ConnectionCommand{Action: "connect", RequestKey: uuid.NewString(), ExpectedRevision: 1, EndpointID: &command.Profile.Endpoints[0].ID, PortID: &port.ID, ConfigurationID: &command.Profile.Configurations[0].ID})
			require.NoError(t, err)
			exp, err := from.repos.Exports.Create(ctx, src.ID)
			require.NoError(t, err)
			path, _, err := from.svc.Exports.buildArtifact(ctx, exp.ID, src.ID)
			require.NoError(t, err)
			bucket, err := blob.OpenBucket(ctx, from.repos.Attachments.GetConnString())
			require.NoError(t, err)
			defer func() { _ = bucket.Close() }()
			data, err := bucket.ReadAll(ctx, from.repos.Attachments.GetFullPath(path))
			require.NoError(t, err)
			// The deliberately reciprocal correction links came from v19 or
			// earlier. A v20 archive must reject the same malformed history,
			// not silently invoke the legacy repair.
			switch tc.variant {
			case legacyArchive, ambiguousArchive:
				data = garageArchiveForVersion(t, data, 19)
			case strictArchive:
				data = garageArchiveForVersion(t, data, 20)
			}
			dst, err := to.repos.Groups.GroupCreate(ctx, "Target", uuid.Nil)
			require.NoError(t, err)
			owner, err := to.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: dst.ID, IsOwner: true})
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
			if tc.variant == ambiguousArchive || tc.variant == strictArchive {
				require.Equal(t, "failed", out.Status)
				if tc.variant == ambiguousArchive {
					require.Contains(t, out.Error, "cyclic cable correction")
				} else {
					require.Contains(t, out.Error, "invalid cable superseded assertion")
				}
				require.Zero(t, to.client.CableProfile.Query().CountX(ctx))
				require.Zero(t, to.client.CableStockMovement.Query().CountX(ctx))
				require.False(t, to.client.Group.GetX(ctx, dst.ID).CablesEnabled)
				return
			}
			require.Equal(t, "completed", out.Status, out.Error)
			restoredMeasurement := to.client.CableStockMovement.Query().Where(cablestockmovement.SequenceNo(3)).OnlyX(ctx)
			restoredCorrection := to.client.CableStockMovement.Query().Where(cablestockmovement.SequenceNo(4)).OnlyX(ctx)
			require.Nil(t, restoredMeasurement.CorrectsID)
			require.Equal(t, restoredMeasurement.ID, *restoredCorrection.CorrectsID)
			require.Equal(t, int64(7800), *restoredCorrection.RemainingMm)
			require.True(t, to.client.Group.GetX(ctx, dst.ID).CablesEnabled)
			modular := to.client.CableProfile.Query().Where(cableprofile.Kind(command.Profile.Kind)).OnlyX(ctx)
			require.NotEqual(t, leadID, modular.EntityID)
			detail, err := to.repos.Entities.CableProfile(SetUserCtx(ctx, &owner, ""), dst.ID, modular.EntityID)
			require.NoError(t, err)
			require.Len(t, detail.Profile.Configurations, 1)
			cfg := detail.Profile.Configurations[0]
			require.NotEqual(t, command.Profile.Configurations[0].ID, cfg.ID)
			require.Len(t, cfg.Tips, 1)
			require.NotEqual(t, tipID, *cfg.Tips[0].ItemID)
			require.Equal(t, "Tip", to.client.Entity.GetX(ctx, *cfg.Tips[0].ItemID).Name)
			require.Len(t, detail.Profile.Paths, 1)
			route := detail.Profile.Paths[0]
			require.Equal(t, cfg.ID, *route.ConfigurationID)
			require.Equal(t, cfg.Tips[0].InterfaceID, route.To)
			require.Equal(t, int64(5000), *route.Converter.OutputMV)
			require.Equal(t, "power", route.Channels[0].Signal)
			history, err := to.repos.Entities.CableHistory(SetUserCtx(ctx, &owner, ""), dst.ID, modular.EntityID)
			require.NoError(t, err)
			require.Len(t, history.Results, 2)
			old, corrected := history.Results[0], history.Results[1]
			if old.SupersedesID != nil {
				old, corrected = corrected, old
			}
			require.Nil(t, old.SupersedesID)
			require.Nil(t, to.client.CableRun.GetX(ctx, *old.RunID).CorrectsID)
			require.Equal(t, old.ID, *corrected.SupersedesID)
			require.NotEqual(t, original.Results[0].ID, old.ID)
			require.Equal(t, old.RunID, to.client.CableRun.GetX(ctx, *corrected.RunID).CorrectsID)
			require.Equal(t, int64(50000), *corrected.NumberValue)
			require.Equal(t, route.Channels[0].ID, corrected.ChannelID)
			require.Equal(t, route.ID, *corrected.PathID)
			require.Equal(t, cfg.ID, *corrected.ConfigurationID)
			link := to.client.CableLink.Query().OnlyX(ctx)
			require.Equal(t, dst.ID, link.GroupID)
			require.Equal(t, cfg.ID, *link.ConfigurationID)
			require.Equal(t, route.From, *link.EndpointID)
			restoredPort := to.client.CablePort.Query().OnlyX(ctx)
			require.Equal(t, restoredPort.ID, *link.PortID)
			require.NotEqual(t, deviceID, restoredPort.EntityID)
			require.Equal(t, "Host", to.client.Entity.GetX(ctx, restoredPort.EntityID).Name)
			require.Zero(t, to.client.CableReceipt.Query().CountX(ctx))
			restored := to.client.CableProfile.Query().Where(cableprofile.Kind("cable")).OnlyX(ctx)
			cut := to.client.CableStockMovement.Query().Where(cablestockmovement.SequenceNo(2)).OnlyX(ctx)
			require.Equal(t, restored.EntityID, *cut.LeadID)
			require.NotEqual(t, spool.ID, *cut.SpoolID)
			require.Equal(t, int64(7950), *cut.RemainingMm)
			require.Equal(t, dst.ID, restored.GroupID)
			require.NotEqual(t, item.ID, restored.EntityID)
			value := to.client.CableAssertion.Query().Where(cableassertion.ProfileID(restored.ID)).OnlyX(ctx)
			require.Equal(t, restored.ID, value.ProfileID)
			restoredEvidence := to.client.CableEvidence.Query().Where(cableevidence.ProfileID(restored.ID)).OnlyX(ctx)
			require.Equal(t, restoredEvidence.ID, value.EvidenceID)
			require.Equal(t, "pass", restoredEvidence.Outcome)
			restoredRun := to.client.CableRun.Query().Where(cablerun.ProfileID(restored.ID)).OnlyX(ctx)
			require.Equal(t, restoredRun.ID, *restoredEvidence.RunID)
			require.NotEqual(t, run.ID, restoredRun.ID)
			require.Equal(t, restored.ID, restoredRun.ProfileID)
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
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = repo.WithCableActor(ctx, owner.ID, repo.CableWrite)
			cable := create("Cable", 1)
			device := create("Device", 2)
			create("Legacy duplicate", 2)
			p, err := f.client.CableProfile.Create().SetGroupID(g.ID).SetEntityID(cable.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Save(repo.FixtureCtx(ctx))
			require.NoError(t, err)
			require.ErrorIs(t, f.repos.Entities.Patch(ctx, g.ID, cable.ID, repo.EntityPatch{Quantity: new(2.0)}), repo.ErrCableIdentity)
			_, err = f.repos.Entities.Create(ctx, g.ID, repo.EntityCreate{Name: "Collision", Quantity: 1, AssetID: 1})
			require.ErrorIs(t, err, repo.ErrCableAsset)
			end, err := f.client.CableEndpoint.Create().SetGroupID(g.ID).SetProfileID(p.ID).SetOrdinal(0).SetLabel("A").SetConnectorKey(fixtureUSBC).SetTermination("plug").SetSubtype("").SetRole("unknown").SetDetails("").Save(ctx)
			require.NoError(t, err)
			port, err := f.client.CablePort.Create().SetGroupID(g.ID).SetEntityID(device.ID).SetLabel("Power").SetConnectorKey(fixtureUSBC).SetTermination("receptacle").SetRole("unknown").SetDetails("").SetRevision(1).Save(ctx)
			require.NoError(t, err)
			connect := func() *ent.CableLinkCreate {
				return f.client.CableLink.Create().SetGroupID(g.ID).SetEndpointID(end.ID).SetPortID(port.ID).SetConnectedAt(time.Now()).SetSnapshot("A to Power").SetRevision(1)
			}
			photo, err := f.repos.Attachments.Create(ctx, device.ID, repo.ItemCreateAttachment{Title: "Photo", Content: strings.NewReader("sample")}, attachment.TypeManual, false)
			require.NoError(t, err)
			require.NoError(t, f.client.CableEndpoint.UpdateOne(end).SetPhotoID(photo.ID).Exec(ctx))
			blocked, err := f.repos.Entities.DeletionPreview(ctx, g.ID, device.ID)
			require.NoError(t, err)
			require.True(t, blocked.CableEvidenceInUse)
			require.ErrorIs(t, f.repos.Entities.DeleteByGroup(ctx, g.ID, device.ID), repo.ErrAttachmentReferenced)
			own, err := f.repos.Attachments.Create(ctx, cable.ID, repo.ItemCreateAttachment{Title: "Mark", Content: strings.NewReader("sample")}, attachment.TypeManual, false)
			require.NoError(t, err)
			require.NoError(t, f.client.CableEndpoint.UpdateOne(end).SetPhotoID(own.ID).Exec(ctx))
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
			require.NoError(t, f.repos.Entities.DeleteByGroup(ctx, g.ID, cable.ID))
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
	owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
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

func modularCableFixture(tipID uuid.UUID) repo.CableSave {
	a, b, config := uuid.New(), uuid.New(), uuid.New()
	return repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{
		Kind: "modular_cable", LengthEvidence: "marked", LengthMM: new(int64(1000)),
		Endpoints:      []cables.Endpoint{{ID: a, Label: "A", Connector: fixtureUSBC, Termination: "plug", Role: fixtureInput}, {ID: b, Label: "B", Connector: "modular.tip", Termination: "tip_interface", Role: fixtureOutput}},
		Configurations: []cables.Configuration{{ID: config, Label: "USB-C", Tips: []cables.Tip{{ItemID: &tipID, InterfaceID: b}}}},
		Paths:          []cables.Path{{ID: uuid.New(), From: a, To: b, Direction: "forward", Kind: "conversion", ConfigurationID: &config, Converter: &cables.Converter{OutputMV: new(int64(5000))}, Channels: []cables.Channel{{Signal: "power"}}}},
	}}
}

func TestCableCommands(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Cables", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			e := f.repos.Entities
			item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Lead", Quantity: 1})
			require.NoError(t, err)
			tip, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Modular tip", Quantity: 1})
			require.NoError(t, err)
			input := modularCableFixture(tip.ID)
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
			preview, err := e.SaveCable(repo.WithCablePreview(ctx), g.ID, item.ID, input, true)
			require.NoError(t, err)
			require.Equal(t, int64(1), preview.Revision)
			require.Zero(t, f.client.CableProfile.Query().CountX(ctx))
			require.Zero(t, f.client.CableReceipt.Query().CountX(ctx))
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

func TestCableCustomDefinitionsAndStock(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Stock", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			e := f.repos.Entities
			input := repo.CableDefinitionInput{Key: "custom.keyed", Label: "USB Type-C", Mate: fixtureUSBC, Requirements: "Keyed host only", Category: "connector", RequestKey: uuid.NewString()}
			catalog, err := e.SaveCableDefinition(ctx, g.ID, input)
			require.NoError(t, err)
			require.True(t, catalog.HasConnector(input.Key))
			require.False(t, cables.Registry().HasConnector(input.Key))
			input.Key = fixtureUSBC
			input.RequestKey = uuid.NewString()
			_, err = e.SaveCableDefinition(ctx, g.ID, input)
			require.ErrorIs(t, err, cables.ErrInvalid)
			item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Spool", Quantity: 1})
			require.NoError(t, err)
			_, err = e.SaveCable(ctx, g.ID, item.ID, repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthMM: new(int64(30480)), LengthEvidence: "marked"}}, true)
			require.NoError(t, err)
			initial, err := e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Empty(t, initial.Movements)
			m := repo.CableMeasurement{RequestKey: uuid.NewString(), ExpectedRevision: 1, RemainingMM: new(int64(10000)), Source: "Tape measure"}
			first, err := e.MeasureCable(ctx, g.ID, item.ID, m)
			require.NoError(t, err)
			again, err := e.MeasureCable(ctx, g.ID, item.ID, m)
			require.NoError(t, err)
			require.Equal(t, first, again)
			m.RequestKey = uuid.NewString()
			m.ExpectedRevision = 2
			m.CorrectsID = &first.Movements[0].ID
			m.RemainingMM = new(int64(9500))
			corrected, err := e.MeasureCable(ctx, g.ID, item.ID, m)
			require.NoError(t, err)
			require.Len(t, corrected.Movements, 2)
			require.Nil(t, corrected.Movements[1].CorrectsID)
			require.Equal(t, int64(-500), *corrected.Movements[0].DeltaMM)
			require.Equal(t, first.Movements[0].ID, *corrected.Movements[0].CorrectsID)
			edit := repo.CableSave{RequestKey: uuid.NewString(), ExpectedRevision: corrected.Revision, Profile: cables.Profile{
				Kind: "cable", LengthEvidence: cables.Unknown, Endpoints: []cables.Endpoint{
					{ID: uuid.New(), Label: "A", Connector: fixtureUSBC, Termination: "plug", Role: fixtureInput},
					{ID: uuid.New(), Label: "B", Connector: fixtureUSBC, Termination: "plug", Role: fixtureOutput},
				},
			}}
			_, err = e.SaveCable(ctx, g.ID, item.ID, edit, true)
			require.ErrorIs(t, err, repo.ErrCableStockHistory)
			require.ErrorIs(t, err, repo.ErrCableHistory)
			after, err := e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Equal(t, corrected, after)
			edit.Profile = cables.Profile{Kind: cables.Spool, LengthEvidence: "marked", LengthMM: new(int64(30480)), Colors: "red"}
			_, err = e.SaveCable(ctx, g.ID, item.ID, edit, true)
			require.NoError(t, err)
		})
	}
}

func TestCableConcurrentInventory(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Races", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			for _, op := range []string{"quantity", "type", "archive", "delete"} {
				t.Run(op, func(t *testing.T) {
					e := f.repos.Entities
					kind, err := f.repos.EntityTypes.Create(ctx, g.ID, repo.EntityTypeCreate{Name: op})
					require.NoError(t, err)
					item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Synthetic spool", EntityTypeID: kind.ID, Quantity: 1})
					require.NoError(t, err)
					start := make(chan struct{})
					result := make(chan error, 2)
					go func() {
						<-start
						_, err := e.SaveCable(ctx, g.ID, item.ID, repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthEvidence: cables.Unknown}}, true)
						result <- err
					}()
					go func() {
						<-start
						var err error
						switch op {
						case "quantity":
							err = e.Patch(ctx, g.ID, item.ID, repo.EntityPatch{Quantity: new(2.0)})
						case "type":
							_, err = f.repos.EntityTypes.Update(ctx, g.ID, repo.EntityTypeUpdate{ID: kind.ID, Name: kind.Name, IsLocation: true})
						case "archive":
							err = e.Patch(ctx, g.ID, item.ID, repo.EntityPatch{Archived: new(true)})
						case "delete":
							err = e.DeleteByGroup(ctx, g.ID, item.ID)
						}
						result <- err
					}()
					close(start)
					a, b := <-result, <-result
					require.True(t, a == nil || b == nil, "%v / %v", a, b)
					switch op {
					case "quantity", "type":
						require.True(t, a != nil || b != nil)
					case "archive":
						require.NoError(t, a)
						require.NoError(t, b)
						require.True(t, f.client.Entity.GetX(ctx, item.ID).Archived)
					case "delete":
						_, err = e.CableProfile(ctx, g.ID, item.ID)
						require.True(t, ent.IsNotFound(err))
					}
				})
			}
		})
	}
}

func TestCableTestHistory(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Cables", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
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
				Endpoints:      []cables.Endpoint{{ID: a, Label: "A", Connector: fixtureUSBC, Termination: "plug", Role: fixtureInput}, {ID: b, Label: "B", Connector: "modular.tip", Termination: "tip_interface", Role: fixtureOutput}},
				Configurations: []cables.Configuration{{ID: config, Label: "USB-C", Tips: []cables.Tip{{ItemID: &tip.ID, InterfaceID: b}}}},
				Paths:          []cables.Path{{ID: uuid.New(), From: a, To: b, Direction: "forward", Kind: "conversion", ConfigurationID: &config, Converter: &cables.Converter{OutputMV: new(int64(5000))}, Channels: []cables.Channel{{Signal: "power"}}}},
			}}

			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			d, err := e.SaveCable(ctx, g.ID, item.ID, input, true)
			require.NoError(t, err)
			path := d.Profile.Paths[0]
			scope := cables.Scope{ConfigurationID: &config, PathID: &path.ID, ChannelID: path.Channels[0].ID}
			in := repo.CableTestInput{TestContext: repo.TestContext{Method: "bench", Conditions: "A to B using camera tip"}, ObservedAt: time.Now().UTC(), ExpectedRevision: d.Revision, RequestKey: uuid.NewString(), Preview: true, Measurements: []cables.Observation{
				{Scope: scope, Source: "marker", Status: "supported", Property: "power.rating", NumberValue: new(int64(240000)), Unit: "mW", Outcome: "pass"},
				{Scope: scope, Source: "load", Status: "supported", Property: "power.sustained", NumberValue: new(int64(55000)), Unit: "mW", Outcome: "pass"},
			}}
			record := func() (repo.CableHistory, error) { return e.RecordCableTest(ctx, g.ID, item.ID, in) }
			in.Method = "FNIRSI USB-CT1"
			_, err = record()
			require.ErrorIs(t, err, cables.ErrInvalid)
			in.Method = "bench"
			preview, err := record()
			require.NoError(t, err)
			require.Len(t, preview.Results, 2)
			require.Zero(t, f.client.CableRun.Query().CountX(ctx))
			in.Preview = false
			in.Measurements[1].ChannelID = new(uuid.New())
			_, err = record()
			require.ErrorIs(t, err, cables.ErrInvalid)
			require.Zero(t, f.client.CableRun.Query().CountX(ctx))
			in.Measurements[1].ChannelID = scope.ChannelID
			saved, err := record()
			require.NoError(t, err)
			again, err := record()
			require.NoError(t, err)
			require.Equal(t, saved, again)
			summary, err := e.CableProfileOverview(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Len(t, summary.Overview.Current, 2)
			for _, row := range summary.Overview.Current {
				require.Nil(t, row.RunID)
				require.Empty(t, row.Conditions)
			}
			plain, err := e.CableProfile(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Nil(t, plain.Overview)
			require.Equal(t, 1, f.client.CableRun.Query().CountX(ctx))
			for _, r := range saved.Results {
				require.Equal(t, r.Source == "load", r.Verified)
				require.Equal(t, scope.ChannelID, r.ChannelID)
				for i, o := range in.Measurements {
					if o.Property == r.Property {
						in.Measurements[i].Replaces = &r.ID
					}
				}
			}
			in.CorrectsID = saved.Results[0].RunID
			in.Measurements[1].Outcome = "fail"
			_, err = record()
			require.ErrorIs(t, err, repo.ErrCableConflict)
			in.RequestKey = uuid.NewString()
			in.ExpectedRevision = saved.Revision
			corrected, err := record()
			require.NoError(t, err)
			require.Len(t, corrected.Results, 4)
			for _, r := range corrected.Results {
				if r.Corrected {
					require.False(t, r.Current)
				} else {
					require.NotNil(t, r.SupersedesID)
					require.Equal(t, r.Source == "load", r.NeedsRetest)
				}
				require.False(t, r.Verified)
			}
			in.ExpectedRevision = corrected.Revision
			in.RequestKey = uuid.NewString()
			_, err = record()
			require.ErrorIs(t, err, repo.ErrCableConflict)
			require.Equal(t, 2, f.client.CableRun.Query().CountX(ctx))
			d.Profile.Colors = "Blue"
			change := repo.CableSave{Profile: d.Profile, ExpectedRevision: corrected.Revision, RequestKey: uuid.NewString()}
			updated, err := e.SaveCable(ctx, g.ID, item.ID, change, true)
			require.NoError(t, err)
			require.Equal(t, scope.ChannelID, updated.Profile.Paths[0].Channels[0].ID)
			change.ExpectedRevision = updated.Revision
			change.RequestKey = uuid.NewString()
			change.Profile.Paths = nil
			_, err = e.SaveCable(ctx, g.ID, item.ID, change, true)
			require.ErrorIs(t, err, repo.ErrCableTestHistory)
			require.ErrorIs(t, err, repo.ErrCableHistory)
		})
	}
}

func TestCableUnknownBalanceCut(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Stock", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).SetCurrency("KWD").Exec(ctx))
			e := f.repos.Entities

			item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Spool", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetPurchasePrice(100).SetEstimatedMarketValue(85.17).Exec(repo.FixtureCtx(ctx)))
			_, err = e.SaveCable(ctx, g.ID, item.ID, repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthEvidence: cables.Unknown}}, true)
			require.NoError(t, err)

			_, err = e.MeasureCable(ctx, g.ID, item.ID, repo.CableMeasurement{RequestKey: uuid.NewString(), ExpectedRevision: 1, Source: "Original length unavailable"})
			require.NoError(t, err)
			in := repo.CableCut{RequestKey: uuid.NewString(), LeadID: uuid.New(), ExpectedRevision: 2, Source: "Ruler", Name: "Lead", LengthMM: 2000, WasteMM: 50}
			_, err = e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.ErrorIs(t, err, cables.ErrInvalid)
			in.ShareBPS = new(int64(2500))
			plan, err := e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Nil(t, plan.RemainingMM)
			require.Equal(t, 3, plan.Decimals)
			require.Equal(t, "KWD", plan.Currency)
			require.Equal(t, int64(25000), plan.Output.Purchase)
			require.Equal(t, int64(75000), plan.Spool.Purchase)
			require.Equal(t, int64(85170), *plan.Output.Market+*plan.Spool.Market)
			in.Confirm = &plan
			_, err = e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			stock, err := e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Nil(t, stock.Movements[0].RemainingMM)
			require.Equal(t, int64(-2050), *stock.Movements[0].DeltaMM)
		})
	}
}

func TestCableCorrectionUpgrade(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			ctx := context.Background()
			var before, after, firstRun, lastRun, priorMeasurement, correction uuid.UUID
			f := newGarageFixtureFrom(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 20261231000022, func(prior garageFixture) {
				src, err := prior.repos.Groups.GroupCreate(ctx, "Source", uuid.Nil)
				require.NoError(t, err)
				require.NoError(t, prior.client.Group.UpdateOneID(src.ID).SetCablesEnabled(true).Exec(ctx))
				item, err := prior.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Cable", Quantity: 1})
				require.NoError(t, err)
				p, err := prior.client.CableProfile.Create().SetGroupID(src.ID).SetEntityID(item.ID).SetDefinitionVersion(1).SetRevision(1).SetKind("cable").SetLengthEvidence("unknown").SetColors("").SetConstruction("unknown").SetShielding("unknown").SetJacket("").SetEnvironmentRating("").SetReserved(false).Save(repo.FixtureCtx(ctx))
				require.NoError(t, err)
				run, err := prior.client.CableRun.Create().SetGroupID(src.ID).SetProfileID(p.ID).SetObservedAt(time.Now()).SetMethod("E-marker reader").SetOperatorLabel("Operator").SetConditions("Bench").SetOutcome("pass").SetRawText("40 Gbit/s").SetTesterSnapshot("Reader").Save(ctx)
				require.NoError(t, err)
				ev, err := prior.client.CableEvidence.Create().SetRunID(run.ID).SetOutcome("pass").SetGroupID(src.ID).SetProfileID(p.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetCitation("").SetNotes("").Save(ctx)
				require.NoError(t, err)
				first, err := prior.client.CableAssertion.Create().SetProfileID(p.ID).SetEvidenceID(ev.ID).SetGroupID(src.ID).SetPropertyKey("future.rate").SetFamily("usb").SetVersion(2).SetStatus("supported").SetValueKind("number").SetNumberValue(40_000_000_000).SetUnit("bit/s").SetObservedAt(time.Now()).SetIsCurrent(false).Save(ctx)
				require.NoError(t, err)

				replacement := prior.client.CableRun.Create().SetGroupID(src.ID).SetProfileID(p.ID).SetObservedAt(time.Now()).SetMethod("bench").SetOperatorLabel("Operator").SetConditions("Bench").SetOutcome("pass").SetRawText("").SetTesterSnapshot("").SetCorrectsID(run.ID).SaveX(ctx)
				next := prior.client.CableEvidence.Create().SetRunID(replacement.ID).SetOutcome("pass").SetGroupID(src.ID).SetProfileID(p.ID).SetSourceClass("marker").SetObservedAt(time.Now()).SetCitation("").SetNotes("").SaveX(ctx)
				second := prior.client.CableAssertion.Create().SetProfileID(p.ID).SetEvidenceID(next.ID).SetGroupID(src.ID).SetPropertyKey(first.PropertyKey).SetFamily(first.Family).SetVersion(2).SetStatus(first.Status).SetValueKind(first.ValueKind).SetNumberValue(20000000000).SetUnit(first.Unit).SetObservedAt(time.Now()).SetIsCurrent(true).SetSupersedesID(first.ID).SaveX(ctx)
				before, after, firstRun, lastRun = first.ID, second.ID, run.ID, replacement.ID
				require.NoError(t, first.Update().SetSupersedesID(after).Exec(ctx))
				require.NoError(t, run.Update().SetCorrectsID(lastRun).Exec(ctx))
				spool, err := prior.repos.Entities.Create(ctx, src.ID, repo.EntityCreate{Name: "Wire", Quantity: 1})
				require.NoError(t, err)
				movement := func(n int64) *ent.CableStockMovementCreate {
					return prior.client.CableStockMovement.Create().SetGroupID(src.ID).SetSpoolID(spool.ID).SetSequenceNo(n).SetOccurredAt(time.Now()).SetSnapshot("Wire").SetWasteMm(0).SetAmountMinor(0).SetCurrency("usd")
				}
				priorMeasurement = movement(1).SetOperation("measurement").SetRemainingMm(10000).SaveX(ctx).ID
				correction = movement(2).SetOperation("correction").SetCorrectsID(priorMeasurement).SetRemainingMm(9500).SetDeltaMm(-500).SaveX(ctx).ID
				require.NoError(t, prior.client.CableStockMovement.UpdateOneID(priorMeasurement).SetCorrectsID(correction).Exec(ctx))
			})
			require.Nil(t, f.client.CableStockMovement.GetX(ctx, priorMeasurement).CorrectsID)
			require.Equal(t, priorMeasurement, *f.client.CableStockMovement.GetX(ctx, correction).CorrectsID)
			require.Nil(t, f.client.CableAssertion.GetX(ctx, before).SupersedesID)
			require.Equal(t, before, *f.client.CableAssertion.GetX(ctx, after).SupersedesID)
			require.Nil(t, f.client.CableRun.GetX(ctx, firstRun).CorrectsID)
			require.Equal(t, firstRun, *f.client.CableRun.GetX(ctx, lastRun).CorrectsID)
		})
	}
}

// A tag event drains the FIFO queue so we can check for absent events without sleeps.
func cableMutationFixture(t *testing.T, client *ent.Client, gid uuid.UUID) (*repo.EntityRepository, func(int)) {
	t.Helper()
	bus := eventbus.New()
	entities := repo.New(client, bus, config.Storage{ConnString: "mem://"}, "mem://{{ .Topic }}", config.Thumbnail{}, nil).Entities
	var groups []uuid.UUID
	drained := make(chan []uuid.UUID, 1)
	bus.Subscribe(eventbus.EventEntityMutation, func(data any) { groups = append(groups, data.(eventbus.GroupMutationEvent).GID) })
	bus.Subscribe(eventbus.EventTagMutation, func(any) { drained <- groups; groups = nil })
	go func() { _ = bus.Run(t.Context()) }()
	return entities, func(count int) {
		t.Helper()
		bus.Publish(eventbus.EventTagMutation, eventbus.GroupMutationEvent{GID: gid})
		select {
		case got := <-drained:
			require.Len(t, got, count)
			for _, id := range got {
				require.Equal(t, gid, id)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("mutation event queue did not drain")
		}
	}
}

func TestCableSpoolCut(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Stock", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			e := f.repos.Entities

			item, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Spool", Quantity: 1})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(item.ID).SetPurchasePrice(100).SetEstimatedMarketValue(85.17).Exec(repo.FixtureCtx(ctx)))
			_, err = e.SaveCable(ctx, g.ID, item.ID, repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthEvidence: cables.Unknown}}, true)
			require.NoError(t, err)
			_, err = e.MeasureCable(ctx, g.ID, item.ID, repo.CableMeasurement{RequestKey: uuid.NewString(), ExpectedRevision: 1, RemainingMM: new(int64(10000)), Source: "Tape"})
			require.NoError(t, err)
			e, events := cableMutationFixture(t, f.client, g.ID)
			in := repo.CableCut{RequestKey: uuid.NewString(), LeadID: uuid.New(), ExpectedRevision: 2, Source: "Ruler", Name: "Lead", LengthMM: 2000, WasteMM: 50}
			plan, err := e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Equal(t, int64(7950), *plan.RemainingMM)
			_, err = f.client.Entity.Get(ctx, in.LeadID)
			require.Error(t, err)
			stock, err := e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Len(t, stock.Movements, 1)
			altered := plan
			altered.Output.Purchase++
			in.Confirm = &altered
			_, err = e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.ErrorIs(t, err, repo.ErrCableConflict)
			in.Confirm = &plan
			changed := in
			changed.WasteMM++
			changed.LengthMM--
			_, err = e.CutCable(ctx, g.ID, item.ID, changed, true, f.svc.Currencies)
			require.ErrorIs(t, err, repo.ErrCableConflict)
			other := in
			other.RequestKey = uuid.NewString()
			other.LeadID = uuid.New()
			events(0)
			other.Confirm = nil
			otherPlan, err := e.CutCable(ctx, g.ID, item.ID, other, true, f.svc.Currencies)
			require.NoError(t, err)
			_, err = e.CutCable(repo.WithCablePreview(ctx), g.ID, item.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			events(0)
			other.Confirm = &otherPlan
			done := make(chan error, 1)
			go func() { _, cutErr := e.CutCable(ctx, g.ID, item.ID, other, true, f.svc.Currencies); done <- cutErr }()
			_, err = e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			second := <-done
			if err != nil {
				require.NoError(t, second)
				in = other
				plan = otherPlan
			} else {
				require.Error(t, second)
			}
			events(1)
			again, err := e.CutCable(ctx, g.ID, item.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Equal(t, plan, again)
			events(0)
			stock, err = e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Len(t, stock.Movements, 2)
			require.Equal(t, plan.RemainingMM, stock.Movements[0].RemainingMM)
			lead := f.client.Entity.GetX(ctx, in.LeadID)
			spool := f.client.Entity.GetX(ctx, item.ID)
			require.NotZero(t, lead.AssetID)
			require.NotEqual(t, lead.AssetID, spool.AssetID)
			require.InDelta(t, 100.0, lead.PurchasePrice+spool.PurchasePrice, 0.00001)
			require.InDelta(t, 85.17, *lead.EstimatedMarketValue+*spool.EstimatedMarketValue, 0.00001)
			profile, err := e.CableProfile(ctx, g.ID, in.LeadID)
			require.NoError(t, err)
			require.Equal(t, in.LengthMM, *profile.Profile.LengthMM)
			undo := repo.CableCut{RequestKey: uuid.NewString(), ExpectedRevision: stock.Revision, LeadID: in.LeadID, ReverseID: &stock.Movements[0].ID, Source: "Recorded in error"}
			reversal, err := e.CutCable(ctx, g.ID, item.ID, undo, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Equal(t, int64(10000), *reversal.RemainingMM)
			require.False(t, f.client.Entity.GetX(ctx, lead.ID).Archived)
			events(0)
			undo.Confirm = &reversal
			_, err = e.CutCable(ctx, g.ID, item.ID, undo, true, f.svc.Currencies)
			require.NoError(t, err)
			events(1)
			require.True(t, f.client.Entity.GetX(ctx, lead.ID).Archived)
			require.InDelta(t, 100.0, f.client.Entity.GetX(ctx, item.ID).PurchasePrice, 0.00001)
			after, err := e.CableStock(ctx, g.ID, item.ID)
			require.NoError(t, err)
			require.Equal(t, "reversal", after.Movements[0].Operation)
			require.Equal(t, stock.Movements[0].ID, *after.Movements[0].CorrectsID)

			// The whole price goes to the lead, and the 0 left on the spool is a known price.
			all := repo.CableCut{RequestKey: uuid.NewString(), LeadID: uuid.New(), ExpectedRevision: after.Revision, Source: "Ruler", Name: "Rest", LengthMM: 10000}
			allPlan, err := e.CutCable(ctx, g.ID, item.ID, all, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Zero(t, allPlan.Spool.Purchase)
			require.True(t, allPlan.Spool.PurchaseKnown)
			all.Confirm = &allPlan
			_, err = e.CutCable(ctx, g.ID, item.ID, all, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Zero(t, f.client.Entity.GetX(ctx, item.ID).PurchasePrice)
			require.True(t, f.client.Entity.GetX(ctx, item.ID).GaragePurchasePriceKnown)
			// The lead has a price that is not 0, so nothing more is stored about it.
			require.False(t, f.client.Entity.GetX(ctx, all.LeadID).GaragePurchasePriceKnown)
			require.False(t, f.client.Entity.GetX(ctx, all.LeadID).GarageSalePriceKnown)

			// A price that someone else forgets makes the preview stale.
			free, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Free spool", Quantity: 1})
			require.NoError(t, err)
			recorded := func(id uuid.UUID, known bool) {
				require.NoError(t, f.client.Entity.UpdateOneID(id).SetGaragePurchasePriceKnown(known).Exec(repo.FixtureCtx(ctx)))
			}
			recorded(free.ID, true)
			_, err = e.SaveCable(ctx, g.ID, free.ID, repo.CableSave{RequestKey: uuid.NewString(), Profile: cables.Profile{Kind: cables.Spool, LengthEvidence: cables.Unknown}}, true)
			require.NoError(t, err)
			_, err = e.MeasureCable(ctx, g.ID, free.ID, repo.CableMeasurement{RequestKey: uuid.NewString(), ExpectedRevision: 1, RemainingMM: new(int64(1000)), Source: "Tape"})
			require.NoError(t, err)
			piece := repo.CableCut{RequestKey: uuid.NewString(), LeadID: uuid.New(), ExpectedRevision: 2, Source: "Ruler", Name: "Piece", LengthMM: 100}
			known, err := e.CutCable(ctx, g.ID, free.ID, piece, true, f.svc.Currencies)
			require.NoError(t, err)
			recorded(free.ID, false)
			piece.Confirm = &known
			_, err = e.CutCable(ctx, g.ID, free.ID, piece, true, f.svc.Currencies)
			require.ErrorIs(t, err, repo.ErrCableConflict)
			recorded(free.ID, true)
			_, err = e.CutCable(ctx, g.ID, free.ID, piece, true, f.svc.Currencies)
			require.NoError(t, err)

			// Each side of a reversal keeps what is known about its own 0.
			recorded(free.ID, false)
			left, err := e.CableStock(ctx, g.ID, free.ID)
			require.NoError(t, err)
			back := repo.CableCut{RequestKey: uuid.NewString(), ExpectedRevision: left.Revision, LeadID: piece.LeadID, ReverseID: &left.Movements[0].ID, Source: "Recorded in error"}
			backPlan, err := e.CutCable(ctx, g.ID, free.ID, back, true, f.svc.Currencies)
			require.NoError(t, err)
			require.True(t, backPlan.Output.PurchaseKnown)
			require.False(t, backPlan.Spool.PurchaseKnown)
			back.Confirm = &backPlan
			_, err = e.CutCable(ctx, g.ID, free.ID, back, true, f.svc.Currencies)
			require.NoError(t, err)
			require.True(t, f.client.Entity.GetX(ctx, piece.LeadID).GaragePurchasePriceKnown)
			require.False(t, f.client.Entity.GetX(ctx, free.ID).GaragePurchasePriceKnown)
		})
	}
}

func TestCableBatch(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Stock", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			e := f.repos.Entities

			profile := cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown, Endpoints: []cables.Endpoint{
				{ID: uuid.New(), Label: "A", Connector: fixtureUSBC, Termination: "plug", Role: fixtureInput},
				{ID: uuid.New(), Label: "B", Connector: fixtureUSBC, Termination: "plug", Role: fixtureOutput},
			}}
			product, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Product", Quantity: 1})
			require.NoError(t, err)
			in := repo.CableBatch{RequestKey: uuid.NewString(), PhysicalCount: 20, Profile: profile, Citation: "Manufacturer datasheet", Claims: []cables.Observation{{Property: "power.rating", Unit: "mW", Source: "manufacturer", Status: cables.Supported, NumberValue: new(int64(60000)), Outcome: "not_attempted"}}}
			for range 20 {
				in.Units = append(in.Units, repo.CableUnit{Name: "Unit"})
			}
			e, events := cableMutationFixture(t, f.client, g.ID)
			preview, err := e.BatchCables(ctx, g.ID, product.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Len(t, preview.Rows, 20)
			in.Confirm = &preview
			events(0)
			_, err = e.BatchCables(repo.WithCablePreview(ctx), g.ID, product.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			events(0)
			saved, err := e.BatchCables(ctx, g.ID, product.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			events(1)
			again, err := e.BatchCables(ctx, g.ID, product.ID, in, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Equal(t, saved, again)
			events(0)
			seen := map[int64]bool{}
			for _, row := range saved.Rows {
				require.NotZero(t, row.Asset)
				require.False(t, seen[row.Asset])
				seen[row.Asset] = true
				unit := f.client.Entity.GetX(ctx, row.ID)
				require.InDelta(t, 1.0, unit.Quantity, 0.00001)
				history, err := e.CableHistory(ctx, g.ID, row.ID)
				require.NoError(t, err)
				require.Len(t, history.Results, 1)
				require.False(t, history.Results[0].Verified)
			}
			in.Claims[0].Outcome = "pass"
			_, err = e.BatchCables(ctx, g.ID, product.ID, in, true, f.svc.Currencies)
			require.ErrorIs(t, err, cables.ErrInvalid)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCurrency("JPY").Exec(ctx))
			yen, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Yen *pair*", Quantity: 2})
			require.NoError(t, err)
			require.NoError(t, f.client.Entity.UpdateOneID(yen.ID).SetPurchasePrice(101).Exec(repo.FixtureCtx(ctx)))
			pair := repo.CableBatch{RequestKey: uuid.NewString(), Split: true, PhysicalCount: 2, Profile: profile, Units: []repo.CableUnit{{Name: "A"}, {Name: "B"}}}
			yenPlan, err := e.BatchCables(ctx, g.ID, yen.ID, pair, true, f.svc.Currencies)
			require.NoError(t, err)
			require.Zero(t, yenPlan.Decimals)
			pair.Confirm = &yenPlan
			_, err = e.BatchCables(ctx, g.ID, yen.ID, pair, true, f.svc.Currencies)
			require.NoError(t, err)
			require.InDelta(t, 51, f.client.Entity.GetX(ctx, yenPlan.Rows[0].ID).PurchasePrice, 0.00001)
			require.Empty(t, f.client.Entity.GetX(ctx, yenPlan.Rows[0].ID).Notes)
			require.Equal(t, "Split from Yen \\*pair\\*. The price was shared equally.", f.client.Entity.GetX(ctx, yenPlan.Rows[1].ID).Notes)
			require.InDelta(t, 50, f.client.Entity.GetX(ctx, yenPlan.Rows[1].ID).PurchasePrice, 0.00001)
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCurrency("USD").Exec(ctx))
			for _, qty := range []int{1, 3} {
				lot, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Lot", Quantity: float64(qty)})
				require.NoError(t, err)
				require.NoError(t, f.client.Entity.UpdateOneID(lot.ID).SetPurchasePrice(10).SetEstimatedMarketValue(8.11).SetSoldPrice(7.99).SetAssetID(int64(500+qty)).Exec(repo.FixtureCtx(ctx)))
				photo := f.client.Attachment.Create().SetEntityID(lot.ID).SetType(attachment.TypePhoto).SetPath(uuid.NewString()).SaveX(repo.FixtureCtx(ctx))
				primary := f.client.Attachment.Create().SetEntityID(lot.ID).SetType(attachment.TypePhoto).SetPath(uuid.NewString()).SetPrimary(true).SaveX(repo.FixtureCtx(ctx))
				retained := f.client.Attachment.Create().SetEntityID(lot.ID).SetType(attachment.TypePhoto).SetPath(uuid.NewString()).SaveX(repo.FixtureCtx(ctx))
				split := repo.CableBatch{RequestKey: uuid.NewString(), Split: true, Keep: 1, PhysicalCount: max(2, qty), Profile: profile, Units: []repo.CableUnit{{Name: "Red", Photos: []uuid.UUID{photo.ID}}, {Name: "Black"}}}
				if qty == 3 {
					split.Units = append(split.Units, repo.CableUnit{Name: "White", Photos: []uuid.UUID{primary.ID}})
				}
				plan, err := e.BatchCables(ctx, g.ID, lot.ID, split, true, f.svc.Currencies)
				require.NoError(t, err)
				require.InDelta(t, float64(qty), f.client.Entity.GetX(ctx, lot.ID).Quantity, 0.00001)
				require.True(t, f.client.Attachment.GetX(ctx, primary.ID).Primary)
				require.False(t, f.client.Attachment.GetX(ctx, photo.ID).Primary)
				require.False(t, f.client.Attachment.GetX(ctx, retained.ID).Primary)
				split.Confirm = &plan
				result, err := e.BatchCables(ctx, g.ID, lot.ID, split, true, f.svc.Currencies)
				require.NoError(t, err)
				require.Equal(t, lot.ID, result.Rows[1].ID)
				require.Equal(t, int64(500+qty), result.Rows[1].Asset)
				require.Equal(t, fmt.Sprintf("Split from Lot (asset ID 000-50%d). The price was shared equally.", qty), f.client.Entity.GetX(ctx, result.Rows[0].ID).Notes)
				require.Equal(t, result.Rows[0].ID, photo.QueryEntity().OnlyX(ctx).ID)
				require.True(t, f.client.Attachment.GetX(ctx, photo.ID).Primary)
				require.True(t, f.client.Attachment.GetX(ctx, primary.ID).Primary)
				require.Equal(t, qty == 3, f.client.Attachment.GetX(ctx, retained.ID).Primary)
				page, err := e.SearchCables(ctx, g.ID, repo.CableQuery{Asset: result.Rows[0].Asset, Limit: 1})
				require.NoError(t, err)
				require.Len(t, page.Items, 1)
				require.Equal(t, &photo.ID, page.Items[0].Item.ImageID)
				var purchase, market, sold float64
				for _, row := range result.Rows {
					unit := f.client.Entity.GetX(ctx, row.ID)
					purchase += unit.PurchasePrice
					market += *unit.EstimatedMarketValue
					sold += unit.SoldPrice
					// No share is 0, so a split leaves the flags as they were.
					require.False(t, unit.GaragePurchasePriceKnown)
					require.False(t, unit.GarageSalePriceKnown)
				}
				require.InDelta(t, 10, purchase, 0.0001)
				require.InDelta(t, 8.11, market, 0.0001)
				require.InDelta(t, 7.99, sold, 0.0001)
			}
			for _, known := range []bool{true, false} {
				free, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Free lot", Quantity: 2})
				require.NoError(t, err)
				require.NoError(t, f.client.Entity.UpdateOneID(free.ID).SetGaragePurchasePriceKnown(known).Exec(repo.FixtureCtx(ctx)))
				split := repo.CableBatch{RequestKey: uuid.NewString(), Split: true, PhysicalCount: 2, Profile: profile, Units: []repo.CableUnit{{Name: "A"}, {Name: "B"}}}
				plan, err := e.BatchCables(ctx, g.ID, free.ID, split, true, f.svc.Currencies)
				require.NoError(t, err)
				split.Confirm = &plan
				_, err = e.BatchCables(ctx, g.ID, free.ID, split, true, f.svc.Currencies)
				require.NoError(t, err)
				for _, row := range plan.Rows {
					unit := f.client.Entity.GetX(ctx, row.ID)
					require.Equal(t, known, unit.GaragePurchasePriceKnown)
					require.False(t, unit.GarageSalePriceKnown)
				}
			}
		})
	}
}

func TestCableConnections(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Stock", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			e := f.repos.Entities

			profile := cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown, Endpoints: []cables.Endpoint{
				{ID: uuid.New(), Label: "A", Connector: fixtureUSBC, Termination: "plug", Role: fixtureInput},
				{ID: uuid.New(), Label: "B", Connector: fixtureUSBC, Termination: "plug", Role: fixtureOutput},
			}}

			profile.Paths = []cables.Path{{ID: uuid.New(), From: profile.Endpoints[0].ID, To: profile.Endpoints[1].ID, Kind: "direct", Direction: "forward", Protocols: []string{"USB"}}}
			device, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Camera", Quantity: 1})
			require.NoError(t, err)
			lead, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "USB cable", Quantity: 1})
			require.NoError(t, err)
			_, err = e.SaveCable(ctx, g.ID, lead.ID, repo.CableSave{Profile: profile, RequestKey: uuid.NewString()}, true)
			require.NoError(t, err)
			port := repo.DevicePort{ID: uuid.New(), Label: "USB", Connector: fixtureUSBC, Termination: "receptacle", Role: "device"}
			save := repo.ConnectionCommand{Action: savePort, RequestKey: uuid.NewString(), Port: &port}
			ports, err := e.ChangeConnection(ctx, g.ID, device.ID, save)
			require.NoError(t, err)
			require.Len(t, ports.Ports, 1)
			again, err := e.ChangeConnection(ctx, g.ID, device.ID, save)
			require.NoError(t, err)
			require.Equal(t, ports, again)
			find := cables.Finder{Source: cables.Socket{Connector: fixtureUSBC, Termination: "receptacle"}, Destination: cables.Socket{PortID: &port.ID}, Protocol: "USB"}
			routes, err := e.FindCables(ctx, g.ID, find)
			require.NoError(t, err)
			require.Len(t, routes.Routes, 1)
			require.Equal(t, lead.ID, routes.Routes[0].Segments[0].ID)
			kind, err := f.client.Entity.GetX(ctx, lead.ID).QueryEntityType().OnlyID(ctx)
			require.NoError(t, err)
			seedCableSearch(t, f.client, g.ID, kind, 502, 501)
			constrained := find
			constrained.RequiredItemID = &lead.ID
			routes, err = e.FindCables(ctx, g.ID, constrained)
			require.NoError(t, err)
			require.Len(t, routes.Routes, 1)
			require.Equal(t, lead.ID, routes.Routes[0].Segments[0].ID)
			row := f.client.CableProfile.Query().Where(cableprofile.EntityID(lead.ID)).OnlyX(ctx)
			f.client.CableProfile.UpdateOne(row).SetReserved(true).ExecX(repo.FixtureCtx(ctx))
			routes, err = e.FindCables(ctx, g.ID, constrained)
			require.NoError(t, err)
			require.Empty(t, routes.Routes)
			f.client.CableProfile.UpdateOne(row).SetReserved(false).ExecX(repo.FixtureCtx(ctx))
			foreign, err := f.repos.Groups.GroupCreate(ctx, "Other", uuid.Nil)
			require.NoError(t, err)
			other, err := e.Create(ctx, foreign.ID, repo.EntityCreate{Name: "Foreign device", Quantity: 1})
			require.NoError(t, err)
			constrained.RequiredItemID = &other.ID
			routes, err = e.FindCables(ctx, g.ID, constrained)
			require.NoError(t, err)
			require.Empty(t, routes.Routes)
			_, err = e.ChangeConnection(ctx, g.ID, other.ID, repo.ConnectionCommand{Action: savePort, RequestKey: uuid.NewString(), Port: &port})
			require.Error(t, err)
			connect := func(i int) error {
				_, err := e.ChangeConnection(ctx, g.ID, device.ID, repo.ConnectionCommand{Action: "connect", RequestKey: uuid.NewString(), ExpectedRevision: 1, EndpointID: &profile.Endpoints[i].ID, PortID: &port.ID})
				return err
			}
			done := make(chan error, 1)
			go func() { done <- connect(0) }()
			aErr, bErr := connect(1), <-done
			if aErr != nil {
				require.ErrorIs(t, aErr, repo.ErrCableConflict)
				require.NoError(t, bErr)
			} else {
				require.ErrorIs(t, bErr, repo.ErrCableConflict)
			}
			_, err = e.FindCables(ctx, g.ID, find)
			require.ErrorIs(t, err, repo.ErrCableConflict)
			history, err := e.CableConnections(ctx, g.ID, lead.ID)
			require.NoError(t, err)
			require.Len(t, history.Links, 1)
			require.Contains(t, history.Links[0].Snapshot, "Camera")
			port.Revision = 1
			save.RequestKey = uuid.NewString()
			_, err = e.ChangeConnection(ctx, g.ID, device.ID, save)
			require.ErrorIs(t, err, repo.ErrCableConflict)
			end := repo.ConnectionCommand{Action: "disconnect", LinkID: &history.Links[0].ID, ExpectedRevision: 1, RequestKey: uuid.NewString()}
			_, err = e.ChangeConnection(ctx, g.ID, other.ID, end)
			require.Error(t, err)
			off, err := e.ChangeConnection(ctx, g.ID, lead.ID, end)
			require.NoError(t, err)
			require.NotNil(t, off.Links[0].DisconnectedAt)
			_, err = e.ChangeConnection(ctx, g.ID, device.ID, repo.ConnectionCommand{Action: "delete_port", Port: &port, RequestKey: uuid.NewString()})
			require.ErrorIs(t, err, repo.ErrCableConflict)
			retained, err := e.CableConnections(ctx, g.ID, device.ID)
			require.NoError(t, err)
			require.Len(t, retained.Links, 1)
			require.Equal(t, off.Links[0].ID, retained.Links[0].ID)

			require.NoError(t, connect(0))
			require.NoError(t, e.Patch(ctx, g.ID, device.ID, repo.EntityPatch{Archived: new(true)}))
			history, err = e.CableConnections(ctx, g.ID, lead.ID)
			require.NoError(t, err)
			require.Len(t, history.Links, 2)
			require.NotNil(t, history.Links[0].DisconnectedAt)
			require.Error(t, connect(1))
		})
	}
}

// The stored text keeps connector keys. What is shown comes from the
// collection's catalog, whatever happens to the port afterwards.
func TestCableConnectionText(t *testing.T) {
	for _, driver := range []string{config.DriverSqlite3, config.DriverPostgres} {
		t.Run(driver, func(t *testing.T) {
			f := newGarageFixture(t, driver, os.Getenv("HOMEBOX_TEST_GARAGE_POSTGRES_DSN"), 0)
			ctx := context.Background()
			g, err := f.repos.Groups.GroupCreate(ctx, "Connections", uuid.Nil)
			require.NoError(t, err)
			owner, err := f.repos.Users.Create(ctx, repo.UserCreate{Name: cableOwnerName, Email: cableOwnerEmail, DefaultGroupID: g.ID, IsOwner: true})
			require.NoError(t, err)
			ctx = SetUserCtx(ctx, &owner, "")
			require.NoError(t, f.client.Group.UpdateOneID(g.ID).SetCablesEnabled(true).Exec(ctx))
			e := f.repos.Entities
			_, err = e.SaveCableDefinition(ctx, g.ID, repo.CableDefinitionInput{Key: "custom.dock", Label: "Dock plug", Category: "connector", Requirements: "Dock only", RequestKey: uuid.NewString()})
			require.NoError(t, err)

			device, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Camera", Quantity: 1})
			require.NoError(t, err)
			lead, err := e.Create(ctx, g.ID, repo.EntityCreate{Name: "Lead", Quantity: 1})
			require.NoError(t, err)
			end := cables.Endpoint{ID: uuid.New(), Label: "A", Connector: "custom.dock", Termination: "plug", Role: fixtureInput}
			_, err = e.SaveCable(ctx, g.ID, lead.ID, repo.CableSave{Profile: cables.Profile{Kind: "cable", LengthEvidence: cables.Unknown, Endpoints: []cables.Endpoint{end, {ID: uuid.New(), Label: "B", Connector: fixtureUSBC, Termination: "plug", Role: fixtureOutput}}}, RequestKey: uuid.NewString()}, true)
			require.NoError(t, err)
			port := repo.DevicePort{ID: uuid.New(), Label: "Rear", Connector: fixtureUSBC, Termination: "receptacle", Role: "device"}
			change := func(command repo.ConnectionCommand) repo.CableConnections {
				command.RequestKey = uuid.NewString()
				out, err := e.ChangeConnection(ctx, g.ID, device.ID, command)
				require.NoError(t, err)
				return out
			}
			change(repo.ConnectionCommand{Action: savePort, Port: &port})

			const shown = "Lead · A (Dock plug) ↔ Camera · Rear (USB Type-C) taped (blue)"
			linked := change(repo.ConnectionCommand{Action: "connect", ExpectedRevision: 1, EndpointID: &end.ID, PortID: &port.ID, Notes: "taped (blue)"}).Links
			require.Len(t, linked, 1)
			require.Equal(t, shown, linked[0].Snapshot)
			require.Equal(t, "Lead · A (custom.dock) ↔ Camera · Rear (usb.c) taped (blue)", f.client.CableLink.GetX(ctx, linked[0].ID).Snapshot)
			detail, err := e.CableProfileOverview(ctx, g.ID, lead.ID)
			require.NoError(t, err)
			require.Equal(t, []string{shown}, detail.Overview.Installed)
			preview, err := e.DeletionPreview(ctx, g.ID, lead.ID)
			require.NoError(t, err)
			require.Equal(t, []string{shown}, preview.Cables.Connections)

			changed := detail.Profile
			changed.Endpoints[1].Label = "C"
			_, err = e.SaveCable(ctx, g.ID, lead.ID, repo.CableSave{Profile: changed, ExpectedRevision: detail.Revision, RequestKey: uuid.NewString()}, true)
			require.ErrorIs(t, err, repo.ErrCableLinkHistory)
			require.ErrorIs(t, err, repo.ErrCableHistory)
			change(repo.ConnectionCommand{Action: "disconnect", LinkID: &linked[0].ID, ExpectedRevision: linked[0].Revision})
			port.Revision, port.Connector = 1, "hdmi.a"
			history := change(repo.ConnectionCommand{Action: savePort, Port: &port})
			require.Equal(t, "hdmi.a", history.Ports[0].Connector)
			require.NotNil(t, history.Links[0].DisconnectedAt)
			require.Equal(t, shown, history.Links[0].Snapshot)
		})
	}
}
