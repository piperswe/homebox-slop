package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecompatibilityevidence"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagereading"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

type WheelFitmentChange struct {
	InstallationChangeInput
	Position            string     `json:"position"`
	FitOdometerHost     *uuid.UUID `json:"fitOdometerHost,omitempty"     extensions:"x-nullable,x-omitempty"`
	RemovalOdometerHost *uuid.UUID `json:"removalOdometerHost,omitempty" extensions:"x-nullable,x-omitempty"`
}

type WheelOdometer struct {
	HostID uuid.UUID `json:"hostId"`
	VisitReading
}

type WheelFitmentInput struct {
	RequestKey      string               `json:"requestKey"`
	Reason          string               `json:"reason"`
	Rotate          bool                 `json:"rotate"`
	ConfirmWarnings bool                 `json:"confirmWarnings"`
	Changes         []WheelFitmentChange `json:"changes"`
	Odometers       []WheelOdometer      `json:"odometers,omitempty" extensions:"x-nullable,x-omitempty"`
}

type WheelFitmentView struct {
	InstallationActionView
	Warnings []string `json:"warnings"`
}

func (r *GarageRepository) ApplyWheelFitment(ctx context.Context, tx *ent.Tx, gid uuid.UUID, actor string, in WheelFitmentInput, now time.Time) (uuid.UUID, error) {
	command, warnings, err := r.prepareWheelFitmentCommand(ctx, tx, gid, in, now)
	if err != nil {
		return uuid.Nil, err
	}
	if len(warnings) > 0 && !in.ConfirmWarnings {
		return uuid.Nil, fmt.Errorf("%w: review the wheel fitment warnings before recording it", garage.ErrInstallationConflict)
	}
	encoded, err := json.Marshal(warnings)
	if err != nil {
		return uuid.Nil, err
	}
	metadata := string(encoded)
	command.wheelWarnings = &metadata
	return r.ApplyInstallation(ctx, tx, gid, actor, command, now)
}

func (r *GarageRepository) prepareWheelFitmentCommand(ctx context.Context, tx *ent.Tx, gid uuid.UUID, in WheelFitmentInput, now time.Time) (InstallationCommandInput, []string, error) {
	if len(in.Changes) == 0 || len(in.Changes) > 25 || len(in.Odometers) > 25 {
		return InstallationCommandInput{}, nil, fmt.Errorf("%w: enter from 1 to 25 wheel changes", garage.ErrInstallationInput)
	}
	states, err := readInstallationTimeline(ctx, tx.Client(), gid)
	if err != nil {
		return InstallationCommandInput{}, nil, err
	}
	timeline, err := loadWheelTimeline(ctx, tx.Client(), gid, states)
	if err != nil {
		return InstallationCommandInput{}, nil, err
	}
	warnings, err := wheelFitmentWarnings(in, timeline, states)
	if err != nil {
		return InstallationCommandInput{}, nil, err
	}
	readings, err := r.wheelOdometers(ctx, tx, gid, in, now)
	if err != nil {
		return InstallationCommandInput{}, nil, err
	}
	command := InstallationCommandInput{}
	for _, entry := range in.Changes {
		change, err := prepareWheelFitment(ctx, tx, gid, timeline, entry, readings)
		if err != nil {
			return InstallationCommandInput{}, nil, err
		}
		command.Changes = append(command.Changes, change)
	}
	evidence, err := wheelCompatibilityWarnings(ctx, tx.Client(), gid, command.Changes)
	if err != nil {
		return InstallationCommandInput{}, nil, err
	}
	warnings = append(warnings, evidence...)
	command.Reason = in.Reason
	return command, warnings, nil
}

func wheelCompatibilityWarnings(ctx context.Context, db *ent.Client, gid uuid.UUID, changes []InstallationChangeInput) ([]string, error) {
	type fit struct{ part, role uuid.UUID }
	fitments := make(map[fit]bool)
	var roleIDs []uuid.UUID
	for _, change := range changes {
		if change.RoleID != nil {
			fitments[fit{change.PartID, *change.RoleID}] = true
			roleIDs = append(roleIDs, *change.RoleID)
		}
	}
	if len(roleIDs) == 0 {
		return nil, nil
	}
	roles, err := db.EquipmentRole.Query().Where(equipmentrole.IDIn(roleIDs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	destinations := make(map[uuid.UUID]*ent.EquipmentRole, len(roles))
	for _, role := range roles {
		destinations[role.ID] = role
	}

	// Distinct active roles can name the same physical slot, just as in
	// validateInstallationPositions. Match the part against that slot while
	// retaining exact role matching and excluding retired aliases.
	matches := make([]predicate.GarageCompatibilityEvidence, 0, len(fitments))
	for target := range fitments {
		roleMatch := garagecompatibilityevidence.RoleID(target.role)
		if role := destinations[target.role]; role != nil && !role.Retired && role.Position != "" {
			roleMatch = garagecompatibilityevidence.Or(roleMatch, garagecompatibilityevidence.HasRoleWith(
				equipmentrole.EntityID(role.EntityID), equipmentrole.Component(role.Component),
				equipmentrole.Position(role.Position), equipmentrole.Retired(false),
			))
		}
		matches = append(matches, garagecompatibilityevidence.And(garagecompatibilityevidence.PartID(target.part), roleMatch))
	}
	rows, err := db.GarageCompatibilityEvidence.Query().Where(garagecompatibilityevidence.GroupID(gid),
		garagecompatibilityevidence.Or(matches...),
		garagecompatibilityevidence.StateIn(garagecompatibilityevidence.StateIncompatible, garagecompatibilityevidence.StateConditional)).All(ctx)
	if err != nil {
		return nil, err
	}
	var warnings []string
	for _, entry := range rows {
		if entry.State == garagecompatibilityevidence.StateIncompatible {
			warnings = append(warnings, garage.WheelWarningIncompatible)
		} else {
			warnings = append(warnings, garage.WheelWarningConditional)
		}
	}
	slices.Sort(warnings)
	return slices.Compact(warnings), nil
}

func wheelFitmentWarnings(in WheelFitmentInput, timeline wheelTimeline, states map[uuid.UUID]installationState) ([]string, error) {
	warnings := []string{}
	if !in.Rotate {
		for _, change := range in.Changes {
			if change.Kind == garage.FitPart || change.Kind == garage.TransferPart {
				return []string{garage.WheelWarningUnverified}, nil
			}
		}
		return warnings, nil
	}
	if err := validateWheelRotation(in.Changes, timeline, states); err != nil {
		return nil, err
	}
	if !standardWheelRotation(in.Changes, timeline, states) {
		warnings = append(warnings, garage.WheelWarningCustomRotation)
	}
	return append(warnings, garage.WheelWarningUnverified), nil
}

func validateWheelRotation(changes []WheelFitmentChange, timeline wheelTimeline, states map[uuid.UUID]installationState) error {
	if len(changes) < 2 || len(changes) > 4 || changes[0].HostID == nil {
		return fmt.Errorf("%w: rotate from two to four installed wheels or tires together", garage.ErrInstallationInput)
	}
	first := changes[0]
	oldPositions, newPositions := make([]string, 0, len(changes)), make([]string, 0, len(changes))
	for _, change := range changes {
		state := states[optionalID(change.InstallationID)]
		role := timeline.role(state)
		if change.Kind != garage.TransferPart || state.End != nil || state.Voided || role == nil || !isWheelCornerRole(role) ||
			state.HostID != *first.HostID || optionalID(change.HostID) != *first.HostID || change.At != first.At {
			return fmt.Errorf("%w: choose one event and move each part within the same set or vehicle", garage.ErrInstallationInput)
		}
		if slices.Contains(oldPositions, role.Position) || slices.Contains(newPositions, change.Position) {
			return fmt.Errorf("%w: each position can appear only once in a rotation", garage.ErrInstallationInput)
		}
		oldPositions = append(oldPositions, role.Position)
		newPositions = append(newPositions, change.Position)
	}
	slices.Sort(oldPositions)
	slices.Sort(newPositions)
	if !slices.Equal(oldPositions, newPositions) {
		return fmt.Errorf("%w: a rotation exchanges positions without adding or removing parts", garage.ErrInstallationInput)
	}
	return nil
}

func standardWheelRotation(changes []WheelFitmentChange, timeline wheelTimeline, states map[uuid.UUID]installationState) bool {
	if len(changes) != len(garage.FindWheelLayout("four").Positions) {
		return false
	}
	set := timeline.specs[optionalID(changes[0].HostID)]
	if set.Kind == garage.WheelSetKind && set.RearSize != "" && !strings.EqualFold(set.Size, set.RearSize) {
		return false
	}
	size := timeline.specs[changes[0].PartID].Size
	if size == "" {
		return false
	}
	for _, change := range changes {
		spec := timeline.specs[change.PartID]
		role := timeline.role(states[optionalID(change.InstallationID)])
		if !strings.EqualFold(spec.Size, size) || !sameWheelSide(role.Position, change.Position) {
			return false
		}
	}
	return true
}

func sameWheelSide(one, two string) bool {
	return one != two && (strings.HasSuffix(one, "_left") && strings.HasSuffix(two, "_left") ||
		strings.HasSuffix(one, "_right") && strings.HasSuffix(two, "_right"))
}

func prepareWheelFitment(ctx context.Context, tx *ent.Tx, gid uuid.UUID, timeline wheelTimeline, entry WheelFitmentChange, readings map[uuid.UUID]InstallationReadingInput) (InstallationChangeInput, error) {
	change := entry.InstallationChangeInput
	spec, ok := timeline.specs[change.PartID]
	if !ok || change.RoleID != nil || change.Kind == garage.CorrectFit || change.End != nil {
		return change, fmt.Errorf("%w: select a registered wheel item and one fitting or removal point", garage.ErrInstallationInput)
	}
	if change.Kind == garage.FitPart || change.Kind == garage.TransferPart {
		host := optionalID(change.HostID)
		position, err := resolveWheelDestination(ctx, tx.Client(), gid, host, spec, timeline.specs[host], entry.Position)
		if err != nil {
			return change, err
		}
		change.RoleID, err = ensureWheelRole(ctx, tx, host, spec.Kind, position)
		if err != nil {
			return change, err
		}
	}
	for _, lookup := range []struct {
		host  *uuid.UUID
		links *[]InstallationReadingInput
	}{{entry.FitOdometerHost, &change.FitReadings}, {entry.RemovalOdometerHost, &change.RemovalReadings}} {
		if lookup.host == nil {
			continue
		}
		reading, ok := readings[*lookup.host]
		if !ok {
			return change, fmt.Errorf("%w: enter the selected host's boundary reading", garage.ErrInstallationInput)
		}
		*lookup.links = append(slices.Clone(*lookup.links), reading)
	}
	return change, nil
}

func resolveWheelDestination(ctx context.Context, db *ent.Client, gid, hostID uuid.UUID, part, host garage.WheelSpec, position string) (string, error) {
	if _, err := serviceItem(ctx, db, gid, hostID); err != nil {
		return "", err
	}
	rolePosition, err := wheelFitPosition(part, host, position)
	if err != nil || host.Kind != "" {
		return rolePosition, err
	}
	profile, err := db.VehicleProfile.Query().Where(vehicleprofile.EntityID(hostID)).Only(ctx)
	if ent.IsNotFound(err) {
		return rolePosition, nil
	}
	if err != nil {
		return "", err
	}
	if part.Kind == garage.WheelSetKind && part.Layout == profile.WheelLayout ||
		part.Kind != garage.WheelSetKind && slices.Contains(garage.FindWheelLayout(profile.WheelLayout).Positions, position) {
		return rolePosition, nil
	}
	return "", fmt.Errorf("%w: select a position in the vehicle's configured wheel layout", garage.ErrInstallationInput)
}

func ensureWheelRole(ctx context.Context, tx *ent.Tx, host uuid.UUID, kind, position string) (*uuid.UUID, error) {
	role, err := serviceRoles(tx.Client(), host).Where(equipmentrole.Component(kind), equipmentrole.Position(position)).
		Order(ent.Asc(equipmentrole.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		name := strings.ReplaceAll(position, "_", " ")
		if kind == garage.WheelSetKind {
			name = "Wheel set " + strings.NewReplacer("_", " ", ",", ", ").Replace(strings.TrimPrefix(position, garage.WheelSetSlot+":"))
		}
		role, err = tx.EquipmentRole.Create().SetEntityID(host).SetComponent(kind).SetPosition(position).SetName(name).Save(ctx)
	} else if err == nil && role.Retired {
		// The unique component/position identity survives retirement. A
		// reviewed fitment reactivates it instead of creating a duplicate.
		role, err = role.Update().SetRetired(false).AddRevision(1).Save(ctx)
	}
	if err != nil {
		return nil, err
	}
	return &role.ID, nil
}

func (r *GarageRepository) wheelOdometers(ctx context.Context, tx *ent.Tx, gid uuid.UUID, in WheelFitmentInput, now time.Time) (map[uuid.UUID]InstallationReadingInput, error) {
	used := make(map[uuid.UUID]string)
	for _, change := range in.Changes {
		for _, host := range []*uuid.UUID{change.FitOdometerHost, change.RemovalOdometerHost} {
			if host == nil {
				continue
			}
			if date, exists := used[*host]; exists && date != change.At.Date {
				return nil, fmt.Errorf("%w: supply one event date per host odometer", garage.ErrInstallationInput)
			}
			used[*host] = change.At.Date
		}
	}
	result := make(map[uuid.UUID]InstallationReadingInput, len(in.Odometers))
	plans := make([]visitReadingPlan, 0, len(in.Odometers))
	for _, odometer := range in.Odometers {
		date, exists := used[odometer.HostID]
		_, duplicate := result[odometer.HostID]
		if !exists || duplicate {
			return nil, fmt.Errorf("%w: an odometer must be used once per boundary host", garage.ErrInstallationInput)
		}
		if _, err := serviceItem(ctx, tx.Client(), gid, odometer.HostID); err != nil {
			return nil, err
		}
		meterID, err := wheelOdometerMeter(ctx, tx.Client(), gid, odometer, date)
		if err != nil {
			return nil, err
		}
		plan, err := planVisitReading(ctx, tx.Client(), gid, odometer.HostID, date, &odometer.VisitReading, now)
		if err != nil {
			if errors.Is(err, garage.ErrUsageInput) || errors.Is(err, garage.ErrServiceInput) {
				return nil, fmt.Errorf("%w: %w", garage.ErrInstallationInput, err)
			}
			return nil, err
		}
		plans = append(plans, plan)
		result[odometer.HostID] = InstallationReadingInput{MeterID: meterID}
	}
	for i, odometer := range in.Odometers {
		id, err := plans[i].record(ctx, tx, now)
		if err != nil {
			return nil, err
		}
		reading := result[odometer.HostID]
		reading.ReadingID = id
		result[odometer.HostID] = reading
	}
	return result, nil
}

func wheelOdometerMeter(ctx context.Context, db *ent.Client, gid uuid.UUID, odometer WheelOdometer, date string) (uuid.UUID, error) {
	meters := usageMetersForItem(db, gid, odometer.HostID).Where(
		usagemeter.ModeEQ(usagemeter.ModeCounter), usagemeter.DimensionEQ(usagemeter.DimensionDistance))
	invalid := fmt.Errorf("%w: select a distance counter reading or enter an observation for this host and event date", garage.ErrInstallationInput)
	if odometer.ReadingID != nil {
		if odometer.MeterID != nil || odometer.Observation != nil {
			return uuid.Nil, invalid
		}
		row, err := meters.QueryReadings().Where(usagereading.ID(*odometer.ReadingID), usagereading.ObservedDate(date)).Only(ctx)
		if ent.IsNotFound(err) {
			return uuid.Nil, invalid
		}
		if err != nil {
			return uuid.Nil, err
		}
		return row.MeterID, nil
	}
	observation := odometer.Observation
	if odometer.MeterID == nil || observation == nil || observation.At.Date != date || observation.TripStart != nil || observation.Transition != nil {
		return uuid.Nil, invalid
	}
	id, err := meters.Where(usagemeter.ID(*odometer.MeterID)).OnlyID(ctx)
	if ent.IsNotFound(err) {
		return uuid.Nil, invalid
	}
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := garage.NormalizeQuantity(observation.RawValue, observation.Unit, garage.Distance); err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", garage.ErrInstallationInput, err)
	}
	return id, nil
}
