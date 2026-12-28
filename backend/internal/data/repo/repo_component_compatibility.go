package repo

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecompatibilityevidence"
)

type CompatibilityInput struct {
	ServiceCommand
	HostID      uuid.UUID                 `json:"hostId"`
	RoleID      uuid.UUID                 `json:"roleId"`
	AdapterID   *uuid.UUID                `json:"adapterId,omitempty" extensions:"x-nullable,x-omitempty"`
	State       garage.CompatibilityState `json:"state"`
	Source      string                    `json:"source"`
	Reference   string                    `json:"reference"`
	Constraints string                    `json:"constraints"`
}

type CompatibilityView struct {
	ID       uuid.UUID `json:"id"`
	PartID   uuid.UUID `json:"partId"`
	Revision int       `json:"revision"`
	CompatibilityInput
}

type CompatibilityPage struct {
	Evidence   []CompatibilityView `json:"evidence"`
	NextCursor *uuid.UUID          `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

func (r *GarageRepository) SaveCompatibility(ctx context.Context, tx *ent.Tx, gid, part, id uuid.UUID, in CompatibilityInput, now time.Time) (uuid.UUID, error) {
	adapterID := optionalID(in.AdapterID)
	evidence := garage.CompatibilityEvidence{PartID: part, HostID: in.HostID, PositionID: in.RoleID, AdapterID: adapterID,
		State: in.State, Source: in.Source, Reference: in.Reference, Constraints: in.Constraints}
	if err := evidence.Validate(); err != nil {
		return uuid.Nil, err
	}
	for _, participant := range []uuid.UUID{part, in.HostID, adapterID} {
		if participant != uuid.Nil {
			if _, err := serviceItem(ctx, tx.Client(), gid, participant); err != nil {
				return uuid.Nil, err
			}
		}
	}
	role, err := tx.EquipmentRole.Query().Where(equipmentrole.ID(in.RoleID), equipmentrole.EntityID(in.HostID)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		if in.ExpectedRevision != 0 || role.Retired {
			return uuid.Nil, ErrServiceRevision
		}
		create := tx.GarageCompatibilityEvidence.Create().SetGroupID(gid).SetPartID(part).SetRoleID(in.RoleID).
			SetState(garagecompatibilityevidence.State(in.State)).SetSource(garagecompatibilityevidence.Source(in.Source)).
			SetReference(in.Reference).SetConstraints(in.Constraints).SetCreatedAt(now).SetUpdatedAt(now)
		if adapterID != uuid.Nil {
			create.SetAdapterID(adapterID)
		}
		row, err := create.Save(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		return row.ID, nil
	}
	row, err := compatibilityQuery(tx.Client(), gid, part).Where(garagecompatibilityevidence.ID(id)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if row.RoleID != in.RoleID || row.Revision != in.ExpectedRevision {
		return uuid.Nil, ErrServiceRevision
	}
	q := tx.GarageCompatibilityEvidence.UpdateOneID(id).SetState(garagecompatibilityevidence.State(in.State)).
		SetSource(garagecompatibilityevidence.Source(in.Source)).SetReference(in.Reference).SetConstraints(in.Constraints).
		AddRevision(1).SetUpdatedAt(now)
	if adapterID == uuid.Nil {
		q.ClearAdapterID()
	} else {
		q.SetAdapterID(adapterID)
	}
	return id, q.Exec(ctx)
}

func compatibilityQuery(db *ent.Client, gid, part uuid.UUID) *ent.GarageCompatibilityEvidenceQuery {
	return db.GarageCompatibilityEvidence.Query().Where(garagecompatibilityevidence.GroupID(gid), garagecompatibilityevidence.PartID(part)).WithRole()
}

func compatibilityView(row *ent.GarageCompatibilityEvidence) CompatibilityView {
	return CompatibilityView{ID: row.ID, PartID: row.PartID, Revision: row.Revision, CompatibilityInput: CompatibilityInput{
		HostID: row.Edges.Role.EntityID, RoleID: row.RoleID, AdapterID: row.AdapterID, State: garage.CompatibilityState(row.State),
		Source: string(row.Source), Reference: row.Reference, Constraints: row.Constraints,
	}}
}

func (r *GarageRepository) Compatibility(ctx context.Context, gid, part, id uuid.UUID) (CompatibilityView, error) {
	row, err := compatibilityQuery(r.db, gid, part).Where(garagecompatibilityevidence.ID(id)).Only(ctx)
	if err != nil {
		return CompatibilityView{}, err
	}
	return compatibilityView(row), nil
}

func (r *GarageRepository) CompatibilityHistory(ctx context.Context, gid, part, cursor uuid.UUID, limit int) (CompatibilityPage, error) {
	page := CompatibilityPage{Evidence: []CompatibilityView{}}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, part); err != nil {
		return page, err
	}
	q := compatibilityQuery(r.db, gid, part).Order(ent.Asc(garagecompatibilityevidence.FieldID)).Limit(limit + 1)
	if cursor != uuid.Nil {
		q.Where(garagecompatibilityevidence.IDGT(cursor))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return page, err
	}
	if len(rows) > limit {
		page.NextCursor = &rows[limit-1].ID
		rows = rows[:limit]
	}
	for _, row := range rows {
		page.Evidence = append(page.Evidence, compatibilityView(row))
	}
	return page, nil
}
