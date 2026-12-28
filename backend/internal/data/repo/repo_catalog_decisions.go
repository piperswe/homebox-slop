package repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

func catalogLiveDecisions(statuses []garage.ServicePlanProgress, decisions map[garage.ServiceOccurrenceKey]garage.ServiceOccurrenceDecision) []garage.ServiceOccurrenceDecision {
	var out []garage.ServiceOccurrenceDecision
	for _, status := range statuses {
		for _, key := range status.Skipped {
			if decision, exists := decisions[key]; exists {
				out = append(out, decision)
			}
		}
		if status.Decision != nil {
			out = append(out, *status.Decision)
		}
	}
	return out
}

func validateCatalogDecisionChoice(choice string) error {
	switch choice {
	case "", "carry", "clear":
		return nil
	default:
		return fmt.Errorf("%w: choose whether to carry or clear the existing schedule decisions", catalog.ErrInput)
	}
}

func (r *GarageRepository) reconcileCatalogDecisions(ctx context.Context, tx *ent.Tx, gid, itemID uuid.UUID, action catalogAction, previous map[garage.ServiceOccurrenceKey]garage.ServiceOccurrenceDecision, statuses []garage.ServicePlanProgress, now time.Time, apply bool) error {
	choice := action.input.DecisionChoice
	if err := validateCatalogDecisionChoice(choice); err != nil {
		return err
	}
	decisions := catalogLiveDecisions(action.status, previous)
	if len(decisions) == 0 && choice == "carry" {
		return fmt.Errorf("%w: no live decision is available to carry", catalog.ErrInput)
	}
	if len(decisions) == 0 || choice == "clear" {
		return nil
	}
	if choice == "" && !apply {
		return nil
	}
	if choice != "carry" {
		return fmt.Errorf("%w: choose whether to carry or clear the existing schedule decisions", catalog.ErrInput)
	}
	if len(statuses) != 1 {
		return fmt.Errorf("%w: the updated occurrence cannot carry its decision", catalog.ErrInput)
	}
	first := statuses[0]
	for _, decision := range decisions {
		key := decision.Occurrence
		if key.AnchorID == key.RevisionID {
			key.AnchorID = first.Occurrence.RevisionID
		}
		key.RevisionID = first.Occurrence.RevisionID
		decision.Occurrence = key
		if _, err := r.ApplyScheduleDecision(ctx, tx, gid, itemID, ScheduleDecisionUpdate{ServiceOccurrenceDecision: decision}, now); err != nil {
			if errors.Is(err, garage.ErrServiceInterval) || errors.Is(err, ErrServiceRevision) {
				return fmt.Errorf("%w: the updated occurrence cannot carry this decision; review it before clearing", catalog.ErrInput)
			}
			return err
		}
	}
	return nil
}
