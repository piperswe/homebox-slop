package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
)

type CatalogMatchInput struct {
	Answers map[string]string `json:"answers"`
	Duty    string            `json:"duty"`
}

type CatalogMatchResult struct {
	Vehicle      catalog.Vehicle          `json:"vehicle"`
	CatalogHash  string                   `json:"catalogHash"`
	Version      string                   `json:"version"`
	State        string                   `json:"state"`
	Matches      []catalog.Match          `json:"matches"`
	Observations []CatalogObservationView `json:"observations"`
}

func (r *GarageRepository) CatalogMatches(ctx context.Context, gid, itemID uuid.UUID, index *catalog.Catalog, in CatalogMatchInput) (CatalogMatchResult, error) {
	var out CatalogMatchResult
	if err := catalog.CheckAnswers(in.Answers); err != nil {
		return out, err
	}
	if in.Duty != "" && in.Duty != catalog.Normal && in.Duty != catalog.Severe {
		return out, catalog.ErrInput
	}
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	item, err := serviceItem(ctx, db, gid, itemID)
	if err != nil {
		return out, err
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return out, err
	}
	if !collection.GarageEnabled {
		return out, ErrGarageDisabled
	}
	data, err := loadCatalogStatus(ctx, db, gid, []uuid.UUID{itemID})
	if err != nil {
		return out, err
	}
	out = CatalogMatchResult{Vehicle: catalogVehicle(item, data.profiles[itemID]), CatalogHash: index.Digest(), Version: index.Version("homebox"),
		State: "unsupported", Matches: []catalog.Match{}, Observations: []CatalogObservationView{}}
	if out.Vehicle.Kind == "" || strings.TrimSpace(out.Vehicle.Make) == "" || strings.TrimSpace(out.Vehicle.Model) == "" {
		out.State = "identity_required"
		return out, nil
	}
	for _, observation := range data.observed {
		out.Observations = append(out.Observations, data.observationView(observation))
	}
	slices.SortFunc(out.Observations, func(a, b CatalogObservationView) int { return strings.Compare(a.RoleID.String(), b.RoleID.String()) })
	out.Matches = index.Match(out.Vehicle, in.Answers, in.Duty)
	for i := range out.Matches {
		match := &out.Matches[i]
		if component := match.Rule.Applies.Component; component != nil {
			fits := false
			for _, view := range out.Observations {
				role := data.observed[view.RoleID].Edges.Role
				if view.Current && component.Matches(view.Make, view.Model, role.Component, role.Position) {
					fits = true
					break
				}
			}
			if !fits {
				match.Missing = append(match.Missing, "installedComponent")
			}
		}
		if len(match.Missing) == 0 {
			out.State = "matched"
		}
	}
	if out.State != "matched" && len(out.Matches) > 0 {
		out.State = "confirmation_required"
	}
	return out, nil
}

func validateCatalogRole(ctx context.Context, db *ent.Client, itemID uuid.UUID, rule catalog.Rule, selection CatalogSelection, data catalogStatusData) (*ent.CatalogComponentObservation, error) {
	if rule.Applies.Component == nil {
		if selection.ObservationRoleID != nil {
			return nil, fmt.Errorf("%w: this rule has no fitted assembly requirement", catalog.ErrInput)
		}
		return nil, nil
	}
	if selection.RoleID == nil || selection.ObservationRoleID == nil {
		return nil, fmt.Errorf("%w: choose the task and confirmed assembly positions", catalog.ErrInput)
	}
	target, err := serviceRoles(db, itemID).Where(equipmentrole.ID(*selection.RoleID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	observation := data.observed[*selection.ObservationRoleID]
	if observation == nil || target.Retired || !data.observationView(observation).Current {
		return nil, fmt.Errorf("%w: confirm the currently fitted assembly", catalog.ErrInput)
	}
	role := observation.Edges.Role
	if target.Position != role.Position || !rule.Applies.Component.Matches(observation.Make, observation.Model, role.Component, role.Position) {
		return nil, fmt.Errorf("%w: the fitted assembly does not match the published model and position", catalog.ErrInput)
	}
	op, _ := garage.BuiltinOperation(rule.Operation)
	if target.Component != op.Component {
		return nil, fmt.Errorf("%w: choose an equipment position for %s", catalog.ErrInput, op.Component)
	}
	return observation, nil
}
