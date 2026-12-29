package repo

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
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
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.Entities.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	count, err := apply(r.inventoryCSVTransaction(tx))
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

func (r *AllRepos) inventoryCSVTransaction(tx *ent.Tx) *InventoryCSVTransaction {
	entities := *r.Entities
	entities.db, entities.bus = tx.Client(), nil
	tags := *r.Tags
	tags.db, tags.bus = tx.Client(), nil
	return &InventoryCSVTransaction{EntityRepository: &entities, Tags: &tags, tx: tx}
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
	return updateEntityByGroup(ctx, r.tx, gid, data, nil)
}

func (r *InventoryCSVTransaction) Patch(ctx context.Context, gid, id uuid.UUID, data EntityPatch) error {
	return patchEntityInTx(ctx, r.tx, gid, id, data)
}

// TagSummaries needs names and IDs only. The ordinary tag listing also
// computes counts via a raw DB connection, which is not a transaction driver.
func (r *InventoryCSVTransaction) TagSummaries(ctx context.Context, gid uuid.UUID) ([]TagSummary, error) {
	rows, err := r.tx.Tag.Query().Where(tag.HasGroupWith(group.ID(gid))).All(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]TagSummary, 0, len(rows))
	for _, row := range rows {
		result = append(result, TagSummary{ID: row.ID, Name: row.Name})
	}
	return result, nil
}

// LocationTree uses transaction-local entity reads rather than opening the
// nontransactional SQL connection used by the public Tree endpoint.
func (r *InventoryCSVTransaction) LocationTree(ctx context.Context, gid uuid.UUID) ([]TreeItem, error) {
	rows, err := r.tx.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(true))).
		WithParent().Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	nodes := make(map[uuid.UUID]*TreeItem, len(rows))
	for _, row := range rows {
		nodes[row.ID] = &TreeItem{ID: row.ID, Name: row.Name, Type: string(EntityPathTypeLocation), Children: []*TreeItem{}}
	}
	var roots []*TreeItem
	for _, row := range rows {
		if row.Edges.Parent == nil {
			roots = append(roots, nodes[row.ID])
		} else if parent := nodes[row.Edges.Parent.ID]; parent != nil {
			parent.Children = append(parent.Children, nodes[row.ID])
		}
	}
	result := make([]TreeItem, 0, len(roots))
	for _, root := range roots {
		result = append(result, *root)
	}
	return result, nil
}

func (r *InventoryCSVTransaction) GetOneByGroup(ctx context.Context, gid, id uuid.UUID) (EntityOut, error) {
	// CSV does not need child card counts, whose public read path uses raw SQL.
	return r.getOneTx(ctx, r.tx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
}
