package repo

import (
	"context"
	"fmt"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

// RunDemoSeed serializes demo inventory recovery across startups. The inventory
// writes and the completion marker are visible together, only after commit.
func (r *AllRepos) RunDemoSeed(ctx context.Context, uid uuid.UUID, email string, apply func(*InventoryCSVTransaction, uuid.UUID) error) error {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.Entities.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.User.Query().Where(user.ID(uid), user.EmailEqualFold(normalizeEmail(email))).OnlyID(ctx); err != nil {
		return err
	}
	seeded, err := demoInventorySeeded(ctx, tx, uid)
	if err != nil || seeded {
		return err
	}
	owner, err := tx.UserGroup.Query().Where(usergroup.UserID(uid), usergroup.RoleEQ(usergroup.RoleOwner),
		func(sel *entsql.Selector) {
			seeds := entsql.Table("demo_inventory_seeds")
			record := entsql.Select(seeds.C("user_id")).From(seeds).Where(entsql.EQ(seeds.C("user_id"), uid))
			matches := record.Clone().Where(entsql.ColumnsEQ(seeds.C("group_id"), sel.C(usergroup.FieldGroupID)))
			sel.Where(entsql.Or(entsql.NotExists(record), entsql.Exists(matches)))
		}).Only(ctx)
	if err != nil {
		return fmt.Errorf("resolve owned demo seed collection: %w", err)
	}
	gid := owner.GroupID
	if err := apply(r.inventoryCSVTransaction(tx), gid); err != nil {
		return err
	}
	if err := tx.Exec(ctx, `INSERT INTO demo_inventory_seeds (user_id, group_id, completed) VALUES ($1, $2, true)
		ON CONFLICT (user_id) DO UPDATE SET completed = true`, uid, gid); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.Entities.publishMutationEvent(gid)
	r.Tags.publishMutationEvent(gid)
	return nil
}

func demoInventorySeeded(ctx context.Context, tx *ent.Tx, uid uuid.UUID) (bool, error) {
	return tx.User.Query().Where(user.ID(uid), func(sel *entsql.Selector) {
		seeds := entsql.Table("demo_inventory_seeds")
		sel.Where(entsql.Exists(entsql.Select(seeds.C("user_id")).From(seeds).
			Where(entsql.And(entsql.ColumnsEQ(seeds.C("user_id"), sel.C(user.FieldID)), entsql.IsTrue(seeds.C("completed"))))))
	}).Exist(ctx)
}

// DemoSeedCandidates loads only the data needed to recognize previous demo fixtures.
func (r *InventoryCSVTransaction) DemoSeedCandidates(ctx context.Context, gid uuid.UUID, names, models []string) ([]*ent.Entity, error) {
	return r.tx.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), entity.HasEntityTypeWith(entitytype.IsLocation(false)),
			entity.Or(entity.NameIn(names...), entity.ModelNumberIn(models...))).
		Select(entity.FieldName, entity.FieldDescription, entity.FieldManufacturer, entity.FieldModelNumber).
		WithParent(func(q *ent.EntityQuery) { q.Select(entity.FieldID) }).
		All(ctx)
}
