package repo

import (
	"context"
	"errors"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/cableprofile"
)

// DetailInventory shadows the required legacy serial field so a passive
// vehicle read omits the key altogether, even for an empty serial.
type DetailInventory struct {
	EntityOut
	SerialNumber *string `json:"serialNumber,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ItemDetailContext struct {
	Item           DetailInventory `json:"item"`
	Profile        string          `json:"profile"                 enums:"ordinary,vehicle,cable,conflict"`
	Garage         VehicleDetail   `json:"garage"`
	CableAccess    string          `json:"cableAccess"             enums:"disabled,denied,read,write"`
	CableRevision  int64           `json:"cableRevision,omitempty" extensions:"x-nullable,x-omitempty"`
	CanSetupCable  bool            `json:"canSetupCable"`
	CanCreateIssue bool            `json:"canCreateIssue"`
	IdentityLocked bool            `json:"identityLocked"`
}

// Resolve membership even for an unprofiled item, so the access result does
// not distinguish a hidden profile from a collection with no cable data.
func (r *EntityRepository) detailCableAccess(ctx context.Context, g Group) (string, error) {
	if !g.CablesEnabled {
		return "disabled", nil
	}
	err := cableAccess(ctx, r.db, g.ID, false)
	if errors.Is(err, ErrCableAccess) {
		return "denied", nil
	}
	if err != nil {
		return "", err
	}
	err = cableAccess(ctx, r.db, g.ID, true)
	if errors.Is(err, ErrCableAccess) {
		return CableRead, nil
	}
	return CableWrite, err
}

func (r *EntityRepository) ItemDetail(ctx context.Context, g Group, item EntityOut, vehicle VehicleDetail) (ItemDetailContext, error) {
	access, err := r.detailCableAccess(ctx, g)
	if err != nil {
		return ItemDetailContext{}, err
	}
	profile, err := r.db.CableProfile.Query().Where(cableprofile.GroupID(g.ID), cableprofile.EntityID(item.ID)).Select(cableprofile.FieldRevision).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return ItemDetailContext{}, err
	}
	physical := item.Quantity == 1 && item.EntityType != nil && !item.EntityType.IsLocation
	result := ItemDetailContext{Profile: "ordinary", CableAccess: access, IdentityLocked: profile != nil || vehicle.Profile != nil}
	if vehicle.Profile != nil {
		result.Profile = "vehicle"
		item.SerialNumber = ""
	} else {
		result.Item.SerialNumber = &item.SerialNumber
	}
	result.Item.EntityOut = item
	if profile != nil {
		vehicle.CanEnable = false
		if vehicle.Profile != nil {
			result.Profile = "conflict"
			vehicle = VehicleDetail{GroupID: g.ID, VehicleSummary: VehicleSummary{EntityID: item.ID}}
		} else if access == CableRead || access == CableWrite {
			result.Profile = "cable"
			result.CableRevision = profile.Revision
		}
	}
	result.CanSetupCable = physical && !result.IdentityLocked && access == CableWrite
	result.Garage = vehicle
	if vehicle.CanWrite && physical {
		err = checkIssueWritable(ctx, r.db, g.ID, item.ID)
		if err != nil && !errors.Is(err, ErrVehicleIneligible) && !errors.Is(err, ErrGarageIdentity) && !errors.Is(err, garage.ErrStockConflict) {
			return ItemDetailContext{}, err
		}
		result.CanCreateIssue = err == nil
	}
	return result, nil
}
