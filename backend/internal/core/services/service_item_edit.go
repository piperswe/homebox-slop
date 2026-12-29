package services

import (
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func (s *GarageService) editPrincipal(ctx Context, key []byte) repo.EditPrincipal {
	caller := "user:" + ctx.UID.String()
	if credential, ok := ctx.Value(ContextWorkloadIdentity).(uuid.UUID); ok {
		caller = "workload:" + credential.String()
	}
	return repo.EditPrincipal{GroupID: ctx.GID, UserID: ctx.UID, Caller: caller, Key: key, Paused: s.emergencyStop, AutoAsset: s.autoIncrementAssetID}
}

// DetailDraft loads the editable inventory and profile for the current principal.
func (s *GarageService) DetailDraft(ctx Context, id uuid.UUID, key []byte) (repo.DetailDraft, error) {
	out, err := s.repos.Entities.EditDraft(ctx, s.editPrincipal(ctx, key), id)
	if IsWorkloadIdentityAuth(ctx) {
		out.CanEditVehicle = false
	}
	return out, err
}

// SaveDetail commits one authorized inventory and profile change.
func (s *GarageService) SaveDetail(ctx Context, id uuid.UUID, in repo.DetailEdit, key []byte, now time.Time) (repo.DetailResult, error) {
	if in.Vehicle != nil || in.ChangeSerial {
		if err := RequireGaragePrivateAccess(ctx); err != nil {
			return repo.DetailResult{}, err
		}
	}
	if in.Vehicle == nil && (in.ChangeVIN || in.ChangeFrame) || in.Item == nil && in.ChangeSerial {
		return repo.DetailResult{}, repo.ErrInvalidDetailEdit
	}
	if in.Item != nil {
		if q := in.Item.Quantity; q < 0 || math.IsNaN(q) || math.IsInf(q, 0) {
			return repo.DetailResult{}, validate.NewFieldErrors(validate.NewFieldError("quantity", "Quantity must be a finite number of zero or more."))
		}
		item := *in.Item
		item.ID = id
		if !in.ChangeSerial {
			item.SerialNumber = ""
		}
		in.Item = &item
	}
	if in.Vehicle != nil {
		vehicle := *in.Vehicle
		vehicle.RequestKey = in.RequestKey
		if !in.ChangeVIN {
			vehicle.VIN = ""
		}
		if !in.ChangeFrame {
			vehicle.FrameNumber = ""
		}
		if err := normalizeVehicle(&vehicle, s.VehicleDefinitions()); err != nil {
			return repo.DetailResult{}, err
		}
		in.Vehicle = &vehicle
	}
	if in.Cable != nil {
		cable := *in.Cable
		cable.RequestKey = in.RequestKey
		in.Cable = &cable
	}
	if err := validate.Check(in); err != nil {
		return repo.DetailResult{}, repo.ErrInvalidDetailEdit
	}
	return s.repos.Entities.SaveDetail(ctx, s.editPrincipal(ctx, key), id, in, now.UTC())
}
