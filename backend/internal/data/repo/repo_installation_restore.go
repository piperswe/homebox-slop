package repo

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationreading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
)

func validateRestoredInstallationHistory(ctx context.Context, db *ent.Client, gid uuid.UUID) error {
	rows, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid)).
		WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
			q.Order(ent.Asc(garageinstallationrevision.FieldRevision)).WithAction().
				WithReadings(func(readings *ent.GarageInstallationReadingQuery) { readings.WithReading() })
		}).All(ctx)
	if err != nil {
		return err
	}
	members := make(map[uuid.UUID]int)
	undoTargets := make(map[uuid.UUID]uuid.UUID)
	unmatchedReadings := make(map[uuid.UUID][]garage.UsagePoint)
	for _, row := range rows {
		if err := validateRestoredInstallationRevisions(row, members, undoTargets, unmatchedReadings); err != nil {
			return err
		}
	}
	for undo, target := range undoTargets {
		if members[undo] != members[target] {
			return fmt.Errorf("%w: undo must reverse every installation in the original change", garage.ErrInstallationConflict)
		}
	}
	return validateRestoredInstallationReadingCorrections(ctx, db, unmatchedReadings)
}

func validateRestoredInstallationRevisions(row *ent.GarageInstallation, members map[uuid.UUID]int,
	undoTargets map[uuid.UUID]uuid.UUID, unmatched map[uuid.UUID][]garage.UsagePoint) error {
	revisions := row.Edges.Revisions
	states := make([]installationState, 0, len(revisions))
	actionRevision := make(map[uuid.UUID]int, len(revisions))
	for i, rev := range revisions {
		action := rev.Edges.Action
		_, seen := actionRevision[rev.ActionID]
		if rev.Revision != i+1 || action == nil || seen {
			return fmt.Errorf("%w: invalid installation revision sequence", garage.ErrInstallationInput)
		}
		actionRevision[rev.ActionID] = i
		members[rev.ActionID]++
		state := readInstallationState(row, rev)
		if err := validateRestoredInstallationSnapshot(state, rev, unmatched); err != nil {
			return err
		}
		if action.UndoOfID == nil {
			if state.Voided {
				return fmt.Errorf("%w: a voided installation must come from an undo", garage.ErrInstallationConflict)
			}
		} else {
			originalIndex, found := actionRevision[*action.UndoOfID]
			if !found || originalIndex >= i {
				return fmt.Errorf("%w: undo has no preceding installation change", garage.ErrInstallationConflict)
			}
			// Older releases allowed an undo after intervening changes had
			// returned the installation to the exact targeted snapshot.
			original := states[originalIndex]
			if original.Voided || !sameRestoredInstallationState(states[i-1], original) {
				return fmt.Errorf("%w: undo does not follow the targeted installation change", garage.ErrInstallationConflict)
			}
			reversed := original
			if originalIndex == 0 {
				reversed.Voided = true
			} else {
				reversed = states[originalIndex-1]
			}
			if !sameRestoredInstallationState(state, reversed) {
				return fmt.Errorf("%w: undo does not restore the preceding installation snapshot", garage.ErrInstallationConflict)
			}
			undoTargets[rev.ActionID] = *action.UndoOfID
		}
		states = append(states, state)
	}
	return nil
}

func sameRestoredInstallationState(a, b installationState) bool {
	return a.SameState(b.Installation) && sameRole(a.AdapterID, b.AdapterID) &&
		sameRole(a.FitLineID, b.FitLineID) && sameRole(a.RemovalLineID, b.RemovalLineID)
}

func validateRestoredInstallationSnapshot(state installationState, rev *ent.GarageInstallationRevision,
	unmatched map[uuid.UUID][]garage.UsagePoint) error {
	if err := state.Validate(serviceRestoredLastDay); err != nil {
		return err
	}
	if state.End == nil && (rev.EndTime != "" || rev.EndOrder != 0 || state.RemovalLineID != nil) {
		return fmt.Errorf("%w: removal evidence requires a removal point", garage.ErrInstallationInput)
	}
	if len(state.StartReadings) > 25 || len(state.EndReadings) > 25 ||
		len(rev.Edges.Readings) != len(state.StartReadings)+len(state.EndReadings) {
		return fmt.Errorf("%w: invalid number of readings at an installation boundary", garage.ErrInstallationInput)
	}
	for _, link := range rev.Edges.Readings {
		point := state.Start
		switch link.Boundary {
		case garageinstallationreading.BoundaryStart:
		case garageinstallationreading.BoundaryEnd:
			point = *state.End
		default:
			return fmt.Errorf("%w: unknown installation reading boundary", garage.ErrInstallationInput)
		}
		reading := link.Edges.Reading
		if reading == nil || reading.MeterID != link.MeterID {
			return fmt.Errorf("%w: an installation reading must belong to its meter", garage.ErrInstallationInput)
		}
		if !installationReadingAt(point, reading.ObservedDate, reading.ObservedTime) {
			unmatched[link.ReadingID] = append(unmatched[link.ReadingID], point)
		}
	}
	return nil
}

func installationReadingAt(at garage.UsagePoint, date, clock string) bool {
	return at.Date == date && (at.Time == "" || clock == "" || at.Time == clock)
}

func validateRestoredInstallationReadingCorrections(ctx context.Context, db *ent.Client, unmatched map[uuid.UUID][]garage.UsagePoint) error {
	if len(unmatched) == 0 {
		return nil
	}
	rows, err := db.UsageReading.Query().Where(usagereading.IDIn(slices.Collect(maps.Keys(unmatched))...)).
		WithCorrectionLinks(func(q *ent.UsageCorrectionLinkQuery) { q.WithCorrection() }).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		points := unmatched[row.ID]
		for _, link := range row.Edges.CorrectionLinks {
			correction, err := readUsageCorrection(link)
			if err != nil {
				return err
			}
			at := correction.Before.At
			points = slices.DeleteFunc(points, func(point garage.UsagePoint) bool {
				return installationReadingAt(point, at.Date, at.Time)
			})
		}
		if len(points) != 0 {
			return fmt.Errorf("%w: installation reading does not match the recorded boundary", garage.ErrInstallationInput)
		}
		delete(unmatched, row.ID)
	}
	if len(unmatched) != 0 {
		return fmt.Errorf("%w: missing historical installation reading", garage.ErrInstallationInput)
	}
	return nil
}
