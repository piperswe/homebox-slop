package repo

import (
	"errors"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// NormalizeVehicleDescription is shared by manual and enrichment writes.
func NormalizeVehicleDescription(d *VehicleDescription) error {
	for _, v := range []*string{&d.Market, &d.Generation, &d.Trim, &d.Powertrain, &d.Drivetrain, &d.PaintCode} {
		*v = strings.TrimSpace(*v)
		if strings.ContainsRune(*v, 0) {
			return errors.New("vehicle fields cannot contain NUL")
		}
	}
	return validate.Check(d)
}

func (w *EnrichWrite) vehicleForEnrichment(stop bool) (*ent.Entity, error) {
	if stop {
		return nil, ErrGarageEmergencyStop
	}
	b, err := w.tx.EnrichBatch.Get(w.ctx, w.run.BatchID)
	if err != nil {
		return nil, err
	}
	g, err := w.tx.Group.Get(w.ctx, w.run.GroupID)
	if err != nil {
		return nil, err
	}
	if b.CredentialKind == enrichWorkload || !g.GarageEnabled {
		return nil, ErrVehicleIneligible
	}
	item, err := vehicleItem(w.ctx, w.tx.Client(), w.run.GroupID, *w.run.EntityID)
	if err != nil {
		return nil, err
	}
	if item.Edges.VehicleProfile == nil || !profileData(item.Edges.VehicleProfile, garage.Definitions()).Editable {
		return nil, ErrVehicleIneligible
	}
	return item, nil
}

// VehicleSnapshot excludes all private identifiers.
func (w *EnrichWrite) VehicleSnapshot(stop bool) (VehicleProfileData, error) {
	item, err := w.vehicleForEnrichment(stop)
	if err != nil {
		return VehicleProfileData{}, err
	}
	p := profileData(item.Edges.VehicleProfile, garage.Definitions())
	p.Identifiers = nil
	return *p, nil
}

// PatchVehicleDescriptionTx changes only descriptive fields under the storage lock.
func (w *EnrichWrite) PatchVehicleDescriptionTx(stop bool, revision int, d VehicleDescription) (VehicleProfileData, error) {
	if err := w.checkWrite(); err != nil {
		return VehicleProfileData{}, err
	}
	if err := NormalizeVehicleDescription(&d); err != nil {
		return VehicleProfileData{}, err
	}
	item, err := w.vehicleForEnrichment(stop)
	if err != nil {
		return VehicleProfileData{}, err
	}
	p := item.Edges.VehicleProfile
	defs := garage.Definitions()
	current := profileData(p, defs)
	update := VehicleUpdate{VehicleDescription: d, ExpectedRevision: revision, Kind: p.Kind, Capabilities: &current.Capabilities, VIN: p.Vin, FrameNumber: p.FrameNumber}
	review, err := reviewVehicle(w.ctx, w.tx.Client(), w.run.GroupID, item, update, defs)
	if err != nil {
		return VehicleProfileData{}, err
	}
	if len(review.Warnings) > 0 {
		return VehicleProfileData{}, ErrVehicleReview
	}
	q := p.Update().SetUpdatedAt(time.Now()).AddRevision(1).SetMarket(d.Market).SetGeneration(d.Generation).SetTrim(d.Trim).SetPowertrain(d.Powertrain).SetDrivetrain(d.Drivetrain).SetPaintCode(d.PaintCode)
	if d.ModelYear == nil {
		q.ClearModelYear()
	} else {
		q.SetModelYear(*d.ModelYear)
	}
	if err := q.Exec(w.ctx); err != nil {
		return VehicleProfileData{}, err
	}
	w.dirty = true
	return w.VehicleSnapshot(stop)
}
