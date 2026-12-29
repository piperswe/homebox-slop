package repo

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationaction"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garagewheelitem"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

type WheelPositionView struct {
	Position string                  `json:"position"`
	SetID    *uuid.UUID              `json:"setId,omitempty" extensions:"x-nullable,x-omitempty"`
	Mounted  []WheelPositionItemView `json:"mounted"`
}

type WheelPositionItemView struct {
	InstallationView
	Kind string `json:"kind"`
	Size string `json:"size"`
}

type TireSetView struct {
	WheelItemView
	Mount *InstallationView `json:"mount,omitempty" extensions:"x-nullable,x-omitempty"`
}

type TireSetsPage struct {
	GroupID     uuid.UUID           `json:"groupId"`
	Today       string              `json:"today"`
	CanWrite    bool                `json:"canWrite"`
	Layout      string              `json:"layout"`
	Positions   []WheelPositionView `json:"positions"`
	TireSets    []TireSetView       `json:"tireSets"`
	MountedSets []TireSetView       `json:"mountedSets"`
	NextCursor  *uuid.UUID          `json:"nextCursor,omitempty" extensions:"x-nullable,x-omitempty"`
}

// TireSets lists available sets and mounted wheel positions at the given event or today.
func (r *GarageRepository) TireSets(ctx context.Context, gid, item, cursor uuid.UUID, limit int, now time.Time, emergencyStop bool, point *garage.UsagePoint) (TireSetsPage, error) {
	page := TireSetsPage{GroupID: gid, Positions: []WheelPositionView{}, TireSets: []TireSetView{}, MountedSets: []TireSetView{}}
	tx, err := usageReadTx(ctx, r.db)
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	db := tx.Client()
	host, err := db.Entity.Query().Where(entity.ID(item), entity.HasGroupWith(group.ID(gid))).WithVehicleProfile().Only(ctx)
	if err != nil {
		return page, err
	}
	settings, err := db.Group.Get(ctx, gid)
	if err != nil {
		return page, err
	}
	page.Today, err = serviceDay(settings.GarageTimeZone, now)
	if err != nil {
		return page, err
	}
	at := garage.UsagePoint{Date: page.Today, Order: 1_000_000}
	if point != nil {
		if err := point.Validate(page.Today); err != nil {
			return page, err
		}
		at = *point
	}
	page.CanWrite = settings.GarageEnabled && !emergencyStop && itemLifecycle(host) == garage.Active
	states, err := readInstallationTimeline(ctx, db, gid)
	if err != nil {
		return page, err
	}
	timeline, err := loadWheelTimeline(ctx, db, gid, states)
	if err != nil {
		return page, err
	}
	hostSpec := timeline.specs[item]
	page.Layout = hostSpec.Layout
	positions := hostSpec.Positions
	if hostSpec.Kind == garage.WheelKind || hostSpec.Kind == garage.TireKind {
		positions = []string{garage.WheelNestedSlot}
	}
	if profile := host.Edges.VehicleProfile; profile != nil {
		page.Layout = profile.WheelLayout
		positions = garage.FindWheelLayout(page.Layout).Positions
	}
	visible := make(map[string][]installationState)
	covered := make(map[string]uuid.UUID)
	var mountedSetIDs []uuid.UUID
	for id, spec := range timeline.specs {
		mounted := timeline.mountAt(id, at, true)
		if spec.Kind == garage.WheelSetKind && mounted.HostID == item {
			mountedSetIDs = append(mountedSetIDs, id)
			for _, position := range spec.Positions {
				covered[position] = id
			}
			continue
		}
		if position, found := timeline.positionOf(id, item, at, true); found && slices.Contains(positions, position) &&
			(position != garage.WheelNestedSlot || mounted.HostID == item) {
			visible[position] = append(visible[position], mounted)
		}
	}
	rows, more, err := wheelSetsForPage(ctx, db, gid, item, page.Layout, cursor, limit, timeline)
	if err != nil {
		return page, err
	}
	page.NextCursor = more
	mountedRows, err := wheelViewQuery(db, gid).Where(garagewheelitem.ItemIDIn(mountedSetIDs...)).
		Order(ent.Asc(garagewheelitem.FieldID)).All(ctx)
	if err != nil {
		return page, err
	}
	allRows := append(slices.Clone(mountedRows), rows...)
	names, err := wheelMountNames(ctx, db, gid, timeline, visible, allRows, at)
	if err != nil {
		return page, err
	}
	for _, position := range positions {
		entry := WheelPositionView{Position: position, Mounted: []WheelPositionItemView{}}
		if id := covered[position]; id != uuid.Nil {
			entry.SetID = &id
		}
		for _, state := range visible[position] {
			spec := timeline.specs[state.PartID]
			entry.Mounted = append(entry.Mounted, WheelPositionItemView{
				InstallationView: namedWheelMount(state, timeline, names), Kind: spec.Kind, Size: spec.Size,
			})
		}
		slices.SortFunc(entry.Mounted, func(a, b WheelPositionItemView) int {
			return strings.Compare(a.Kind, b.Kind)
		})
		page.Positions = append(page.Positions, entry)
	}
	page.MountedSets, page.TireSets, err = buildTireSetPages(ctx, db, timeline, names, mountedRows, rows, at)
	return page, err
}

func wheelSetsForPage(ctx context.Context, db *ent.Client, gid, item uuid.UUID, layout string, cursor uuid.UUID, limit int, timeline wheelTimeline) ([]*ent.GarageWheelItem, *uuid.UUID, error) {
	if layout == "" || layout == "none" {
		return nil, nil, nil
	}
	var previous []uuid.UUID
	for id, spec := range timeline.specs {
		if spec.Kind == garage.WheelSetKind && slices.ContainsFunc(timeline.byPart[id], func(state installationState) bool { return state.HostID == item }) {
			previous = append(previous, id)
		}
	}
	query := wheelViewQuery(db, gid).Where(garagewheelitem.Kind(garage.WheelSetKind),
		garagewheelitem.Or(garagewheelitem.Layout(layout), garagewheelitem.ItemIDIn(previous...))).
		Order(ent.Asc(garagewheelitem.FieldID)).Limit(limit + 1)
	if cursor != uuid.Nil {
		query.Where(garagewheelitem.IDGT(cursor))
	}
	rows, err := query.All(ctx)
	if err != nil || len(rows) <= limit {
		return rows, nil, err
	}
	return rows[:limit], &rows[limit-1].ID, nil
}

func buildTireSetPages(ctx context.Context, db *ent.Client, timeline wheelTimeline, names map[uuid.UUID]string, mounted, candidates []*ent.GarageWheelItem, at garage.UsagePoint) ([]TireSetView, []TireSetView, error) {
	mountedViews, err := buildTireSetViews(ctx, db, timeline, names, mounted, at)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[uuid.UUID]TireSetView, len(mountedViews))
	for _, view := range mountedViews {
		byID[view.ItemID] = view
	}
	var remaining []*ent.GarageWheelItem
	for _, row := range candidates {
		if _, exists := byID[row.ItemID]; !exists {
			remaining = append(remaining, row)
		}
	}
	newViews, err := buildTireSetViews(ctx, db, timeline, names, remaining, at)
	if err != nil {
		return nil, nil, err
	}
	for _, view := range newViews {
		byID[view.ItemID] = view
	}
	views := make([]TireSetView, 0, len(candidates))
	for _, row := range candidates {
		views = append(views, byID[row.ItemID])
	}
	return mountedViews, views, nil
}

func wheelMountNames(ctx context.Context, db *ent.Client, gid uuid.UUID, timeline wheelTimeline, positions map[string][]installationState, sets []*ent.GarageWheelItem, at garage.UsagePoint) (map[uuid.UUID]string, error) {
	var ids []uuid.UUID
	for _, states := range positions {
		for _, state := range states {
			ids = append(ids, state.PartID, state.HostID)
		}
	}
	for _, set := range sets {
		if fitted := timeline.mountAt(set.ItemID, at, true); fitted.HostID != uuid.Nil {
			ids = append(ids, fitted.PartID, fitted.HostID)
		}
	}
	items, err := db.Entity.Query().Where(entity.IDIn(ids...), entity.HasGroupWith(group.ID(gid))).All(ctx)
	names := make(map[uuid.UUID]string, len(items))
	for _, item := range items {
		names[item.ID] = item.Name
	}
	return names, err
}

func namedWheelMount(state installationState, timeline wheelTimeline, names map[uuid.UUID]string) InstallationView {
	view := installationView(state)
	view.PartName, view.HostName = names[state.PartID], names[state.HostID]
	if role := timeline.role(state); role != nil {
		view.RoleName = role.Name
	}
	return view
}

func buildTireSetViews(ctx context.Context, db *ent.Client, timeline wheelTimeline, names map[uuid.UUID]string, rows []*ent.GarageWheelItem, at garage.UsagePoint) ([]TireSetView, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ItemID)
	}
	prior, err := wheelPriorUsages(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	sets := make([]TireSetView, 0, len(rows))
	for _, row := range rows {
		item, err := wheelItemView(ctx, db, row)
		if err != nil {
			return nil, err
		}
		item.StartingDistance = prior[row.ItemID]
		set := TireSetView{WheelItemView: item}
		if state := timeline.mountAt(row.ItemID, at, true); state.ID != uuid.Nil {
			mount := namedWheelMount(state, timeline, names)
			set.Mount = &mount
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// WheelFitment loads a wheel-specific action and allows older actions only on verified replay.
func (r *GarageRepository) WheelFitment(ctx context.Context, gid, id uuid.UUID, verifiedReplay bool) (WheelFitmentView, error) {
	db := r.db
	out := WheelFitmentView{Warnings: []string{}}
	action, err := db.GarageInstallationAction.Query().Where(garageinstallationaction.GroupID(gid), garageinstallationaction.ID(id)).Only(ctx)
	if err != nil {
		return out, err
	}
	if action.Kind != "change" || (action.WheelWarnings == nil && !verifiedReplay) {
		return out, &ent.NotFoundError{}
	}
	if action.WheelWarnings != nil {
		out.Warnings, err = garage.ParseWheelWarnings(*action.WheelWarnings)
		if err != nil {
			return out, err
		}
	}
	out.InstallationActionView, err = installationActionView(ctx, db, gid, id)
	return out, err
}

func (r *GarageRepository) PreviewWheelFitment(ctx context.Context, gid uuid.UUID, actor string, in WheelFitmentInput, now time.Time) (WheelFitmentView, error) {
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return WheelFitmentView{}, err
	}
	defer func() { _ = tx.Rollback() }()
	settings, err := tx.Group.Get(ctx, gid)
	if err != nil {
		return WheelFitmentView{}, err
	}
	if !settings.GarageEnabled {
		return WheelFitmentView{}, ErrGarageDisabled
	}
	command, warnings, err := r.prepareWheelFitmentCommand(ctx, tx, gid, in, now)
	if err != nil {
		return WheelFitmentView{}, err
	}
	view, err := previewInstallationCommand(ctx, tx, settings, actor, command, now)
	return WheelFitmentView{InstallationActionView: view, Warnings: warnings}, err
}
