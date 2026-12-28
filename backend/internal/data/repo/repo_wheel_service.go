package repo

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

const (
	rotateTiresOperation = "tire.rotate"
	replaceTireOperation = "tire.replace"
	changeoverOperation  = "tire_set.changeover"
)

func wheelServiceApplies(kind, operation string) bool {
	switch kind {
	case garage.WheelSetKind:
		return operation == changeoverOperation
	case garage.WheelKind:
		switch operation {
		case changeoverOperation, "wheel.adjust", "wheel.align", "wheel.balance", "wheel.build", "wheel.inspect", "wheel.replace", "wheel.true", rotateTiresOperation:
			return true
		default:
			return false
		}
	case garage.TireKind:
		switch operation {
		case changeoverOperation, "tire.dismount", "tire.inspect", "tire.measure", "tire.mount", "tire.repair", replaceTireOperation, rotateTiresOperation:
			return true
		default:
			return false
		}
	case garage.InnerTubeKind:
		return operation == "inner_tube.replace" || operation == "inner_tube.repair"
	default:
		return false
	}
}

func wheelWholeAssemblyLine(operation string) bool {
	return operation == rotateTiresOperation || operation == replaceTireOperation || operation == changeoverOperation || operation == "inner_tube.replace"
}

func wheelServiceRoleMatches(line *ent.ServiceLine, position string, explicitPart, legacyCoverage bool) bool {
	if line.RoleID == nil {
		return explicitPart || wheelWholeAssemblyLine(line.OperationKey)
	}
	role := line.Edges.Role
	if role == nil {
		return false
	}
	if role.Position == position {
		return true
	}
	if line.OperationKey != changeoverOperation || role.Component != garage.WheelSetKind {
		return false
	}
	if legacyCoverage {
		return true
	}
	coverage, ok := strings.CutPrefix(role.Position, garage.WheelSetSlot+":")
	if !ok {
		return false
	}
	positions := strings.Split(coverage, ",")
	if !slices.Contains(positions, position) {
		return false
	}
	for _, layout := range garage.Definitions().Options.WheelLayouts {
		if validCoverageForLayout(positions, layout.Positions) {
			return true
		}
	}
	return false
}

func validCoverageForLayout(positions, layout []string) bool {
	if len(positions) > len(layout) {
		return false
	}
	for i, position := range positions {
		if !slices.Contains(layout, position) || slices.Contains(positions[:i], position) {
			return false
		}
	}
	return true
}

func (t wheelTimeline) supportsWheelBoundary(host, part uuid.UUID, at garage.UsagePoint, opening bool, line *ent.ServiceLine, legacyCoverage bool) bool {
	if !wheelServiceApplies(t.specs[part].Kind, line.OperationKey) {
		return false
	}
	position, found := t.positionOf(part, host, at, opening)
	if found && wheelServiceRoleMatches(line, position, false, legacyCoverage) {
		return true
	}
	// A shop can put tires onto a detached assembly before fitting it to
	// the vehicle on that same visit. The selected tire and assembly must
	// actually overlap on the recorded host on that day.
	state := t.mountAt(part, at, opening)
	return state.ID != uuid.Nil && wheelWholeAssemblyLine(line.OperationKey) && t.supportsWheelVisit(host, state, at.Date, line, false, legacyCoverage)
}

func (t wheelTimeline) supportsWheelVisit(host uuid.UUID, state installationState, day string, line *ent.ServiceLine, explicitPart, legacyCoverage bool) bool {
	if day == "" || !wheelServiceApplies(t.specs[state.PartID].Kind, line.OperationKey) {
		return false
	}
	for _, at := range t.wheelServicePoints(state.HostID, state, day) {
		// Service is recorded to the day. Check both sides of each fitment
		// boundary, using the same side throughout the host chain.
		for _, opening := range []bool{true, false} {
			if t.mountAt(state.PartID, at, opening).ID != state.ID {
				continue
			}
			position, ok := t.positionOf(state.PartID, host, at, opening)
			if ok && wheelServiceRoleMatches(line, position, explicitPart, legacyCoverage) {
				return true
			}
		}
	}
	return false
}

func (t wheelTimeline) wheelServicePoints(host uuid.UUID, state installationState, day string) []garage.UsagePoint {
	points := []garage.UsagePoint{{Date: day, Order: 1}}
	if state.Start.Date == day {
		points = append(points, state.Start)
	}
	if state.End != nil && state.End.Date == day {
		points = append(points, *state.End)
	}
	seen := make(map[uuid.UUID]bool)
	queue := []uuid.UUID{host}
	for len(queue) != 0 {
		item := queue[0]
		queue = queue[1:]
		if seen[item] {
			continue
		}
		seen[item] = true
		for _, mount := range t.byPart[item] {
			if mount.Start.Date > day || (mount.End != nil && mount.End.Date < day) {
				continue
			}
			if mount.Start.Date == day {
				points = append(points, mount.Start)
			}
			if mount.End != nil && mount.End.Date == day {
				points = append(points, *mount.End)
			}
			queue = append(queue, mount.HostID)
		}
	}
	return points
}
