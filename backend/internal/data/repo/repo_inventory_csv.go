package repo

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// InventoryCSVTransaction keeps the whole source sheet in one writer-held
// transaction, including provisional tags and locations and parent patches.
// Repositories used for reads share the transaction's client; none of the
// mutation methods here starts or commits an independent transaction.
type InventoryCSVTransaction struct {
	*EntityRepository
	Tags *TagRepository
	tx   *ent.Tx
}

func (r *AllRepos) RunInventoryCSVTransaction(ctx context.Context, gid uuid.UUID, apply func(*InventoryCSVTransaction) (int, error)) (int, error) {
	tx, err := beginStorageMutation(ctx, r.Entities.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	entities := *r.Entities
	entities.db, entities.bus = tx.Client(), nil
	tags := *r.Tags
	tags.db, tags.bus = tx.Client(), nil
	count, err := apply(&InventoryCSVTransaction{EntityRepository: &entities, Tags: &tags, tx: tx})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	r.Entities.publishMutationEvent(gid)
	r.Tags.publishMutationEvent(gid)
	return count, nil
}

func (r *InventoryCSVTransaction) Create(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	if err := validateQuantity("CSV create entity", data.Quantity); err != nil {
		return EntityOut{}, err
	}
	id, err := insertEntity(ctx, r.tx, gid, data)
	if err != nil {
		return EntityOut{}, err
	}
	return r.getOneTx(ctx, r.tx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
}

func (r *InventoryCSVTransaction) CreateContainer(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	if data.ParentID != uuid.Nil {
		parentIsLocation, err := r.tx.Entity.Query().Where(entity.ID(data.ParentID), entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(true))).Exist(ctx)
		if err != nil {
			return EntityOut{}, err
		}
		if !parentIsLocation {
			return EntityOut{}, fmt.Errorf("location parent must be a location in this collection")
		}
	}
	var err error
	data.EntityTypeID, err = resolveDefaultEntityType(ctx, r.tx.EntityType, gid, true)
	if err != nil {
		return EntityOut{}, err
	}
	data.Quantity = 1
	return r.Create(ctx, gid, data)
}

func (r *InventoryCSVTransaction) UpdateByGroup(ctx context.Context, gid uuid.UUID, data EntityUpdate) error {
	return updateEntityByGroup(ctx, r.tx, gid, data)
}

func (r *InventoryCSVTransaction) Patch(ctx context.Context, gid, id uuid.UUID, data EntityPatch) error {
	return patchEntityInTx(ctx, r.tx, gid, id, data)
}
