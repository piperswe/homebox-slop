package enrich

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/cables"
)

const (
	cableKind   = "cable:kind"
	cableLength = "cable:lengthMm"
	cableEnds   = "cable:endpoints"
)

func cableText(p *cables.Profile) map[string]*string {
	return map[string]*string{cableKind: &p.Kind, "cable:colors": &p.Colors, "cable:construction": &p.Construction, "cable:shielding": &p.Shielding, "cable:jacket": &p.Jacket, "cable:environmentRating": &p.EnvironmentRating}
}

func patchCable(p *cables.Profile, c Change, create bool) error {
	switch c.Field {
	case cableEnds:
		var keys []string
		if !create || json.Unmarshal(c.Value, &keys) != nil || len(keys) < 2 || len(keys) > 128 {
			return cables.ErrInvalid
		}
		catalog := cables.Registry()
		var ends []cables.Endpoint
		for i, key := range keys {
			if !catalog.HasConnector(key) || key == cables.Unknown {
				return cables.ErrInvalid
			}
			end := cables.Endpoint{ID: uuid.New(), Label: fmt.Sprintf("%d", i+1), Connector: key, Role: cables.Unknown, Termination: cables.Unknown}
			if key == "apple.watch" || key == "wireless.qi" {
				end.Termination = cables.Contactless
			}
			ends = append(ends, end)
		}
		p.Endpoints = ends
	case cableLength:
		var mm int64
		if c.Basis != brandField || p.LengthEvidence == "measured" || p.LengthEvidence == "marked" || json.Unmarshal(c.Value, &mm) != nil || !cables.ValidLength(&mm) {
			return cables.ErrInvalid
		}
		p.LengthMM = &mm
		p.LengthEvidence = brandField
	default:
		dst := cableText(p)[c.Field]
		var v string
		if dst == nil || json.Unmarshal(c.Value, &v) != nil || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
			return cables.ErrInvalid
		}
		if c.Field == cableKind && !create && (p.Kind == cables.Spool || v == cables.Spool) {
			return cables.ErrInvalid
		}
		*dst = strings.TrimSpace(v)
	}
	return nil
}
