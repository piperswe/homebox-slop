package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableassertion"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablechannel"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconfiguration"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableconverter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabledefinition"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablematingrule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablepath"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablereceipt"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablestockmovement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cabletip"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

var (
	ErrCableDisabled = errors.New("cable library is disabled")
	ErrCableConflict = errors.New("the cable changed after it was loaded; reload it before saving")
	// ErrCableHistory covers the changes that would rewrite recorded history.
	// Every CableHistoryError is one.
	ErrCableHistory = errors.New("this part of the cable is kept for its history")
	// ErrCableStockHistory means that recorded stock keeps a spool a spool.
	ErrCableStockHistory = &CableHistoryError{Code: "cable_has_stock", reason: "this spool has recorded stock, so it has to stay a spool"}
	// ErrCableTestHistory means that recorded tests keep the parts they name.
	ErrCableTestHistory = &CableHistoryError{Code: "cable_has_tests", reason: "this cable has recorded tests, so its connectors, configurations and paths cannot change"}
	// ErrCableLinkHistory means that recorded connections keep the parts they name.
	ErrCableLinkHistory = &CableHistoryError{Code: "cable_has_connections", reason: "this cable has recorded connections, so its connectors, configurations and paths cannot change"}
)

// CableHistoryError names the records that keep a cable as it is. The code is
// part of the API: the interface chooses its message by it.
type CableHistoryError struct {
	Code   string
	reason string
}

func (e *CableHistoryError) Error() string { return e.reason }
func (e *CableHistoryError) Unwrap() error { return ErrCableHistory }

// ErrorCode is the code that the API sends beside the message.
func (e *CableHistoryError) ErrorCode() string { return e.Code }

type CableSave struct {
	RequestKey       string         `json:"requestKey"       validate:"required,max=128"`
	ExpectedRevision int64          `json:"expectedRevision"`
	Profile          cables.Profile `json:"profile"`
}

// CableOverview summarizes a cable profile for the item page.
type CableOverview struct {
	Current     []CableResult `json:"current"`
	Installed   []string      `json:"installed"`
	RemainingMM *int64        `json:"remainingMm" extensions:"x-nullable"`
	Snapshot    string        `json:"snapshot"`
}

type CableDetail struct {
	Overview          *CableOverview `json:"overview,omitempty" extensions:"x-nullable,x-omitempty"`
	ID                uuid.UUID      `json:"id"`
	EntityID          uuid.UUID      `json:"entityId"`
	Revision          int64          `json:"revision"`
	DefinitionVersion int64          `json:"definitionVersion"`
	Profile           cables.Profile `json:"profile"`
}

func cableEnabled(ctx context.Context, db *ent.Client, gid uuid.UUID, write bool) error {
	if err := cableAccess(ctx, db, gid, write); err != nil {
		return err
	}
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return err
	}
	if !g.CablesEnabled {
		return ErrCableDisabled
	}
	return nil
}

func (r *EntityRepository) CableCatalog(ctx context.Context, gid uuid.UUID) (cables.Catalog, error) {
	if err := cableEnabled(ctx, r.db, gid, false); err != nil {
		return cables.Catalog{}, err
	}
	return cableCatalog(ctx, r.db, gid)
}

func cableCatalog(ctx context.Context, db *ent.Client, gid uuid.UUID) (cables.Catalog, error) {
	c := cables.Registry()
	defs, err := db.CableDefinition.Query().Where(cabledefinition.GroupID(gid), cabledefinition.Retired(false)).Order(ent.Asc(cabledefinition.FieldRegistryKey)).All(ctx)
	if err != nil {
		return c, err
	}
	rules, err := db.CableMatingRule.Query().Where(cablematingrule.GroupID(gid)).All(ctx)
	if err != nil {
		return c, err
	}
	mates := map[string]string{}
	for _, rule := range rules {
		mates[rule.LeftKey] = rule.RightKey
	}
	for _, d := range defs {
		switch d.Category {
		case "connector":
			c.Connectors = append(c.Connectors, cables.Connector{Key: d.RegistryKey, Label: d.Label, Revision: d.Version, Mate: mates[d.RegistryKey], Requirements: d.Specification})
		case "property":
			c.Properties = append(c.Properties, cables.Property{Revision: d.Version, Key: d.RegistryKey, Label: d.Label, Kind: d.ValueKind, Unit: d.Unit})
		}
	}
	return c, err
}

func (r *EntityRepository) CableProfile(ctx context.Context, gid, id uuid.UUID) (CableDetail, error) {
	if err := cableEnabled(ctx, r.db, gid, false); err != nil {
		return CableDetail{}, err
	}
	return readCable(ctx, r.db, gid, id)
}

// CableProfileOverview projects the assessed results, never the evidence timeline.
// Assessment needs the entire correction chain even when only four facts are shown.
func (r *EntityRepository) CableProfileOverview(ctx context.Context, gid, id uuid.UUID) (CableDetail, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return CableDetail{}, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err = cableEnabled(ctx, db, gid, false); err != nil {
		return CableDetail{}, err
	}
	d, err := readCable(ctx, db, gid, id)
	if err != nil {
		return CableDetail{}, err
	}
	rows, err := readCableResults(ctx, db, gid, []uuid.UUID{d.ID})
	if err != nil {
		return CableDetail{}, err
	}
	o := &CableOverview{Current: []CableResult{}, Installed: []string{}}
	for _, row := range rows[d.ID] {
		if row.Current {
			row.Notes = ""
			row.Setup = ""
			o.Current = append(o.Current, CableResult{Reading: row.Reading, Assessment: row.Assessment})
			if len(o.Current) == 4 {
				break
			}
		}
	}
	if d.Profile.Kind == cables.Spool {
		latest, e := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolID(id)).Order(ent.Desc(cablestockmovement.FieldSequenceNo)).First(ctx)
		if e != nil && !ent.IsNotFound(e) {
			return CableDetail{}, e
		}
		if latest != nil {
			o.RemainingMM = latest.RemainingMm
			o.Snapshot = latest.Snapshot
		}
	} else {
		links, e := itemLinks(db, gid, id).Where(cablelink.DisconnectedAtIsNil()).Order(ent.Desc(cablelink.FieldConnectedAt, cablelink.FieldID)).All(ctx)
		if e != nil {
			return CableDetail{}, e
		}
		if len(links) > 0 {
			catalog, e := cableCatalog(ctx, db, gid)
			if e != nil {
				return CableDetail{}, e
			}
			for _, l := range links {
				o.Installed = append(o.Installed, catalog.DescribeConnection(l.Snapshot))
			}
		}
	}
	d.Overview = o
	return d, tx.Commit()
}

func readCable(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (CableDetail, error) {
	p, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id), cableprofile.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).Only(ctx)
	if err != nil {
		return CableDetail{}, err
	}
	d := CableDetail{ID: p.ID, EntityID: id, Revision: p.Revision, DefinitionVersion: p.DefinitionVersion, Profile: cables.Profile{
		Kind: p.Kind, LengthMM: p.LengthMm, LengthEvidence: p.LengthEvidence, Colors: p.Colors, Construction: p.Construction, Shielding: p.Shielding, Jacket: p.Jacket, EnvironmentRating: p.EnvironmentRating, Reserved: p.Reserved,
		Endpoints: []cables.Endpoint{}, Configurations: []cables.Configuration{}, Paths: []cables.Path{},
	}}
	ends, err := db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.ProfileID(p.ID)).Order(ent.Asc(cableendpoint.FieldOrdinal)).All(ctx)
	if err != nil {
		return CableDetail{}, err
	}
	for _, e := range ends {
		d.Profile.Endpoints = append(d.Profile.Endpoints, cables.Endpoint{ID: e.ID, Label: e.Label, Connector: e.ConnectorKey, Termination: e.Termination, Subtype: e.Subtype, Role: e.Role, Details: e.Details, HostID: e.HostID, PhotoID: e.PhotoID})
	}
	configs, err := db.CableConfiguration.Query().Where(cableconfiguration.GroupID(gid), cableconfiguration.ProfileID(p.ID)).Order(ent.Asc(cableconfiguration.FieldID)).All(ctx)
	if err != nil {
		return CableDetail{}, err
	}
	for _, c := range configs {
		tips, err := db.CableTip.Query().Where(cabletip.GroupID(gid), cabletip.ConfigurationID(c.ID)).Order(ent.Asc(cabletip.FieldInterfaceID)).All(ctx)
		if err != nil {
			return CableDetail{}, err
		}
		config := cables.Configuration{ID: c.ID, Label: c.Label, Tips: []cables.Tip{}}
		for _, tip := range tips {
			config.Tips = append(config.Tips, cables.Tip{ItemID: tip.TipID, InterfaceID: tip.InterfaceID, Snapshot: tip.Snapshot})
		}
		d.Profile.Configurations = append(d.Profile.Configurations, config)
	}
	err = readCablePaths(ctx, db, gid, &d)
	return d, err
}

func readCablePaths(ctx context.Context, db *ent.Client, gid uuid.UUID, d *CableDetail) error {
	paths, err := db.CablePath.Query().Where(cablepath.GroupID(gid), cablepath.ProfileID(d.ID)).Order(ent.Asc(cablepath.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, p := range paths {
		path := cables.Path{ID: p.ID, From: p.FromID, To: p.ToID, Direction: p.Direction, Kind: p.Kind, Mapping: p.Mapping, LengthMM: p.LengthMm, ConfigurationID: p.ConfigurationID, Channels: []cables.Channel{}}
		if err := json.Unmarshal([]byte(p.Protocols), &path.Protocols); err != nil {
			return err
		}
		channels, err := db.CableChannel.Query().Where(cablechannel.GroupID(gid), cablechannel.PathID(p.ID)).Order(ent.Asc(cablechannel.FieldID)).All(ctx)
		if err != nil {
			return err
		}
		for _, ch := range channels {
			path.Channels = append(path.Channels, cables.Channel{ID: &ch.ID, Signal: ch.Signal, InputRole: ch.InputRole, OutputRole: ch.OutputRole, Mapping: ch.Mapping})
		}
		v, err := db.CableConverter.Query().Where(cableconverter.GroupID(gid), cableconverter.PathID(p.ID)).Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if v != nil {
			path.Converter = &cables.Converter{InputMinMV: v.InputMinMv, InputMaxMV: v.InputMaxMv, OutputMV: v.OutputMv, CutoffMV: v.CutoffMv, FuseMA: v.FuseMa, Details: v.Details}
		}
		d.Profile.Paths = append(d.Profile.Paths, path)
	}
	return nil
}

func (r *EntityRepository) SaveCable(ctx context.Context, gid, id uuid.UUID, in CableSave, autoAsset bool) (CableDetail, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return CableDetail{}, err
	}
	defer func() { _ = tx.Rollback() }()
	d, replay, err := r.SaveCableTx(ctx, tx, gid, id, in, autoAsset)
	if err != nil {
		return CableDetail{}, err
	}
	if cablePreview(ctx) {
		return d, nil
	}
	if err := tx.Commit(); err != nil {
		return CableDetail{}, err
	}
	if !replay {
		r.publishMutationEvent(gid)
	}
	return d, nil
}

// SaveCableTx validates and saves inside an existing storage mutation.
// The caller publishes one mutation event after commit unless this was a replay.
func (r *EntityRepository) SaveCableTx(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, in CableSave, autoAsset bool) (CableDetail, bool, error) {
	db := tx.Client()
	if err := cableEnabled(ctx, db, gid, true); err != nil {
		return CableDetail{}, false, err
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "save", in.RequestKey, in)
	if err != nil {
		return CableDetail{}, false, err
	}
	if !replay {
		if err := r.writeCable(ctx, tx, gid, id, in, autoAsset); err != nil {
			if ent.IsConstraintError(err) {
				return CableDetail{}, false, ErrCableConflict
			}
			return CableDetail{}, false, err
		}
	}
	d, err := readCable(ctx, db, gid, id)
	if err != nil {
		return CableDetail{}, false, err
	}
	return d, replay, nil
}

// CableSnapshot rechecks write authorization inside the storage lock.
func (w *EnrichWrite) CableSnapshot() (CableDetail, error) {
	if err := cableEnabled(w.ctx, w.tx.Client(), w.run.GroupID, true); err != nil {
		return CableDetail{}, err
	}
	d, err := readCable(w.ctx, w.tx.Client(), w.run.GroupID, *w.run.EntityID)
	if ent.IsNotFound(err) {
		return CableDetail{}, nil
	}
	return d, err
}

// SaveCable never assigns an asset number or commits separately from the run.
func (w *EnrichWrite) SaveCable(in CableSave) (CableDetail, error) {
	if err := w.checkWrite(); err != nil {
		return CableDetail{}, err
	}
	r := &EntityRepository{db: w.tx.Client()}
	d, replay, err := r.SaveCableTx(w.ctx, w.tx, w.run.GroupID, *w.run.EntityID, in, false)
	if err == nil && !replay {
		w.dirty = true
	}
	return d, err
}

func claimCableRequest(ctx context.Context, db *ent.Client, gid, id uuid.UUID, command, key string, payload any) (bool, error) {
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) > 512*1024 || len(key) == 0 || len(key) > 128 {
		return false, cables.ErrInvalid
	}
	actor, ok := ctx.Value(cableActorKey{}).(cableActor)
	if !ok {
		return false, ErrCableAccess
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	now := time.Now().UTC()
	if _, err := db.CableReceipt.Delete().Where(cablereceipt.GroupID(gid), cablereceipt.ExpiresAtLTE(now)).Exec(ctx); err != nil {
		return false, err
	}
	row, err := db.CableReceipt.Query().Where(cablereceipt.GroupID(gid), cablereceipt.Caller(actor.user.String()), cablereceipt.Command(command), cablereceipt.RequestKey(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, db.CableReceipt.Create().SetGroupID(gid).SetCaller(actor.user.String()).SetCommand(command).SetRequestKey(key).SetDigest(digest).SetResultRef(id.String()).SetExpiresAt(now.Add(24 * time.Hour)).Exec(ctx)
	}
	if err != nil {
		return false, err
	}
	if row.Digest != digest || row.ResultRef != id.String() {
		return false, ErrCableConflict
	}
	return true, nil
}

func (r *EntityRepository) writeCable(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, in CableSave, autoAsset bool) error {
	db := tx.Client()
	catalog, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return err
	}
	if err := in.Profile.Validate(catalog); err != nil {
		return err
	}
	item, err := db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.Quantity(1), entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Not(entity.HasVehicleProfile())).Only(ctx)
	if err != nil {
		return err
	}
	if err := requirePhysicalItem(ctx, db, gid, id); err != nil {
		return err
	}
	if autoAsset && item.AssetID == 0 {
		highest, err := r.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			return err
		}
		if err := db.Entity.UpdateOneID(id).SetAssetID(int64(highest) + 1).Exec(ctx); err != nil {
			return err
		}
	}
	if err := checkCableAsset(ctx, db, gid, id, item.AssetID, true); err != nil {
		return err
	}
	profileID, err := upsertCable(ctx, db, gid, id, in)
	if err != nil {
		return err
	}
	if in.ExpectedRevision != 0 {
		// Preserve referenced IDs when only the profile metadata changed.
		saved, err := readCable(ctx, db, gid, id)
		if err != nil {
			return err
		}
		if sameCableTopology(saved.Profile, in.Profile) {
			return nil
		}
		if err := clearTopology(ctx, db, gid, profileID); err != nil {
			return err
		}
	}
	return writeTopology(ctx, db, gid, id, profileID, in.Profile)
}

func sameCableTopology(a, b cables.Profile) bool {
	equalPaths := slices.EqualFunc(a.Paths, b.Paths, func(left, right cables.Path) bool {
		if !slices.Equal(left.Protocols, right.Protocols) ||
			!slices.EqualFunc(left.Channels, right.Channels, func(x, y cables.Channel) bool { return reflect.DeepEqual(x, y) }) {
			return false
		}
		left.Protocols, right.Protocols = nil, nil
		left.Channels, right.Channels = nil, nil
		return reflect.DeepEqual(left, right)
	})
	equalConfigurations := slices.EqualFunc(a.Configurations, b.Configurations, func(left, right cables.Configuration) bool {
		return left.ID == right.ID && left.Label == right.Label &&
			slices.EqualFunc(left.Tips, right.Tips, func(x, y cables.Tip) bool { return reflect.DeepEqual(x, y) })
	})
	return equalPaths && equalConfigurations &&
		slices.EqualFunc(a.Endpoints, b.Endpoints, func(x, y cables.Endpoint) bool { return reflect.DeepEqual(x, y) })
}

func upsertCable(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in CableSave) (uuid.UUID, error) {
	p := in.Profile
	if in.ExpectedRevision == 0 {
		row, err := db.CableProfile.Create().SetGroupID(gid).SetEntityID(id).SetDefinitionVersion(cables.Version).SetRevision(1).SetKind(p.Kind).SetNillableLengthMm(p.LengthMM).SetLengthEvidence(p.LengthEvidence).SetColors(p.Colors).SetConstruction(p.Construction).SetShielding(p.Shielding).SetJacket(p.Jacket).SetEnvironmentRating(p.EnvironmentRating).SetReserved(p.Reserved).Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	old, err := db.CableProfile.Query().Where(cableprofile.GroupID(gid), cableprofile.EntityID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if old.Revision != in.ExpectedRevision || old.DefinitionVersion != cables.Version {
		return uuid.Nil, ErrCableConflict
	}
	if old.Kind == cables.Spool && p.Kind != cables.Spool {
		used, err := db.CableStockMovement.Query().Where(cablestockmovement.GroupID(gid), cablestockmovement.SpoolID(id)).Exist(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		if used {
			return uuid.Nil, ErrCableStockHistory
		}
	}
	q := db.CableProfile.UpdateOne(old).AddRevision(1).SetKind(p.Kind).SetLengthEvidence(p.LengthEvidence).SetColors(p.Colors).SetConstruction(p.Construction).SetShielding(p.Shielding).SetJacket(p.Jacket).SetEnvironmentRating(p.EnvironmentRating).SetReserved(p.Reserved)
	if p.LengthMM == nil {
		q.ClearLengthMm()
	} else {
		q.SetLengthMm(*p.LengthMM)
	}
	return old.ID, q.Exec(ctx)
}

func clearTopology(ctx context.Context, db *ent.Client, gid, pid uuid.UUID) error {
	used, err := db.CableAssertion.Query().Where(cableassertion.GroupID(gid), cableassertion.ProfileID(pid)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrCableTestHistory
	}
	ids, err := db.CableEndpoint.Query().Where(cableendpoint.GroupID(gid), cableendpoint.ProfileID(pid)).IDs(ctx)
	if err != nil {
		return err
	}
	linked, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.EndpointIDIn(ids...)).Exist(ctx)
	if err != nil {
		return err
	}
	if linked {
		return ErrCableLinkHistory
	}
	if _, err := db.CablePath.Delete().Where(cablepath.ProfileID(pid)).Exec(ctx); err != nil {
		return err
	}
	if _, err := db.CableConfiguration.Delete().Where(cableconfiguration.ProfileID(pid)).Exec(ctx); err != nil {
		return err
	}
	_, err = db.CableEndpoint.Delete().Where(cableendpoint.ProfileID(pid)).Exec(ctx)
	return err
}

func writeTopology(ctx context.Context, db *ent.Client, gid, id, pid uuid.UUID, p cables.Profile) error {
	for i, e := range p.Endpoints {
		if e.HostID != nil {
			if *e.HostID == id || *e.HostID == uuid.Nil {
				return cables.ErrInvalid
			}
			if err := assertEntityInGroup(ctx, db.Entity, gid, *e.HostID); err != nil {
				return err
			}
		}
		if e.PhotoID != nil {
			if _, err := db.Attachment.Query().Where(attachment.ID(*e.PhotoID), attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).OnlyID(ctx); err != nil {
				return err
			}
		}
		if err := db.CableEndpoint.Create().SetID(e.ID).SetGroupID(gid).SetProfileID(pid).SetOrdinal(int64(i)).SetConnectorKey(e.Connector).SetLabel(e.Label).SetTermination(e.Termination).SetRole(e.Role).SetSubtype(e.Subtype).SetDetails(e.Details).SetNillableHostID(e.HostID).SetNillablePhotoID(e.PhotoID).Exec(ctx); err != nil {
			return err
		}
	}
	for _, c := range p.Configurations {
		if err := db.CableConfiguration.Create().SetID(c.ID).SetGroupID(gid).SetProfileID(pid).SetRevision(1).SetLabel(c.Label).Exec(ctx); err != nil {
			return err
		}
		for _, t := range c.Tips {
			tip, err := db.Entity.Query().Where(entity.ID(*t.ItemID), entity.IDNEQ(id), entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Quantity(1)).Only(ctx)
			if err != nil {
				return err
			}
			if err := db.CableTip.Create().SetGroupID(gid).SetConfigurationID(c.ID).SetInterfaceID(t.InterfaceID).SetTipID(tip.ID).SetSnapshot(tip.Name).Exec(ctx); err != nil {
				return err
			}
		}
	}
	for _, path := range p.Paths {
		if err := writeCablePath(ctx, db, gid, pid, path); err != nil {
			return err
		}
	}
	return nil
}

func writeCablePath(ctx context.Context, db *ent.Client, gid, pid uuid.UUID, p cables.Path) error {
	protocols, err := json.Marshal(p.Protocols)
	if err != nil {
		return err
	}
	if err := db.CablePath.Create().SetID(p.ID).SetGroupID(gid).SetProfileID(pid).SetFromID(p.From).SetToID(p.To).SetKind(p.Kind).SetDirection(p.Direction).SetProtocols(string(protocols)).SetMapping(p.Mapping).SetNillableLengthMm(p.LengthMM).SetNillableConfigurationID(p.ConfigurationID).Exec(ctx); err != nil {
		return err
	}
	for _, ch := range p.Channels {
		if err := db.CableChannel.Create().SetGroupID(gid).SetPathID(p.ID).SetSignal(ch.Signal).SetInputRole(ch.InputRole).SetOutputRole(ch.OutputRole).SetMapping(ch.Mapping).Exec(ctx); err != nil {
			return err
		}
	}
	if v := p.Converter; v != nil {
		return db.CableConverter.Create().SetGroupID(gid).SetPathID(p.ID).SetNillableInputMinMv(v.InputMinMV).SetNillableInputMaxMv(v.InputMaxMV).SetNillableOutputMv(v.OutputMV).SetNillableCutoffMv(v.CutoffMV).SetNillableFuseMa(v.FuseMA).SetDetails(v.Details).Exec(ctx)
	}
	return nil
}

// WithCablePreview runs the same ownership checks and writes as a live command.
// The transaction's deferred rollback also discards the idempotency receipt.
type cablePreviewKey struct{}

func WithCablePreview(ctx context.Context) context.Context {
	return context.WithValue(ctx, cablePreviewKey{}, true)
}
func cablePreview(ctx context.Context) bool { return ctx.Value(cablePreviewKey{}) == true }
func finishCableWrite(ctx context.Context, tx *ent.Tx) error {
	if cablePreview(ctx) {
		return nil
	}
	return tx.Commit()
}

// CableChangedSince includes test results that do not edit the profile itself.
func (w *EnrichWrite) CableChangedSince(id uuid.UUID, at time.Time) (bool, error) {
	return w.tx.CableAssertion.Query().Where(cableassertion.GroupID(w.run.GroupID), cableassertion.ProfileID(id), cableassertion.CreatedAtGTE(at)).Exist(w.ctx)
}
