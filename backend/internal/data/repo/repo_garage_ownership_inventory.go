package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecoverageterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagedocument"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageplateperiod"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageprovenance"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagerenewalterm"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
)

type garageOwnershipInventoryCount struct {
	GarageDocuments     int `json:"garageDocuments"`
	GarageProvenance    int `json:"garageProvenance"`
	GarageCoverageTerms int `json:"garageCoverageTerms"`
	GarageRenewalTerms  int `json:"garageRenewalTerms"`
	GaragePlatePeriods  int `json:"garagePlatePeriods"`
}

func (c garageOwnershipInventoryCount) total() int {
	return c.GarageDocuments + c.GarageProvenance + c.GarageCoverageTerms + c.GarageRenewalTerms + c.GaragePlatePeriods
}

func countOwnershipInventory(ctx context.Context, db *ent.Client, gid uuid.UUID, ids ...uuid.UUID) (garageOwnershipInventoryCount, error) {
	var c garageOwnershipInventoryCount
	q := entity.And(entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid)))
	for _, count := range []struct {
		value *int
		query func(context.Context) (int, error)
	}{
		{&c.GarageDocuments, db.GarageDocument.Query().Where(garagedocument.HasEntityWith(q)).Count},
		{&c.GarageProvenance, db.GarageProvenance.Query().Where(garageprovenance.HasEntityWith(q)).Count},
		{&c.GarageCoverageTerms, db.GarageCoverageTerm.Query().Where(garagecoverageterm.HasEntityWith(q)).Count},
		{&c.GarageRenewalTerms, db.GarageRenewalTerm.Query().Where(garagerenewalterm.HasEntityWith(q)).Count},
		{&c.GaragePlatePeriods, db.GaragePlatePeriod.Query().Where(garageplateperiod.HasEntityWith(q)).Count},
	} {
		n, err := count.query(ctx)
		if err != nil {
			return c, err
		}
		*count.value = n
	}
	return c, nil
}

type GarageDocumentOwner struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func garageDocumentOwners(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) ([]GarageDocumentOwner, error) {
	scope := entity.HasGroupWith(group.ID(gid))
	rows, err := db.GarageDocument.Query().Where(
		garagedocument.HasAttachmentWith(attachment.HasEntityWith(scope, entity.ID(itemID))),
		garagedocument.HasEntityWith(scope, entity.IDNEQ(itemID)),
	).QueryEntity().Select(entity.FieldID, entity.FieldName).Order(ent.Asc(entity.FieldName, entity.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GarageDocumentOwner, 0, len(rows))
	for _, owner := range rows {
		out = append(out, GarageDocumentOwner{ID: owner.ID, Name: owner.Name})
	}
	return out, nil
}

// Drop owned links before originals or observation history. Cross-item
// indexes on a surviving item still protect their collection's originals.
func removeGarageOwnership(ctx context.Context, tx *ent.Tx, filters []predicate.Entity) error {
	if _, err := tx.GarageDocument.Delete().Where(garagedocument.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageCoverageTerm.Delete().Where(garagecoverageterm.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	if _, err := tx.GarageRenewalTerm.Delete().Where(garagerenewalterm.HasEntityWith(filters...)).Exec(ctx); err != nil {
		return err
	}
	return nil
}
