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
	return []Requirement{
		{FeatureSearch, []string{opEmbed}, []string{"query", "document"}, nil, text},
		{FeaturePhotos, []string{opImage}, []string{opImage}, []string{opCrossModal, opJoint}, append(slices.Clone(text), "photos", "crops")},
		{FeatureRegions, []string{opRegions}, []string{opRegions}, nil, []string{"photos", "name"}},
		{FeatureRerank, []string{opRerank}, []string{"scores"}, nil, text},
		{FeatureTags, []string{opDecisions}, []string{"binary"}, []string{"vision"}, []string{"name", "manufacturer", "modelNumber", "description", "paths", "photos"}},
		{FeatureInvoice, []string{opChat, opResponses}, []string{"vision", "extraction"}, nil, []string{"documents", "photos"}},
		{FeatureOdometer, []string{opChat, opResponses}, []string{"vision", "extraction"}, nil, []string{"photos"}},
	}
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
		if ids[profile.ID] || !identifier.MatchString(profile.ID) || !validName(profile.Name) {
			return fmt.Errorf("profiles[%d].id: %w", i, ErrInvalid)
		}
		ids[profile.ID] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return fmt.Errorf("profiles[%d].connection: %w", i, ErrMissing)
		}
		g, err := p.target(gid, c)
		if err != nil || !c.permits(profile.Model) {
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

func validateOptions(p Profile, g Target) error {
	c := contracts[g.Provider]
	if !slices.Contains(c.operations, p.Operation) || p.Operation == opList || !c.supports(p) {
		return ErrPolicy
	}
	if len(p.ModelRevision) > 256 || p.Daily < 0 || p.Daily > 10000000 {
		return ErrInvalid
	}
	if p.Format != "" && !slices.Contains(c.formats[p.Operation], p.Format) {
		return ErrInvalid
	}
	// This dialect has no field for a task.
	if c.dialects[variant(p.Operation, p.Format)] == dialectInput && p.QueryTask+p.DocumentTask != "" {
		return ErrInvalid
	}
	// Require that every submitted option is meaningful for this transport.
	clean := Profile{ID: p.ID, Name: p.Name, Connection: p.Connection, Model: p.Model, ModelRevision: p.ModelRevision, Operation: p.Operation, Daily: p.Daily, Format: p.Format}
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
	return nil
}

func (p Options) validateAssignment(gid uuid.UUID, s Settings, feature string, a Assignment) error {
	r, ok := requirement(feature)
	if !ok {
		return ErrInvalid
	}
	switch a.Mode {
	case ModeDisabled:
		if a.Profile != "" || len(a.Alternatives) > 0 || len(a.Data) > 0 {
			return ErrInvalid
		}
		return nil
	case ModeAssigned:
		if len(a.Alternatives) > 16 || len(a.Alternatives) > 0 && feature != FeatureInvoice && feature != FeatureOdometer {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	// Garage selects by model ID. Distinct connections must not make
	// the same submitted choice resolve to two different recipients.
	models := map[string]bool{}
	seen := map[string]bool{}
	for _, id := range append([]string{a.Profile}, a.Alternatives...) {
		profile, ok := s.profile(id)
		if !ok || seen[id] || models[profile.Model] || !slices.Contains(r.Operations, profile.Operation) {
			return ErrInvalid
		}
		seen[id] = true
		models[profile.Model] = true
		c, ok := s.connection(profile.Connection)
		if !ok {
			return ErrMissing
		}
		g, err := p.target(gid, c)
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
