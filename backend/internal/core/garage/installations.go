package garage

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
)

var (
	ErrInstallationInput    = errors.New("invalid installation")
	ErrInstallationConflict = errors.New("installation conflicts with recorded history")
)

// Installation describes a half-open relationship between two inventory items.
// Observed means Start is when the item was confirmed fitted, with an unknown
// fit date. PositionID identifies a slot on HostID, independent of PartID.
// Start and End use installation event order. Reading links are keyed by meter
// and each linked observation retains its own order within that meter.
type Installation struct {
	ID            uuid.UUID
	PartID        uuid.UUID
	HostID        uuid.UUID
	PositionID    uuid.UUID
	Start         UsagePoint
	End           *UsagePoint
	StartReadings map[uuid.UUID]uuid.UUID
	EndReadings   map[uuid.UUID]uuid.UUID
	Observed      bool
	Voided        bool
	Revision      int
}

type installationBoundary struct {
	installation Installation
	at           UsagePoint
	opening      bool
}

type installationSlot struct {
	host, position uuid.UUID
}

type installationPartDay struct {
	part uuid.UUID
	day  string
}

// ValidateInstallations checks the graph at every boundary, including backdated
// relationships and assemblies that move as one unit. Touching intervals may
// release and claim the same part or slot at one event.
func ValidateInstallations(installations []Installation, today string) error {
	boundaries := make([]installationBoundary, 0, len(installations)*2)
	ids := make(map[uuid.UUID]struct{}, len(installations))
	for _, installed := range installations {
		if err := validateInstallation(installed, today); err != nil {
			return err
		}
		if _, exists := ids[installed.ID]; exists {
			return fmt.Errorf("%w: duplicate installation identity", ErrInstallationInput)
		}
		ids[installed.ID] = struct{}{}
		if installed.Voided {
			continue
		}
		boundaries = append(boundaries, installationBoundary{installed, installed.Start, true})
		if installed.End != nil {
			boundaries = append(boundaries, installationBoundary{installed, *installed.End, false})
		}
	}
	slices.SortFunc(boundaries, compareInstallationBoundaries)
	partEvents := make(map[installationPartDay][]UsagePoint)
	for _, boundary := range boundaries {
		if boundary.at.Time != "" {
			key := installationPartDay{boundary.installation.PartID, boundary.at.Date}
			partEvents[key] = append(partEvents[key], boundary.at)
		}
	}
	active := make(map[uuid.UUID]Installation)
	occupied := make(map[installationSlot]uuid.UUID)
	partClocks := make(map[uuid.UUID]UsagePoint)
	slotClocks := make(map[installationSlot]UsagePoint)
	for _, boundary := range boundaries {
		installed := boundary.installation
		slot := installationSlot{installed.HostID, installed.PositionID}
		if err := validateInstallationClock(partClocks, installed.PartID, boundary.at); err != nil {
			return err
		}
		if installed.PositionID != uuid.Nil {
			if err := validateInstallationClock(slotClocks, slot, boundary.at); err != nil {
				return err
			}
		}
		if err := validateAssemblyClock(boundary.at, installed.HostID, active, partEvents); err != nil {
			return err
		}
		if !boundary.opening {
			delete(active, installed.PartID)
			delete(occupied, slot)
			continue
		}
		if _, exists := active[installed.PartID]; exists {
			return fmt.Errorf("%w: a part cannot be installed on overlapping periods", ErrInstallationConflict)
		}
		if _, exists := occupied[slot]; exists {
			return fmt.Errorf("%w: another part occupies this position", ErrInstallationConflict)
		}
		for hostID := installed.HostID; hostID != uuid.Nil; hostID = active[hostID].HostID {
			if hostID == installed.PartID {
				return fmt.Errorf("%w: the installation creates a cycle", ErrInstallationConflict)
			}
		}
		active[installed.PartID] = installed
		if installed.PositionID != uuid.Nil {
			occupied[slot] = installed.PartID
		}
	}
	return nil
}

// Child events share chronology with an assembly's own fitment events.
func validateAssemblyClock(at UsagePoint, host uuid.UUID, active map[uuid.UUID]Installation, partEvents map[installationPartDay][]UsagePoint) error {
	if at.Time == "" {
		return nil
	}
	for ; host != uuid.Nil; host = active[host].HostID {
		for _, event := range partEvents[installationPartDay{host, at.Date}] {
			first, second := event, at
			if first.Order > second.Order {
				first, second = second, first
			}
			if err := validateClock(&first, second); err != nil {
				return fmt.Errorf("%w: local times disagree with the assembly's installation event order", ErrInstallationInput)
			}
		}
	}
	return nil
}

func validateInstallationClock[K comparable](clocks map[K]UsagePoint, key K, at UsagePoint) error {
	last := clocks[key]
	if err := validateClock(&last, at); err != nil {
		return fmt.Errorf("%w: local times disagree with installation event order", ErrInstallationInput)
	}
	clocks[key] = last
	return nil
}

func validateInstallation(installed Installation, today string) error {
	if installed.ID == uuid.Nil || installed.PartID == uuid.Nil || installed.HostID == uuid.Nil || installed.Revision < 1 {
		return fmt.Errorf("%w: an installation requires a part, host, identity and revision", ErrInstallationInput)
	}
	if installed.PartID == installed.HostID {
		return fmt.Errorf("%w: a part cannot be installed on itself", ErrInstallationInput)
	}
	if err := installed.Start.Validate(today); err != nil {
		return err
	}
	for _, readings := range []map[uuid.UUID]uuid.UUID{installed.StartReadings, installed.EndReadings} {
		for meter, reading := range readings {
			if meter == uuid.Nil || reading == uuid.Nil {
				return fmt.Errorf("%w: reading evidence requires a meter and observation", ErrInstallationInput)
			}
		}
	}
	if installed.End == nil {
		if len(installed.EndReadings) > 0 {
			return fmt.Errorf("%w: an open installation cannot have a removal reading", ErrInstallationInput)
		}
		return nil
	}
	if err := installed.End.Validate(today); err != nil {
		return err
	}
	if CompareUsagePoints(installed.Start, *installed.End) >= 0 {
		return fmt.Errorf("%w: removal must follow the fit or first observation", ErrInstallationInput)
	}
	last := installed.Start
	return validateClock(&last, *installed.End)
}

func compareInstallationBoundaries(a, b installationBoundary) int {
	if order := CompareUsagePoints(a.at, b.at); order != 0 {
		return order
	}
	if a.opening != b.opening {
		if a.opening {
			return 1
		}
		return -1
	}
	return slices.Compare(a.installation.ID[:], b.installation.ID[:])
}

type InstallationActionKind string

const (
	FitPart      InstallationActionKind = "fit"
	RemovePart   InstallationActionKind = "remove"
	TransferPart InstallationActionKind = "transfer"
	CorrectFit   InstallationActionKind = "correct"
)

type InstallationAction struct {
	Kind             InstallationActionKind
	PartID           uuid.UUID
	InstallationID   uuid.UUID
	ExpectedRevision int
	NewID            uuid.UUID
	HostID           uuid.UUID
	PositionID       uuid.UUID
	At               UsagePoint
	End              *UsagePoint
	RemovalReadings  map[uuid.UUID]uuid.UUID
	FitReadings      map[uuid.UUID]uuid.UUID
	Observed         bool
}

// InstallationRevision holds the before and after state of a command. A nil
// Before identifies a new installation that can be voided by undo.
type InstallationRevision struct {
	Before *Installation
	After  Installation
}

// PlanInstallationBatch validates the complete replacement or swap together.
// An installation can be edited once in the batch. A historical fit may carry
// both boundaries and can be added even when a later installation is recorded.
func PlanInstallationBatch(timeline []Installation, actions []InstallationAction, today string) ([]InstallationRevision, error) {
	if len(actions) == 0 {
		return nil, fmt.Errorf("%w: enter at least one installation change", ErrInstallationInput)
	}
	changes := make([]InstallationRevision, 0, len(actions))
	for _, action := range actions {
		planned, err := planInstallationAction(timeline, action)
		if err != nil {
			return nil, err
		}
		changes = append(changes, planned...)
	}
	return validateInstallationChanges(timeline, changes, today)
}

func planInstallationAction(timeline []Installation, action InstallationAction) ([]InstallationRevision, error) {
	var changes []InstallationRevision
	switch action.Kind {
	case FitPart:
		if action.InstallationID != uuid.Nil || action.ExpectedRevision != 0 {
			return nil, fmt.Errorf("%w: a fit has no installation to close", ErrInstallationInput)
		}
	case RemovePart, TransferPart, CorrectFit:
		current, ok := findInstallation(timeline, action.InstallationID)
		if !ok || current.Voided || current.PartID != action.PartID || current.Revision != action.ExpectedRevision {
			return nil, fmt.Errorf("%w: reload the installation before editing it", ErrInstallationConflict)
		}
		if action.Kind == CorrectFit {
			if action.NewID != uuid.Nil || (action.HostID != uuid.Nil && action.HostID != current.HostID) {
				return nil, fmt.Errorf("%w: a correction must keep the same installation and host", ErrInstallationInput)
			}
			corrected := current
			corrected.Start, corrected.End, corrected.PositionID = action.At, action.End, action.PositionID
			corrected.StartReadings, corrected.EndReadings = action.FitReadings, action.RemovalReadings
			corrected.Observed = action.Observed
			corrected.Revision++
			return []InstallationRevision{{Before: &current, After: corrected}}, nil
		}
		if current.End != nil {
			return nil, fmt.Errorf("%w: reload the current installation before closing it", ErrInstallationConflict)
		}
		if action.End != nil || action.Observed {
			return nil, fmt.Errorf("%w: give one event point for a removal or transfer", ErrInstallationInput)
		}
		closed := current
		closed.End = &action.At
		closed.EndReadings = action.RemovalReadings
		closed.Revision++
		changes = append(changes, InstallationRevision{Before: &current, After: closed})
		if action.Kind == TransferPart && action.HostID == current.HostID && action.PositionID == current.PositionID {
			return nil, fmt.Errorf("%w: a transfer requires a different host or position", ErrInstallationInput)
		}
	default:
		return nil, fmt.Errorf("%w: choose fit, remove or transfer", ErrInstallationInput)
	}
	if action.Kind != RemovePart {
		fitted := Installation{
			ID: action.NewID, PartID: action.PartID, HostID: action.HostID, PositionID: action.PositionID,
			Start: action.At, End: action.End, StartReadings: action.FitReadings, Observed: action.Observed, Revision: 1,
		}
		if action.Kind == FitPart {
			fitted.EndReadings = action.RemovalReadings
		}
		changes = append(changes, InstallationRevision{After: fitted})
	} else if action.NewID != uuid.Nil || action.HostID != uuid.Nil || action.PositionID != uuid.Nil || len(action.FitReadings) != 0 {
		return nil, fmt.Errorf("%w: a removal has no destination installation", ErrInstallationInput)
	}
	return changes, nil
}

// PlanInstallationUndo reverses the original action as one change. It preserves
// the mistaken fit in history and checks any subsequent use of its part or slot.
func PlanInstallationUndo(timeline []Installation, original []InstallationRevision, today string) ([]InstallationRevision, error) {
	if len(original) == 0 {
		return nil, fmt.Errorf("%w: select an installation action to undo", ErrInstallationInput)
	}
	changes := make([]InstallationRevision, 0, len(original))
	for _, change := range original {
		current, ok := findInstallation(timeline, change.After.ID)
		if !ok || !sameInstallationState(current, change.After) || current.Voided {
			return nil, fmt.Errorf("%w: the action was already corrected or has dependent changes", ErrInstallationConflict)
		}
		reversed := current
		if change.Before == nil {
			reversed.Voided = true
		} else {
			reversed = *change.Before
		}
		reversed.Revision = current.Revision + 1
		changes = append(changes, InstallationRevision{Before: &current, After: reversed})
	}
	return validateInstallationChanges(timeline, changes, today)
}

// Compare the recorded relationship and evidence across revisions.
func sameInstallationState(a, b Installation) bool {
	return a.ID == b.ID && a.PartID == b.PartID && a.HostID == b.HostID && a.PositionID == b.PositionID &&
		a.Start == b.Start && (a.End == nil && b.End == nil || a.End != nil && b.End != nil && *a.End == *b.End) &&
		a.Observed == b.Observed && a.Voided == b.Voided && maps.Equal(a.StartReadings, b.StartReadings) && maps.Equal(a.EndReadings, b.EndReadings)
}

func findInstallation(timeline []Installation, id uuid.UUID) (Installation, bool) {
	index := slices.IndexFunc(timeline, func(installed Installation) bool { return installed.ID == id })
	if index < 0 {
		return Installation{}, false
	}
	return timeline[index], true
}

func validateInstallationChanges(timeline []Installation, changes []InstallationRevision, today string) ([]InstallationRevision, error) {
	updated := slices.Clone(timeline)
	edited := make(map[uuid.UUID]bool, len(changes))
	for _, change := range changes {
		if edited[change.After.ID] {
			return nil, fmt.Errorf("%w: an installation can only change once in the same batch", ErrInstallationInput)
		}
		edited[change.After.ID] = true
		if change.Before == nil {
			updated = append(updated, change.After)
			continue
		}
		index := slices.IndexFunc(updated, func(installed Installation) bool { return installed.ID == change.Before.ID })
		updated[index] = change.After
	}
	if err := ValidateInstallations(updated, today); err != nil {
		return nil, err
	}
	return changes, nil
}
