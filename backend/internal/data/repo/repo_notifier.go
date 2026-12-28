package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

type NotifierRepository struct {
	db     *ent.Client
	mapper MapFunc[*ent.Notifier, NotifierOut]
}

func NewNotifierRepository(db *ent.Client) *NotifierRepository {
	return &NotifierRepository{
		db: db,
		mapper: func(n *ent.Notifier) NotifierOut {
			return NotifierOut{
				ID:        n.ID,
				UserID:    n.UserID,
				GroupID:   n.GroupID,
				CreatedAt: n.CreatedAt,
				UpdatedAt: n.UpdatedAt,

				Name:     n.Name,
				IsActive: n.IsActive,
				URL:      n.URL,
			}
		},
	}
}

type (
	NotifierCreate struct {
		Name     string `json:"name"     validate:"required,min=1,max=255"`
		IsActive bool   `json:"isActive"`
		URL      string `json:"url"      validate:"required,shoutrrr"`
	}

	NotifierUpdate struct {
		Name     string  `json:"name"     validate:"required,min=1,max=255"`
		IsActive bool    `json:"isActive"`
		URL      *string `json:"url"      validate:"omitempty,shoutrrr"     extensions:"x-nullable"`
	}

	// NotifierPatch updates only fields supplied by the owner.
	NotifierPatch struct {
		Name     *string `json:"name"     validate:"omitnil,min=1,max=255"`
		IsActive *bool   `json:"isActive"`
		URL      *string `json:"url"      validate:"omitnil,shoutrrr"`
	}

	NotifierOut struct {
		ID        uuid.UUID `json:"id"`
		UserID    uuid.UUID `json:"userId"`
		GroupID   uuid.UUID `json:"groupId"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`

		Name     string `json:"name"`
		IsActive bool   `json:"isActive"`
		URL      string `json:"url"`
	}
)

func (r *NotifierRepository) GetByUser(ctx context.Context, userID uuid.UUID, tenantID uuid.UUID) ([]NotifierOut, error) {
	notifier, err := r.db.Notifier.Query().
		Where(notifier.UserID(userID)).
		Where(notifier.GroupID(tenantID)).
		Order(ent.Asc(notifier.FieldName)).
		All(ctx)

	return r.mapper.MapEachErr(notifier, err)
}

func (r *NotifierRepository) GetByGroup(ctx context.Context, groupID uuid.UUID) ([]NotifierOut, error) {
	notifier, err := r.db.Notifier.Query().
		Where(notifier.GroupID(groupID)).
		Order(ent.Asc(notifier.FieldName)).
		All(ctx)

	return r.mapper.MapEachErr(notifier, err)
}

func (r *NotifierRepository) GetActiveByGroup(ctx context.Context, groupID uuid.UUID) ([]NotifierOut, error) {
	notifier, err := r.db.Notifier.Query().
		Where(notifier.GroupID(groupID), notifier.IsActive(true),
			notifier.HasUserWith(user.HasUserGroupsWith(usergroup.GroupID(groupID)))).
		Order(ent.Asc(notifier.FieldName)).
		All(ctx)

	return r.mapper.MapEachErr(notifier, err)
}

func (r *NotifierRepository) Create(ctx context.Context, groupID, userID uuid.UUID, input NotifierCreate) (NotifierOut, error) {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return NotifierOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	created, err := tx.Notifier.
		Create().
		SetGroupID(groupID).
		SetUserID(userID).
		SetName(input.Name).
		SetIsActive(input.IsActive).
		SetURL(input.URL).
		Save(ctx)
	if err != nil {
		return NotifierOut{}, err
	}
	if created.IsActive {
		if err := markActiveGarageRemindersDirty(ctx, tx, created.GroupID); err != nil {
			return NotifierOut{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return NotifierOut{}, err
	}
	return r.mapper.Map(created), nil
}

func (r *NotifierRepository) Update(ctx context.Context, userID uuid.UUID, id uuid.UUID, input NotifierUpdate) (NotifierOut, error) {
	return r.Patch(ctx, userID, id, NotifierPatch{Name: &input.Name, IsActive: &input.IsActive, URL: input.URL})
}

// Patch applies a partial update within the owner's current membership.
func (r *NotifierRepository) Patch(ctx context.Context, userID uuid.UUID, id uuid.UUID, input NotifierPatch) (NotifierOut, error) {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return NotifierOut{}, err
	}
	defer func() { _ = tx.Rollback() }()
	owned, err := tx.Notifier.Query().Where(notifier.ID(id), notifier.UserID(userID)).Only(ctx)
	if err != nil {
		return NotifierOut{}, err
	}
	member, err := tx.UserGroup.Query().Where(usergroup.UserID(userID), usergroup.GroupID(owned.GroupID)).Exist(ctx)
	if err != nil {
		return NotifierOut{}, err
	}
	if !member {
		return NotifierOut{}, &ent.NotFoundError{}
	}

	if input.Name == nil && input.IsActive == nil && input.URL == nil {
		return r.mapper.Map(owned), nil
	}
	q := tx.Notifier.UpdateOneID(id).
		SetNillableName(input.Name).
		SetNillableIsActive(input.IsActive).
		SetNillableURL(input.URL)
	updated, err := q.Save(ctx)
	if err != nil {
		return NotifierOut{}, err
	}
	// Use the stored collection. An account can manage its own notifier from
	// another selected collection, and the notifier never changes ownership.
	if owned.IsActive != updated.IsActive || (updated.IsActive && owned.URL != updated.URL) {
		if err := markActiveGarageRemindersDirty(ctx, tx, owned.GroupID); err != nil {
			return NotifierOut{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return NotifierOut{}, err
	}
	return r.mapper.Map(updated), nil
}

func (r *NotifierRepository) Delete(ctx context.Context, userID uuid.UUID, id uuid.UUID) error {
	deleted, err := r.db.Notifier.Delete().Where(notifier.UserID(userID), notifier.ID(id)).Exec(ctx)
	if err == nil && deleted == 0 {
		return &ent.NotFoundError{}
	}
	return err
}
