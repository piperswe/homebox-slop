package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageservicecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

type ServiceComponentTarget struct {
	PartID         uuid.UUID  `json:"partId"`
	InstallationID *uuid.UUID `json:"installationId,omitempty" extensions:"x-nullable,x-omitempty"`
}

type ComponentWork struct {
	ID                 uuid.UUID  `json:"id"`
	LineID             uuid.UUID  `json:"lineId"`
	HostID             uuid.UUID  `json:"hostId"`
	VisitID            *uuid.UUID `json:"visitId,omitempty"        extensions:"x-nullable,x-omitempty"`
	HistoricalID       *uuid.UUID `json:"historicalId,omitempty"   extensions:"x-nullable,x-omitempty"`
	InstallationID     *uuid.UUID `json:"installationId,omitempty" extensions:"x-nullable,x-omitempty"`
	DateFrom           string     `json:"dateFrom"`
	DateTo             string     `json:"dateTo"`
	Title              string     `json:"title"`
	Operation          string     `json:"operation"`
	DefinitionRevision int        `json:"definitionRevision"`
	Effect             string     `json:"effect"`
}

type ComponentWorkPage struct {
	Work       []ComponentWork `json:"work"`
	NextCursor *uuid.UUID      `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

// ComponentWork exposes the physical target's operations across hosts without
// assigning any of the host visit's costs to the component.
func (r *GarageRepository) ComponentWork(ctx context.Context, gid, part, cursor uuid.UUID, limit int) (ComponentWorkPage, error) {
	page := ComponentWorkPage{Work: []ComponentWork{}}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, part); err != nil {
		return page, err
	}
	q := r.db.GarageServiceComponent.Query().Where(garageservicecomponent.GroupID(gid), garageservicecomponent.PartID(part)).
		Order(ent.Asc(garageservicecomponent.FieldID)).Limit(limit + 1).WithLine(func(q *ent.ServiceLineQuery) {
		q.WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).WithHistoricalEvent()
	})
	if cursor != uuid.Nil {
		q.Where(garageservicecomponent.IDGT(cursor))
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
		line := row.Edges.Line
		work := ComponentWork{ID: row.ID, LineID: row.LineID, InstallationID: row.InstallationID, Operation: line.OperationKey,
			DefinitionRevision: line.OperationRevision, Effect: line.Effect, VisitID: line.VisitID, HistoricalID: line.HistoricalEventID}
		if visit := line.Edges.Visit; visit != nil {
			work.HostID, work.Title = visit.EntityID, visit.Edges.Entry.Name
			work.DateFrom = types.DateFromDBTime(visit.Edges.Entry.Date).String()
			work.DateTo = work.DateFrom
		} else if record := line.Edges.HistoricalEvent; record != nil {
			work.HostID, work.Title = record.EntityID, record.Title
			work.DateFrom, work.DateTo = record.DateFrom, record.DateTo
		}
		page.Work = append(page.Work, work)
	}
	return page, nil
}

func writeServiceComponentTarget(ctx context.Context, tx *ent.Tx, gid, host uuid.UUID, line *ent.ServiceLine, target ServiceComponentTarget, first, last string, now time.Time) error {
	current, err := tx.GarageServiceComponent.Query().Where(garageservicecomponent.LineID(line.ID), garageservicecomponent.GroupID(gid)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if current != nil {
		if current.PartID != target.PartID || optionalID(current.InstallationID) != optionalID(target.InstallationID) {
			return fmt.Errorf("%w: create a replacement line when changing the physical component target", ErrServiceRevision)
		}
		if target.InstallationID != nil {
			return checkComponentTargetInstallation(ctx, tx.Client(), gid, host, first, last, line, target)
		}
		return nil
	}
	if _, err := serviceItem(ctx, tx.Client(), gid, target.PartID); err != nil {
		return err
	}
	if target.InstallationID == nil {
		if target.PartID != host {
			return fmt.Errorf("%w: choose the installation recorded for this component", garage.ErrInstallationInput)
		}
	} else {
		if first == "" || first != last {
			return fmt.Errorf("%w: an exact service day is required to select a physical installation", garage.ErrInstallationInput)
		}
		if err := checkComponentTargetInstallation(ctx, tx.Client(), gid, host, first, last, line, target); err != nil {
			return err
		}
	}
	return tx.GarageServiceComponent.Create().SetGroupID(gid).SetLineID(line.ID).SetPartID(target.PartID).
		SetNillableInstallationID(target.InstallationID).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
}

func checkComponentTargetInstallation(ctx context.Context, db *ent.Client, gid, host uuid.UUID, first, last string, line *ent.ServiceLine, target ServiceComponentTarget) error {
	row, err := db.GarageInstallation.Query().Where(garageinstallation.ID(*target.InstallationID), garageinstallation.GroupID(gid),
		garageinstallation.PartID(target.PartID)).WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
		q.Where(garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false))
	}).Only(ctx)
	if err != nil {
		return err
	}
	if len(row.Edges.Revisions) != 1 {
		return garage.ErrInstallationConflict
	}
	rev := row.Edges.Revisions[0]
	if row.HostID == host && sameRole(line.RoleID, rev.RoleID) && installationOverlapsDates(rev.StartDate, rev.EndDate, first, last) {
		return nil
	}
	if first == "" || first != last {
		return fmt.Errorf("%w: choose a matching installation on the service date", garage.ErrInstallationConflict)
	}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	if line.RoleID != nil && line.Edges.Role == nil {
		line.Edges.Role, err = serviceRoles(db, host).Where(equipmentrole.ID(*line.RoleID)).Only(ctx)
		if err != nil {
			return err
		}
	}
	if timeline.supportsWheelVisit(host, states[row.ID], first, line, true) {
		return nil
	}
	return fmt.Errorf("%w: choose a matching installation on the service date", garage.ErrInstallationConflict)
}

func populateComponentTargets(ctx context.Context, db *ent.Client, gid uuid.UUID, lines []ServiceLineView) error {
	if len(lines) == 0 {
		return nil
	}
	index := make(map[uuid.UUID]int, len(lines))
	ids := make([]uuid.UUID, 0, len(lines))
	for i, line := range lines {
		index[line.ID] = i
		ids = append(ids, line.ID)
	}
	rows, err := db.GarageServiceComponent.Query().Where(garageservicecomponent.GroupID(gid), garageservicecomponent.LineIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		lines[index[row.LineID]].PhysicalTarget = &ServiceComponentTarget{PartID: row.PartID, InstallationID: row.InstallationID}
	}
	return nil
}

func checkComponentServiceDates(ctx context.Context, db *ent.Client, gid, host uuid.UUID, first, last string, filters ...predicate.ServiceLine) error {
	rows, err := db.GarageServiceComponent.Query().Where(garageservicecomponent.GroupID(gid),
		garageservicecomponent.InstallationIDNotNil(), garageservicecomponent.HasLineWith(filters...)).WithLine().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := checkComponentTargetInstallation(ctx, db, gid, host, first, last, row.Edges.Line, ServiceComponentTarget{
			PartID: row.PartID, InstallationID: row.InstallationID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkComponentInstallations(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) error {
	rows, err := db.GarageServiceComponent.Query().Where(garageservicecomponent.GroupID(gid), garageservicecomponent.InstallationIDNotNil()).
		WithLine(func(q *ent.ServiceLineQuery) {
			q.WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).WithHistoricalEvent().WithRole()
		}).All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	for _, row := range rows {
		state, exists := states[*row.InstallationID]
		line := row.Edges.Line
		if !exists || state.Voided || state.PartID != row.PartID {
			return fmt.Errorf("%w: this installation is the recorded target of other service work", garage.ErrInstallationConflict)
		}
		end := ""
		if state.End != nil {
			end = state.End.Date
		}
		host, first, last := componentVisitBounds(line)
		if state.HostID == host && sameRole(line.RoleID, state.RoleID) && installationOverlapsDates(state.Start.Date, end, first, last) {
			continue
		}
		if first != last || !timeline.supportsWheelVisit(host, state, first, line, true) {
			return fmt.Errorf("%w: the new fitment excludes a linked service operation", garage.ErrInstallationConflict)
		}
	}
	return nil
}

func componentVisitBounds(line *ent.ServiceLine) (uuid.UUID, string, string) {
	if visit := line.Edges.Visit; visit != nil {
		day := types.DateFromDBTime(visit.Edges.Entry.Date).String()
		return visit.EntityID, day, day
	}
	if history := line.Edges.HistoricalEvent; history != nil {
		return history.EntityID, history.DateFrom, history.DateTo
	}
	return uuid.Nil, "", ""
}

func installationOverlapsDates(start, end, first, last string) bool {
	return first == "" || (last >= start && (end == "" || first <= end))
}
