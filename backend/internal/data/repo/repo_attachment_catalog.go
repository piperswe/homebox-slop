package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentcategory"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachmentpreference"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

type AttachmentCategoryEdit struct {
	Name             *string `json:"name,omitempty"`
	Group            *string `json:"group,omitempty"`
	ExpectedRevision *int    `json:"expectedRevision,omitempty"`
	Archived         *bool   `json:"-"`
}

func (r *AttachmentRepo) Categories(ctx context.Context, gid uuid.UUID, archived bool) ([]*ent.AttachmentCategory, error) {
	query := r.db.AttachmentCategory.Query().Where(attachmentcategory.GroupID(gid))
	if !archived {
		query.Where(attachmentcategory.Archived(false))
	}
	return query.Order(ent.Asc(attachmentcategory.FieldNameKey), ent.Asc(attachmentcategory.FieldID)).All(ctx)
}

func (r *AttachmentRepo) EditCategory(ctx context.Context, gid, id uuid.UUID, data AttachmentCategoryEdit) (*ent.AttachmentCategory, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var previous *ent.AttachmentCategory
	var name, catalogGroup string
	if id != uuid.Nil {
		previous, err = tx.AttachmentCategory.Query().Where(attachmentcategory.ID(id), attachmentcategory.GroupID(gid)).Only(ctx)
		if err != nil {
			return nil, err
		}
		if data.ExpectedRevision == nil || *data.ExpectedRevision != previous.Revision {
			return nil, &AttachmentConflict{ID: id, Revision: previous.Revision}
		}
		name, catalogGroup = previous.Name, previous.CatalogGroup
	}
	if data.Name != nil {
		name = strings.TrimSpace(*data.Name)
	}
	if data.Group != nil {
		catalogGroup = *data.Group
	}
	nameKey, err := attachmentcatalog.NameKey(name, catalogGroup)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAttachmentDetails, err)
	}
	var saved *ent.AttachmentCategory
	if previous == nil {
		saved, err = tx.AttachmentCategory.Create().SetGroupID(gid).SetName(name).
			SetNameKey(nameKey).SetCatalogGroup(catalogGroup).Save(ctx)
	} else {
		archived := previous.Archived
		if data.Archived != nil {
			archived = *data.Archived
		}
		if name == previous.Name && catalogGroup == previous.CatalogGroup && archived == previous.Archived {
			return previous, nil
		}
		saved, err = tx.AttachmentCategory.UpdateOne(previous).SetName(name).SetNameKey(nameKey).
			SetCatalogGroup(catalogGroup).SetArchived(archived).AddRevision(1).Save(ctx)
	}
	if ent.IsConstraintError(err) {
		return nil, fmt.Errorf("%w: category name is already used", ErrInvalidAttachmentDetails)
	}
	if err != nil {
		return nil, err
	}
	// Full inventory records include the category name, so a rename must
	// advance their change-feed watermark with the category update.
	if previous != nil && previous.Name != saved.Name {
		err := tx.Entity.Update().Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.HasAttachmentsWith(attachment.CustomCategoryIDEQ(id)),
		).SetUpdatedAt(time.Now().UTC()).Exec(ctx)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	r.publishAttachmentMutation(gid)
	return saved, nil
}

type AttachmentPreferences struct {
	Favorites []string `json:"favorites"`
	Hidden    []string `json:"hidden"`
	Revision  int      `json:"revision"`
}

func decodeAttachmentPreferences(row *ent.AttachmentPreference, err error) (AttachmentPreferences, error) {
	preferences := AttachmentPreferences{Favorites: []string{}, Hidden: []string{}}
	if ent.IsNotFound(err) {
		return preferences, nil
	}
	if err != nil {
		return preferences, err
	}
	preferences.Revision = row.Revision
	if err := json.Unmarshal([]byte(row.Favorites), &preferences.Favorites); err != nil {
		return preferences, err
	}
	err = json.Unmarshal([]byte(row.Hidden), &preferences.Hidden)
	return preferences, err
}

func (r *AttachmentRepo) Preferences(ctx context.Context, gid, userID uuid.UUID) (AttachmentPreferences, error) {
	return decodeAttachmentPreferences(r.db.AttachmentPreference.Query().
		Where(attachmentpreference.GroupID(gid), attachmentpreference.UserID(userID)).Only(ctx))
}

func (r *AttachmentRepo) SetPreferences(ctx context.Context, gid, userID uuid.UUID, pref AttachmentPreferences) (AttachmentPreferences, error) {
	if len(pref.Favorites)+len(pref.Hidden) > 1024 || userID == uuid.Nil {
		return AttachmentPreferences{}, ErrInvalidAttachmentDetails
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return AttachmentPreferences{}, err
	}
	defer func() { _ = tx.Rollback() }()
	member, err := tx.UserGroup.Query().Where(usergroup.GroupID(gid), usergroup.UserID(userID)).Exist(ctx)
	if err != nil {
		return AttachmentPreferences{}, err
	}
	if !member {
		return AttachmentPreferences{}, &ent.NotFoundError{}
	}

	row, err := tx.AttachmentPreference.Query().Where(attachmentpreference.GroupID(gid), attachmentpreference.UserID(userID)).Only(ctx)
	current, err := decodeAttachmentPreferences(row, err)
	if err != nil {
		return AttachmentPreferences{}, err
	}
	if current.Revision != pref.Revision {
		var id uuid.UUID
		if row != nil {
			id = row.ID
		}
		return AttachmentPreferences{}, &AttachmentConflict{ID: id, Revision: current.Revision}
	}
	customIDs, err := tx.AttachmentCategory.Query().Where(attachmentcategory.GroupID(gid)).IDs(ctx)
	if err != nil {
		return AttachmentPreferences{}, err
	}
	custom := make(map[string]bool, len(customIDs))
	for _, id := range customIDs {
		custom[id.String()] = true
	}
	seen := map[string]bool{}
	for _, set := range [][]string{pref.Favorites, pref.Hidden} {
		for _, id := range set {
			_, builtin := attachmentcatalog.Get(id)
			if seen[id] || (!builtin && !custom[id]) {
				return AttachmentPreferences{}, fmt.Errorf("%w: unknown, duplicate or contradictory category preference", ErrInvalidAttachmentDetails)
			}
			seen[id] = true
		}
	}
	favorites, _ := json.Marshal(append([]string{}, pref.Favorites...))
	hidden, _ := json.Marshal(append([]string{}, pref.Hidden...))
	if row == nil && len(pref.Favorites) == 0 && len(pref.Hidden) == 0 {
		return current, nil
	}
	if row == nil {
		row, err = tx.AttachmentPreference.Create().SetGroupID(gid).SetUserID(userID).
			SetFavorites(string(favorites)).SetHidden(string(hidden)).Save(ctx)
	} else if row.Favorites != string(favorites) || row.Hidden != string(hidden) {
		row, err = tx.AttachmentPreference.UpdateOne(row).SetFavorites(string(favorites)).SetHidden(string(hidden)).AddRevision(1).Save(ctx)
	}
	if err != nil {
		return AttachmentPreferences{}, err
	}
	if err := tx.Commit(); err != nil {
		return AttachmentPreferences{}, err
	}
	return decodeAttachmentPreferences(row, nil)
}

type AttachmentCategoryView struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Group    string    `json:"group"`
	Archived bool      `json:"archived"`
	Revision int       `json:"revision"`
}

func ViewAttachmentCategory(row *ent.AttachmentCategory) AttachmentCategoryView {
	if row == nil {
		return AttachmentCategoryView{}
	}
	return AttachmentCategoryView{ID: row.ID, Name: row.Name, Group: row.CatalogGroup, Archived: row.Archived, Revision: row.Revision}
}

func ViewAttachmentCategories(rows []*ent.AttachmentCategory) []AttachmentCategoryView {
	views := make([]AttachmentCategoryView, 0, len(rows))
	for _, row := range rows {
		views = append(views, ViewAttachmentCategory(row))
	}
	return views
}

func (r *AttachmentRepo) Category(ctx context.Context, gid, id uuid.UUID) (*ent.AttachmentCategory, error) {
	return r.db.AttachmentCategory.Query().Where(attachmentcategory.GroupID(gid), attachmentcategory.ID(id)).Only(ctx)
}
