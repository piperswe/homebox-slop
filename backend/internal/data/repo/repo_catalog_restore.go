package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulecatalogsource"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/scheduleplan"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerule"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schedulerulerevision"
)

// ValidateRestoredCatalog verifies archived provenance against the restored M4
// records. The installed catalog may have a different version or no matching rule.
func ValidateRestoredCatalog(ctx context.Context, tx *sql.Tx, dialect string, gid uuid.UUID) error {
	db := ent.NewClient(ent.Driver(entsql.NewDriver(strings.TrimSuffix(dialect, "3"), entsql.Conn{ExecQuerier: tx})))
	owner := entity.HasGroupWith(group.ID(gid))
	observations, err := db.CatalogComponentObservation.Query().Where(catalogcomponentobservation.HasRoleWith(equipmentrole.HasEntityWith(owner))).
		WithRole().WithAccountedLines().Order(ent.Asc(catalogcomponentobservation.FieldRevision)).All(ctx)
	if err != nil {
		return err
	}
	last := map[uuid.UUID]*ent.CatalogComponentObservation{}
	for _, row := range observations {
		previous := last[row.RoleID]
		if (previous == nil && row.Revision != 1) || (previous != nil && (previous.Revision+1 != row.Revision || previous.ObservedOn > row.ObservedOn)) {
			return fmt.Errorf("%w: invalid observation revision history", catalog.ErrInput)
		}
		lines := catalogAccountedLineIDs(row)
		if err := validateCatalogObservation(CatalogObservationUpdate{ObservedOn: row.ObservedOn, Make: row.Make, Model: row.Model,
			Confidence: row.Confidence, Evidence: row.Evidence, AccountedLineIDs: lines}, serviceRestoredLastDay); err != nil {
			return err
		}
		for _, id := range lines {
			if _, err := catalogAccountedReplacement(ctx, db, gid, row.Edges.Role, id); err != nil {
				return err
			}
		}
		last[row.RoleID] = row
	}
	sources, err := db.ScheduleCatalogSource.Query().Where(schedulecatalogsource.HasScheduleRevisionWith(schedulerulerevision.HasRuleWith(
		schedulerule.HasPlanWith(scheduleplan.HasEntityWith(owner))))).
		WithObservation(func(q *ent.CatalogComponentObservationQuery) { q.WithRole() }).
		WithScheduleRevision(func(q *ent.ScheduleRuleRevisionQuery) {
			q.WithRole().WithRule(func(q *ent.ScheduleRuleQuery) { q.WithPlan() })
		}).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range sources {
		snapshot, err := sourceSnapshot(row)
		if err != nil {
			return err
		}
		revision := row.Edges.ScheduleRevision
		if revision.OperationKey != snapshot.Rule.Operation || revision.OperationRevision != snapshot.Rule.OperationRevision ||
			revision.Effect != snapshot.Rule.Effect || revision.Mode != snapshot.Rule.Mode {
			return fmt.Errorf("%w: archived source operation does not match the rule revision", catalog.ErrInput)
		}
		component, observed := snapshot.Rule.Applies.Component, row.Edges.Observation
		if component == nil && observed == nil {
			continue
		}
		if component == nil || observed == nil || revision.Edges.Role == nil || observed.Confidence != "observed" ||
			observed.Edges.Role.EntityID != revision.Edges.Rule.Edges.Plan.EntityID || revision.Edges.Role.Position != observed.Edges.Role.Position ||
			!component.Matches(observed.Make, observed.Model, observed.Edges.Role.Component, observed.Edges.Role.Position) {
			return fmt.Errorf("%w: archived source component is inconsistent with its scoped observation", catalog.ErrInput)
		}
	}
	return nil
}
