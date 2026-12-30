package ai

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Settings is a self-contained revision. Secret values never enter this type.
type Settings struct {
	// Reactivate is issued only by Apply after explicit approval. Maintenance
	// jobs may never inherit it from the active revision.
	Reactivate    []string                         `json:"reactivate,omitempty"`
	Overrides     map[string]map[string]Annotation `json:"overrides,omitempty"`
	Approvals     map[string]string                `json:"approvals,omitempty"`
	Destinations  map[string]string                `json:"destinations,omitempty"`
	Spaces        map[string]Space                 `json:"spaces,omitempty"`
	Connections   []Connection                     `json:"connections"`
	Profiles      []Profile                        `json:"profiles"`
	Assignments   map[string]Assignment            `json:"assignments"`
	MonthlyMicros int64                            `json:"monthlyMicros"`
	WarningMicros int64                            `json:"warningMicros"`
}

// Connection stores only public settings. Credentials are written separately.
type Connection struct {
	ID                string           `json:"id"`
	Name              string           `json:"name"`
	Provider          string           `json:"provider"`
	Endpoint          string           `json:"endpoint"`
	Account           string           `json:"account"`
	Source            string           `json:"source"`
	Local             bool             `json:"local"`
	Prices            map[string]Price `json:"prices,omitempty"`
	Allow             []string         `json:"allow"`
	Deny              []string         `json:"deny"`
	Timeout           int              `json:"timeout"`
	Attempts          int              `json:"attempts"`
	Concurrency       int              `json:"concurrency"`
	Enabled           bool             `json:"enabled"`
	CredentialVersion int64            `json:"credentialVersion"`
}

// Profile records an exact upstream ID, independent of catalog availability.
type Profile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Connection     string   `json:"connection"`
	Model          string   `json:"model"`
	ModelRevision  string   `json:"modelRevision,omitempty"`
	Operation      string   `json:"operation"`
	OmitDimensions bool     `json:"omitDimensions,omitempty"`
	Dimensions     int      `json:"dimensions,omitempty"`
	BatchSize      int      `json:"batchSize,omitempty"`
	QueryPrefix    string   `json:"queryPrefix,omitempty"`
	QueryTask      string   `json:"queryTask,omitempty"`
	DocumentTask   string   `json:"documentTask,omitempty"`
	Normalize      bool     `json:"normalize,omitempty"`
	Truncate       int      `json:"truncate,omitempty"`
	CrossModal     bool     `json:"crossModal,omitempty"`
	Joint          bool     `json:"joint,omitempty"`
	Vision         bool     `json:"vision,omitempty"`
	ReviewSelected bool     `json:"reviewSelected,omitempty"`
	Daily          int      `json:"daily,omitempty"`
	Regions        int      `json:"regions,omitempty"`
	Candidates     int      `json:"candidates,omitempty"`
	Threshold      float64  `json:"threshold,omitempty"`
	OutputLimit    int      `json:"outputLimit,omitempty"`
	Temperature    *float64 `json:"temperature,omitempty"`
	Reasoning      string   `json:"reasoning,omitempty"`
	OutputMode     string   `json:"outputMode,omitempty"`
	// Format selects a request format the provider offers for the operation.
	Format string `json:"format,omitempty"`
}

// Assignment is disabled by default. Alternatives are explicit capture choices.
type Assignment struct {
	Mode         string   `json:"mode"`
	Profile      string   `json:"profile,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
	Data         []string `json:"data"`
}

// Assignment modes. Missing entries default to disabled after migration.
const (
	ModeDisabled = "disabled"
	ModeAssigned = "assigned"
	// ModeDefault makes an enrichment stage use the enrichment default's
	// profile, approval and evidence. It is not deployment inheritance.
	ModeDefault = "default"
)

func (s Settings) connection(id string) (Connection, bool) {
	for _, c := range s.Connections {
		if c.ID == id {
			return c, true
		}
	}
	return Connection{}, false
}

func (s Settings) profile(id string) (Profile, bool) {
	for _, p := range s.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

func validName(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && len(s) <= 256 && !strings.ContainsAny(s, "\x00\n\r")
}

func (c Connection) permits(model string) bool {
	return validName(model) && strings.TrimSpace(model) == model &&
		(len(c.Allow) == 0 || slices.Contains(c.Allow, model)) && !slices.Contains(c.Deny, model)
}

func validateConnection(c Connection, g Target) error {
	if !identifier.MatchString(c.ID) || c.CredentialVersion < 0 {
		return ErrInvalid
	}
	if !validName(c.Name) {
		return problem(ErrInvalid, "connection.name", "name")
	}
	if c.Timeout < 1 || c.Timeout > g.Timeout {
		return outside(ErrPolicy, "connection.timeout", "timeout", 1, g.Timeout)
	}
	if c.Attempts < 1 || c.Attempts > g.Attempts {
		return outside(ErrPolicy, "connection.attempts", "attempts", 1, g.Attempts)
	}
	if c.Concurrency < 1 || c.Concurrency > g.Concurrency {
		return outside(ErrPolicy, "connection.concurrency", "concurrency", 1, g.Concurrency)
	}
	if len(c.Allow) > 500 || len(c.Deny) > 500 {
		return problem(ErrInvalid, "connection.models", "allow")
	}
	for _, id := range c.Allow {
		if !c.permits(id) {
			return problem(ErrPolicy, "connection.models", "allow")
		}
	}
	for _, id := range c.Deny {
		if !validName(id) {
			return problem(ErrInvalid, "connection.models", "deny")
		}
	}
	return nil
}

func (p Options) validateConnections(gid uuid.UUID, s, prior Settings) error {
	if len(s.Connections) > 64 || len(s.Profiles) > 128 {
		return problem(ErrInvalid, "settings.too_many", "")
	}
	if s.MonthlyMicros < 0 {
		return problem(ErrInvalid, "limits.negative", "monthlyMicros")
	}
	if s.WarningMicros < 0 {
		return problem(ErrInvalid, "limits.negative", "warningMicros")
	}
	if s.MonthlyMicros > 0 && s.WarningMicros > s.MonthlyMicros {
		return problem(ErrInvalid, "limits.warning_above_cap", "warningMicros")
	}
	seen := map[string]bool{}
	for i, c := range s.Connections {
		path := fmt.Sprintf("connections[%d]", i)
		g, err := p.target(gid, c)
		if err != nil {
			return at(path, err)
		}
		if seen[c.ID] {
			return at(path, problem(ErrInvalid, "connection.id", "id"))
		}
		seen[c.ID] = true
		if err := validateConnection(c, g); err != nil {
			return at(path, err)
		}
		prev, exists := prior.connection(c.ID)
		if exists && !prev.sameDestination(c) {
			return at(path, problem(ErrConflict, "connection.destination_locked", "endpoint"))
		}
		if c.CredentialVersion != prev.CredentialVersion {
			return ErrConflict
		}
	}
	return nil
}
