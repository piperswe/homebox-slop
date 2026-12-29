package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationreading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
)

type InstallationReadingInput struct {
	MeterID   uuid.UUID `json:"meterId"`
	ReadingID uuid.UUID `json:"readingId"`
}

type InstallationChangeInput struct {
	Kind             garage.InstallationActionKind `json:"kind"`
	PartID           uuid.UUID                     `json:"partId"`
	InstallationID   *uuid.UUID                    `json:"installationId,omitempty"  extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int                           `json:"expectedRevision"`
	HostID           *uuid.UUID                    `json:"hostId,omitempty"          extensions:"x-nullable,x-omitempty"`
	RoleID           *uuid.UUID                    `json:"roleId,omitempty"          extensions:"x-nullable,x-omitempty"`
	AdapterID        *uuid.UUID                    `json:"adapterId,omitempty"       extensions:"x-nullable,x-omitempty"`
	At               garage.UsagePoint             `json:"at"`
	End              *garage.UsagePoint            `json:"end,omitempty"             extensions:"x-nullable,x-omitempty"`
	RemovalReadings  []InstallationReadingInput    `json:"removalReadings,omitempty" extensions:"x-nullable,x-omitempty"`
	FitReadings      []InstallationReadingInput    `json:"fitReadings,omitempty"     extensions:"x-nullable,x-omitempty"`
	RemovalLineID    *uuid.UUID                    `json:"removalLineId,omitempty"   extensions:"x-nullable,x-omitempty"`
	FitLineID        *uuid.UUID                    `json:"fitLineId,omitempty"       extensions:"x-nullable,x-omitempty"`
	Observed         bool                          `json:"observed"`
}

type InstallationCommandInput struct {
	wheelWarnings *string
	RequestKey    string                    `json:"requestKey"`
	Changes       []InstallationChangeInput `json:"changes,omitempty"  extensions:"x-nullable,x-omitempty"`
	UndoOfID      *uuid.UUID                `json:"undoOfId,omitempty" extensions:"x-nullable,x-omitempty"`
	Reason        string                    `json:"reason"`
}

type installationState struct {
	garage.Installation
	RoleID, AdapterID, FitLineID, RemovalLineID *uuid.UUID
}

type installationBatch struct {
	changes  []installationState
	undoOf   *uuid.UUID
	affected map[uuid.UUID]map[uuid.UUID]bool
}

func readInstallationTimeline(ctx context.Context, db *ent.Client, gid uuid.UUID) (map[uuid.UUID]installationState, error) {
	rows, err := db.GarageInstallation.Query().Where(garageinstallation.GroupID(gid)).
		WithRevisions(func(q *ent.GarageInstallationRevisionQuery) {
			q.Where(garageinstallationrevision.Current(true)).WithReadings()
		}).All(ctx)
	if err != nil {
		return nil, err
	}
	states := make(map[uuid.UUID]installationState, len(rows))
	for _, row := range rows {
		if len(row.Edges.Revisions) != 1 {
			return nil, fmt.Errorf("%w: installation must have exactly one current revision", garage.ErrInstallationInput)
		}
		states[row.ID] = readInstallationState(row, row.Edges.Revisions[0])
	}
	return states, nil
}

func readInstallationState(row *ent.GarageInstallation, rev *ent.GarageInstallationRevision) installationState {
	state := installationState{RoleID: rev.RoleID, AdapterID: rev.AdapterID, FitLineID: rev.StartLineID, RemovalLineID: rev.EndLineID}
	state.Installation = garage.Installation{
		ID: row.ID, PartID: row.PartID, HostID: row.HostID, PositionID: optionalID(rev.RoleID),
		Start:    garage.UsagePoint{Date: rev.StartDate, Time: rev.StartTime, Order: rev.StartOrder},
		Observed: rev.Observed, Voided: rev.Voided, Revision: rev.Revision,
		StartReadings: make(map[uuid.UUID]uuid.UUID), EndReadings: make(map[uuid.UUID]uuid.UUID),
	}
	if rev.EndDate != "" {
		state.End = &garage.UsagePoint{Date: rev.EndDate, Time: rev.EndTime, Order: rev.EndOrder}
	}
	for _, link := range rev.Edges.Readings {
		if link.Boundary == garageinstallationreading.BoundaryStart {
			state.StartReadings[link.MeterID] = link.ReadingID
		} else {
			state.EndReadings[link.MeterID] = link.ReadingID
		}
	}
	return state
}

func optionalID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func installationIDs(readings []InstallationReadingInput) (map[uuid.UUID]uuid.UUID, error) {
	if len(readings) > 25 {
		return nil, fmt.Errorf("%w: enter up to 25 distinct meter readings at a boundary", garage.ErrInstallationInput)
	}
	ids := make(map[uuid.UUID]uuid.UUID, len(readings))
	for _, reading := range readings {
		if reading.MeterID == uuid.Nil || reading.ReadingID == uuid.Nil || ids[reading.MeterID] != uuid.Nil {
			return nil, fmt.Errorf("%w: choose one confirmed reading per meter", garage.ErrInstallationInput)
		}
		ids[reading.MeterID] = reading.ReadingID
	}
	return ids, nil
}

func prepareInstallationChange(in InstallationChangeInput) (garage.InstallationAction, error) {
	startReadings, err := installationIDs(in.FitReadings)
	if err != nil {
		return garage.InstallationAction{}, err
	}
	endReadings, err := installationIDs(in.RemovalReadings)
	if err != nil {
		return garage.InstallationAction{}, err
	}
	action := garage.InstallationAction{
		Kind: in.Kind, PartID: in.PartID, InstallationID: optionalID(in.InstallationID), ExpectedRevision: in.ExpectedRevision,
		HostID: optionalID(in.HostID), PositionID: optionalID(in.RoleID), At: in.At, End: in.End, Observed: in.Observed,
		FitReadings: startReadings, RemovalReadings: endReadings,
	}
	if in.Kind == garage.FitPart || in.Kind == garage.TransferPart {
		action.NewID = uuid.New()
	}
	return action, nil
}

func planInstallationBatch(ctx context.Context, tx *ent.Tx, gid uuid.UUID, in InstallationCommandInput, now time.Time) (installationBatch, error) {
	if len(in.Changes) > 25 || (in.UndoOfID != nil && len(in.Changes) != 0) || !garage.ServiceText(in.Reason, 1000, false) {
		return installationBatch{}, garage.ErrInstallationInput
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return installationBatch{}, err
	}
	states, err := readInstallationTimeline(ctx, tx.Client(), gid)
	if err != nil {
		return installationBatch{}, err
	}
	timeline := make([]garage.Installation, 0, len(states))
	for _, state := range states {
		timeline = append(timeline, state.Installation)
	}
	var batch installationBatch
	if in.UndoOfID == nil {
		batch.changes, err = planInstallationChanges(timeline, states, in, today)
	} else {
		batch.undoOf = in.UndoOfID
		batch.changes, err = planInstallationUndo(ctx, tx.Client(), gid, timeline, states, *in.UndoOfID, today)
	}
	if err != nil {
		return installationBatch{}, err
	}
	batch.affected = make(map[uuid.UUID]map[uuid.UUID]bool)
	for _, change := range batch.changes {
		batch.affected[change.PartID] = nil
	}
	for _, change := range batch.changes {
		roles, exists := batch.affected[change.HostID]
		if !exists {
			roles = make(map[uuid.UUID]bool)
			batch.affected[change.HostID] = roles
		}
		if roles != nil {
			roles[optionalID(change.RoleID)] = true
			if before, exists := states[change.ID]; exists {
				roles[optionalID(before.RoleID)] = true
			}
		}
	}
	addInstallationImpactAncestors(batch.affected, states, today)
	if err := validateInstallationChanges(ctx, tx.Client(), gid, states, batch.changes, today); err != nil {
		return installationBatch{}, err
	}
	addInstallationImpactAncestors(batch.affected, states, today)
	return batch, nil
}

func planInstallationChanges(timeline []garage.Installation, state map[uuid.UUID]installationState, in InstallationCommandInput, today string) ([]installationState, error) {
	actions := make([]garage.InstallationAction, 0, len(in.Changes))
	inputs := make(map[uuid.UUID]InstallationChangeInput, 2*len(in.Changes))
	for _, change := range in.Changes {
		if change.Kind == garage.CorrectFit && !garage.ServiceText(in.Reason, 1000, true) {
			return nil, fmt.Errorf("%w: provide a reason for the correction", garage.ErrInstallationInput)
		}
		action, err := prepareInstallationChange(change)
		if err != nil {
			return nil, err
		}
		actions = append(actions, action)
		inputs[action.NewID], inputs[action.InstallationID] = change, change
	}
	planned, err := garage.PlanInstallationBatch(timeline, actions, today)
	if err != nil {
		return nil, err
	}
	changes := make([]installationState, 0, len(planned))
	for _, change := range planned {
		before := state[change.After.ID]
		input := inputs[change.After.ID]
		after := before
		after.Installation = change.After
		if change.Before == nil || input.Kind == garage.CorrectFit {
			after.RoleID, after.AdapterID, after.FitLineID = input.RoleID, input.AdapterID, input.FitLineID
		}
		if (change.Before != nil && input.Kind != garage.CorrectFit) || input.Kind == garage.FitPart || input.Kind == garage.CorrectFit {
			after.RemovalLineID = input.RemovalLineID
		}
		changes = append(changes, after)
	}
	return changes, nil
}

func planInstallationUndo(ctx context.Context, db *ent.Client, gid uuid.UUID, timeline []garage.Installation, states map[uuid.UUID]installationState, id uuid.UUID, today string) ([]installationState, error) {
	action, err := db.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(gid), garageinstallationaction.ID(id)).
		WithUndoneBy().WithRevisions(func(q *ent.GarageInstallationRevisionQuery) { q.WithReadings().WithInstallation() }).Only(ctx)
	if err != nil {
		return nil, err
	}
	if action.Kind == "undo" || action.Edges.UndoneBy != nil {
		return nil, fmt.Errorf("%w: choose an installation change that has not been undone", garage.ErrInstallationConflict)
	}
	previous := make(map[uuid.UUID]installationState)
	original := make([]garage.InstallationRevision, 0, len(action.Edges.Revisions))
	for _, rev := range action.Edges.Revisions {
		state := readInstallationState(rev.Edges.Installation, rev)
		current := states[state.ID]
		if optionalID(state.AdapterID) != optionalID(current.AdapterID) || optionalID(state.FitLineID) != optionalID(current.FitLineID) ||
			optionalID(state.RemovalLineID) != optionalID(current.RemovalLineID) {
			return nil, fmt.Errorf("%w: the installation has dependent changes", garage.ErrInstallationConflict)
		}
		if current.Revision > rev.Revision {
			activeLaterChange, err := db.GarageInstallationRevision.Query().Where(
				garageinstallationrevision.InstallationID(state.ID),
				garageinstallationrevision.RevisionGT(rev.Revision),
				garageinstallationrevision.HasActionWith(garageinstallationaction.KindNEQ("undo"),
					garageinstallationaction.Not(garageinstallationaction.HasUndoneBy())),
			).Exist(ctx)
			if err != nil {
				return nil, err
			}
			if activeLaterChange {
				return nil, fmt.Errorf("%w: the installation has dependent changes", garage.ErrInstallationConflict)
			}
		}
		change := garage.InstallationRevision{After: state.Installation}
		if rev.Revision > 1 {
			before, err := db.GarageInstallationRevision.Query().Where(garageinstallationrevision.InstallationID(state.ID),
				garageinstallationrevision.Revision(rev.Revision-1)).WithReadings().Only(ctx)
			if err != nil {
				return nil, err
			}
			state = readInstallationState(rev.Edges.Installation, before)
			change.Before = &state.Installation
		}
		previous[state.ID] = state
		original = append(original, change)
	}
	planned, err := garage.PlanInstallationUndo(timeline, original, today)
	if err != nil {
		return nil, err
	}
	changes := make([]installationState, 0, len(planned))
	for _, change := range planned {
		state := previous[change.After.ID]
		state.Installation = change.After
		changes = append(changes, state)
	}
	return changes, nil
}

func (r *GarageRepository) ApplyInstallation(ctx context.Context, tx *ent.Tx, gid uuid.UUID, actor string, in InstallationCommandInput, now time.Time) (uuid.UUID, error) {
	batch, err := planInstallationBatch(ctx, tx, gid, in, now)
	if err != nil {
		return uuid.Nil, err
	}
	return writeInstallationBatch(ctx, tx, gid, actor, in, batch, now)
}

func writeInstallationBatch(ctx context.Context, tx *ent.Tx, gid uuid.UUID, actor string, in InstallationCommandInput, batch installationBatch, now time.Time) (uuid.UUID, error) {
	kind := "change"
	if batch.undoOf != nil {
		kind = "undo"
	}
	action, err := tx.GarageInstallationAction.Create().SetGroupID(gid).SetActorLabel(actor).SetReason(in.Reason).
		SetNillableWheelWarnings(in.wheelWarnings).
		SetKind(kind).SetNillableUndoOfID(batch.undoOf).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, change := range batch.changes {
		if err := writeInstallationRevision(ctx, tx, gid, action.ID, change, now); err != nil {
			return uuid.Nil, err
		}
	}
	return action.ID, nil
}

func writeInstallationRevision(ctx context.Context, tx *ent.Tx, gid, actionID uuid.UUID, state installationState, now time.Time) error {
	if state.Revision == 1 {
		if err := tx.GarageInstallation.Create().SetID(state.ID).SetGroupID(gid).SetPartID(state.PartID).
			SetHostID(state.HostID).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return err
		}
	} else {
		n, err := tx.GarageInstallationRevision.Update().Where(garageinstallationrevision.InstallationID(state.ID),
			garageinstallationrevision.Current(true), garageinstallationrevision.Revision(state.Revision-1)).SetCurrent(false).Save(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return garage.ErrInstallationConflict
		}
	}
	b := tx.GarageInstallationRevision.Create().SetInstallationID(state.ID).SetActionID(actionID).SetRevision(state.Revision).
		SetStartDate(state.Start.Date).SetStartTime(state.Start.Time).SetStartOrder(state.Start.Order).
		SetNillableRoleID(state.RoleID).SetNillableAdapterID(state.AdapterID).SetNillableStartLineID(state.FitLineID).
		SetObserved(state.Observed).SetVoided(state.Voided).SetCreatedAt(now).SetUpdatedAt(now)
	if state.End != nil {
		b.SetEndDate(state.End.Date).SetEndTime(state.End.Time).SetEndOrder(state.End.Order).SetNillableEndLineID(state.RemovalLineID)
	}
	revision, err := b.Save(ctx)
	if err != nil {
		return err
	}
	for boundary, readings := range map[garageinstallationreading.Boundary]map[uuid.UUID]uuid.UUID{
		garageinstallationreading.BoundaryStart: state.StartReadings, garageinstallationreading.BoundaryEnd: state.EndReadings,
	} {
		for meter, reading := range readings {
			if err := tx.GarageInstallationReading.Create().SetRevisionID(revision.ID).SetBoundary(boundary).SetMeterID(meter).
				SetReadingID(reading).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
