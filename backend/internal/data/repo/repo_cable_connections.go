package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableendpoint"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cablelink"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableport"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type PortAttributes struct {
	Position string               `json:"position"`
	Subtype  string               `json:"subtype"`
	Details  string               `json:"details"`
	Claims   []cables.Observation `json:"claims"`
}

type DevicePort struct {
	PortAttributes
	ID          uuid.UUID `json:"id"`
	Label       string    `json:"label"`
	Connector   string    `json:"connector"`
	Termination string    `json:"termination"`
	Role        string    `json:"role"`
	Revision    int64     `json:"revision"`
}

type CableConnection struct {
	ID              uuid.UUID  `json:"id"`
	EndpointID      *uuid.UUID `json:"endpointId"      extensions:"x-nullable"`
	PortID          *uuid.UUID `json:"portId"          extensions:"x-nullable"`
	ConfigurationID *uuid.UUID `json:"configurationId" extensions:"x-nullable"`
	ConnectedAt     time.Time  `json:"connectedAt"`
	DisconnectedAt  *time.Time `json:"disconnectedAt"  extensions:"x-nullable"`
	Snapshot        string     `json:"snapshot"`
	Revision        int64      `json:"revision"`
}
type CableConnections struct {
	Ports []DevicePort      `json:"ports"`
	Links []CableConnection `json:"links"`
}
type ConnectionCommand struct {
	RequestKey       string      `json:"requestKey"       validate:"required,max=128"`
	Action           string      `json:"action"`
	Port             *DevicePort `json:"port"             extensions:"x-nullable"`
	PortID           *uuid.UUID  `json:"portId"           extensions:"x-nullable"`
	EndpointID       *uuid.UUID  `json:"endpointId"       extensions:"x-nullable"`
	ConfigurationID  *uuid.UUID  `json:"configurationId"  extensions:"x-nullable"`
	LinkID           *uuid.UUID  `json:"linkId"           extensions:"x-nullable"`
	ExpectedRevision int64       `json:"expectedRevision"`
	Notes            string      `json:"notes"`
}

func portDetails(row *ent.CablePort) DevicePort {
	p := DevicePort{ID: row.ID, Label: row.Label, Connector: row.ConnectorKey, Role: row.Role, Termination: row.Termination, Revision: row.Revision}
	if err := json.Unmarshal([]byte(row.Details), &p.PortAttributes); err != nil {
		p.PortAttributes = PortAttributes{Details: row.Details}
	}
	return p
}
func itemLinks(db *ent.Client, gid, id uuid.UUID) *ent.CableLinkQuery {
	return db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.Or(
		cablelink.HasPortWith(cableport.GroupID(gid), cableport.EntityID(id)),
		cablelink.HasEndpointWith(cableendpoint.GroupID(gid), cableendpoint.HasProfileWith(cableprofile.GroupID(gid), cableprofile.EntityID(id)))))
}
func connectionHistory(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (CableConnections, error) {
	out := CableConnections{Ports: []DevicePort{}, Links: []CableConnection{}}
	ports, err := db.CablePort.Query().Where(cableport.GroupID(gid), cableport.EntityID(id)).Order(ent.Asc(cableport.FieldLabel, cableport.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range ports {
		out.Ports = append(out.Ports, portDetails(row))
	}
	links, err := itemLinks(db, gid, id).Order(ent.Desc(cablelink.FieldConnectedAt, cablelink.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	if len(links) == 0 {
		return out, nil
	}
	catalog, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return out, err
	}
	for _, l := range links {
		out.Links = append(out.Links, CableConnection{ID: l.ID, EndpointID: l.EndpointID, PortID: l.PortID, ConfigurationID: l.ConfigurationID, ConnectedAt: l.ConnectedAt, DisconnectedAt: l.DisconnectedAt, Snapshot: catalog.DescribeConnection(l.Snapshot), Revision: l.Revision})
	}
	return out, nil
}
func (r *EntityRepository) CableConnections(ctx context.Context, gid, id uuid.UUID) (CableConnections, error) {
	if err := cableEnabled(ctx, r.db, gid, false); err != nil {
		return CableConnections{}, err
	}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, id); err != nil {
		return CableConnections{}, err
	}
	return connectionHistory(ctx, r.db, gid, id)
}
func (r *EntityRepository) ChangeConnection(ctx context.Context, gid, id uuid.UUID, in ConnectionCommand) (CableConnections, error) {
	var out CableConnections
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	if err = cableEnabled(ctx, db, gid, true); err != nil {
		return out, err
	}
	replay, err := claimCableRequest(ctx, db, gid, id, "connection", in.RequestKey, in)
	if err != nil {
		return out, err
	}
	if !replay {
		if err = modifyConnection(ctx, db, gid, id, in); err != nil {
			if ent.IsConstraintError(err) {
				return out, ErrCableConflict
			}
			return out, err
		}
	}
	out, err = connectionHistory(ctx, db, gid, id)
	if err != nil {
		return out, err
	}
	return out, finishCableWrite(ctx, tx)
}
func activeDevice(db *ent.Client, gid, id uuid.UUID) *ent.EntityQuery {
	return db.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)), entity.Quantity(1), entity.Archived(false), entity.SoldDateIsNil(), entity.GarageDispositionKind(""))
}
func modifyConnection(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in ConnectionCommand) error {
	if in.Action == "disconnect" && in.LinkID != nil {
		link, err := itemLinks(db, gid, id).Where(cablelink.ID(*in.LinkID), cablelink.DisconnectedAtIsNil(), cablelink.Revision(in.ExpectedRevision)).Only(ctx)
		if ent.IsNotFound(err) {
			return ErrCableConflict
		}
		if err != nil {
			return err
		}
		return db.CableLink.UpdateOne(link).SetDisconnectedAt(time.Now().UTC()).AddRevision(1).Exec(ctx)
	}
	device, err := activeDevice(db, gid, id).Only(ctx)
	if err != nil {
		return err
	}
	switch in.Action {
	case "save_port", "delete_port":
		return changePort(ctx, db, gid, id, in)
	case "connect":
		return connectCable(ctx, db, gid, device, in)
	default:
		return cables.ErrInvalid
	}
}

func changePort(ctx context.Context, db *ent.Client, gid, id uuid.UUID, in ConnectionCommand) error {
	p := in.Port
	if p == nil || p.ID == uuid.Nil {
		return cables.ErrInvalid
	}
	deleting := in.Action == "delete_port"
	if p.Revision != 0 || deleting {
		// The port is the device-side identity for historical links. Edits
		// preserve that identity, but removal would null their foreign key.
		links := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.PortID(p.ID))
		if !deleting {
			links.Where(cablelink.DisconnectedAtIsNil())
		}
		busy, err := links.Exist(ctx)
		if err != nil {
			return err
		}
		if busy {
			return ErrCableConflict
		}
	}
	where := db.CablePort.Query().Where(cableport.ID(p.ID), cableport.EntityID(id), cableport.GroupID(gid), cableport.Revision(p.Revision))
	if deleting {
		row, err := where.Only(ctx)
		if err != nil {
			return err
		}
		return db.CablePort.DeleteOne(row).Exec(ctx)
	}
	c, err := cableCatalog(ctx, db, gid)
	if err != nil {
		return err
	}
	if !p.valid(c) {
		return cables.ErrInvalid
	}
	details, err := json.Marshal(p.PortAttributes)
	if err != nil {
		return err
	}
	if p.Revision == 0 {
		return db.CablePort.Create().SetGroupID(gid).SetID(p.ID).SetEntityID(id).SetConnectorKey(p.Connector).SetTermination(p.Termination).SetRole(p.Role).SetLabel(p.Label).SetDetails(string(details)).SetRevision(1).Exec(ctx)
	}
	row, err := where.Only(ctx)
	if ent.IsNotFound(err) {
		return ErrCableConflict
	}
	if err != nil {
		return err
	}
	return db.CablePort.UpdateOne(row).SetConnectorKey(p.Connector).SetTermination(p.Termination).SetRole(p.Role).SetLabel(p.Label).SetDetails(string(details)).AddRevision(1).Exec(ctx)
}
func (p DevicePort) valid(c cables.Catalog) bool {
	if !c.HasConnector(p.Connector) || !slices.Contains(c.Roles, p.Role) || !slices.Contains(c.Terminations, p.Termination) || len(p.Label) > 255 || len(p.Position) > 255 || len(p.Subtype) > 255 || len(p.Details) > 2048 || len(p.Claims) > 64 {
		return false
	}
	for _, o := range p.Claims {
		if o.Scope != (cables.Scope{}) || o.Replaces != nil || o.Outcome != "not_attempted" || !slices.Contains([]string{"manufacturer", "user", "marking"}, o.Source) || !slices.ContainsFunc(c.Properties, o.Valid) {
			return false
		}
	}
	return true
}
func connectCable(ctx context.Context, db *ent.Client, gid uuid.UUID, device *ent.Entity, in ConnectionCommand) error {
	if in.EndpointID == nil || in.PortID == nil || len(in.Notes) > 2048 {
		return cables.ErrInvalid
	}
	port, err := db.CablePort.Query().Where(cableport.ID(*in.PortID), cableport.GroupID(gid), cableport.EntityID(device.ID)).Only(ctx)
	if err != nil {
		return err
	}
	if port.Revision != in.ExpectedRevision {
		return ErrCableConflict
	}
	end, err := db.CableEndpoint.Query().Where(cableendpoint.ID(*in.EndpointID), cableendpoint.GroupID(gid)).Only(ctx)
	if err != nil {
		return err
	}
	profile, err := db.CableProfile.Query().Where(cableprofile.ID(end.ProfileID), cableprofile.GroupID(gid), cableprofile.Reserved(false)).Only(ctx)
	if err != nil {
		return err
	}
	if profile.EntityID == device.ID || end.HostID != nil && *end.HostID != device.ID {
		return cables.ErrInvalid
	}
	lead, err := activeDevice(db, gid, profile.EntityID).Only(ctx)
	if err != nil {
		return err
	}
	if err = checkConfiguration(ctx, db, gid, profile.ID, lead.ID, in.ConfigurationID); err != nil {
		return err
	}
	snapshot := fmt.Sprintf("%s · %s (%s) ↔ %s · %s (%s) %s", lead.Name, end.Label, end.ConnectorKey, device.Name, port.Label, port.ConnectorKey, in.Notes)
	return db.CableLink.Create().SetGroupID(gid).SetPortID(port.ID).SetEndpointID(end.ID).SetNillableConfigurationID(in.ConfigurationID).SetRevision(1).SetSnapshot(snapshot).SetConnectedAt(time.Now().UTC()).Exec(ctx)
}

func checkConfiguration(ctx context.Context, db *ent.Client, gid, pid, leadID uuid.UUID, config *uuid.UUID) error {
	c := &cableCandidate{row: CableRow{Item: EntitySummary{ID: leadID}}}
	if err := loadSearchConfigurations(ctx, db, gid, []uuid.UUID{pid}, map[uuid.UUID]*cableCandidate{pid: c}); err != nil {
		return err
	}
	if c.row.Installed {
		return ErrCableConflict
	}
	if config == nil {
		if c.configs > 0 {
			return cables.ErrInvalid
		}
		return nil
	}
	if !slices.ContainsFunc(c.profile.Configurations, func(v cables.Configuration) bool { return v.ID == *config }) {
		return ErrCableConflict
	}
	mixed, err := db.CableLink.Query().Where(cablelink.GroupID(gid), cablelink.DisconnectedAtIsNil(), cablelink.HasEndpointWith(cableendpoint.ProfileID(pid)), cablelink.ConfigurationIDNEQ(*config)).Exist(ctx)
	if err != nil {
		return err
	}
	if mixed {
		return ErrCableConflict
	}
	return nil
}
