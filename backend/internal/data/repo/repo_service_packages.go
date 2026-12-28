package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicepackage"
)

type ServicePackageStep struct {
	Operation string `json:"operation"`
	Position  string `json:"position"`
	Label     string `json:"label"`
	Quantity  int    `json:"quantity"`
	Optional  bool   `json:"optional"`
}

type ServicePackageDefinition struct {
	Kinds []string             `json:"kinds"`
	Steps []ServicePackageStep `json:"steps"`
}

type ServicePackageInput struct {
	ServiceCommand
	ServicePackageDefinition
	Name    string `json:"name"`
	Retired bool   `json:"retired"`
}

type ServicePackageView struct {
	ServicePackageDefinition
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
	Custom   bool   `json:"custom"`
	Retired  bool   `json:"retired"`
}

func starterPackage(id, name string, kinds []string, steps ...ServicePackageStep) ServicePackageView {
	return ServicePackageView{ID: id, Name: name, Revision: 1, ServicePackageDefinition: ServicePackageDefinition{Kinds: kinds, Steps: steps}}
}

func packageStep(key, position string, optional bool) ServicePackageStep {
	return ServicePackageStep{Operation: key, Position: position, Quantity: 1, Optional: optional}
}

func starterServicePackages() []ServicePackageView {
	motor := []string{"automobile", "motorcycle"}
	drive := []string{"motorcycle", "bicycle"}
	return []ServicePackageView{
		starterPackage("oil_filter", "Oil and filter", motor, packageStep("engine_oil.replace", "", false), packageStep("engine_oil_filter.replace", "", true)),
		starterPackage("brakes", "Brake service", nil, packageStep("brake_pad.replace", "", false), packageStep("brake_rotor.measure", "", true), packageStep("brake_fluid.replace", "", true)),
		starterPackage("wheel_change", "Seasonal wheel change", nil, packageStep("tire_set.changeover", "", false), packageStep("tire_pressure.adjust", "", true)),
		starterPackage("chain_sprockets", "Chain and sprockets", drive, packageStep("drive_chain.replace", "", false), packageStep("sprocket.replace", "front", true), packageStep("sprocket.replace", "rear", true)),
		starterPackage("pre_event", "Pre-event inspection", nil, packageStep("vehicle.inspect", "", false), packageStep("tire.inspect", "", true), packageStep("brake_system.inspect", "", true)),
		starterPackage("post_event", "Post-event inspection", nil, packageStep("vehicle.inspect", "", false), packageStep("tire.measure", "", true), packageStep("brake_pad.measure", "", true)),
		starterPackage("bicycle_tune", "Bicycle tune-up", []string{"bicycle"}, packageStep("vehicle.inspect", "", false), packageStep("drive_chain.measure", "", true), packageStep("derailleur.adjust", "", true), packageStep("brake_system.inspect", "", true)),
	}
}

func mapServicePackage(row *ent.ServicePackage) (ServicePackageView, error) {
	out := ServicePackageView{ID: row.ID.String(), Name: row.Name, Revision: row.Revision, Custom: true, Retired: row.Retired}
	err := json.Unmarshal([]byte(row.Definition), &out.ServicePackageDefinition)
	return out, err
}

func packageQuery(db *ent.Client, gid uuid.UUID) *ent.ServicePackageQuery {
	return db.ServicePackage.Query().Where(servicepackage.GroupID(gid))
}

func (r *GarageRepository) ServicePackages(ctx context.Context, gid uuid.UUID) ([]ServicePackageView, error) {
	out := starterServicePackages()
	rows, err := packageQuery(r.db, gid).Order(ent.Asc(servicepackage.FieldName, servicepackage.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		p, err := mapServicePackage(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (r *GarageRepository) ServicePackage(ctx context.Context, gid, id uuid.UUID) (ServicePackageView, error) {
	row, err := packageQuery(r.db, gid).Where(servicepackage.ID(id)).Only(ctx)
	if err != nil {
		return ServicePackageView{}, err
	}
	return mapServicePackage(row)
}

func validateServicePackage(ctx context.Context, db *ent.Client, gid uuid.UUID, name string, def ServicePackageDefinition, restoring bool, previous []ServicePackageStep) error {
	if !garage.ServiceText(name, 200, true) || len(def.Steps) == 0 || len(def.Steps) > 25 || len(def.Kinds) > 3 {
		return fmt.Errorf("%w: enter a package name and between 1 and 25 steps", garage.ErrServiceInput)
	}
	kinds := make(map[string]bool)
	for _, kind := range def.Kinds {
		if _, ok := garage.Definitions().Kind(kind); !ok || kinds[kind] {
			return garage.ErrServiceInput
		}
		kinds[kind] = true
	}
	retained := make(map[ServicePackageStep]int, len(previous))
	for _, step := range previous {
		retained[step]++
	}
	total := 0
	for _, step := range def.Steps {
		if step.Quantity < 1 || step.Quantity > 25 || !garage.ServiceText(step.Label, 200, false) ||
			!garage.ServiceText(step.Position, 100, false) {
			return garage.ErrServiceInput
		}
		total += step.Quantity
		if _, ok := garage.BuiltinOperation(step.Operation); ok {
			continue
		}
		if !strings.HasPrefix(step.Operation, "custom.") {
			return garage.ErrServiceInput
		}
		revision, err := latestOperation(ctx, db, gid, step.Operation)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if revision == nil || (!restoring && revision.Retired && retained[step] == 0) {
			return fmt.Errorf("%w: package operation is unavailable", garage.ErrServiceInput)
		}
		if retained[step] > 0 {
			retained[step]--
		}
	}
	if total > 100 {
		return garage.ErrServiceInput
	}
	return nil
}

func (r *GarageRepository) SaveServicePackage(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, input ServicePackageInput) (uuid.UUID, error) {
	input.Name = strings.TrimSpace(input.Name)
	var previous []ServicePackageStep
	if id != uuid.Nil {
		row, err := packageQuery(tx.Client(), gid).Where(servicepackage.ID(id), servicepackage.Revision(input.ExpectedRevision)).Only(ctx)
		if ent.IsNotFound(err) {
			return uuid.Nil, ErrServiceRevision
		}
		if err != nil {
			return uuid.Nil, err
		}
		pkg, err := mapServicePackage(row)
		if err != nil {
			return uuid.Nil, err
		}
		previous = pkg.Steps
	}
	if err := validateServicePackage(ctx, tx.Client(), gid, input.Name, input.ServicePackageDefinition, false, previous); err != nil {
		return uuid.Nil, err
	}
	raw, err := json.Marshal(input.ServicePackageDefinition)
	if err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		if err := checkServiceRevision(0, input.ExpectedRevision); err != nil {
			return uuid.Nil, err
		}
		id = uuid.New()
		return id, tx.ServicePackage.Create().SetID(id).SetGroupID(gid).SetName(input.Name).
			SetDefinition(string(raw)).SetRetired(input.Retired).Exec(ctx)
	}
	count, err := tx.ServicePackage.Update().Where(servicepackage.GroupID(gid), servicepackage.ID(id),
		servicepackage.Revision(input.ExpectedRevision)).SetName(input.Name).SetDefinition(string(raw)).
		SetRetired(input.Retired).AddRevision(1).Save(ctx)
	if err == nil && count != 1 {
		err = ErrServiceRevision
	}
	return id, err
}

func validateRestoredPackages(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := packageQuery(db, gid).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		mapped, err := mapServicePackage(row)
		if err != nil {
			return err
		}
		if err := validateServicePackage(ctx, db, gid, mapped.Name, mapped.ServicePackageDefinition, true, nil); err != nil {
			return err
		}
	}
	return nil
}
