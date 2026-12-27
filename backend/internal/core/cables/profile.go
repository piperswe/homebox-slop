package cables

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	Unknown = "unknown"
	Spool   = "bulk_wire_spool"
)

var ErrInvalid = errors.New("invalid cable profile")

type Profile struct {
	Kind              string          `json:"kind"`
	LengthMM          *int64          `json:"lengthMm"          extensions:"x-nullable"`
	LengthEvidence    string          `json:"lengthEvidence"`
	Colors            string          `json:"colors"`
	Construction      string          `json:"construction"`
	Shielding         string          `json:"shielding"`
	Jacket            string          `json:"jacket"`
	EnvironmentRating string          `json:"environmentRating"`
	Reserved          bool            `json:"reserved"`
	Endpoints         []Endpoint      `json:"endpoints"`
	Configurations    []Configuration `json:"configurations"`
	Paths             []Path          `json:"paths"`
}

type Endpoint struct {
	ID          uuid.UUID  `json:"id"`
	Label       string     `json:"label"`
	Connector   string     `json:"connector"`
	Termination string     `json:"termination"`
	Subtype     string     `json:"subtype"`
	Role        string     `json:"role"`
	Details     string     `json:"details"`
	HostID      *uuid.UUID `json:"hostId"      extensions:"x-nullable"`
	PhotoID     *uuid.UUID `json:"photoId"     extensions:"x-nullable"`
}

type Configuration struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
	Tips  []Tip     `json:"tips"`
}

type Tip struct {
	InterfaceID uuid.UUID  `json:"interfaceId"`
	ItemID      *uuid.UUID `json:"itemId"      extensions:"x-nullable"`
	Snapshot    string     `json:"snapshot"`
}

type Path struct {
	ID              uuid.UUID  `json:"id"`
	From            uuid.UUID  `json:"from"`
	To              uuid.UUID  `json:"to"`
	Direction       string     `json:"direction"`
	Kind            string     `json:"kind"`
	Protocols       []string   `json:"protocols"`
	Mapping         string     `json:"mapping"`
	LengthMM        *int64     `json:"lengthMm"        extensions:"x-nullable"`
	ConfigurationID *uuid.UUID `json:"configurationId" extensions:"x-nullable"`
	Channels        []Channel  `json:"channels"`
	Converter       *Converter `json:"converter"       extensions:"x-nullable"`
}

type Channel struct {
	ID         *uuid.UUID `json:"id,omitempty" extensions:"x-nullable"`
	Signal     string     `json:"signal"`
	InputRole  string     `json:"inputRole"`
	OutputRole string     `json:"outputRole"`
	Mapping    string     `json:"mapping"`
}

type Converter struct {
	InputMinMV *int64 `json:"inputMinMv" extensions:"x-nullable"`
	InputMaxMV *int64 `json:"inputMaxMv" extensions:"x-nullable"`
	OutputMV   *int64 `json:"outputMv"   extensions:"x-nullable"`
	CutoffMV   *int64 `json:"cutoffMv"   extensions:"x-nullable"`
	FuseMA     *int64 `json:"fuseMa"     extensions:"x-nullable"`
	Details    string `json:"details"`
}

func bounded(values ...string) bool {
	for _, v := range values {
		if len(v) > 2048 || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return false
		}
	}
	return true
}

func ValidLength(v *int64) bool { return v == nil || *v > 0 && *v <= 1_000_000_000 }

func (p Profile) Validate(c Catalog) error {
	if !slices.Contains(c.Kinds, p.Kind) || !ValidLength(p.LengthMM) || !bounded(p.Colors, p.Construction, p.Shielding, p.Jacket, p.EnvironmentRating) {
		return ErrInvalid
	}
	if !slices.Contains([]string{Unknown, "marked", "measured", "manufacturer", "user_estimate"}, p.LengthEvidence) {
		return ErrInvalid
	}
	if p.Kind == Spool {
		if len(p.Endpoints)+len(p.Paths)+len(p.Configurations) > 0 {
			return ErrInvalid
		}
		return nil
	}
	return p.validateTopology(c)
}

func (p Profile) validateTopology(c Catalog) error {
	if len(p.Endpoints) < 2 || len(p.Endpoints) > 128 || len(p.Paths) > 256 || len(p.Configurations) > 64 {
		return ErrInvalid
	}
	ends := map[uuid.UUID]Endpoint{}
	labels := map[string]bool{}
	for _, e := range p.Endpoints {
		label := strings.TrimSpace(e.Label)
		if e.ID == uuid.Nil || ends[e.ID].ID != uuid.Nil || label == "" || labels[label] || !bounded(e.Label, e.Details, e.Subtype) {
			return ErrInvalid
		}
		if !c.HasConnector(e.Connector) || !slices.Contains(c.Terminations, e.Termination) || !slices.Contains(c.Roles, e.Role) {
			return ErrInvalid
		}
		if (e.Connector == "apple.watch" || e.Connector == "wireless.qi") && e.Termination != Contactless {
			return ErrInvalid
		}
		ends[e.ID] = e
		labels[label] = true
	}
	configs := map[uuid.UUID]bool{}
	for _, config := range p.Configurations {
		if config.ID == uuid.Nil || configs[config.ID] || !config.valid(ends) {
			return ErrInvalid
		}
		configs[config.ID] = true
	}
	seen := map[uuid.UUID]bool{}
	for _, path := range p.Paths {
		if path.ID == uuid.Nil || seen[path.ID] || !path.valid(ends, configs) {
			return ErrInvalid
		}
		seen[path.ID] = true
	}
	return nil
}

func (c Configuration) valid(ends map[uuid.UUID]Endpoint) bool {
	if strings.TrimSpace(c.Label) == "" || !bounded(c.Label) || len(c.Tips) > len(ends) {
		return false
	}
	used := map[uuid.UUID]bool{}
	items := map[uuid.UUID]bool{}
	for _, tip := range c.Tips {
		if ends[tip.InterfaceID].Termination != "tip_interface" || used[tip.InterfaceID] || tip.ItemID == nil || *tip.ItemID == uuid.Nil || items[*tip.ItemID] {
			return false
		}
		used[tip.InterfaceID] = true
		items[*tip.ItemID] = true
	}
	return true
}

func (p Path) valid(ends map[uuid.UUID]Endpoint, configs map[uuid.UUID]bool) bool {
	if p.From == p.To || ends[p.From].ID == uuid.Nil || ends[p.To].ID == uuid.Nil || p.ConfigurationID != nil && !configs[*p.ConfigurationID] {
		return false
	}
	if !slices.Contains([]string{"forward", "reverse", "both", Unknown}, p.Direction) || !slices.Contains([]string{"direct", "conversion", Contactless, Unknown}, p.Kind) {
		return false
	}
	if !ValidLength(p.LengthMM) || len(p.Protocols) > 64 || !bounded(p.Protocols...) || !bounded(p.Mapping) || len(p.Channels) > 128 {
		return false
	}
	for _, ch := range p.Channels {
		if ch.Signal == "" || !bounded(ch.Signal, ch.InputRole, ch.OutputRole, ch.Mapping) {
			return false
		}
	}
	if v := p.Converter; v != nil {
		if p.Kind != "conversion" || !bounded(v.Details) || v.InputMinMV != nil && v.InputMaxMV != nil && *v.InputMinMV > *v.InputMaxMV {
			return false
		}
		for _, n := range []*int64{v.InputMinMV, v.InputMaxMV, v.OutputMV, v.CutoffMV, v.FuseMA} {
			if n != nil && (*n < 0 || *n > 1_000_000_000) {
				return false
			}
		}
	}
	return true
}
