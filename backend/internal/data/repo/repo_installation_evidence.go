package repo

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationreading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
)

func validateInstallationChanges(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState, changes []installationState, today string) error {
	previous := make(map[uuid.UUID]installationState, len(changes))
	for _, change := range changes {
		old := states[change.ID]
		if _, seen := previous[change.ID]; !seen {
			previous[change.ID] = old
		}
		if !change.Voided {
			if err := validateFitmentIdentity(ctx, db, gid, old, change); err != nil {
				return err
			}
		}
		states[change.ID] = change
	}
	if err := validateInstallationPositions(ctx, db, states, today); err != nil {
		return err
	}
	if err := validateWheelInstallations(ctx, db, gid, states); err != nil {
		return err
	}
	if err := validateWheelMeasurementFitments(ctx, db, gid, states); err != nil {
		return err
	}
	if err := checkComponentInstallations(ctx, db, gid, states); err != nil {
		return err
	}
	return validateInstallationEvidence(ctx, db, gid, states, previous)
}

// Equipment roles can have different display names for the same component and
// position. Those roles still describe one physical slot on the host.
func validateInstallationPositions(ctx context.Context, db *ent.Client, states map[uuid.UUID]installationState, today string) error {
	type positionKey struct {
		host      uuid.UUID
		component string
		position  string
	}
	roleIDs := make([]uuid.UUID, 0, len(states))
	for _, state := range states {
		if state.RoleID != nil {
			roleIDs = append(roleIDs, *state.RoleID)
		}
	}
	roles, err := db.EquipmentRole.Query().Where(equipmentrole.IDIn(roleIDs...)).Order(ent.Asc(equipmentrole.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	canonical := make(map[positionKey]uuid.UUID)
	slots := make(map[uuid.UUID]uuid.UUID)
	for _, role := range roles {
		if role.Position == "" {
			slots[role.ID] = role.ID
			continue
		}
		key := positionKey{role.EntityID, role.Component, role.Position}
		if canonical[key] == uuid.Nil {
			canonical[key] = role.ID
		}
		slots[role.ID] = canonical[key]
	}
	timeline := make([]garage.Installation, 0, len(states))
	for _, state := range states {
		row := state.Installation
		row.PositionID = slots[row.PositionID]
		timeline = append(timeline, row)
	}
	return garage.ValidateInstallations(timeline, today)
}

func validateFitmentIdentity(ctx context.Context, db *ent.Client, gid uuid.UUID, old, state installationState) error {
	ids := []uuid.UUID{state.HostID, state.PartID}
	if state.AdapterID != nil {
		if slices.Contains(ids, *state.AdapterID) {
			return fmt.Errorf("%w: select a separate inventory item for the adapter", garage.ErrInstallationInput)
		}
		ids = append(ids, *state.AdapterID)
	}
	isNewFit := old.ID == uuid.Nil || garage.CompareUsagePoints(old.Start, state.Start) != 0
	reopens := old.End != nil && state.End == nil
	for _, id := range ids {
		item, err := serviceItem(ctx, db, gid, id)
		if err != nil {
			return err
		}
		lastDay := dispositionLastDay(item)
		if ((item.Archived || dispositionFields(item) != nil) && (isNewFit || reopens) && state.End == nil) ||
			(lastDay != "" && (state.Start.Date > lastDay || (state.End != nil && state.End.Date > lastDay))) {
			return fmt.Errorf("%w: fit the part while the item is available", garage.ErrInstallationConflict)
		}
	}
	if state.RoleID != nil {
		role, err := db.EquipmentRole.Query().Where(equipmentrole.ID(*state.RoleID), equipmentrole.EntityID(state.HostID)).Only(ctx)
		if err != nil {
			return err
		}
		if role.Retired && (old.ID == uuid.Nil || optionalID(old.RoleID) != role.ID) {
			return fmt.Errorf("%w: select an active equipment role for a new fit", garage.ErrInstallationConflict)
		}
	}
	return nil
}

func validateInstallationEvidence(ctx context.Context, db *ent.Client, gid uuid.UUID, states, previous map[uuid.UUID]installationState) error {
	byPart := make(map[uuid.UUID][]garage.Installation)
	var readingIDs []uuid.UUID
	var lineIDs []uuid.UUID
	for _, state := range states {
		if state.Voided {
			continue
		}
		byPart[state.PartID] = append(byPart[state.PartID], state.Installation)
		for _, group := range []map[uuid.UUID]uuid.UUID{state.StartReadings, state.EndReadings} {
			for _, reading := range group {
				readingIDs = append(readingIDs, reading)
			}
		}
		for _, id := range []*uuid.UUID{state.FitLineID, state.RemovalLineID} {
			if id != nil {
				lineIDs = append(lineIDs, *id)
			}
		}
	}
	readings, err := loadInstallationEvidenceReadings(ctx, db, readingIDs)
	if err != nil {
		return err
	}
	lines, err := loadInstallationEvidenceLines(ctx, db, lineIDs)
	if err != nil {
		return err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	for _, state := range states {
		if state.Voided {
			continue
		}
		old, changed := previous[state.ID]
		unchanged := old.ID == state.ID && !old.Voided && old.PartID == state.PartID && old.HostID == state.HostID && sameRole(old.RoleID, state.RoleID)
		legacyFit := !changed || (unchanged && old.Start == state.Start && sameRole(old.FitLineID, state.FitLineID) && maps.Equal(old.StartReadings, state.StartReadings))
		if err := checkMountBoundary(state, state.Start, true, state.StartReadings, state.FitLineID, gid, byPart, readings, lines, timeline, legacyFit); err != nil {
			return err
		}
		if state.End != nil {
			legacyRemoval := !changed || (unchanged && old.End != nil && *old.End == *state.End && sameRole(old.RemovalLineID, state.RemovalLineID) && maps.Equal(old.EndReadings, state.EndReadings))
			if err := checkMountBoundary(state, *state.End, false, state.EndReadings, state.RemovalLineID, gid, byPart, readings, lines, timeline, legacyRemoval); err != nil {
				return err
			}
		} else if state.RemovalLineID != nil {
			return fmt.Errorf("%w: a removal service line requires a removal point", garage.ErrInstallationInput)
		}
	}
	return nil
}

func loadInstallationEvidenceReadings(ctx context.Context, db *ent.Client, ids []uuid.UUID) (map[uuid.UUID]*ent.UsageReading, error) {
	readings := make(map[uuid.UUID]*ent.UsageReading)
	if len(ids) == 0 {
		return readings, nil
	}
	rows, err := db.UsageReading.Query().Where(usagereading.IDIn(ids...)).WithMeter().All(ctx)
	for _, row := range rows {
		readings[row.ID] = row
	}
	return readings, err
}

func loadInstallationEvidenceLines(ctx context.Context, db *ent.Client, ids []uuid.UUID) (map[uuid.UUID]*ent.ServiceLine, error) {
	lines := make(map[uuid.UUID]*ent.ServiceLine)
	if len(ids) == 0 {
		return lines, nil
	}
	rows, err := db.ServiceLine.Query().Where(serviceline.IDIn(ids...)).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).WithHistoricalEvent().WithRole().All(ctx)
	for _, row := range rows {
		lines[row.ID] = row
	}
	return lines, err
}

func checkMountBoundary(state installationState, at garage.UsagePoint, opening bool, links map[uuid.UUID]uuid.UUID, lineID *uuid.UUID,
	gid uuid.UUID, byPart map[uuid.UUID][]garage.Installation, readings map[uuid.UUID]*ent.UsageReading, lines map[uuid.UUID]*ent.ServiceLine, timeline wheelTimeline, legacyCoverage bool) error {
	for meterID, readingID := range links {
		reading := readings[readingID]
		if reading == nil || reading.MeterID != meterID || !installationAncestorAt(state.HostID, reading.Edges.Meter.EntityID, at, opening, byPart) {
			return &ent.NotFoundError{}
		}
		if reading.ObservedDate != at.Date || (at.Time != "" && reading.ObservedTime != "" && reading.ObservedTime != at.Time) {
			return fmt.Errorf("%w: choose a reading observed at the installation event", garage.ErrInstallationConflict)
		}
	}
	if lineID == nil {
		return nil
	}
	line := lines[*lineID]
	if line == nil {
		return &ent.NotFoundError{}
	}
	if garage.IsReceiptDetail(line.OperationKey) {
		visit, history := line.Edges.Visit, line.Edges.HistoricalEvent
		if (visit == nil || visit.GroupID != gid) && (history == nil || history.GroupID != gid) {
			return &ent.NotFoundError{}
		}
		return fmt.Errorf("%w: choose a performed service operation as installation evidence", garage.ErrInstallationConflict)
	}
	if visit := line.Edges.Visit; visit != nil && visit.GroupID == gid &&
		(visit.EntityID == state.HostID && sameRole(line.RoleID, state.RoleID) || timeline.supportsWheelBoundary(visit.EntityID, state.PartID, at, opening, line, legacyCoverage)) {
		if types.DateFromDBTime(visit.Edges.Entry.Date).String() == at.Date {
			return nil
		}
	} else if history := line.Edges.HistoricalEvent; history != nil && history.GroupID == gid &&
		(history.EntityID == state.HostID && sameRole(line.RoleID, state.RoleID) || timeline.supportsWheelBoundary(history.EntityID, state.PartID, at, opening, line, legacyCoverage)) {
		if history.DateFrom == "" || (history.DateFrom <= at.Date && history.DateTo >= at.Date) {
			return nil
		}
	} else {
		return &ent.NotFoundError{}
	}
	return fmt.Errorf("%w: the linked service and installation dates differ", garage.ErrInstallationConflict)
}

func installationAncestorAt(host, desired uuid.UUID, at garage.UsagePoint, opening bool, byPart map[uuid.UUID][]garage.Installation) bool {
	for host != uuid.Nil {
		if host == desired {
			return true
		}
		var next uuid.UUID
		for _, mount := range byPart[host] {
			from := garage.CompareUsagePoints(mount.Start, at)
			until := 1
			if mount.End != nil {
				until = garage.CompareUsagePoints(*mount.End, at)
			}
			if (opening && from <= 0 && until > 0) || (!opening && from < 0 && until >= 0) {
				next = mount.HostID
				break
			}
		}
		host = next
	}
	return false
}

func checkInstallationReadingCorrection(ctx context.Context, db *ent.Client, gid, readingID uuid.UUID, at garage.UsagePoint) error {
	linked, err := db.GarageInstallationReading.Query().Where(garageinstallationreading.ReadingID(readingID),
		garageinstallationreading.HasRevisionWith(garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false),
			garageinstallationrevision.HasInstallationWith(garageinstallation.GroupID(gid)))).WithRevision().All(ctx)
	if err != nil {
		return err
	}
	for _, row := range linked {
		date, clock := row.Edges.Revision.StartDate, row.Edges.Revision.StartTime
		if row.Boundary == garageinstallationreading.BoundaryEnd {
			date, clock = row.Edges.Revision.EndDate, row.Edges.Revision.EndTime
		}
		if at.Date != date || (clock != "" && at.Time != "" && at.Time != clock) {
			return fmt.Errorf("%w: correct the linked installation before moving this reading", garage.ErrInstallationConflict)
		}
	}
	return nil
}
