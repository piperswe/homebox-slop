package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

// ServicePartAction adds an installation effect to the service operation on
// save. The operation owns its effective day and target role.
type ServicePartAction struct {
	Kind             garage.InstallationActionKind `json:"kind"`
	PartID           *uuid.UUID                    `json:"partId,omitempty"         extensions:"x-nullable,x-omitempty"`
	NewPart          *NewServicePart               `json:"newPart,omitempty"        extensions:"x-nullable,x-omitempty"`
	InstallationID   *uuid.UUID                    `json:"installationId,omitempty" extensions:"x-nullable,x-omitempty"`
	AdapterID        *uuid.UUID                    `json:"adapterId,omitempty"      extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int                           `json:"expectedRevision"`
	Time             string                        `json:"time"`
	Order            int                           `json:"order"`
	Readings         []InstallationReadingInput    `json:"readings,omitempty"       extensions:"x-nullable,x-omitempty"`
}

type NewServicePart struct {
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer"`
	ModelNumber  string `json:"modelNumber"`
	SerialNumber string `json:"serialNumber"`
}

type serviceVisitEffects struct {
	stock    stockEdit
	parts    []InstallationChangeInput
	settings ServicePartSettings
}

type ServicePartSettings struct {
	Actor                string
	AutoIncrementAssetID bool
}

func (effects *serviceVisitEffects) addParts(ctx context.Context, tx *ent.Tx, gid, host uuid.UUID, parent serviceParent, first, last string, inputs []ServiceLineInput, now time.Time) error {
	for i, input := range inputs {
		if len(input.PartActions) == 0 && input.PhysicalTarget == nil {
			continue
		}
		if len(effects.parts)+len(input.PartActions) > 25 {
			return fmt.Errorf("%w: record up to 25 installation effects in one service command", garage.ErrInstallationInput)
		}
		line, err := tx.ServiceLine.Query().Where(parent.lines(), serviceline.LineOrder(i)).Only(ctx)
		if err != nil {
			return err
		}
		if input.PhysicalTarget != nil {
			if err := writeServiceComponentTarget(ctx, tx, gid, host, line, *input.PhysicalTarget, first, last, now); err != nil {
				return err
			}
		}
		for _, action := range input.PartActions {
			change, err := effects.serviceMountChange(ctx, tx, gid, host, first, line, action)
			if err != nil {
				return err
			}
			effects.parts = append(effects.parts, change)
		}
	}
	return nil
}

func (effects *serviceVisitEffects) serviceMountChange(ctx context.Context, tx *ent.Tx, gid, host uuid.UUID, day string, line *ent.ServiceLine, action ServicePartAction) (InstallationChangeInput, error) {
	change := InstallationChangeInput{Kind: action.Kind, PartID: optionalID(action.PartID), InstallationID: action.InstallationID,
		ExpectedRevision: action.ExpectedRevision, At: garage.UsagePoint{Date: day, Time: action.Time, Order: action.Order}}
	switch action.Kind {
	case garage.FitPart:
		if action.NewPart != nil && action.PartID != nil {
			return change, fmt.Errorf("%w: select an existing part or create a new part", garage.ErrInstallationInput)
		}
		if action.NewPart != nil {
			id, err := createPartFromService(ctx, tx, gid, *action.NewPart, effects.settings.AutoIncrementAssetID)
			if err != nil {
				return change, err
			}
			change.PartID = id
		}
		change.HostID, change.RoleID = &host, line.RoleID
		change.AdapterID = action.AdapterID
		change.FitLineID, change.FitReadings = &line.ID, action.Readings
	case garage.RemovePart:
		if action.NewPart != nil || action.AdapterID != nil {
			return change, fmt.Errorf("%w: choose an existing installation to remove", garage.ErrInstallationInput)
		}
		change.RemovalLineID, change.RemovalReadings = &line.ID, action.Readings
	default:
		return change, fmt.Errorf("%w: choose a fit or removal on this service line", garage.ErrInstallationInput)
	}
	return change, nil
}

func createPartFromService(ctx context.Context, tx *ent.Tx, gid uuid.UUID, part NewServicePart, autoIncrement bool) (uuid.UUID, error) {
	part.Name = strings.TrimSpace(part.Name)
	if !garage.ServiceText(part.Name, 255, true) || !garage.ServiceText(part.Manufacturer, 255, false) ||
		!garage.ServiceText(part.ModelNumber, 255, false) || !garage.ServiceText(part.SerialNumber, 255, false) {
		return uuid.Nil, fmt.Errorf("%w: enter a valid part name and optional identifiers", garage.ErrInstallationInput)
	}
	itemType, err := tx.EntityType.Query().Where(entitytype.HasGroupWith(group.ID(gid)), entitytype.IsLocation(false)).
		Order(entitytype.ByCreatedAt()).First(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	create := tx.Entity.Create().SetGroupID(gid).SetEntityTypeID(itemType.ID).SetName(part.Name).SetQuantity(1).
		SetManufacturer(part.Manufacturer).SetModelNumber(part.ModelNumber).SetSerialNumber(part.SerialNumber)
	if autoIncrement {
		entities := EntityRepository{db: tx.Client()}
		highest, err := entities.GetHighestAssetIDTx(ctx, tx, gid)
		if err != nil {
			return uuid.Nil, err
		}
		create.SetAssetID(int64(highest) + 1)
	}
	item, err := create.Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return item.ID, nil
}

func (effects *serviceVisitEffects) apply(ctx context.Context, repo *GarageRepository, tx *ent.Tx, gid uuid.UUID, now time.Time) error {
	if err := effects.stock.apply(ctx, tx, gid, now); err != nil {
		return err
	}
	if len(effects.parts) == 0 {
		return nil
	}
	_, err := repo.ApplyInstallation(ctx, tx, gid, effects.settings.Actor, InstallationCommandInput{Changes: effects.parts}, now)
	return err
}
