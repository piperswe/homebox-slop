package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageplateperiod"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type GarageRenewalFields struct {
	Kind         string `json:"kind"`
	Jurisdiction string `json:"jurisdiction"`
	Reference    string `json:"reference"`
	EffectiveOn  string `json:"effectiveOn"`
	ExpiresOn    string `json:"expiresOn"`
	Notes        string `json:"notes"`
	Remind       bool   `json:"remind"`
}

type GarageRenewalUpdate struct {
	ServiceCommand
	GarageRenewalFields
	PreviousID *uuid.UUID         `json:"previousId,omitempty" extensions:"x-nullable,x-omitempty"`
	Plate      *GaragePlateFields `json:"plate,omitempty"      extensions:"x-nullable,x-omitempty"`
}

type GarageRenewalView struct {
	GarageRenewalFields
	ID         uuid.UUID  `json:"id"`
	Revision   int        `json:"revision"`
	PreviousID *uuid.UUID `json:"previousId,omitempty" extensions:"x-nullable,x-omitempty"`
	State      string     `json:"state"`
}

type GaragePlateFields struct {
	Jurisdiction string `json:"jurisdiction"`
	Plate        string `json:"plate"`
	EffectiveOn  string `json:"effectiveOn"`
}

type GaragePlateUpdate struct {
	ServiceCommand
	GaragePlateFields
}

type GaragePlateView struct {
	GaragePlateFields
	ID       uuid.UUID `json:"id"`
	Revision int       `json:"revision"`
	Current  bool      `json:"current"`
}

type GarageRenewals struct {
	Terms  []GarageRenewalView `json:"terms"`
	Plates []GaragePlateView   `json:"plates"`
}

const garageRegistrationKind = "registration"

var garageRenewalKinds = []string{garageRegistrationKind, "inspection", "emissions"}

func checkedOwnershipItem(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (*ent.Entity, error) {
	item, err := usageItem(ctx, db, gid, itemID)
	if err != nil {
		return nil, err
	}
	if !meterEligible(item) {
		return nil, ErrGarageIdentity
	}
	return item, nil
}

func renewalTermsForItem(db *ent.Client, gid, itemID uuid.UUID) *ent.GarageRenewalTermQuery {
	return db.GarageRenewalTerm.Query().Where(garagerenewalterm.EntityID(itemID),
		garagerenewalterm.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
}

func ResolveGarageRenewalTerm(ctx context.Context, db *ent.Client, gid, itemID, id uuid.UUID) (*ent.GarageRenewalTerm, error) {
	return renewalTermsForItem(db, gid, itemID).Where(garagerenewalterm.ID(id)).Only(ctx)
}

func validateRenewalFields(in GarageRenewalFields) error {
	if !slices.Contains(garageRenewalKinds, in.Kind) || in.EffectiveOn == "" ||
		!garage.ValidateOwnershipLabel(in.Jurisdiction, 160, true) || !garage.ValidateOwnershipLabel(in.Reference, 160, false) ||
		!garage.ValidateOwnershipLabel(in.Notes, 2500, false) {
		return fmt.Errorf("%w: choose the renewal kind and enter its effective date and jurisdiction", garage.ErrOwnershipInput)
	}
	return garage.ValidateOwnershipDates(in.EffectiveOn, in.ExpiresOn)
}

func (r *GarageRepository) SaveGarageRenewal(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in GarageRenewalUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	in.Jurisdiction, in.Reference = strings.TrimSpace(in.Jurisdiction), strings.TrimSpace(in.Reference)
	if err := validateRenewalFields(in.GarageRenewalFields); err != nil {
		return uuid.Nil, err
	}
	if (in.Plate != nil && (in.Kind != garageRegistrationKind || id != uuid.Nil || in.Plate.EffectiveOn != in.EffectiveOn)) ||
		(id != uuid.Nil && in.PreviousID != nil) {
		return uuid.Nil, garage.ErrOwnershipInput
	}
	if id == uuid.Nil {
		if err := checkGarageRenewalPredecessor(ctx, tx.Client(), gid, itemID, in); err != nil {
			return uuid.Nil, err
		}
		row, err := tx.GarageRenewalTerm.Create().SetEntityID(itemID).SetNillablePreviousID(in.PreviousID).
			SetKind(in.Kind).SetJurisdiction(in.Jurisdiction).SetReference(in.Reference).
			SetEffectiveOn(in.EffectiveOn).SetExpiresOn(in.ExpiresOn).SetRemind(in.Remind).SetNotes(in.Notes).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, ownershipConstraint(err)
		}
		if in.Plate != nil {
			if _, err := r.SaveGaragePlate(ctx, tx, gid, itemID, uuid.Nil, GaragePlateUpdate{GaragePlateFields: *in.Plate}, now); err != nil {
				return uuid.Nil, err
			}
		}
		return row.ID, nil
	}
	row, err := ResolveGarageRenewalTerm(ctx, tx.Client(), gid, itemID, id)
	if err != nil {
		return uuid.Nil, err
	}
	if row.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	if row.Kind != in.Kind {
		return uuid.Nil, garage.ErrOwnershipInput
	}
	if err := verifyGarageRenewalOrder(ctx, tx.Client(), gid, itemID, row, in.EffectiveOn); err != nil {
		return uuid.Nil, err
	}
	err = tx.GarageRenewalTerm.UpdateOne(row).SetJurisdiction(in.Jurisdiction).SetReference(in.Reference).
		SetEffectiveOn(in.EffectiveOn).SetExpiresOn(in.ExpiresOn).SetNotes(in.Notes).SetRemind(in.Remind).
		AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	return row.ID, ownershipConstraint(err)
}

func checkGarageRenewalPredecessor(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, in GarageRenewalUpdate) error {
	if in.PreviousID == nil {
		if in.ExpectedRevision != 0 {
			return ErrOwnershipRevision
		}
		return nil
	}
	row, err := ResolveGarageRenewalTerm(ctx, db, gid, itemID, *in.PreviousID)
	if err != nil {
		return err
	}
	if row.Revision != in.ExpectedRevision {
		return ErrOwnershipRevision
	}
	if row.Kind != in.Kind || row.EffectiveOn >= in.EffectiveOn {
		return fmt.Errorf("%w: renew the same kind of term with a later effective date", garage.ErrOwnershipInput)
	}
	later, err := renewalTermsForItem(db, gid, itemID).Where(garagerenewalterm.Kind(row.Kind), garagerenewalterm.EffectiveOnGT(row.EffectiveOn)).Exist(ctx)
	if later {
		return fmt.Errorf("%w: renew the latest term of this kind", ErrOwnershipConflict)
	}
	return err
}

func verifyGarageRenewalOrder(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, row *ent.GarageRenewalTerm, proposed string) error {
	q := renewalTermsForItem(db, gid, itemID)
	wrong, err := q.Where(garagerenewalterm.Or(
		garagerenewalterm.And(garagerenewalterm.PreviousID(row.ID), garagerenewalterm.EffectiveOnLTE(proposed)),
		garagerenewalterm.And(garagerenewalterm.ID(optionalScheduleID(row.PreviousID)), garagerenewalterm.EffectiveOnGTE(proposed)),
	)).Exist(ctx)
	if wrong {
		return fmt.Errorf("%w: maintain the order of the original term and its renewal", ErrOwnershipConflict)
	}
	return err
}

func (r *GarageRepository) SaveGaragePlate(ctx context.Context, tx *ent.Tx, gid, itemID, id uuid.UUID, in GaragePlateUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedOwnershipItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	in.Jurisdiction, in.Plate = strings.TrimSpace(in.Jurisdiction), strings.TrimSpace(in.Plate)
	if err := validatePlateFields(in.GaragePlateFields); err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		if in.ExpectedRevision != 0 {
			return uuid.Nil, ErrOwnershipRevision
		}
		row, err := tx.GaragePlatePeriod.Create().SetEntityID(itemID).SetJurisdiction(in.Jurisdiction).
			SetPlate(in.Plate).SetEffectiveOn(in.EffectiveOn).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return uuid.Nil, ownershipConstraint(err)
		}
		return row.ID, nil
	}
	row, err := tx.GaragePlatePeriod.Query().Where(garageplateperiod.ID(id), garageplateperiod.EntityID(itemID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if row.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrOwnershipRevision
	}
	err = tx.GaragePlatePeriod.UpdateOne(row).SetJurisdiction(in.Jurisdiction).SetPlate(in.Plate).
		SetEffectiveOn(in.EffectiveOn).AddRevision(1).SetUpdatedAt(now).Exec(ctx)
	return row.ID, ownershipConstraint(err)
}

func validatePlateFields(in GaragePlateFields) error {
	if in.EffectiveOn == "" || !garage.ValidateOwnershipLabel(in.Jurisdiction, 160, true) || !garage.ValidateOwnershipLabel(in.Plate, 80, false) {
		return fmt.Errorf("%w: enter a plate jurisdiction and an effective date", garage.ErrOwnershipInput)
	}
	return garage.ValidateOwnershipDates(in.EffectiveOn, "")
}

func garageRenewalsForItem(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, today string) (GarageRenewals, error) {
	out := GarageRenewals{Terms: []GarageRenewalView{}, Plates: []GaragePlateView{}}
	rows, err := renewalTermsForItem(db, gid, itemID).Order(ent.Desc(garagerenewalterm.FieldEffectiveOn), ent.Asc(garagerenewalterm.FieldID)).All(ctx)
	if err != nil {
		return out, err
	}
	current := make(map[string]bool)
	for _, row := range rows {
		term := GarageRenewalView{GarageRenewalFields: renewalFields(row), ID: row.ID, Revision: row.Revision,
			PreviousID: row.PreviousID, State: garage.CoverageActive}
		switch {
		case row.EffectiveOn > today:
			term.State = garage.CoverageFuture
		case current[row.Kind]:
			term.State = "superseded"
		case row.ExpiresOn == "":
			term.State = garage.CoverageUncertain
		case row.ExpiresOn < today:
			term.State = garage.CoverageExpired
		}
		if row.EffectiveOn <= today {
			current[row.Kind] = true
		}
		out.Terms = append(out.Terms, term)
	}
	plates, err := db.GaragePlatePeriod.Query().Where(garageplateperiod.EntityID(itemID)).
		Order(ent.Desc(garageplateperiod.FieldEffectiveOn)).All(ctx)
	if err != nil {
		return out, err
	}
	var currentPlate bool
	for _, row := range plates {
		isCurrent := !currentPlate && row.EffectiveOn <= today
		currentPlate = currentPlate || isCurrent
		out.Plates = append(out.Plates, GaragePlateView{GaragePlateFields: GaragePlateFields{
			Jurisdiction: row.Jurisdiction, EffectiveOn: row.EffectiveOn, Plate: row.Plate,
		}, ID: row.ID, Revision: row.Revision, Current: isCurrent})
	}
	return out, nil
}

func renewalFields(row *ent.GarageRenewalTerm) GarageRenewalFields {
	return GarageRenewalFields{Kind: row.Kind, Jurisdiction: row.Jurisdiction, Reference: row.Reference,
		EffectiveOn: row.EffectiveOn, ExpiresOn: row.ExpiresOn, Notes: row.Notes, Remind: row.Remind}
}

func ownershipConstraint(err error) error {
	if ent.IsConstraintError(err) {
		return ErrOwnershipConflict
	}
	return err
}
