package repo

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
)

type InstallationView struct {
	ID           uuid.UUID                  `json:"id"`
	Revision     int                        `json:"revision"`
	PartID       uuid.UUID                  `json:"partId"`
	HostID       uuid.UUID                  `json:"hostId"`
	PartName     string                     `json:"partName"`
	HostName     string                     `json:"hostName"`
	RoleID       *uuid.UUID                 `json:"roleId,omitempty"       extensions:"x-nullable,x-omitempty"`
	RoleName     string                     `json:"roleName,omitempty"     extensions:"x-nullable,x-omitempty"`
	AdapterID    *uuid.UUID                 `json:"adapterId,omitempty"    extensions:"x-nullable,x-omitempty"`
	FitLineID    *uuid.UUID                 `json:"fitLineId,omitempty"    extensions:"x-nullable,x-omitempty"`
	RemoveLineID *uuid.UUID                 `json:"removeLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ActionID     *uuid.UUID                 `json:"actionId,omitempty"     extensions:"x-nullable,x-omitempty"`
	Start        garage.UsagePoint          `json:"start"`
	End          *garage.UsagePoint         `json:"end,omitempty"          extensions:"x-nullable,x-omitempty"`
	StartReading []InstallationReadingInput `json:"startReadings"`
	EndReading   []InstallationReadingInput `json:"endReadings"`
	Observed     bool                       `json:"observed"`
	Voided       bool                       `json:"voided"`
}

type InstallationPage struct {
	Installations []InstallationView `json:"installations"`
	NextCursor    *uuid.UUID         `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

type InstallationActionView struct {
	ID      *uuid.UUID         `json:"id,omitempty" extensions:"x-nullable,x-omitempty"`
	Changes []InstallationView `json:"changes"`
}

func installationView(state installationState) InstallationView {
	return InstallationView{
		ID: state.ID, Revision: state.Revision, PartID: state.PartID, HostID: state.HostID, Start: state.Start, End: state.End,
		RoleID: state.RoleID, AdapterID: state.AdapterID, FitLineID: state.FitLineID, RemoveLineID: state.RemovalLineID,
		StartReading: listBoundaryReadings(state.StartReadings), EndReading: listBoundaryReadings(state.EndReadings),
		Observed: state.Observed, Voided: state.Voided,
	}
}

func listBoundaryReadings(readings map[uuid.UUID]uuid.UUID) []InstallationReadingInput {
	result := make([]InstallationReadingInput, 0, len(readings))
	for meter, reading := range readings {
		result = append(result, InstallationReadingInput{MeterID: meter, ReadingID: reading})
	}
	slices.SortFunc(result, func(a, b InstallationReadingInput) int { return slices.Compare(a.MeterID[:], b.MeterID[:]) })
	return result
}

func fullInstallationView(row *ent.GarageInstallation, revision *ent.GarageInstallationRevision) InstallationView {
	view := installationView(readInstallationState(row, revision))
	view.ActionID = &revision.ActionID
	view.PartName, view.HostName = row.Edges.Part.Name, row.Edges.Host.Name
	if revision.Edges.Role != nil {
		view.RoleName = revision.Edges.Role.Name
	}
	return view
}

func (r *GarageRepository) Installations(ctx context.Context, gid, itemID, cursor uuid.UUID, limit int) (InstallationPage, error) {
	page := InstallationPage{Installations: []InstallationView{}}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, itemID); err != nil {
		return page, err
	}
	q := r.db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid),
		garageinstallation.Or(garageinstallation.PartID(itemID), garageinstallation.HostID(itemID))).
		Order(ent.Asc(garageinstallation.FieldID)).Limit(limit + 1).
		WithPart().WithHost().WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
		q.Where(garageinstallationrevision.Current(true)).WithReadings().WithRole()
	})
	if cursor != uuid.Nil {
		q.Where(garageinstallation.IDGT(cursor))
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
		if len(row.Edges.Revisions) != 1 {
			return page, garage.ErrInstallationInput
		}
		page.Installations = append(page.Installations, fullInstallationView(row, row.Edges.Revisions[0]))
	}
	return page, nil
}

func (r *GarageRepository) InstallationAction(ctx context.Context, gid, id uuid.UUID) (InstallationActionView, error) {
	return installationActionView(ctx, r.db, gid, id)
}

func installationActionView(ctx context.Context, db *ent.Client, gid, id uuid.UUID) (InstallationActionView, error) {
	view := InstallationActionView{ID: &id, Changes: []InstallationView{}}
	action, err := db.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(gid), garageinstallationaction.ID(id)).
		WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
			q.WithReadings().WithRole().WithInstallation(func(q *ent.GarageInstallationQuery) { q.WithPart().WithHost() })
		}).Only(ctx)
	if err != nil {
		return view, err
	}
	for _, rev := range action.Edges.Revisions {
		view.Changes = append(view.Changes, fullInstallationView(rev.Edges.Installation, rev))
	}
	return view, nil
}

func (r *GarageRepository) PreviewInstallation(ctx context.Context, gid uuid.UUID, actor string, in InstallationCommandInput, now time.Time) (InstallationActionView, error) {
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return InstallationActionView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	collection, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return InstallationActionView{}, err
	}
	if !collection.GarageEnabled {
		return InstallationActionView{}, ErrGarageDisabled
	}
	id, err := r.ApplyInstallation(ctx, tx, gid, actor, in, now)
	if err != nil {
		return InstallationActionView{}, err
	}
	view, err := installationActionView(ctx, tx.Client(), gid, id)
	view.ID = nil
	for i := range view.Changes {
		view.Changes[i].ActionID = nil
	}
	return view, err
}
