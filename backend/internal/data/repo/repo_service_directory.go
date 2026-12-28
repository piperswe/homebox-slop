package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovider"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceoperationrevision"
)

const maxServiceDefinitionBytes = 32_768

func checkServiceRevision(existing, expected int) error {
	if existing != expected {
		return ErrServiceRevision
	}
	return nil
}

func providerQuery(db *ent.Client, gid uuid.UUID) *ent.GarageProviderQuery {
	return db.GarageProvider.Query().Where(garageprovider.GroupID(gid))
}

func mapServiceProvider(p *ent.GarageProvider) ServiceProvider {
	return ServiceProvider{ID: p.ID, Revision: p.Revision, Name: p.Name, Contact: p.Contact,
		Location: p.Location, Notes: p.Notes, DIY: p.Diy, Retired: p.Retired}
}

func (r *GarageRepository) ServiceProviders(ctx context.Context, gid uuid.UUID) ([]ServiceProvider, error) {
	return mapTEachErrFunc(mapServiceProvider)(providerQuery(r.db, gid).Order(ent.Asc(garageprovider.FieldName, garageprovider.FieldID)).All(ctx))
}

func (r *GarageRepository) ServiceProvider(ctx context.Context, gid, id uuid.UUID) (ServiceProvider, error) {
	return mapTErrFunc(mapServiceProvider)(providerQuery(r.db, gid).Where(garageprovider.ID(id)).Only(ctx))
}

func (r *GarageRepository) SaveProvider(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, in ProviderUpdate) (uuid.UUID, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !garage.ServiceText(in.Name, 200, true) || !garage.ServiceText(in.Contact, 500, false) ||
		!garage.ServiceText(in.Location, 500, false) || !garage.ServiceText(in.Notes, 2500, false) {
		return uuid.Nil, fmt.Errorf("%w: provide a name and valid provider details", garage.ErrServiceInput)
	}
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		id = uuid.New()
		err := tx.GarageProvider.Create().SetID(id).SetGroupID(gid).SetName(in.Name).
			SetContact(in.Contact).SetLocation(in.Location).SetNotes(in.Notes).SetDiy(in.DIY).SetRetired(in.Retired).Exec(ctx)
		return id, err
	}
	old, err := providerQuery(tx.Client(), gid).Where(garageprovider.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(old.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	return id, tx.GarageProvider.UpdateOneID(id).SetName(in.Name).SetContact(in.Contact).
		SetLocation(in.Location).SetNotes(in.Notes).SetDiy(in.DIY).SetRetired(in.Retired).AddRevision(1).Exec(ctx)
}

func serviceProviderName(ctx context.Context, db *ent.Client, gid uuid.UUID, id, oldID *uuid.UUID, oldName string) (string, error) {
	if id == nil {
		return "", nil
	}
	if oldID != nil && *oldID == *id {
		return oldName, nil
	}
	provider, err := providerQuery(db, gid).Where(garageprovider.ID(*id)).Only(ctx)
	if err != nil {
		return "", err
	}
	if provider.Retired {
		return "", fmt.Errorf("%w: select an active provider", garage.ErrServiceInput)
	}
	return provider.Name, nil
}

func mapServiceRole(role *ent.EquipmentRole) ServiceRole {
	return ServiceRole{ID: role.ID, Revision: role.Revision, Name: role.Name, Component: role.Component,
		Position: role.Position, Retired: role.Retired}
}

func serviceRoles(db *ent.Client, itemID uuid.UUID) *ent.EquipmentRoleQuery {
	return db.EquipmentRole.Query().Where(equipmentrole.EntityID(itemID))
}

func (r *GarageRepository) EquipmentRoles(ctx context.Context, gid, itemID uuid.UUID) ([]ServiceRole, error) {
	if _, err := usageItem(ctx, r.db, gid, itemID); err != nil {
		return nil, err
	}
	return mapTEachErrFunc(mapServiceRole)(serviceRoles(r.db, itemID).Order(ent.Asc(equipmentrole.FieldName, equipmentrole.FieldID)).All(ctx))
}

func (r *GarageRepository) EquipmentRole(ctx context.Context, gid, itemID, id uuid.UUID) (ServiceRole, error) {
	if _, err := usageItem(ctx, r.db, gid, itemID); err != nil {
		return ServiceRole{}, err
	}
	return mapTErrFunc(mapServiceRole)(serviceRoles(r.db, itemID).Where(equipmentrole.ID(id)).Only(ctx))
}

func (r *GarageRepository) SaveEquipmentRole(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in EquipmentRoleUpdate) (uuid.UUID, error) {
	if _, err := serviceItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Component = strings.TrimSpace(in.Component)
	in.Position = strings.TrimSpace(in.Position)
	if !garage.ServiceText(in.Name, 200, true) || !garage.ServiceText(in.Component, 80, true) ||
		!garage.ServiceText(in.Position, 80, false) {
		return uuid.Nil, fmt.Errorf("%w: provide a valid role, component and position", garage.ErrServiceInput)
	}
	if id == uuid.Nil {
		if err := checkServiceRevision(0, in.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		id = uuid.New()
		err := tx.EquipmentRole.Create().SetID(id).SetEntityID(itemID).SetName(in.Name).
			SetComponent(in.Component).SetPosition(in.Position).SetRetired(in.Retired).Exec(ctx)
		if ent.IsConstraintError(err) {
			return uuid.Nil, fmt.Errorf("%w: this component role already exists", ErrServiceRevision)
		}
		return id, err
	}
	role, err := serviceRoles(tx.Client(), itemID).Where(equipmentrole.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(role.Revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if role.Component != in.Component || role.Position != in.Position {
		return uuid.Nil, fmt.Errorf("%w: create a separate role for a different component or position", garage.ErrServiceInput)
	}
	err = tx.EquipmentRole.UpdateOneID(id).SetName(in.Name).SetRetired(in.Retired).AddRevision(1).Exec(ctx)
	if ent.IsConstraintError(err) {
		return uuid.Nil, fmt.Errorf("%w: this component role already exists", ErrServiceRevision)
	}
	return id, err
}

func operationRevisions(db *ent.Client, gid uuid.UUID) *ent.ServiceOperationRevisionQuery {
	return db.ServiceOperationRevision.Query().Where(serviceoperationrevision.GroupID(gid))
}

func latestOperation(ctx context.Context, db *ent.Client, gid uuid.UUID, key string) (*ent.ServiceOperationRevision, error) {
	return operationRevisions(db, gid).Where(serviceoperationrevision.Key(key)).
		Order(ent.Desc(serviceoperationrevision.FieldRevision)).First(ctx)
}

func (r *GarageRepository) SaveServiceOperation(ctx context.Context, tx *ent.Tx, gid uuid.UUID, in OperationUpdate) (uuid.UUID, error) {
	def := in.Definition
	if !strings.HasPrefix(def.Key, "custom.") {
		return uuid.Nil, fmt.Errorf("%w: custom operation keys must use the custom. prefix", garage.ErrServiceInput)
	}
	def.Revision = 1
	if def.Fields == nil {
		def.Fields = []garage.ServiceField{}
	}
	if err := def.Validate(); err != nil {
		return uuid.Nil, err
	}
	old, err := latestOperation(ctx, tx.Client(), gid, def.Key)
	if err != nil && !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	version := 0
	if old != nil {
		version = old.Revision
	}
	if err := checkServiceRevision(version, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	def.Revision = version + 1
	raw, err := json.Marshal(def)
	if err != nil {
		return uuid.Nil, err
	}
	if len(raw) > maxServiceDefinitionBytes {
		return uuid.Nil, fmt.Errorf("%w: encoded operation definition exceeds %d bytes", garage.ErrServiceInput, maxServiceDefinitionBytes)
	}
	id := uuid.New()
	return id, tx.ServiceOperationRevision.Create().SetID(id).SetGroupID(gid).SetKey(def.Key).
		SetRevision(def.Revision).SetDefinition(string(raw)).SetRetired(in.Retired).Exec(ctx)
}

func decodeServiceDefinition(raw string) (garage.OperationDefinition, error) {
	var d garage.OperationDefinition
	if len(raw) > maxServiceDefinitionBytes {
		return d, garage.ErrServiceInput
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return d, err
	}
	return d, d.Validate()
}

func (r *GarageRepository) CustomServiceOperation(ctx context.Context, gid, id uuid.UUID) (ServiceOperation, error) {
	row, err := operationRevisions(r.db, gid).Where(serviceoperationrevision.ID(id)).Only(ctx)
	if err != nil {
		return ServiceOperation{}, err
	}
	def, err := decodeServiceDefinition(row.Definition)
	if def.Fields == nil {
		def.Fields = []garage.ServiceField{}
	}
	return ServiceOperation{OperationDefinition: def, Custom: true, Retired: row.Retired, Suggested: !row.Retired}, err
}

func (r *GarageRepository) ServiceOperations(ctx context.Context, gid, itemID uuid.UUID, kind string) ([]ServiceOperation, error) {
	var profile *ent.VehicleProfile
	var manufacturer string
	if itemID != uuid.Nil {
		item, err := usageItem(ctx, r.db, gid, itemID)
		if err != nil {
			return nil, err
		}
		manufacturer = strings.TrimSpace(item.Manufacturer)
		profile, err = item.QueryVehicleProfile().Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return nil, err
		}
		if profile != nil {
			kind = profile.Kind
		}
	}
	out := make([]ServiceOperation, 0)
	for _, def := range garage.Operations() {
		out = append(out, ServiceOperation{OperationDefinition: def, ServiceOperationLabel: serviceOperationLabel(def.Key, def.Revision, kind),
			Aliases: garage.OperationAliases(def.Key), Suggested: operationSuggested(def, profile, kind, manufacturer)})
	}
	revs, err := operationRevisions(r.db, gid).Order(ent.Asc(serviceoperationrevision.FieldKey), ent.Desc(serviceoperationrevision.FieldRevision)).All(ctx)
	if err != nil {
		return nil, err
	}
	for i, rev := range revs {
		if i > 0 && rev.Key == revs[i-1].Key {
			continue
		}
		def, err := decodeServiceDefinition(rev.Definition)
		if err != nil {
			return nil, err
		}
		if def.Fields == nil {
			def.Fields = []garage.ServiceField{}
		}
		out = append(out, ServiceOperation{OperationDefinition: def, Custom: true, Retired: rev.Retired,
			Suggested: !rev.Retired && operationSuggested(def, profile, kind, manufacturer)})
	}
	return out, nil
}

func operationSuggested(def garage.OperationDefinition, profile *ent.VehicleProfile, kind, manufacturer string) bool {
	if kind != "" && len(def.Kinds) > 0 && !slices.Contains(def.Kinds, kind) {
		return false
	}
	if manufacturer != "" {
		switch def.Component {
		case "bmw_inspection_i", "bmw_inspection_ii":
			if !strings.EqualFold(manufacturer, "BMW") {
				return false
			}
		case "pdk_gearbox_oil", "pdk_clutch_oil":
			if !strings.EqualFold(manufacturer, "Porsche") {
				return false
			}
		}
	}
	if profile == nil {
		return true
	}
	if !garage.OperationEquipmentMatches(def.Key, profile.Propulsion, profile.FinalDrive, profile.Suspension) {
		return false
	}
	if def.Key == rotateTiresOperation && (profile.Kind != "automobile" || profile.WheelLayout != "four") {
		return false
	}
	electric := profile.Propulsion == "electric" || profile.Propulsion == "electric_assist" || profile.Propulsion == "hybrid"
	switch def.Component {
	case "drive_chain":
		return profile.FinalDrive == "chain" || profile.FinalDrive == ""
	case "drive_belt":
		return profile.FinalDrive == "belt" || profile.FinalDrive == ""
	case "engine_oil", "engine_oil_filter", "fuel_filter", "spark_plug", "carburetor", "engine_compression":
		return profile.Propulsion == "combustion" || profile.Propulsion == "hybrid" || profile.Propulsion == ""
	case "registration":
		return profile.Registration
	case "fork_lower_legs", "suspension_fork":
		return profile.Suspension != "none" && profile.Suspension != "rear"
	case "rear_shock":
		return profile.Suspension != "none" && profile.Suspension != "front"
	default:
		return def.Category != "electric_drive" || electric
	}
}
