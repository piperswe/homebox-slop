package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/catalogcomponentobservation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallation"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/garageinstallationrevision"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/historicalevent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/servicevisit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/vehicleprofile"
)

const catalogReplacementEffect = "component_replaced"

type CatalogObservationUpdate struct {
	ObservedOn       string      `json:"observedOn"`
	Make             string      `json:"make"`
	Model            string      `json:"model"`
	Confidence       string      `json:"confidence"`
	Evidence         string      `json:"evidence"`
	AccountedLineIDs []uuid.UUID `json:"accountedLineIds,omitempty" extensions:"x-nullable,x-omitempty"`
	AccountedLineID  *uuid.UUID  `json:"accountedLineId,omitempty"  extensions:"x-nullable,x-omitempty"`
	ExpectedRevision int         `json:"expectedRevision"`
	RequestKey       string      `json:"requestKey"`
}

type CatalogObservationView struct {
	ID               uuid.UUID                     `json:"id"`
	RoleID           uuid.UUID                     `json:"roleId"`
	Revision         int                           `json:"revision"`
	ObservedOn       string                        `json:"observedOn"`
	Make             string                        `json:"make"`
	Model            string                        `json:"model"`
	Confidence       string                        `json:"confidence"`
	Evidence         string                        `json:"evidence"`
	AccountedLineID  *uuid.UUID                    `json:"accountedLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	AccountedLineIDs []uuid.UUID                   `json:"accountedLineIds"`
	ReconfirmLineIDs []uuid.UUID                   `json:"reconfirmLineIds"`
	ReconfirmLineID  *uuid.UUID                    `json:"reconfirmLineId,omitempty" extensions:"x-nullable,x-omitempty"`
	ConfirmableLines []CatalogReplacementCandidate `json:"confirmableLines"`
	Current          bool                          `json:"current"`
}

type CatalogReplacementCandidate struct {
	LineID     uuid.UUID `json:"lineId"`
	LatestDate string    `json:"latestDate"`
}

type catalogReplacement struct {
	completion garage.ServiceCompletion
	component  string
}

type catalogStatusData struct {
	profile      *ent.VehicleProfile
	observed     map[uuid.UUID]*ent.CatalogComponentObservation
	replacements []catalogReplacement
	fitments     map[catalogFitmentRole]catalogFitmentEvent
}

type catalogFitmentRole struct {
	host, role          uuid.UUID
	component, position string
}

type catalogFitmentEvent struct {
	day        string
	recordedAt time.Time
}

// Normalize makes catalog observation input canonical for both saves and retry receipts.
func (in CatalogObservationUpdate) Normalize() CatalogObservationUpdate {
	in.Make = strings.TrimSpace(in.Make)
	in.Model = strings.TrimSpace(in.Model)
	return in
}

func observedFitmentRole(role *ent.EquipmentRole) catalogFitmentRole {
	if role.Position != "" {
		return catalogFitmentRole{host: role.EntityID, component: role.Component, position: role.Position}
	}
	return catalogFitmentRole{host: role.EntityID, role: role.ID}
}

func catalogVehicle(item *ent.Entity, profile *ent.VehicleProfile) catalog.Vehicle {
	v := catalog.Vehicle{Make: item.Manufacturer, Model: item.ModelNumber, Profile: map[string]string{}}
	if profile == nil {
		return v
	}
	v.Kind, v.Market = profile.Kind, strings.ToUpper(catalog.CanonicalMarket(profile.Market))
	if profile.ModelYear != nil {
		v.Year = *profile.ModelYear
	}
	for key, value := range map[string]string{"generation": profile.Generation, "trim": profile.Trim, "powertrain": profile.Powertrain, "drivetrain": profile.Drivetrain, "propulsion": profile.Propulsion} {
		if value = strings.TrimSpace(value); value != "" {
			v.Profile[key] = value
		}
	}
	return v
}

func loadCatalogStatus(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID) (catalogStatusData, error) {
	data := catalogStatusData{observed: map[uuid.UUID]*ent.CatalogComponentObservation{}}
	profile, err := db.VehicleProfile.Query().Where(vehicleprofile.EntityID(itemID)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return data, err
	}
	data.profile = profile
	observations, err := db.CatalogComponentObservation.Query().Where(catalogcomponentobservation.HasRoleWith(equipmentrole.EntityID(itemID)), func(sel *entsql.Selector) {
		newer := entsql.Table(catalogcomponentobservation.Table).As("newer_catalog_observation")
		sel.Where(entsql.NotExists(entsql.Select(newer.C(catalogcomponentobservation.FieldID)).From(newer).Where(entsql.And(
			entsql.ColumnsEQ(newer.C(catalogcomponentobservation.FieldRoleID), sel.C(catalogcomponentobservation.FieldRoleID)),
			entsql.ColumnsGT(newer.C(catalogcomponentobservation.FieldRevision), sel.C(catalogcomponentobservation.FieldRevision)),
		))))
	}).WithRole().WithAccountedLines().All(ctx)
	if err != nil {
		return data, err
	}
	if len(observations) == 0 {
		return data, nil
	}
	roleIDs := make([]uuid.UUID, 0, len(observations))
	for _, row := range observations {
		data.observed[row.RoleID] = row
		roleIDs = append(roleIDs, row.RoleID)
	}
	query := scheduleServiceLineScope(db, gid, itemID).Where(serviceline.EffectEQ(catalogReplacementEffect),
		serviceline.Or(serviceline.RoleIDIsNil(), serviceline.RoleIDIn(roleIDs...))).
		WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).WithHistoricalEvent()
	lines, err := boundedScheduleServiceLines(ctx, query)
	if err != nil {
		return data, err
	}
	for _, line := range lines {
		owner, replacement, err := catalogReplacementFromLine(line)
		if err != nil {
			return data, err
		}
		if owner == itemID {
			data.replacements = append(data.replacements, replacement)
		}
	}
	data.fitments, err = loadCatalogFitments(ctx, db, gid, itemID)
	return data, err
}

func loadCatalogFitments(ctx context.Context, db *ent.Client, gid, hostID uuid.UUID) (map[catalogFitmentRole]catalogFitmentEvent, error) {
	rows, err := db.GarageInstallationRevision.Query().Where(garageinstallationrevision.Current(true), garageinstallationrevision.Voided(false),
		garageinstallationrevision.RoleIDNotNil(), garageinstallationrevision.HasInstallationWith(garageinstallation.GroupID(gid), garageinstallation.HostID(hostID))).WithRole().All(ctx)
	if err != nil {
		return nil, err
	}
	events := make(map[catalogFitmentRole]catalogFitmentEvent)
	for _, revision := range rows {
		key := observedFitmentRole(revision.Edges.Role)
		day := max(revision.StartDate, revision.EndDate)
		previous := events[key]
		if day > previous.day || (day == previous.day && revision.CreatedAt.After(previous.recordedAt)) {
			events[key] = catalogFitmentEvent{day: day, recordedAt: revision.CreatedAt}
		}
	}
	return events, nil
}

func catalogReplacementFromLine(line *ent.ServiceLine) (uuid.UUID, catalogReplacement, error) {
	itemID, completion := scheduleServiceEvidence(line)
	if history := line.Edges.HistoricalEvent; history != nil && history.ReconciledVisitID != nil {
		completion.Verified = false
	}
	definition, err := decodeServiceDefinition(line.Definition)
	if err != nil {
		return uuid.Nil, catalogReplacement{}, err
	}
	return itemID, catalogReplacement{completion: completion, component: definition.Component}, nil
}

func (r catalogReplacement) covers(role *ent.EquipmentRole) bool {
	return r.component == role.Component && r.completion.Target.Effect == catalogReplacementEffect &&
		(r.completion.Target.RoleID == uuid.Nil || r.completion.Target.RoleID == role.ID)
}

func (r catalogReplacement) supportsObservation(observedOn string) bool {
	day := r.completion.At.Dates.Latest
	return r.completion.Verified && day != "" && day <= observedOn
}

func (d catalogStatusData) observationView(row *ent.CatalogComponentObservation) CatalogObservationView {
	view := CatalogObservationView{ID: row.ID, RoleID: row.RoleID, Revision: row.Revision, ObservedOn: row.ObservedOn, Make: row.Make, Model: row.Model,
		Confidence: row.Confidence, Evidence: row.Evidence, AccountedLineID: row.AccountedLineID, Current: row.Confidence == "observed" && !row.Edges.Role.Retired}
	accounted := make(map[uuid.UUID]bool)
	for _, id := range catalogAccountedLineIDs(row) {
		accounted[id] = false
	}
	view.AccountedLineIDs = sortedCatalogLineIDs(accounted)
	view.ReconfirmLineIDs = []uuid.UUID{}
	view.ConfirmableLines = []CatalogReplacementCandidate{}
	for _, replacement := range d.replacements {
		if !replacement.covers(row.Edges.Role) {
			continue
		}
		id, day := replacement.completion.ID, replacement.completion.At.Dates.Latest
		_, linked := accounted[id]
		if linked {
			accounted[id] = replacement.supportsObservation(row.ObservedOn)
		}
		if !replacement.completion.Verified {
			continue
		}
		if day == "" || day >= row.ObservedOn {
			view.Current = view.Current && accounted[id]
			if day != "" {
				view.ReconfirmLineIDs = append(view.ReconfirmLineIDs, id)
			}
		}
		if day != "" && (linked || day >= row.ObservedOn) {
			view.ConfirmableLines = append(view.ConfirmableLines, CatalogReplacementCandidate{LineID: id, LatestDate: day})
		}
	}
	for _, valid := range accounted {
		view.Current = view.Current && valid
	}
	if fitment := d.fitments[observedFitmentRole(row.Edges.Role)]; fitment.day > row.ObservedOn ||
		(fitment.day == row.ObservedOn && fitment.recordedAt.After(row.CreatedAt)) {
		view.Current = false
	}
	if view.Current {
		view.ReconfirmLineIDs = view.ReconfirmLineIDs[:0]
	}
	slices.SortFunc(view.ConfirmableLines, func(a, b CatalogReplacementCandidate) int { return compareCatalogLineIDs(a.LineID, b.LineID) })
	slices.SortFunc(view.ReconfirmLineIDs, compareCatalogLineIDs)
	if len(view.ReconfirmLineIDs) > 0 {
		view.ReconfirmLineID = &view.ReconfirmLineIDs[0]
	}
	return view
}

func catalogAccountedLineIDs(row *ent.CatalogComponentObservation) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(row.Edges.AccountedLines)+1)
	if row.AccountedLineID != nil {
		ids = append(ids, *row.AccountedLineID)
	}
	for _, link := range row.Edges.AccountedLines {
		ids = append(ids, link.LineID)
	}
	return ids
}

func compareCatalogLineIDs(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }

func sortedCatalogLineIDs(values map[uuid.UUID]bool) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, compareCatalogLineIDs)
	return ids
}

func (r *GarageRepository) SaveCatalogObservation(ctx context.Context, tx *ent.Tx, gid, itemID, roleID uuid.UUID, in CatalogObservationUpdate, now time.Time) (uuid.UUID, error) {
	if _, err := checkedScheduleItem(ctx, tx.Client(), gid, itemID); err != nil {
		return uuid.Nil, err
	}
	role, err := serviceRoles(tx.Client(), itemID).Where(equipmentrole.ID(roleID), equipmentrole.Retired(false)).Only(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	today, err := usageLocalDay(ctx, tx.Client(), gid, now)
	if err != nil {
		return uuid.Nil, err
	}
	in = in.Normalize()
	if err := validateCatalogObservation(in, today); err != nil {
		return uuid.Nil, err
	}
	last, err := tx.CatalogComponentObservation.Query().Where(catalogcomponentobservation.RoleID(roleID)).
		Order(ent.Desc(catalogcomponentobservation.FieldRevision)).First(ctx)
	revision := 0
	if err == nil {
		revision = last.Revision
		if in.ObservedOn < last.ObservedOn {
			return uuid.Nil, fmt.Errorf("%w: observations must follow the current observation date", catalog.ErrInput)
		}
	} else if !ent.IsNotFound(err) {
		return uuid.Nil, err
	}
	if err := checkServiceRevision(revision, in.ExpectedRevision); err != nil {
		return uuid.Nil, err
	}
	if err := validateCatalogReplacement(ctx, tx.Client(), gid, role, in.AccountedLineID, in.ObservedOn); err != nil {
		return uuid.Nil, err
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.AccountedLineIDs {
		if id == uuid.Nil || seen[id] {
			return uuid.Nil, fmt.Errorf("%w: choose distinct confirmed replacements", catalog.ErrInput)
		}
		seen[id] = true
		if err := validateCatalogReplacement(ctx, tx.Client(), gid, role, &id, in.ObservedOn); err != nil {
			return uuid.Nil, err
		}
	}
	row, err := tx.CatalogComponentObservation.Create().SetRoleID(roleID).SetNillableAccountedLineID(in.AccountedLineID).
		SetRevision(revision + 1).SetObservedOn(in.ObservedOn).SetMake(in.Make).SetModel(in.Model).SetConfidence(in.Confidence).SetEvidence(in.Evidence).
		SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, id := range in.AccountedLineIDs {
		if id == optionalScheduleID(in.AccountedLineID) {
			continue
		}
		if err := tx.CatalogObservationLine.Create().SetObservationID(row.ID).SetLineID(id).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return uuid.Nil, err
		}
	}
	return row.ID, nil
}

func validateCatalogObservation(in CatalogObservationUpdate, today string) error {
	day, err := time.Parse(time.DateOnly, in.ObservedOn)
	known := in.Confidence != "unknown"
	lineCount := len(in.AccountedLineIDs)
	if in.AccountedLineID != nil && !slices.Contains(in.AccountedLineIDs, *in.AccountedLineID) {
		lineCount++
	}
	if err != nil || day.Year() < 1800 || in.ObservedOn > today || !slices.Contains([]string{"observed", "reported", "unknown"}, in.Confidence) ||
		!garage.ServiceText(in.Make, 100, known) || !garage.ServiceText(in.Model, 160, known) || !garage.ServiceText(in.Evidence, 500, false) ||
		lineCount > 50 || (lineCount > 0 && in.Confidence != "observed") {
		return fmt.Errorf("%w: provide the observation date, model and confidence", catalog.ErrInput)
	}
	return nil
}

// catalogAccountedReplacement checks only ownership and the stable service effect.
// The observation remains valid archive data even if a visit is later corrected.
func catalogAccountedReplacement(ctx context.Context, db *ent.Client, gid uuid.UUID, role *ent.EquipmentRole, lineID uuid.UUID) (catalogReplacement, error) {
	line, err := db.ServiceLine.Query().Where(serviceline.ID(lineID), serviceline.Or(
		serviceline.HasVisitWith(servicevisit.GroupID(gid), servicevisit.EntityID(role.EntityID)),
		serviceline.HasHistoricalEventWith(historicalevent.GroupID(gid), historicalevent.EntityID(role.EntityID)),
	)).WithVisit(func(q *ent.ServiceVisitQuery) { q.WithEntry() }).WithHistoricalEvent().Only(ctx)
	if err != nil {
		return catalogReplacement{}, err
	}
	_, replacement, err := catalogReplacementFromLine(line)
	if err != nil {
		return catalogReplacement{}, err
	}
	if !replacement.covers(role) {
		return catalogReplacement{}, fmt.Errorf("%w: choose a replacement of this assembly", catalog.ErrInput)
	}
	return replacement, nil
}

func validateCatalogReplacement(ctx context.Context, db *ent.Client, gid uuid.UUID, role *ent.EquipmentRole, lineID *uuid.UUID, observedOn string) error {
	if lineID == nil {
		return nil
	}
	replacement, err := catalogAccountedReplacement(ctx, db, gid, role, *lineID)
	if err != nil {
		return err
	}
	if !replacement.supportsObservation(observedOn) {
		return fmt.Errorf("%w: choose a verified replacement of this assembly on or before the observation", catalog.ErrInput)
	}
	return nil
}
