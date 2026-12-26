package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

const catalogReplacementEffect = "component_replaced"

type CatalogObservationUpdate struct {
	ObservedOn       string     `json:"observedOn"`
	Make             string     `json:"make"`
	Model            string     `json:"model"`
	Confidence       string     `json:"confidence"`
	Evidence         string     `json:"evidence"`
	AccountedLineID  *uuid.UUID `json:"accountedLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int        `json:"expectedRevision"`
	RequestKey       string     `json:"requestKey"`
}

type CatalogObservationView struct {
	ID              uuid.UUID  `json:"id"`
	RoleID          uuid.UUID  `json:"roleId"`
	Revision        int        `json:"revision"`
	ObservedOn      string     `json:"observedOn"`
	Make            string     `json:"make"`
	Model           string     `json:"model"`
	Confidence      string     `json:"confidence"`
	Evidence        string     `json:"evidence"`
	AccountedLineID *uuid.UUID `json:"accountedLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ReconfirmLineID *uuid.UUID `json:"reconfirmLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	Current         bool       `json:"current"`
}

type catalogReplacement struct {
	completion garage.ServiceCompletion
	component  string
}

type catalogStatusData struct {
	profiles     map[uuid.UUID]*ent.VehicleProfile
	observed     map[uuid.UUID]*ent.CatalogComponentObservation
	replacements map[uuid.UUID][]catalogReplacement
}

func catalogVehicle(item *ent.Entity, profile *ent.VehicleProfile) catalog.Vehicle {
	v := catalog.Vehicle{Make: item.Manufacturer, Model: item.ModelNumber, Profile: map[string]string{}}
	if profile == nil {
		return v
	}
	v.Kind, v.Market = profile.Kind, strings.ToUpper(catalog.CanonicalMarket(profile.Market))
	if profile.ModelYear != nil {
		v.Year = *profile.ModelYear
	}
	for key, value := range map[string]string{"generation": profile.Generation, "trim": profile.Trim, "powertrain": profile.Powertrain, "drivetrain": profile.Drivetrain, "propulsion": profile.Propulsion} {
		if value = strings.TrimSpace(value); value != "" {
			v.Profile[key] = value
		}
	}
	return v
}

func loadCatalogStatus(ctx context.Context, db *ent.Client, gid uuid.UUID, ids []uuid.UUID) (catalogStatusData, error) {
	data := catalogStatusData{profiles: map[uuid.UUID]*ent.VehicleProfile{}, observed: map[uuid.UUID]*ent.CatalogComponentObservation{}, replacements: map[uuid.UUID][]catalogReplacement{}}
	profiles, err := db.VehicleProfile.Query().Where(vehicleprofile.EntityIDIn(ids...)).All(ctx)
	if err != nil {
		return data, err
	}
	for _, row := range profiles {
		data.profiles[row.EntityID] = row
	}
	observations, err := db.CatalogComponentObservation.Query().Where(catalogcomponentobservation.HasRoleWith(equipmentrole.EntityIDIn(ids...))).
		WithRole().Order(ent.Desc(catalogcomponentobservation.FieldRevision)).All(ctx)
	if err != nil {
		return data, err
	}
	for _, row := range observations {
		if data.observed[row.RoleID] == nil {
			data.observed[row.RoleID] = row
		}
	}
	if len(data.observed) == 0 {
		return data, nil
	}
	lines, err := scheduleServiceLines(db, gid, ids...).Where(serviceline.EffectEQ(catalogReplacementEffect)).All(ctx)
	if err != nil {
		return data, err
	}
	for _, line := range lines {
		itemID, replacement, err := catalogReplacementFromLine(line)
		if err != nil {
			return data, err
		}
		if itemID != uuid.Nil && replacement.completion.Verified {
			data.replacements[itemID] = append(data.replacements[itemID], replacement)
		}
	}
	return data, nil
}

func catalogReplacementFromLine(line *ent.ServiceLine) (uuid.UUID, catalogReplacement, error) {
	itemID, completion := scheduleServiceEvidence(line)
	definition, err := decodeServiceDefinition(line.Definition)
	if err != nil {
		return uuid.Nil, catalogReplacement{}, err
	}
	return itemID, catalogReplacement{completion: completion, component: definition.Component}, nil
}

func (r catalogReplacement) covers(role *ent.EquipmentRole) bool {
	return r.completion.Verified && r.component == role.Component && r.completion.Target.Effect == catalogReplacementEffect &&
		(r.completion.Target.RoleID == uuid.Nil || r.completion.Target.RoleID == role.ID)
}

func (d catalogStatusData) observationView(row *ent.CatalogComponentObservation) CatalogObservationView {
	view := CatalogObservationView{ID: row.ID, RoleID: row.RoleID, Revision: row.Revision, ObservedOn: row.ObservedOn, Make: row.Make, Model: row.Model,
		Confidence: row.Confidence, Evidence: row.Evidence, AccountedLineID: row.AccountedLineID, Current: row.Confidence == "observed" && !row.Edges.Role.Retired}
	for _, replacement := range d.replacements[row.Edges.Role.EntityID] {
		if !replacement.covers(row.Edges.Role) || replacement.completion.ID == optionalScheduleID(row.AccountedLineID) {
			continue
		}
		if day := replacement.completion.At.Dates.Latest; day == "" || day >= row.ObservedOn {
			view.Current = false
			if view.ReconfirmLineID == nil || replacement.completion.ID.String() < view.ReconfirmLineID.String() {
				id := replacement.completion.ID
				view.ReconfirmLineID = &id
			}
		}
	}
	return view
}

func (r *GarageRepository) SaveCatalogObservation(ctx context.Context, tx *ent.Tx, gid, itemID, roleID uuid.UUID, in CatalogObservationUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	role, err := serviceRoles(tx.Client(), itemID).Where(equipmentrole.ID(roleID), equipmentrole.Retired(false)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	in.Make, in.Model = strings.TrimSpace(in.Make), strings.TrimSpace(in.Model)
	if err := validateCatalogObservation(in, today); err != nil {
		return uuid.Nil, err
	}
	last, err := tx.CatalogComponentObservation.Query().Where(catalogcomponentobservation.RoleID(roleID)).
		Order(ent.Desc(catalogcomponentobservation.FieldRevision)).First(ctx)
	revision := 0
	if err == nil {
		revision = last.Revision
		if in.ObservedOn < last.ObservedOn {
			return uuid.Nil, fmt.Errorf("%w: observations must follow the current observation date", catalog.ErrInput)
		}
	} else if !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if err := validateCatalogReplacement(ctx, tx.Client(), gid, role, in.AccountedLineID, in.ObservedOn); err != nil {
		return uuid.Nil, err
	}
	row, err := tx.CatalogComponentObservation.Create().SetRoleID(roleID).SetNillableAccountedLineID(in.AccountedLineID).
		SetRevision(revision + 1).SetObservedOn(in.ObservedOn).SetMake(in.Make).SetModel(in.Model).SetConfidence(in.Confidence).SetEvidence(in.Evidence).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func validateCatalogObservation(in CatalogObservationUpdate, today string) error {
	day, err := time.Parse(time.DateOnly, in.ObservedOn)
	known := in.Confidence != "unknown"
	if err != nil || day.Year() < 1800 || in.ObservedOn > today || !slices.Contains([]string{"observed", "reported", "unknown"}, in.Confidence) ||
		!garage.ServiceText(in.Make, 100, known) || !garage.ServiceText(in.Model, 160, known) || !garage.ServiceText(in.Evidence, 500, false) ||
		(in.AccountedLineID != nil && in.Confidence != "observed") {
		return fmt.Errorf("%w: provide the observation date, model and confidence", catalog.ErrInput)
	}
	return nil
}

func validateCatalogReplacement(ctx context.Context, db *ent.Client, gid uuid.UUID, role *ent.EquipmentRole, lineID *uuid.UUID, observedOn string) error {
	if lineID == nil {
		return nil
	}
	line, err := scheduleServiceLines(db, gid, role.EntityID).Where(serviceline.ID(*lineID)).Only(ctx)
	if err != nil {
		return err
	}
	_, replacement, err := catalogReplacementFromLine(line)
	if err != nil {
		return err
	}
	if !replacement.covers(role) || replacement.completion.At.Dates.Latest == "" || replacement.completion.At.Dates.Latest > observedOn {
		return fmt.Errorf("%w: choose a verified replacement of this assembly on or before the observation", catalog.ErrInput)
	}
	return nil
}
