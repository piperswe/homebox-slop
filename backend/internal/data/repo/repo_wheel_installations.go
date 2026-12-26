package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

type wheelTimeline struct {
	specs  map[uuid.UUID]garage.WheelSpec
	roles  map[uuid.UUID]*ent.EquipmentRole
	byPart map[uuid.UUID][]installationState
}

func loadWheelTimeline(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) (wheelTimeline, error) {
	timeline := wheelTimeline{specs: make(map[uuid.UUID]garage.WheelSpec), roles: make(map[uuid.UUID]*ent.EquipmentRole),
		byPart: make(map[uuid.UUID][]installationState)}
	items, err := wheelItems(db, gid).All(ctx)
	if err != nil || len(items) == 0 {
		return timeline, err
	}
	for _, item := range items {
		timeline.specs[item.ItemID] = readWheelSpec(item)
	}
	ids := make([]uuid.UUID, 0, len(states))
	for _, state := range states {
		if state.Voided {
			continue
		}
		timeline.byPart[state.PartID] = append(timeline.byPart[state.PartID], state)
		if state.RoleID != nil {
			ids = append(ids, *state.RoleID)
		}
	}
	roles, err := db.EquipmentRole.Query().Where(equipmentrole.IDIn(ids...)).All(ctx)
	for _, role := range roles {
		timeline.roles[role.ID] = role
	}
	return timeline, err
}

func (t wheelTimeline) role(state installationState) *ent.EquipmentRole {
	return t.roles[optionalID(state.RoleID)]
}

func (t wheelTimeline) positionOf(part, host uuid.UUID, at garage.UsagePoint, opening bool) (string, bool) {
	position := ""
	for depth := 0; depth <= len(t.byPart) && part != uuid.Nil; depth++ {
		if part == host {
			return position, true
		}
		mount := t.mountAt(part, at, opening)
		part = mount.HostID
		if role := t.role(mount); role != nil {
			if isWheelCornerRole(role) || (position == "" && role.Position == garage.WheelNestedSlot) {
				position = role.Position
			}
		}
	}
	return "", false
}

func (t wheelTimeline) mountAt(part uuid.UUID, at garage.UsagePoint, opening bool) installationState {
	for _, mount := range t.byPart[part] {
		from, until := garage.CompareUsagePoints(mount.Start, at), 1
		if mount.End != nil {
			until = garage.CompareUsagePoints(*mount.End, at)
		}
		if (opening && from <= 0 && until > 0) || (!opening && from < 0 && until >= 0) {
			return mount
		}
	}
	return installationState{}
}

func wheelSetRolePosition(spec garage.WheelSpec) string {
	return garage.WheelSetSlot + ":" + strings.Join(spec.Positions, ",")
}

func knownWheelPosition(position string) bool {
	for _, layout := range garage.Definitions().Options.WheelLayouts {
		if slices.Contains(layout.Positions, position) {
			return true
		}
	}
	return false
}

func wheelFitPosition(part, host garage.WheelSpec, position string) (string, error) {
	var valid bool
	switch part.Kind {
	case garage.WheelSetKind:
		if host.Kind == "" && position == "" {
			return wheelSetRolePosition(part), nil
		}
	case garage.WheelKind:
		valid = (host.Kind == "" && knownWheelPosition(position)) ||
			(host.Kind == garage.WheelSetKind && slices.Contains(host.Positions, position))
	case garage.TireKind:
		valid = (host.Kind == "" && knownWheelPosition(position)) ||
			(host.Kind == garage.WheelSetKind && slices.Contains(host.Positions, position)) ||
			(host.Kind == garage.WheelKind && position == garage.WheelNestedSlot)
	case garage.InnerTubeKind:
		valid = (host.Kind == garage.TireKind || host.Kind == garage.WheelKind) && position == garage.WheelNestedSlot
	}
	if !valid {
		return "", fmt.Errorf("%w: select a position and assembly that can hold this wheel item", garage.ErrInstallationInput)
	}
	return position, nil
}

func validateWheelInstallations(ctx context.Context, db *ent.Client, gid uuid.UUID, states map[uuid.UUID]installationState) error {
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil || len(timeline.specs) == 0 {
		return err
	}
	claims := make(map[wheelCorner][]wheelClaim)
	var vehicleIDs []uuid.UUID
	for _, state := range states {
		if state.Voided {
			continue
		}
		positions, managed, err := wheelClaimPositions(timeline, state)
		if err != nil {
			return err
		}
		for _, position := range positions {
			key := wheelCorner{state.HostID, position}
			claims[key] = append(claims[key], wheelClaim{state, managed})
		}
		if managed && len(positions) > 0 && state.End == nil && timeline.specs[state.HostID].Kind == "" {
			vehicleIDs = append(vehicleIDs, state.HostID)
		}
	}
	if err := validateWheelClaims(claims); err != nil {
		return err
	}
	profiles, err := db.VehicleProfile.Query().Where(vehicleprofile.EntityIDIn(vehicleIDs...)).All(ctx)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if err := validateOpenWheelLayout(profile.EntityID, profile.WheelLayout, timeline, states); err != nil {
			return err
		}
	}
	return nil
}

type wheelCorner struct {
	host     uuid.UUID
	position string
}

type wheelClaim struct {
	installationState
	managed bool
}

func wheelClaimPositions(timeline wheelTimeline, state installationState) ([]string, bool, error) {
	spec, host := timeline.specs[state.PartID], timeline.specs[state.HostID]
	role := timeline.role(state)
	if spec.Kind == "" {
		if role != nil && isWheelCornerRole(role) {
			return []string{role.Position}, false, nil
		}
		return nil, false, nil
	}
	if role == nil || role.EntityID != state.HostID || role.Component != spec.Kind {
		return nil, true, fmt.Errorf("%w: wheel items require their matching equipment role", garage.ErrInstallationInput)
	}
	position := role.Position
	if spec.Kind == garage.WheelSetKind {
		position = ""
	}
	expected, err := wheelFitPosition(spec, host, position)
	if err != nil {
		return nil, true, err
	}
	if role.Position != expected {
		return nil, true, fmt.Errorf("%w: select the role for this set's coverage", garage.ErrInstallationInput)
	}
	if spec.Kind == garage.WheelSetKind {
		return spec.Positions, true, nil
	}
	if knownWheelPosition(position) {
		return []string{position}, true, nil
	}
	return nil, true, nil
}

func isWheelCornerRole(role *ent.EquipmentRole) bool {
	return (strings.EqualFold(role.Component, garage.WheelKind) || strings.EqualFold(role.Component, garage.TireKind)) && knownWheelPosition(role.Position)
}

func validateWheelClaims(claims map[wheelCorner][]wheelClaim) error {
	for key, intervals := range claims {
		slices.SortFunc(intervals, func(a, b wheelClaim) int { return garage.CompareUsagePoints(a.Start, b.Start) })
		// Untyped inventory may already use arbitrary roles for the same corner.
		// An overlap becomes a conflict when a registered wheel item is involved.
		var latest, latestManaged *wheelClaim
		for i := range intervals {
			claim := &intervals[i]
			if claimStillOpen(latestManaged, claim.Start) || (claim.managed && claimStillOpen(latest, claim.Start)) {
				return fmt.Errorf("%w: multiple wheel items cover position %s at the same time", garage.ErrInstallationConflict, key.position)
			}
			if claimExtendsLater(claim, latest) {
				latest = claim
			}
			if claim.managed && claimExtendsLater(claim, latestManaged) {
				latestManaged = claim
			}
		}
	}
	return nil
}

func claimStillOpen(claim *wheelClaim, at garage.UsagePoint) bool {
	return claim != nil && (claim.End == nil || garage.CompareUsagePoints(*claim.End, at) > 0)
}

func claimExtendsLater(a, b *wheelClaim) bool {
	return b == nil || (b.End != nil && (a.End == nil || garage.CompareUsagePoints(*a.End, *b.End) > 0))
}

func validateOpenWheelLayout(vehicle uuid.UUID, key string, timeline wheelTimeline, states map[uuid.UUID]installationState) error {
	layout := garage.FindWheelLayout(key)
	for _, state := range states {
		spec := timeline.specs[state.PartID]
		if state.HostID != vehicle || state.End != nil || state.Voided || spec.Kind == "" {
			continue
		}
		role := timeline.role(state)
		if spec.Kind == garage.WheelSetKind && spec.Layout == key {
			continue
		}
		if spec.Kind != garage.WheelSetKind && role != nil && slices.Contains(layout.Positions, role.Position) {
			continue
		}
		return fmt.Errorf("%w: open wheel installations conflict with the configured layout", garage.ErrInstallationConflict)
	}
	return nil
}

func checkVehicleWheelLayout(ctx context.Context, db *ent.Client, gid, vehicle uuid.UUID, layout string) error {
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return err
	}
	return validateOpenWheelLayout(vehicle, layout, timeline, states)
}
