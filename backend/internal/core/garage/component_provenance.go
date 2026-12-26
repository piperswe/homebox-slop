package garage

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type ComponentOrigin string

const (
	OriginUnknown     ComponentOrigin = "unknown"
	OriginFactory     ComponentOrigin = "factory"
	OriginReplacement ComponentOrigin = "replacement"
)

// ComponentProvenance describes the physical component independently of any
// current or former installation. A factory part stays factory equipment when
// refitted or moved, with the original host retained separately.
type ComponentProvenance struct {
	Origin         ComponentOrigin
	OriginalHostID uuid.UUID
	Source         string
	Confidence     string
}

func (p ComponentProvenance) Validate(partID uuid.UUID) error {
	if partID == uuid.Nil || p.OriginalHostID == partID {
		return fmt.Errorf("%w: select a physical part and a different original host", ErrInstallationInput)
	}
	switch p.Origin {
	case OriginUnknown, OriginFactory, OriginReplacement:
	default:
		return fmt.Errorf("%w: select the part's origin", ErrInstallationInput)
	}
	if p.Origin != OriginFactory && p.OriginalHostID != uuid.Nil {
		return fmt.Errorf("%w: only factory equipment can reference an original host", ErrInstallationInput)
	}
	switch p.Confidence {
	case "confirmed", "reported":
		if strings.TrimSpace(p.Source) == "" {
			return fmt.Errorf("%w: include the source for a confirmed or reported origin", ErrInstallationInput)
		}
	case "unknown":
	default:
		return fmt.Errorf("%w: select the confidence in the recorded origin", ErrInstallationInput)
	}
	if len(p.Source) > 1000 || strings.ContainsRune(p.Source, 0) {
		return fmt.Errorf("%w: enter an origin source up to 1000 bytes", ErrInstallationInput)
	}
	return nil
}

type CompatibilityState string

const (
	FitUnknown      CompatibilityState = "unknown"
	FitCompatible   CompatibilityState = "compatible"
	FitIncompatible CompatibilityState = "incompatible"
	FitConditional  CompatibilityState = "conditional"
)

// CompatibilityEvidence applies to the particular part and destination slot.
// Using one part successfully does not imply reverse or transitive fitment.
type CompatibilityEvidence struct {
	PartID, HostID, PositionID uuid.UUID
	AdapterID                  uuid.UUID
	State                      CompatibilityState
	Source                     string
	Reference                  string
	Constraints                string
}

func (e CompatibilityEvidence) Validate() error {
	if e.PartID == uuid.Nil || e.HostID == uuid.Nil || e.PositionID == uuid.Nil || e.PartID == e.HostID ||
		e.AdapterID == e.PartID || e.AdapterID == e.HostID {
		return fmt.Errorf("%w: choose separate part and host identities and a destination position", ErrInstallationInput)
	}
	switch e.State {
	case FitUnknown, FitCompatible, FitIncompatible, FitConditional:
	default:
		return fmt.Errorf("%w: select a compatibility outcome", ErrInstallationInput)
	}
	if e.Source != "owner" && e.Source != "published" {
		return fmt.Errorf("%w: choose owner observation or published source", ErrInstallationInput)
	}
	if e.Source == "published" && strings.TrimSpace(e.Reference) == "" {
		return fmt.Errorf("%w: provide a reference for published evidence", ErrInstallationInput)
	}
	if e.State == FitConditional && e.AdapterID == uuid.Nil && strings.TrimSpace(e.Constraints) == "" {
		return fmt.Errorf("%w: add an adapter or describe the conditions for the fit", ErrInstallationInput)
	}
	for _, text := range []string{e.Reference, e.Constraints} {
		if len(text) > 1000 || strings.ContainsRune(text, 0) {
			return fmt.Errorf("%w: limit compatibility references and constraints to 1000 bytes", ErrInstallationInput)
		}
	}
	return nil
}
