package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
)

type GarageOwnershipSnapshot struct {
	GarageRenewals
	MountedDistanceAllowed bool                        `json:"mountedDistanceAllowed"`
	GroupID                uuid.UUID                   `json:"groupId"`
	ItemID                 uuid.UUID                   `json:"itemId"`
	CanWrite               bool                        `json:"canWrite"`
	Enabled                bool                        `json:"enabled"`
	HasDocuments           bool                        `json:"hasDocuments"`
	Today                  string                      `json:"today"`
	Lifecycle              garage.Lifecycle            `json:"lifecycle"`
	WheelWarrantySource    *GarageWheelWarrantySource  `json:"wheelWarrantySource,omitempty" extensions:"x-nullable,x-omitempty"`
	Warranties             []GarageCoverageView        `json:"warranties"`
	Legacy                 GarageLegacyWarranty        `json:"legacy"`
	Provenance             []GarageProvenanceView      `json:"provenance"`
	ModelEvidenceTargets   []GarageModelEvidenceTarget `json:"modelEvidenceTargets"`
}

type GarageModelEvidenceTarget struct {
	ID         uuid.UUID `json:"id"`
	Make       string    `json:"make"`
	Model      string    `json:"model"`
	ObservedOn string    `json:"observedOn"`
	Revision   int       `json:"revision"`
}

func (r *GarageRepository) GarageOwnership(ctx context.Context, gid, itemID uuid.UUID, emergency bool, now time.Time) (GarageOwnershipSnapshot, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := usageItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	local, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	out := GarageOwnershipSnapshot{GroupID: gid, ItemID: itemID, Enabled: g.GarageEnabled,
		CanWrite: g.GarageEnabled && !emergency && meterEligible(item), Today: now.In(local).Format(time.DateOnly),
		Lifecycle: garage.ItemLifecycle(item.Archived, item.SoldDate)}
	out.HasDocuments, err = documentsForItem(tx.Client(), gid, itemID).Exist(ctx)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	out.GarageRenewals, err = garageRenewalsForItem(ctx, tx.Client(), gid, itemID, out.Today)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	out.Warranties, err = garageCoverageViews(ctx, tx.Client(), gid, item, out.Today)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	wheel, err := wheelItems(tx.Client(), gid).Where(garagewheelitem.ItemID(itemID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return GarageOwnershipSnapshot{}, err
	}
	out.MountedDistanceAllowed = wheel != nil
	out.WheelWarrantySource, err = garageWheelWarrantySource(ctx, tx.Client(), gid, itemID, wheel)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	hasLinked := false
	for _, term := range out.Warranties {
		hasLinked = hasLinked || term.LegacyLinked
	}
	if !hasLinked {
		out.Legacy, err = legacyWarrantyReview(item, now)
		if err != nil {
			return GarageOwnershipSnapshot{}, err
		}
	}
	out.Provenance, err = garageProvenanceViews(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	models, err := tx.CatalogComponentObservation.Query().Where(catalogcomponentobservation.HasRoleWith(equipmentrole.EntityID(itemID))).
		Order(ent.Desc(catalogcomponentobservation.FieldObservedOn, catalogcomponentobservation.FieldRevision)).All(ctx)
	if err != nil {
		return GarageOwnershipSnapshot{}, err
	}
	out.ModelEvidenceTargets = make([]GarageModelEvidenceTarget, 0, len(models))
	for _, row := range models {
		out.ModelEvidenceTargets = append(out.ModelEvidenceTargets, GarageModelEvidenceTarget{
			ID: row.ID, Make: row.Make, Model: row.Model, ObservedOn: row.ObservedOn, Revision: row.Revision,
		})
	}
	return out, err
}

// Scope and the response type are deliberately narrower than the private
// inventory view. Free text, contact details and document IDs stay private.
type GarageCoverageLookup struct {
	Today      string                      `json:"today"`
	Warranties []GarageWarrantyLookupEntry `json:"warranties"`
	Renewals   []GarageRenewalLookupEntry  `json:"renewals"`
	Legacy     *GarageLegacyWarrantyLookup `json:"legacy,omitempty"`
}

type GarageLegacyWarrantyLookup struct {
	State     string `json:"state"`
	ExpiresOn string `json:"expiresOn"`
}

type GarageWarrantyLookupEntry struct {
	ID              uuid.UUID `json:"id"`
	Kind            string    `json:"kind"`
	State           string    `json:"state"`
	Reasons         []string  `json:"reasons"`
	StartsOn        string    `json:"startsOn"`
	ExpiresOn       string    `json:"expiresOn"`
	UsageLimit      string    `json:"usageLimit"`
	UsageUnit       string    `json:"usageUnit"`
	UsageMode       string    `json:"usageMode"`
	UsageSource     string    `json:"usageSource"`
	UsageInclusive  bool      `json:"usageInclusive"`
	MeasuredThrough string    `json:"measuredThrough"`
	Superseded      bool      `json:"superseded"`
}

type GarageRenewalLookupEntry struct {
	ID          uuid.UUID `json:"id"`
	Kind        string    `json:"kind"`
	EffectiveOn string    `json:"effectiveOn"`
	ExpiresOn   string    `json:"expiresOn"`
	State       string    `json:"state"`
}

func (r *GarageRepository) GarageOwnershipLookup(ctx context.Context, gid, itemID uuid.UUID, now time.Time) (GarageCoverageLookup, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return GarageCoverageLookup{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := usageItem(ctx, tx.Client(), gid, itemID)
	if err != nil {
		return GarageCoverageLookup{}, err
	}
	g, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return GarageCoverageLookup{}, err
	}
	local, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return GarageCoverageLookup{}, err
	}
	out := GarageCoverageLookup{Today: now.In(local).Format(time.DateOnly), Warranties: []GarageWarrantyLookupEntry{},
		Renewals: []GarageRenewalLookupEntry{}}
	terms, err := garageCoverageViews(ctx, tx.Client(), gid, item, out.Today)
	if err != nil {
		return out, err
	}
	for _, term := range terms {
		out.Warranties = append(out.Warranties, GarageWarrantyLookupEntry{
			ID: term.ID, Kind: term.Kind, State: term.Status.State, Reasons: term.Status.Reasons, StartsOn: term.StartsOn,
			ExpiresOn: term.Status.ExpiresOn, UsageLimit: term.UsageLimit, UsageUnit: term.UsageUnit, UsageSource: term.UsageSource,
			UsageMode: term.UsageMode, UsageInclusive: term.UsageInclusive, MeasuredThrough: term.Status.MeasuredThrough, Superseded: term.Superseded,
		})
	}
	var linked bool
	for _, term := range terms {
		linked = linked || term.LegacyLinked
	}
	if !linked {
		expiry, lifetime, notes, optedIn := legacyWarrantyFields(item)
		if expiry != "" || lifetime || notes != "" || optedIn {
			terms := garage.WarrantyTerms{ExpiresOn: expiry, Lifetime: lifetime}
			status, err := terms.Status(out.Today, "", "", garage.WarrantyUsage{})
			if err != nil {
				return out, err
			}
			out.Legacy = &GarageLegacyWarrantyLookup{State: status.State, ExpiresOn: status.ExpiresOn}
		}
	}
	renewals, err := garageRenewalsForItem(ctx, tx.Client(), gid, itemID, out.Today)
	if err != nil {
		return out, err
	}
	for _, term := range renewals.Terms {
		out.Renewals = append(out.Renewals, GarageRenewalLookupEntry{
			ID: term.ID, Kind: term.Kind, EffectiveOn: term.EffectiveOn, ExpiresOn: term.ExpiresOn, State: term.State,
		})
	}
	return out, nil
}
