package repo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/maintenance/catalog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/equipmentrole"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/serviceline"
)

const maxCatalogSelections = 20

type CatalogSelection struct {
	Key               string                      `json:"key"`
	RuleID            *uuid.UUID                  `json:"ruleId,omitempty"            extensions:"x-nullable,x-omitempty"`
	ExpectedRevision  int                         `json:"expectedRevision"`
	RoleID            *uuid.UUID                  `json:"roleId,omitempty"            extensions:"x-nullable,x-omitempty"`
	ObservationRoleID *uuid.UUID                  `json:"observationRoleId,omitempty" extensions:"x-nullable,x-omitempty"`
	Name              string                      `json:"name,omitempty"`
	Baseline          garage.ServiceDateRange     `json:"baseline"`
	BaselinePhase     garage.ServiceIntervalPhase `json:"baselinePhase,omitempty"`
	Limits            []CatalogLimitChoice        `json:"limits"`
	DecisionChoice    string                      `json:"decisionChoice,omitempty"`
}

type CatalogLimitChoice struct {
	Variant           string     `json:"variant"`
	MeterID           *uuid.UUID `json:"meterId,omitempty"           extensions:"x-nullable,x-omitempty"`
	BaselineReadingID *uuid.UUID `json:"baselineReadingId,omitempty" extensions:"x-nullable,x-omitempty"`
	// BaselineLifetime uses the effective threshold unit shown in the preview.
	BaselineLifetime string                `json:"baselineLifetime,omitempty"`
	Override         *CatalogLimitOverride `json:"override,omitempty"         extensions:"x-nullable,x-omitempty"`
}

type CatalogLimitOverride struct {
	Months int    `json:"months"`
	Days   int    `json:"days"`
	Amount string `json:"amount,omitempty"`
	Unit   string `json:"unit,omitempty"`
}

type CatalogAdoptionInput struct {
	CatalogMatchInput
	PlanID               *uuid.UUID         `json:"planId,omitempty"       extensions:"x-nullable,x-omitempty"`
	CatalogHash          string             `json:"catalogHash"`
	ExpectedPlanRevision int                `json:"expectedPlanRevision"`
	NewPlanName          string             `json:"newPlanName,omitempty"`
	Selections           []CatalogSelection `json:"selections"`
	PreviewToken         string             `json:"previewToken,omitempty"`
	RequestKey           string             `json:"requestKey,omitempty"`
}

// ValidateSelections checks the bounded request shape before catalog or storage access.
func (in CatalogAdoptionInput) ValidateSelections() error {
	if len(in.Selections) == 0 || len(in.Selections) > maxCatalogSelections {
		return catalog.ErrInput
	}
	for _, selection := range in.Selections {
		if err := validateCatalogDecisionChoice(selection.DecisionChoice); err != nil {
			return err
		}
		if err := validateScheduleLimitVariants(selection.Limits, func(limit CatalogLimitChoice) string { return limit.Variant }); err != nil {
			return fmt.Errorf("%w: %w", catalog.ErrInput, err)
		}
	}
	return nil
}

type CatalogRuleChange struct {
	Old                 *ScheduleRuleView            `json:"old,omitempty"       extensions:"x-nullable,x-omitempty"`
	New                 ScheduleRuleView             `json:"new"`
	OldStatus           []garage.ServicePlanProgress `json:"oldStatus"`
	NewStatus           []garage.ServicePlanProgress `json:"newStatus"`
	NeedsDecisionChoice bool                         `json:"needsDecisionChoice"`
}

type CatalogAdoptionPreview struct {
	PlanID  uuid.UUID           `json:"planId"`
	Token   string              `json:"token"`
	Today   string              `json:"today"`
	Changes []CatalogRuleChange `json:"changes"`
}

type catalogAction struct {
	input    CatalogSelection
	draft    ScheduleRuleUpdate
	source   *ent.ScheduleCatalogSource
	previous *ScheduleRuleView
	status   []garage.ServicePlanProgress
}

type catalogAdoption struct {
	item       *ent.Entity
	collection *ent.Group
	plan       *ent.SchedulePlan
	today      string
	before     scheduleData
	actions    []catalogAction
	token      string
}

func (r *GarageRepository) PreviewCatalog(ctx context.Context, gid, itemID, planID uuid.UUID, index *catalog.Catalog, in CatalogAdoptionInput, now time.Time) (CatalogAdoptionPreview, error) {
	if err := in.ValidateSelections(); err != nil {
		return CatalogAdoptionPreview{}, err
	}
	ctx = withChangeSet(ctx)
	tx, err := beginStorageMutation(ctx, r.db)
	if err != nil {
		return CatalogAdoptionPreview{}, err
	}
	defer func() { _ = tx.Rollback() }()
	return r.applyCatalog(ctx, tx, gid, itemID, planID, index, in, now, false)
}

func (r *GarageRepository) AdoptCatalog(ctx context.Context, tx *ent.Tx, gid, itemID, planID uuid.UUID, index *catalog.Catalog, in CatalogAdoptionInput, now time.Time) (uuid.UUID, error) {
	if err := in.ValidateSelections(); err != nil {
		return uuid.Nil, err
	}
	out, err := r.applyCatalog(ctx, tx, gid, itemID, planID, index, in, now, true)
	return out.PlanID, err
}

func prepareCatalogAdoption(ctx context.Context, db *ent.Client, gid, itemID, planID uuid.UUID, index *catalog.Catalog, in CatalogAdoptionInput, now time.Time) (catalogAdoption, error) {
	var out catalogAdoption
	if in.CatalogHash != index.Digest() {
		return out, fmt.Errorf("%w: catalog changed; preview the current revision", ErrServiceRevision)
	}
	if in.Duty != catalog.Normal && in.Duty != catalog.Severe {
		return out, catalog.ErrInput
	}
	if err := catalog.CheckAnswers(in.Answers); err != nil {
		return out, err
	}
	item, err := checkedScheduleItem(ctx, db, gid, itemID)
	if err != nil {
		return out, err
	}
	if planID != uuid.Nil {
		out.plan, err = scopedSchedulePlan(ctx, db, gid, itemID, planID, in.ExpectedPlanRevision)
		if err != nil {
			return out, err
		}
		if out.plan.Basis != string(garage.ServicePlanManufacturer) || planCatalogDuty(out.plan.SevereDuty) != in.Duty || in.NewPlanName != "" {
			return out, fmt.Errorf("%w: choose a manufacturer plan with the same operating duty", catalog.ErrInput)
		}
	} else if in.ExpectedPlanRevision != 0 || !garage.ServiceText(strings.TrimSpace(in.NewPlanName), 200, true) {
		return out, fmt.Errorf("%w: name the new manufacturer plan", catalog.ErrInput)
	}
	collection, err := db.Group.Get(ctx, gid)
	if err != nil {
		return out, err
	}
	if !collection.GarageEnabled {
		return out, ErrGarageDisabled
	}
	today, err := usageLocalDay(ctx, db, gid, now)
	if err != nil {
		return out, err
	}
	out.item, out.collection, out.today = item, collection, today
	selectedRules := make(map[uuid.UUID]bool)
	for _, selection := range in.Selections {
		if selection.RuleID != nil {
			selectedRules[*selection.RuleID] = true
		}
	}
	out.before, err = loadScheduleDataForWheelRules(ctx, db, gid, []uuid.UUID{itemID}, today, func(revision *ent.ScheduleRuleRevision) bool {
		return selectedRules[revision.RuleID]
	})
	if err != nil {
		return out, err
	}
	if out.before.limited[itemID] {
		return out, ErrScheduleProjectionLimit
	}
	before, err := catalogDecisionSnapshot(out.before, item, collection, today, now)
	if err != nil {
		return out, err
	}
	data, err := loadCatalogStatus(ctx, db, gid, itemID)
	if err != nil {
		return out, err
	}
	out.actions, err = buildCatalogActions(ctx, db, gid, before, out.before.revisions, planID, index, in, data, catalogVehicle(item, data.profile))
	if err != nil {
		return out, err
	}
	evidence, err := loadCatalogPreviewEvidence(ctx, db, gid, itemID, out.actions, &out.before, today)
	if err != nil {
		return out, err
	}
	var scopeHashes []string
	for _, action := range out.actions {
		baselines := make([]string, len(action.draft.Limits))
		for i, limit := range action.draft.Limits {
			baselines[i] = limit.catalogBaseline
		}
		scopeHashes = append(scopeHashes, catalog.Digest(struct {
			Snapshot    string
			Observation *uuid.UUID
			Draft       ScheduleRuleUpdate
			Baselines   []string
		}{action.source.Digest, action.source.ObservationID, action.draft, baselines}))
	}
	in.PreviewToken, in.RequestKey = "", ""
	revision := 0
	if profile := data.profile; profile != nil {
		revision = profile.Revision
	}
	out.token = catalog.Digest(struct {
		GroupID, ItemID, PlanID uuid.UUID
		ProfileRevision         int
		Before                  ServiceScheduleSnapshot
		Evidence                catalogPreviewEvidence
		Input                   CatalogAdoptionInput
		SourceHashes            []string
	}{gid, itemID, planID, revision, before, evidence, in, scopeHashes})
	return out, nil
}

type catalogPreviewEvidence struct {
	Meters      map[uuid.UUID]garage.ServiceMeterHistory
	Completions map[uuid.UUID]garage.ServiceCompletion
	Conditions  []garage.ServiceConditionObservation
}

func loadCatalogPreviewEvidence(ctx context.Context, db *ent.Client, gid, itemID uuid.UUID, actions []catalogAction, data *scheduleData, today string) (catalogPreviewEvidence, error) {
	out := catalogPreviewEvidence{Completions: map[uuid.UUID]garage.ServiceCompletion{}}
	meterIDs := map[uuid.UUID]bool{}
	targets := map[garage.ServiceTarget]bool{}
	for _, action := range actions {
		targets[action.draft.Target] = true
		for _, limit := range action.draft.Limits {
			if limit.MeterID != nil {
				meterIDs[*limit.MeterID] = true
			}
		}
	}
	var err error
	out.Meters, err = loadScheduleMeters(ctx, db, gid, []uuid.UUID{itemID}, meterIDs, today)
	if err != nil {
		return out, err
	}
	// A selected task can have qualifying history before there is a saved rule.
	lines, err := boundedScheduleServiceLines(ctx, scheduleServiceLines(db, gid, itemID).Where(serviceline.Or(scheduleTargetLinePredicates(targets)...)))
	if err != nil {
		return out, err
	}
	historicalMeters, err := loadHistoricalScheduleMeters(ctx, db, lines, out.Meters)
	if err != nil {
		return out, err
	}
	for _, line := range lines {
		_, completion := scheduleEvidenceWithHistoricalUsage(line, historicalMeters, out.Meters)
		out.Completions[completion.ID] = completion
	}
	for _, condition := range data.conditions[itemID] {
		out.Conditions = append(out.Conditions, scheduleConditionEvidence(condition, scheduleConditionView(condition)))
	}
	// A condition rule proposed for the first time may already have wheel
	// evidence. Include it in consent under the same cap used by projection.
	type wheelAction struct {
		role *ent.EquipmentRole
		rule garage.ServiceConditionRule
	}
	var wheelActions []wheelAction
	wheelTargets := make(map[wheelConditionTarget]bool)
	for _, action := range actions {
		def := action.draft.ScheduleRuleDefinition
		if !usesWheelConditions(def.Mode, def.ConditionSignal, def.ConditionUnit) {
			continue
		}
		var role *ent.EquipmentRole
		if def.Target.RoleID != uuid.Nil {
			role, err = serviceRoles(db, itemID).Where(equipmentrole.ID(def.Target.RoleID)).Only(ctx)
			if err != nil {
				return out, err
			}
			if !wheelConditionRole(role) {
				continue
			}
		}
		addWheelConditionTarget(wheelTargets, role, def.Mode, def.ConditionSignal, def.ConditionUnit)
		wheelActions = append(wheelActions, wheelAction{role: role, rule: def.condition(uuid.Nil, uuid.Nil)})
	}
	if err := data.loadScheduleWheelEvidence(ctx, db, gid, itemID, today, wheelTargets); err != nil {
		return out, err
	}
	for _, action := range wheelActions {
		observations, err := data.wheels[itemID].projectCondition(itemID, action.role, action.rule)
		if err != nil {
			return out, err
		}
		out.Conditions = append(out.Conditions, observations...)
	}
	return out, nil
}

func catalogDecisionSnapshot(data scheduleData, item *ent.Entity, collection *ent.Group, today string, now time.Time) (ServiceScheduleSnapshot, error) {
	// Source titles and labels do not change the evidence that determines adoption.
	data.baselineLines = nil
	before, err := data.snapshot(item, collection, today, now, false)
	if err != nil || !slices.ContainsFunc(before.Statuses, func(status garage.ServicePlanProgress) bool { return status.ApplicabilityReview }) {
		return before, err
	}
	// Review suppresses deadlines but consent must still include live decisions.
	underlying, err := data.projectSnapshot(item, collection, today, now, false, false)
	if err != nil {
		return before, err
	}
	byRule := make(map[uuid.UUID]garage.ServicePlanProgress, len(underlying.Statuses))
	for _, status := range underlying.Statuses {
		byRule[status.RuleID] = status
	}
	for i := range before.Statuses {
		status := &before.Statuses[i]
		if status.ApplicabilityReview {
			live := byRule[status.RuleID]
			status.Decision, status.Skipped = live.Decision, live.Skipped
		}
	}
	return before, nil
}

func buildCatalogActions(ctx context.Context, db *ent.Client, gid uuid.UUID, before ServiceScheduleSnapshot, revisions map[uuid.UUID]*ent.ScheduleRuleRevision, planID uuid.UUID,
	index *catalog.Catalog, in CatalogAdoptionInput, data catalogStatusData, vehicle catalog.Vehicle) ([]catalogAction, error) {
	actions := make([]catalogAction, 0, len(in.Selections))
	seen := map[string]bool{}
	type alternativeTask struct {
		operation string
		name      string
		role      uuid.UUID
	}
	alternatives := map[alternativeTask]bool{}
	var planRules []ScheduleRuleView
	for _, plan := range before.Plans {
		if plan.ID == planID {
			planRules = plan.Rules
			break
		}
	}
	for _, selection := range in.Selections {
		rule, found := index.Rule(selection.Key)
		if !found {
			return nil, fmt.Errorf("%w: unavailable catalog rule", catalog.ErrInput)
		}
		missing, fits := rule.Applies.Match(vehicle, in.Answers, in.Duty)
		if !fits || len(missing) > 0 {
			return nil, fmt.Errorf("%w: confirm exact vehicle applicability for %s", catalog.ErrInput, selection.Key)
		}
		role := optionalScheduleID(selection.RoleID)
		id := role.String()
		alternative := alternativeTask{operation: rule.Operation, name: rule.Alternative, role: role}
		if seen[rule.Operation+id] || (rule.Alternative != "" && alternatives[alternative]) {
			return nil, fmt.Errorf("%w: choose one compatible rule per task", catalog.ErrInput)
		}
		seen[rule.Operation+id] = true
		if rule.Alternative != "" {
			alternatives[alternative] = true
		}
		observation, err := validateCatalogRole(ctx, db, before.ItemID, rule, selection, data)
		if err != nil {
			return nil, err
		}
		previous, err := previousCatalogRule(planRules, rule, selection)
		if err != nil {
			return nil, err
		}
		snapshot := catalog.Snapshot{Schema: catalog.SchemaVersion, Version: index.Version(rule.Namespace()), CatalogHash: index.Digest(), Rule: rule, Vehicle: vehicle, Answers: catalogAnswers(rule, in.Answers), Duty: in.Duty}
		source, err := catalogSourceRecord(snapshot, observation)
		if err != nil {
			return nil, err
		}
		var storedLimits []ScheduleLimitSettings
		if previous != nil {
			if revision := revisions[previous.ID]; revision != nil && revision.ID == previous.RevisionID {
				storedLimits = scheduleDefinitionFromRow(revision).Limits
			} else {
				return nil, ErrServiceRevision
			}
		}
		draft, err := catalogScheduleDraft(ctx, db, gid, before.ItemID, snapshot, selection, previous, storedLimits)
		if err != nil {
			return nil, err
		}
		action := catalogAction{input: selection, draft: draft, source: source, previous: previous, status: []garage.ServicePlanProgress{}}
		if previous != nil {
			action.status = ruleStatuses(before, previous.ID)
		}
		actions = append(actions, action)
	}
	return actions, nil
}

func previousCatalogRule(planRules []ScheduleRuleView, rule catalog.Rule, selection CatalogSelection) (*ScheduleRuleView, error) {
	var previous *ScheduleRuleView
	for i := range planRules {
		peer := &planRules[i]
		if peer.ID == optionalScheduleID(selection.RuleID) {
			previous = peer
			continue
		}
		if !peer.Retired && peer.Target.RoleID == optionalScheduleID(selection.RoleID) && peer.Target.Operation == rule.Operation {
			return nil, fmt.Errorf("%w: this plan already has an active rule for the selected task", ErrServiceRevision)
		}
		if peer.CatalogSource != nil && peer.Target.RoleID == optionalScheduleID(selection.RoleID) &&
			(peer.CatalogSource.Rule.Key == rule.Key || (!peer.Retired && peer.Target.Operation == rule.Operation && rule.Alternative != "" && peer.CatalogSource.Rule.Alternative == rule.Alternative)) {
			return nil, fmt.Errorf("%w: review the existing adopted rule", ErrServiceRevision)
		}
	}
	if selection.RuleID != nil && (previous == nil || previous.CatalogSource == nil || previous.CatalogSource.Rule.Key != rule.Key || previous.Revision != selection.ExpectedRevision) {
		return nil, fmt.Errorf("%w: select the existing adopted rule and revision", ErrServiceRevision)
	}
	if previous != nil && catalog.Digest(previous.CatalogSource.Rule) != catalog.Digest(rule) && rule.Revision <= previous.CatalogSource.Rule.Revision {
		return nil, fmt.Errorf("%w: changed source guidance requires a newer catalog rule revision", ErrServiceRevision)
	}
	return previous, nil
}

func catalogAnswers(rule catalog.Rule, answers map[string]string) map[string]string {
	out := map[string]string{}
	for key := range rule.Applies.Confirm {
		out[key] = answers[key]
	}
	return out
}

func (r *GarageRepository) applyCatalog(ctx context.Context, tx *ent.Tx, gid, itemID, planID uuid.UUID, index *catalog.Catalog, in CatalogAdoptionInput, now time.Time, apply bool) (CatalogAdoptionPreview, error) {
	out := CatalogAdoptionPreview{Changes: []CatalogRuleChange{}}
	prepared, err := prepareCatalogAdoption(ctx, tx.Client(), gid, itemID, planID, index, in, now)
	if err != nil {
		return out, err
	}
	if apply && (!catalog.ValidDigest(in.PreviewToken) || in.PreviewToken != prepared.token) {
		return out, fmt.Errorf("%w: review the current catalog changes before saving", ErrServiceRevision)
	}
	if planID == uuid.Nil {
		planID, err = createSchedulePlan(ctx, tx, gid, itemID, SchedulePlanSettings{Name: strings.TrimSpace(in.NewPlanName), Basis: garage.ServicePlanManufacturer,
			Enabled: true, SevereDuty: in.Duty == catalog.Severe}, now)
		if err != nil {
			return out, err
		}
	}
	out.PlanID, out.Token, out.Today = planID, prepared.token, prepared.today
	ids := make([]uuid.UUID, 0, len(prepared.actions))
	for _, action := range prepared.actions {
		id, err := r.saveScheduleRule(ctx, tx, gid, itemID, planID, optionalScheduleID(action.input.RuleID), action.draft, action.source, now)
		if err != nil {
			return out, err
		}
		ids = append(ids, id)
	}
	load := func() (ServiceScheduleSnapshot, error) {
		data, err := loadScheduleDataForWheelRules(ctx, tx.Client(), gid, []uuid.UUID{itemID}, prepared.today, func(revision *ent.ScheduleRuleRevision) bool {
			return slices.Contains(ids, revision.RuleID)
		})
		if err != nil {
			return ServiceScheduleSnapshot{}, err
		}
		if data.limited[itemID] {
			return ServiceScheduleSnapshot{}, ErrScheduleProjectionLimit
		}
		return data.snapshot(prepared.item, prepared.collection, prepared.today, now, false)
	}
	after, err := load()
	if err != nil {
		return out, err
	}
	for i, action := range prepared.actions {
		if err := r.reconcileCatalogDecisions(ctx, tx, gid, itemID, action, prepared.before.decisions, ruleStatuses(after, ids[i]), now, apply); err != nil {
			return out, err
		}
	}
	after, err = load()
	if err != nil {
		return out, err
	}
	for i, id := range ids {
		action := prepared.actions[i]
		for _, plan := range after.Plans {
			if ix := slices.IndexFunc(plan.Rules, func(rule ScheduleRuleView) bool { return rule.ID == id }); ix >= 0 {
				out.Changes = append(out.Changes, CatalogRuleChange{Old: action.previous, New: plan.Rules[ix], OldStatus: action.status, NewStatus: ruleStatuses(after, id),
					NeedsDecisionChoice: len(catalogLiveDecisions(action.status, prepared.before.decisions)) > 0 && action.input.DecisionChoice == ""})
				break
			}
		}
	}
	return out, nil
}

func ruleStatuses(snapshot ServiceScheduleSnapshot, id uuid.UUID) []garage.ServicePlanProgress {
	out := []garage.ServicePlanProgress{}
	for _, row := range snapshot.Statuses {
		if row.RuleID == id {
			out = append(out, row)
		}
	}
	return out
}
