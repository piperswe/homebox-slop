package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// EnsureImportRefs assigns stable, collection-local unique references to all
// entities lacking one, under the same write gate as inventory mutations.
func (r *EntityRepository) EnsureImportRefs(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).
		Select(entity.FieldID, entity.FieldImportRef).All(ctx)
	if err != nil {
		return 0, err
	}
	reserved := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.ImportRef != "" {
			reserved[row.ImportRef] = struct{}{}
		}
	}
	count := 0
	for _, row := range rows {
		if row.ImportRef != "" {
			continue
		}
		ref := row.ID.String()
		for {
			if _, exists := reserved[ref]; !exists {
				break
			}
			ref = uuid.NewString()
		}
		reserved[ref] = struct{}{}
		if err := tx.Entity.UpdateOneID(row.ID).SetImportRef(ref).Exec(ctx); err != nil {
			return 0, err
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if count > 0 {
		r.publishMutationEvent(gid)
	}
	return count, nil
}
