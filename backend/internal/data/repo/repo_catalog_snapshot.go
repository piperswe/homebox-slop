package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

const (
	catalogVehicleReview   = "catalog_vehicle_needs_review"
	catalogComponentReview = "catalog_component_needs_confirmation"
	catalogDutyReview      = "catalog_duty_needs_review"
)

func planCatalogDuty(severe bool) string {
	if severe {
		return catalog.Severe
	}
	return catalog.Normal
}

func catalogSource(row *ent.ScheduleRuleRevision) *ent.ScheduleCatalogSource {
	if row == nil || len(row.Edges.CatalogSources) == 0 {
		return nil
	}
	return row.Edges.CatalogSources[0]
}

func withCatalogSource(q *ent.ScheduleCatalogSourceQuery) {
	q.WithObservation(func(q *ent.CatalogComponentObservationQuery) { q.WithRole() })
}

func sourceSnapshot(row *ent.ScheduleCatalogSource) (*catalog.Snapshot, error) {
	if row == nil {
		return nil, nil
	}
	var snapshot catalog.Snapshot
	if len(row.Snapshot) > 32_768 {
		return nil, catalog.ErrInput
	}
	if err := catalog.Decode([]byte(row.Snapshot), &snapshot); err != nil {
		return nil, err
	}
	if catalog.Digest(snapshot) != row.Digest {
		return nil, fmt.Errorf("%w: source snapshot digest mismatch", catalog.ErrInput)
	}
	if err := snapshot.Validate(); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func catalogSourceRecord(snapshot catalog.Snapshot, observation *ent.CatalogComponentObservation) (*ent.ScheduleCatalogSource, error) {
	if err := snapshot.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	if len(raw) > 32_768 {
		return nil, fmt.Errorf("%w: source snapshot is too large", catalog.ErrInput)
	}
	row := &ent.ScheduleCatalogSource{Snapshot: string(raw), Digest: catalog.Digest(snapshot)}
	if observation != nil {
		row.ObservationID = &observation.ID
		row.Edges.Observation = observation
	}
	return row, nil
}

func insertCatalogSource(ctx context.Context, tx *ent.Tx, revisionID uuid.UUID, source *ent.ScheduleCatalogSource, now time.Time) error {
	if source == nil {
		return nil
	}
	return tx.ScheduleCatalogSource.Create().SetScheduleRevisionID(revisionID).SetNillableObservationID(source.ObservationID).
		SetSnapshot(source.Snapshot).SetDigest(source.Digest).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
}

func (d catalogStatusData) reviewReason(item *ent.Entity, plan *ent.SchedulePlan, source *ent.ScheduleCatalogSource, snapshot *catalog.Snapshot) string {
	if snapshot == nil {
		return ""
	}
	if plan.Basis != string(garage.ServicePlanManufacturer) || (snapshot.Rule.Applies.Duty != "" && snapshot.Rule.Applies.Duty != planCatalogDuty(plan.SevereDuty)) {
		return catalogDutyReview
	}
	current := catalogVehicle(item, d.profile)
	if missing, fits := snapshot.Rule.Applies.Match(current, snapshot.Answers, planCatalogDuty(plan.SevereDuty)); !fits || len(missing) > 0 ||
		current.Year != snapshot.Vehicle.Year || current.Market != snapshot.Vehicle.Market ||
		!sameCatalogProfile(current.Profile, snapshot.Vehicle.Profile) {
		return catalogVehicleReview
	}
	if component := snapshot.Rule.Applies.Component; component != nil {
		adopted := source.Edges.Observation
		if adopted == nil {
			return catalogComponentReview
		}
		live := d.observed[adopted.RoleID]
		if live == nil || !d.observationView(live).Current ||
			!component.Matches(live.Make, live.Model, live.Edges.Role.Component, live.Edges.Role.Position) {
			return catalogComponentReview
		}
	}
	return ""
}

func sameCatalogProfile(current, adopted map[string]string) bool {
	for key, value := range adopted {
		if value != "" && !catalog.EqualLabel(value, current[key]) {
			return false
		}
	}
	for key, value := range current {
		if value != "" && !catalog.EqualLabel(value, adopted[key]) {
			return false
		}
	}
	return true
}

func checkCatalogSchedule(ctx context.Context, db *ent.Client, gid uuid.UUID, item *ent.Entity, plan *ent.SchedulePlan, source *ent.ScheduleCatalogSource, def ScheduleRuleDefinition) error {
	if source == nil {
		return nil
	}
	snapshot, err := sourceSnapshot(source)
	if err != nil {
		return err
	}
	if def.Target.Operation != snapshot.Rule.Operation || def.Target.Effect != snapshot.Rule.Effect || def.OperationRevision != snapshot.Rule.OperationRevision || def.Mode != snapshot.Rule.Mode {
		return fmt.Errorf("%w: keep the adopted operation and mode or create a separate manual rule", catalog.ErrInput)
	}
	if condition := snapshot.Rule.Condition; condition != nil &&
		(def.ConditionSignal != condition.Signal || def.ConditionCompare != condition.Comparison) {
		return fmt.Errorf("%w: keep the adopted condition signal and comparison", catalog.ErrInput)
	}
	data, err := loadCatalogStatus(ctx, db, gid, item.ID)
	if err != nil {
		return err
	}
	if reason := data.reviewReason(item, plan, source, snapshot); reason != "" {
		return fmt.Errorf("%w: %s", catalog.ErrInput, reason)
	}
	return nil
}

func preserveCatalogSource(def *ScheduleRuleDefinition, snapshot *catalog.Snapshot, previous *ent.ScheduleRuleRevision) {
	first := snapshot.Rule.Sources[0]
	def.SourceName = first.Publisher
	def.SourceReference = first.Document + " · " + first.Locator
	if len(def.SourceReference) > 500 {
		def.SourceReference = first.Locator
	}
	if previous == nil {
		return
	}
	for i := range def.Limits {
		current := &def.Limits[i]
		current.SourceMonths, current.SourceDays = 0, 0
		current.SourceAmount, current.SourceUnit = "", ""
		for _, limit := range snapshot.Rule.Limits {
			if limit.Variant == current.Variant {
				current.SourceMonths, current.SourceDays, _ = limit.CalendarInterval()
				if usage, ok := limit.SelectUsage(current.Unit); ok {
					current.SourceAmount, current.SourceUnit = usage.Amount, usage.Unit
				}
			}
		}
		for _, limit := range previous.Edges.Limits {
			if limit.Variant == current.Variant {
				current.SourceMonths, current.SourceDays = limit.SourceMonths, limit.SourceDays
				current.SourceAmount, current.SourceUnit = limit.SourceAmount, limit.SourceUnit
				break
			}
		}
	}
}
