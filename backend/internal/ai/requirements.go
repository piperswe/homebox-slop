package ai

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Requirement is shared by the picker and draft, publication and runtime checks.
type Requirement struct {
	Feature    string   `json:"feature"`
	Operations []string `json:"operations"`
	Required   []string `json:"required"`
	Optional   []string `json:"optional"`
	Data       []string `json:"data"`
}

// Requirements separates typed Decisions and embeddings from ordinary generation.
func Requirements() []Requirement {
	text := []string{"name", "entityType", "description", "manufacturer", "modelNumber", "notes", "customFields", "serials", "paths", "tags", "query"}
	rows := []Requirement{
		{FeatureSearch, []string{opEmbed}, []string{"query", "document"}, nil, text},
		{FeaturePhotos, []string{opImage}, []string{opImage}, []string{opCrossModal, opJoint}, append(slices.Clone(text), "photos", "crops")},
		{FeatureRegions, []string{opRegions}, []string{opRegions}, nil, []string{"photos", "name"}},
		{FeatureRerank, []string{opRerank}, []string{"scores"}, nil, text},
		{FeatureTags, []string{opDecisions}, []string{"binary"}, []string{"vision"}, []string{"name", "manufacturer", "modelNumber", "description", "paths", "photos"}},
		{FeatureReceipts, []string{opChat, opResponses}, []string{signalVision, "extraction"}, nil, []string{FeatureReceipts, "documents"}},
		{FeatureReceiptsIndex, []string{opEmbed}, []string{"query", "document"}, nil, []string{FeatureReceipts, fieldQuery}},
		{FeatureInvoice, []string{opChat, opResponses}, []string{"vision", "extraction"}, nil, []string{"documents", "photos"}},
		{FeatureOdometer, []string{opChat, opResponses}, []string{"vision", "extraction"}, nil, []string{"photos"}},
	}
	return append(rows, enrichRequirements()...)
}

// enrichRequirements is the only table of what each stage may be shown. No
// stage that can reach the web holds serial numbers, receipts or prices.
const signalVision = "vision"

func enrichRequirements() []Requirement {
	const maker, model = "manufacturer", "modelNumber"
	identity := []string{"name", maker, model}
	with := func(extra ...string) []string { return append(slices.Clone(identity), extra...) }
	stages := map[string][]string{
		FeatureEnrichIdentify:  {"name", "entityType", maker, model, "customFields", "serials", FeaturePhotos},
		FeatureEnrichRecord:    {"name", "entityType", "description", maker, model, "customFields", "tags"},
		FeatureEnrichDocuments: identity,
		FeatureEnrichDrivers:   identity,
		FeatureEnrichPurchase:  with("receipts", "purchaseDate", "purchaseSeller", "purchasePrice"),
		FeatureEnrichWarranty:  identity,
		FeatureEnrichValue:     with("condition", "quantity", "relatedItems"),
		FeatureEnrichCable:     with("customFields", "profile"),
		FeatureEnrichGarage:    with("profile"),
	}
	operations, required := []string{opChat, opResponses}, []string{"tools"}
	all := Requirement{Feature: FeatureEnrichDefault, Operations: operations, Required: required, Optional: []string{signalVision}}
	rows := make([]Requirement, 0, len(stages)+1)
	for _, f := range EnrichFeatures() {
		row := Requirement{Feature: f, Operations: operations, Required: required, Data: slices.Clone(stages[f])}
		if slices.Contains(row.Data, FeaturePhotos) {
			row.Optional = []string{signalVision}
		}
		for _, class := range row.Data {
			if !slices.Contains(all.Data, class) {
				all.Data = append(all.Data, class)
			}
		}
		rows = append(rows, row)
	}
	return append([]Requirement{all}, rows...)
}

func requirement(feature string) (Requirement, bool) {
	for _, r := range Requirements() {
		if r.Feature == feature {
			return r, true
		}
	}
	return Requirement{}, false
}

func (p Options) validateProfiles(gid uuid.UUID, s Settings) error {
	ids := map[string]bool{}
	for i, profile := range s.Profiles {
		path := fmt.Sprintf("profiles[%d]", i)
		if !identifier.MatchString(profile.ID) {
			return fmt.Errorf("%s.id: %w", path, ErrInvalid)
		}
		if ids[profile.ID] {
			return at(path, problem(ErrInvalid, "profile.id", "id"))
		}
		if !validName(profile.Name) {
			return at(path, problem(ErrInvalid, "profile.name", "name"))
		}
		ids[profile.ID] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return at(path, problem(ErrMissing, "profile.connection", "connection"))
		}
		g, err := p.target(gid, c)
		if err != nil {
			return fmt.Errorf("%s.model: %w", path, ErrPolicy)
		}
		if strings.TrimSpace(profile.Model) == "" {
			return at(path, problem(ErrPolicy, "profile.model", "model"))
		}
		if !c.permits(profile.Model) {
			return at(path, problem(ErrPolicy, "profile.model_not_allowed", "model"))
		}
		if err := validateOptions(profile, g); err != nil {
			return at(path, err)
		}
	}
	// Report in a fixed order. Map iteration would name a different
	// assignment on each attempt.
	for _, r := range Requirements() {
		a, ok := s.Assignments[r.Feature]
		if !ok {
			continue
		}
		a.Data = effectiveGrants(r.Feature, a.Data)
		if err := p.validateAssignment(gid, s, r.Feature, a); err != nil {
			return at("assignments."+r.Feature, err)
		}
	}
	for feature := range s.Assignments {
		if _, ok := requirement(feature); !ok {
			return problem(ErrInvalid, "assignment.unknown_feature", "")
		}
	}
	return nil
}

func validateOptions(p Profile, g Target) error {
	c := contracts[g.Provider]
	if !slices.Contains(c.operations, p.Operation) || p.Operation == opList || !c.supports(p) {
		return problem(ErrPolicy, "profile.operation", "operation")
	}
	if len(p.ModelRevision) > 256 {
		return problem(ErrInvalid, "profile.too_long", "modelRevision", "option", "modelRevision", "max", "256")
	}
	if p.Daily < 0 || p.Daily > 10000000 {
		return option("profile.range", "daily", 0, 10000000)
	}
	if p.Format != "" && !slices.Contains(c.formats[p.Operation], p.Format) {
		return problem(ErrInvalid, "profile.format", "format")
	}
	// This dialect has no field for a task.
	if c.dialects[variant(p.Operation, p.Format)] == dialectInput && p.QueryTask+p.DocumentTask != "" {
		return problem(ErrInvalid, "profile.unknown_option", "queryTask")
	}
	// Require that every submitted option is meaningful for this transport.
	clean := Profile{ID: p.ID, Name: p.Name, Connection: p.Connection, Model: p.Model, ModelRevision: p.ModelRevision, Operation: p.Operation, Daily: p.Daily, Format: p.Format}
	if err := copyOptions(&clean, p); err != nil {
		return err
	}
	if clean != p {
		return problem(ErrInvalid, "profile.unknown_option", "")
	}
	return nil
}

func copyOptions(dst *Profile, p Profile) error {
	switch p.Operation {
	case opEmbed:
		if p.BatchSize < 1 || p.BatchSize > 128 {
			return option("profile.range", "batchSize", 1, 128)
		}
		for _, text := range []struct {
			name  string
			value string
			limit int
		}{{"queryPrefix", p.QueryPrefix, 1024}, {"queryTask", p.QueryTask, 128}, {"documentTask", p.DocumentTask, 128}} {
			if len(text.value) > text.limit {
				return problem(ErrInvalid, "profile.too_long", text.name, "option", text.name, "max", strconv.Itoa(text.limit))
			}
		}
		if p.Dimensions < 1 || p.Dimensions > 16384 {
			return option("profile.range", "dimensions", 1, 16384)
		}
		if p.Truncate < 0 || p.Truncate > p.Dimensions {
			return option("profile.range", "truncate", 0, p.Dimensions)
		}
		if p.Threshold < 0 || p.Threshold > 1 {
			return option("profile.range", "threshold", 0, 1)
		}
		dst.OmitDimensions, dst.Threshold = p.OmitDimensions, p.Threshold
		dst.Dimensions, dst.BatchSize, dst.QueryPrefix = p.Dimensions, p.BatchSize, p.QueryPrefix
		dst.QueryTask, dst.DocumentTask, dst.Normalize, dst.Truncate = p.QueryTask, p.DocumentTask, p.Normalize, p.Truncate
	case opImage:
		if p.Dimensions < 1 || p.Dimensions > 16384 {
			return option("profile.range", "dimensions", 1, 16384)
		}
		if p.Joint && !p.CrossModal {
			return problem(ErrInvalid, "profile.joint", "joint")
		}
		dst.Dimensions, dst.CrossModal, dst.Joint = p.Dimensions, p.CrossModal, p.Joint
	case opRegions:
		if p.Regions < 1 || p.Regions > 8 {
			return option("profile.range", "regions", 1, 8)
		}
		dst.Regions = p.Regions
	case opRerank:
		if p.Candidates < 1 || p.Candidates > 100 {
			return option("profile.range", "candidates", 1, 100)
		}
		if p.Threshold < 0 || p.Threshold > 1 {
			return option("profile.range", "threshold", 0, 1)
		}
		dst.Candidates, dst.Threshold = p.Candidates, p.Threshold
	case opDecisions:
		if p.Daily > 1000 {
			return option("profile.range", "daily", 0, 1000)
		}
		dst.Vision, dst.ReviewSelected = p.Vision, p.ReviewSelected
	case opChat, opResponses:
		return generationOptions(dst, p)
	default:
		return problem(ErrInvalid, "profile.operation", "operation")
	}
	return nil
}

func generationOptions(dst *Profile, p Profile) error {
	if p.OutputLimit < 1 || p.OutputLimit > 16384 {
		return option("profile.range", "outputLimit", 1, 16384)
	}
	if p.Temperature != nil && (*p.Temperature < 0 || *p.Temperature > 2) {
		return option("profile.range", "temperature", 0, 2)
	}
	if !slices.Contains([]string{"", "low", "medium", "high"}, p.Reasoning) {
		return problem(ErrInvalid, "profile.reasoning", "reasoning")
	}
	if !slices.Contains([]string{"json_schema", "json_object"}, p.OutputMode) {
		return problem(ErrInvalid, "profile.output_mode", "outputMode")
	}
	dst.OutputLimit, dst.Temperature, dst.Reasoning, dst.OutputMode = p.OutputLimit, p.Temperature, p.Reasoning, p.OutputMode
	// Photo input for enrichment. Garage profiles accept images with or without it.
	dst.Vision = p.Vision
	return nil
}

// validateUnassigned covers the modes that store no profile. Only a stage
// may follow the enrichment default.
func validateUnassigned(feature string, a Assignment) error {
	switch a.Mode {
	case ModeDisabled:
	case ModeDefault:
		if !enrichStage(feature) {
			return problem(ErrInvalid, "assignment.mode", "mode")
		}
	default:
		return problem(ErrInvalid, "assignment.mode", "mode")
	}
	if a.Profile != "" || len(a.Alternatives) > 0 || len(a.Data) > 0 {
		return problem(ErrInvalid, "assignment.disabled_data", "mode")
	}
	return nil
}

func (p Options) validateAssignment(gid uuid.UUID, s Settings, feature string, a Assignment) error {
	r, ok := requirement(feature)
	if !ok {
		return ErrInvalid
	}
	if a.Mode != ModeAssigned {
		return validateUnassigned(feature, a)
	}
	garage := feature == FeatureInvoice || feature == FeatureOdometer
	// Enrichment has exactly one escalation profile.
	if len(a.Alternatives) > 16 || len(a.Alternatives) > 0 && !garage && !enrichFeature(feature) || len(a.Alternatives) > 1 && !garage {
		return problem(ErrInvalid, "assignment.alternatives", "alternatives")
	}
	// Garage selects by model ID. Distinct connections must not make
	// the same submitted choice resolve to two different recipients.
	// Enrichment selects by profile, so one model may escalate to itself
	// with a different reasoning effort.
	models := map[string]bool{}
	seen := map[string]bool{}
	for _, id := range append([]string{a.Profile}, a.Alternatives...) {
		profile, ok := s.profile(id)
		if !ok {
			return problem(ErrInvalid, "assignment.profile", "profile")
		}
		if seen[id] || models[profile.Model] && !enrichFeature(feature) {
			return problem(ErrInvalid, "assignment.duplicate_model", "alternatives")
		}
		if !slices.Contains(r.Operations, profile.Operation) {
			return problem(ErrInvalid, "assignment.operation", "profile")
		}
		seen[id] = true
		models[profile.Model] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return ErrMissing
		}
		g, err := p.target(gid, c)
		if err != nil || !slices.Contains(g.Features, feature) {
			return problem(ErrPolicy, "assignment.provider", "profile")
		}
		for _, field := range a.Data {
			if !slices.Contains(g.Data, field) || !slices.Contains(r.Data, field) {
				return problem(ErrPolicy, "assignment.data", "data")
			}
		}
	}
	return nil
}

// effectiveGrants leaves stored approval digests intact while retiring grants.
func effectiveGrants(feature string, data []string) []string {
	return slices.DeleteFunc(slices.Clone(data), func(class string) bool {
		switch feature {
		case FeatureEnrichWarranty:
			return class == "purchaseDate" || class == "purchaseSeller"
		case FeatureEnrichIdentify:
			return class == "description" || class == "notes"
		case FeatureEnrichDefault:
			return class == "notes"
		}
		return false
	})
}

func (s Settings) pruneRetiredGrants() {
	for f, a := range s.Assignments {
		a.Data = effectiveGrants(f, a.Data)
		s.Assignments[f] = a
	}
}
