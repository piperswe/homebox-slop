package repo

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagecomponent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usagemeter"
)

type MountedUsageView struct {
	Measure         string                             `json:"measure"`
	Dimension       garage.Dimension                   `json:"dimension"`
	Unit            string                             `json:"unit"`
	Known           string                             `json:"known,omitempty"           extensions:"x-nullable,x-omitempty"`
	KnownNormalized string                             `json:"knownNormalized,omitempty" extensions:"x-nullable,x-omitempty"` // Exact rational amount in NormalizedUnit.
	MeasuredThrough string                             `json:"measuredThrough,omitempty" extensions:"x-nullable,x-omitempty"` // Date of the last confirmed observation used.
	NormalizedUnit  string                             `json:"normalizedUnit"`
	Prior           *ComponentPriorUsage               `json:"prior,omitempty"           extensions:"x-nullable,x-omitempty"`
	Gaps            []string                           `json:"gaps"`
	GapPeriods      []MountedUsageGapView              `json:"gapPeriods"`
	StoredPeriods   []garage.MountedUsageStoragePeriod `json:"storedPeriods"`
	Through         garage.UsagePoint                  `json:"through"`
}

type MountedUsageGapView struct {
	Start  *garage.UsagePoint `json:"start,omitempty" extensions:"x-nullable,x-omitempty"`
	End    garage.UsagePoint  `json:"end"`
	Reason string             `json:"reason"`
}

func (r *GarageRepository) ComponentUsage(ctx context.Context, gid, part uuid.UUID, dimension garage.Dimension, measure, unit string, now time.Time) (MountedUsageView, error) {
	return r.ComponentUsageWithOptions(ctx, gid, part, dimension, measure, unit, now, garage.MountedUsageOptions{})
}

func (r *GarageRepository) ComponentUsageWithOptions(ctx context.Context, gid, part uuid.UUID, dimension garage.Dimension, measure, unit string, now time.Time, options garage.MountedUsageOptions) (MountedUsageView, error) {
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return MountedUsageView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	return componentUsageInSnapshot(ctx, tx.Client(), gid, part, dimension, measure, unit, now, options)
}

func componentUsageInSnapshot(ctx context.Context, db *ent.Client, gid, part uuid.UUID, dimension garage.Dimension, measure, unit string, now time.Time, options garage.MountedUsageOptions) (MountedUsageView, error) {
	out := MountedUsageView{Dimension: dimension, Measure: measure, Unit: unit,
		Gaps: []string{}, GapPeriods: []MountedUsageGapView{}, StoredPeriods: []garage.MountedUsageStoragePeriod{}}
	if err := garage.ValidateMeterUnit(dimension, unit); err != nil {
		return out, err
	}
	out.NormalizedUnit = garage.NormalizedMeterUnit(dimension)
	if err := assertEntityInGroup(ctx, db.Entity, gid, part); err != nil {
		return out, err
	}
	g, err := db.Group.Get(ctx, gid)
	if err != nil {
		return out, err
	}
	zone, err := time.LoadLocation(g.GarageTimeZone)
	if err != nil {
		return out, err
	}
	local := now.In(zone)
	out.Through = garage.UsagePoint{Date: local.Format(time.DateOnly), Time: local.Format("15:04"), Order: 1_000_000}
	if options.From != nil {
		if err := options.From.Validate(out.Through.Date); err != nil {
			return out, err
		}
		if options.From.Date == out.Through.Date && options.From.Time > out.Through.Time {
			return out, fmt.Errorf("%w: the start of the usage window follows its cutoff", garage.ErrUsageInput)
		}
	}
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return out, err
	}
	timeline, hosts := connectedInstallationHosts(part, states)
	isWheel, options, err := wheelMountedUsageOptions(ctx, db, gid, part, hosts, dimension, options)
	if err != nil {
		return out, err
	}
	meters, meterNames, err := selectMountMeters(ctx, db, gid, hosts, dimension, measure)
	if err != nil {
		return out, err
	}
	options.Dimension = dimension
	usage := garage.CalculateMountedUsageWithOptions(part, timeline, meters, out.Through, options)
	out.Gaps = describeMountedUsageGaps(usage.Gaps)
	out.MeasuredThrough = usage.MeasuredThrough
	out.StoredPeriods = append(out.StoredPeriods, usage.StoredPeriods...)
	for _, period := range usage.GapPeriods {
		codes := describeMountedUsageGaps(period.Gap)
		if len(codes) != 0 {
			out.GapPeriods = append(out.GapPeriods, MountedUsageGapView{Start: period.Start, End: period.End, Reason: codes[0]})
		}
	}
	if usage.Known != "" {
		out.KnownNormalized = usage.Known
		out.Known, err = garage.DisplayQuantity(usage.Known, unit, dimension)
		if err != nil {
			return out, err
		}
	}
	component, err := componentQuery(db, gid).Where(garagecomponent.PartID(part)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return out, err
	}
	if component != nil {
		priorMeasure := measure
		if priorMeasure == "" && !isWheel {
			priorMeasure = commonMountMeterName(meterNames)
		}
		if priorMeasure != "" {
			out.Prior = findPriorUsage(component.Edges.PriorUsage, dimension, priorMeasure)
		}
		if out.Prior == nil && isWheel {
			out.Prior = findPriorUsage(component.Edges.PriorUsage, dimension, wheelDistanceMeasure)
		}
	}
	return out, nil
}

func commonMountMeterName(names map[uuid.UUID]string) string {
	var common string
	for _, name := range names {
		if common != "" && !strings.EqualFold(common, name) {
			return ""
		}
		if common == "" || name < common {
			common = name
		}
	}
	return common
}

func findPriorUsage(rows []*ent.GarageComponentPriorUsage, dimension garage.Dimension, measure string) *ComponentPriorUsage {
	var best *ent.GarageComponentPriorUsage
	for _, row := range rows {
		if garage.Dimension(row.Dimension) != dimension || !strings.EqualFold(row.Measure, measure) {
			continue
		}
		if row.Measure == measure {
			best = row
			break
		}
		if best == nil || row.Measure < best.Measure {
			best = row
		}
	}
	if best == nil {
		return nil
	}
	return &ComponentPriorUsage{Measure: best.Measure, Dimension: dimension, Value: best.RawValue, Unit: best.RawUnit, Complete: best.Complete}
}

func wheelMountedUsageOptions(ctx context.Context, db *ent.Client, gid, part uuid.UUID, hosts []uuid.UUID, dimension garage.Dimension, options garage.MountedUsageOptions) (bool, garage.MountedUsageOptions, error) {
	if dimension != garage.Distance {
		return false, options, nil
	}
	ids := append([]uuid.UUID{part}, hosts...)
	rows, err := wheelItems(db, gid).Where(garagewheelitem.ItemIDIn(ids...)).All(ctx)
	if err != nil || len(rows) == 0 {
		return false, options, err
	}
	passive := make(map[uuid.UUID]bool, len(options.PassiveHosts)+len(rows))
	maps.Copy(passive, options.PassiveHosts)
	isWheel := false
	for _, wheel := range rows {
		passive[wheel.ItemID] = true
		isWheel = isWheel || wheel.ItemID == part
	}
	options.PassiveHosts = passive
	return isWheel, options, nil
}

func connectedInstallationHosts(part uuid.UUID, states map[uuid.UUID]installationState) ([]garage.Installation, []uuid.UUID) {
	byPart := make(map[uuid.UUID][]garage.Installation)
	for _, state := range states {
		if !state.Voided {
			byPart[state.PartID] = append(byPart[state.PartID], state.Installation)
		}
	}
	var history []garage.Installation
	var hosts []uuid.UUID
	seen := map[uuid.UUID]bool{part: true}
	queue := []uuid.UUID{part}
	for len(queue) != 0 {
		item := queue[0]
		queue = queue[1:]
		for _, row := range byPart[item] {
			history = append(history, row)
			if !seen[row.HostID] {
				seen[row.HostID] = true
				queue = append(queue, row.HostID)
				hosts = append(hosts, row.HostID)
			}
		}
	}
	return history, hosts
}

// Without a named measure use the primary meter or the only meter for the
// dimension on each host. A named measure selects one exact meter name on each
// host so hours spent riding, engine hours and other timers remain independent.
func selectMountMeters(ctx context.Context, db *ent.Client, gid uuid.UUID, hosts []uuid.UUID, dimension garage.Dimension, measure string) (map[uuid.UUID]garage.MountMeter, map[uuid.UUID]string, error) {
	result := make(map[uuid.UUID]garage.MountMeter)
	names := make(map[uuid.UUID]string)
	if len(hosts) == 0 {
		return result, names, nil
	}
	query := db.UsageMeter.Query().Where(usagemeter.EntityIDIn(hosts...), usagemeter.DimensionEQ(usagemeter.Dimension(dimension)),
		usagemeter.HasEntityWith(entity.HasGroupWith(group.ID(gid))))
	if measure != "" {
		query.Where(usagemeter.NameEqualFold(measure))
	}
	rows, err := query.Order(ent.Desc(usagemeter.FieldIsPrimary), ent.Asc(usagemeter.FieldID)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	selected := make(map[uuid.UUID]*ent.UsageMeter)
	for _, row := range rows {
		first, exists := selected[row.EntityID]
		if !exists {
			selected[row.EntityID] = row
		} else if first == nil || !first.IsPrimary || measure != "" {
			selected[row.EntityID] = nil
		}
	}
	for host, meter := range selected {
		if meter == nil {
			continue
		}
		state, err := loadMeterHistory(ctx, db.UsageMeter.Query().Where(usagemeter.ID(meter.ID)))
		if err != nil {
			return nil, nil, err
		}
		history, err := state.replay()
		if err != nil {
			return nil, nil, err
		}
		mount, err := garage.NewMountMeter(meter.ID, state.records, history)
		if err != nil {
			return nil, nil, fmt.Errorf("mounted usage on host %s: %w", host, err)
		}
		result[host] = mount
		names[host] = meter.Name
	}
	return result, names, nil
}

func describeMountedUsageGaps(gaps garage.MountedUsageGap) []string {
	out := make([]string, 0, 6)
	for _, gap := range []struct {
		flag garage.MountedUsageGap
		code string
	}{
		{garage.MountUnknownStart, "unknown_fit_date"}, {garage.MountMissingFirstReading, "first_reading_missing"},
		{garage.MountMissingLastReading, "last_reading_missing"}, {garage.MountCounterDiscontinuity, "counter_discontinuity"},
		{garage.MountUnobservedPeriod, "unobserved_period"}, {garage.MountNoMeter, "meter_missing_or_ambiguous"},
	} {
		if gaps&gap.flag != 0 {
			out = append(out, gap.code)
		}
	}
	return out
}
