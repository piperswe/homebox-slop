package ai

import (
	"fmt"
	"slices"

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
		FeatureEnrichIdentify:  {"name", "entityType", "description", maker, model, "notes", "customFields", "serials", FeaturePhotos},
		FeatureEnrichRecord:    {"name", "entityType", "description", maker, model, "customFields", "tags"},
		FeatureEnrichDocuments: identity,
		FeatureEnrichDrivers:   identity,
		FeatureEnrichPurchase:  with("receipts", "purchaseDate", "purchaseSeller", "purchasePrice"),
		FeatureEnrichWarranty:  with("purchaseDate", "purchaseSeller"),
		FeatureEnrichValue:     with("condition"),
		FeatureEnrichCable:     with("customFields"),
		FeatureEnrichGarage:    identity,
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

func (p Policy) validateProfiles(gid uuid.UUID, s Settings) error {
	ids := map[string]bool{}
	for i, profile := range s.Profiles {
		if ids[profile.ID] || !identifier.MatchString(profile.ID) || !validName(profile.Name) {
			return fmt.Errorf("profiles[%d].id: %w", i, ErrInvalid)
		}
		ids[profile.ID] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return fmt.Errorf("profiles[%d].connection: %w", i, ErrMissing)
		}
		g, err := p.grant(gid, c.Grant)
		if err != nil || !c.permits(g, profile.Model) {
			return fmt.Errorf("profiles[%d].model: %w", i, ErrPolicy)
		}
		if err := validateOptions(profile, g); err != nil {
			return fmt.Errorf("profiles[%d].options: %w", i, err)
		}
	}
	for feature, a := range s.Assignments {
		if err := p.validateAssignment(gid, s, feature, a); err != nil {
			return fmt.Errorf("assignment: %w", err)
		}
	}
	return nil
}

func validateOptions(p Profile, g Grant) error {
	if !slices.Contains(reviewedContracts()[g.Provider].operations, p.Operation) || p.Operation == opList {
		return ErrPolicy
	}
	if _, err := extensions(p, g); err != nil {
		return err
	}
	if len(p.ModelRevision) > 256 || p.Daily < 0 || p.Daily > 10000000 {
		return ErrInvalid
	}
	// Require that every submitted option is meaningful for this transport.
	clean := Profile{ID: p.ID, Name: p.Name, Connection: p.Connection, Model: p.Model, ModelRevision: p.ModelRevision, Operation: p.Operation, Daily: p.Daily, Extensions: p.Extensions}
	if err := copyOptions(&clean, p); err != nil {
		return err
	}
	if clean != p {
		return ErrInvalid
	}
	return nil
}

func copyOptions(dst *Profile, p Profile) error {
	switch p.Operation {
	case opEmbed:
		if p.BatchSize < 1 || p.BatchSize > 128 || len(p.QueryPrefix) > 1024 || len(p.QueryTask) > 128 || len(p.DocumentTask) > 128 {
			return ErrInvalid
		}
		if p.Dimensions < 1 || p.Dimensions > 16384 || p.Truncate < 0 || p.Truncate > p.Dimensions {
			return ErrInvalid
		}
		if p.Threshold < 0 || p.Threshold > 1 {
			return ErrInvalid
		}
		dst.OmitDimensions, dst.Threshold = p.OmitDimensions, p.Threshold
		dst.Dimensions, dst.BatchSize, dst.QueryPrefix = p.Dimensions, p.BatchSize, p.QueryPrefix
		dst.QueryTask, dst.DocumentTask, dst.Normalize, dst.Truncate = p.QueryTask, p.DocumentTask, p.Normalize, p.Truncate
	case opImage:
		if p.Dimensions < 1 || p.Dimensions > 16384 || p.Joint && !p.CrossModal {
			return ErrInvalid
		}
		dst.Dimensions, dst.CrossModal, dst.Joint = p.Dimensions, p.CrossModal, p.Joint
	case opRegions:
		if p.Regions < 1 || p.Regions > 8 {
			return ErrInvalid
		}
		dst.Regions = p.Regions
	case opRerank:
		if p.Candidates < 1 || p.Candidates > 100 || p.Threshold < 0 || p.Threshold > 1 {
			return ErrInvalid
		}
		dst.Candidates, dst.Threshold = p.Candidates, p.Threshold
	case opDecisions:
		if p.Daily > 1000 {
			return ErrInvalid
		}
		dst.Vision, dst.ReviewSelected = p.Vision, p.ReviewSelected
	case opChat, opResponses:
		return generationOptions(dst, p)
	default:
		return ErrInvalid
	}
	return nil
}

func generationOptions(dst *Profile, p Profile) error {
	if p.OutputLimit < 1 || p.OutputLimit > 16384 || p.Temperature != nil && (*p.Temperature < 0 || *p.Temperature > 2) {
		return ErrInvalid
	}
	if !slices.Contains([]string{"", "low", "medium", "high"}, p.Reasoning) || !slices.Contains([]string{"json_schema", "json_object"}, p.OutputMode) {
		return ErrInvalid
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
	case ModeDisabled, ModeInherited:
	case ModeDefault:
		if !enrichStage(feature) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	if a.Profile != "" || len(a.Alternatives) > 0 || len(a.Data) > 0 {
		return ErrInvalid
	}
	return nil
}

func (p Policy) validateAssignment(gid uuid.UUID, s Settings, feature string, a Assignment) error {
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
		return ErrInvalid
	}
	// Garage selects by model ID. Distinct connections must not make
	// the same submitted choice resolve to two different recipients.
	// Enrichment selects by profile, so one model may escalate to itself
	// with a different reasoning effort.
	models := map[string]bool{}
	seen := map[string]bool{}
	for _, id := range append([]string{a.Profile}, a.Alternatives...) {
		profile, ok := s.profile(id)
		if !ok || seen[id] || models[profile.Model] && !enrichFeature(feature) || !slices.Contains(r.Operations, profile.Operation) {
			return ErrInvalid
		}
		seen[id] = true
		models[profile.Model] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return ErrMissing
		}
		g, err := p.grant(gid, c.Grant)
		if err != nil || !slices.Contains(g.Features, feature) {
			return ErrPolicy
		}
		for _, field := range a.Data {
			if !slices.Contains(g.Data, field) || !slices.Contains(r.Data, field) {
				return ErrPolicy
			}
		}
	}
	return nil
}
