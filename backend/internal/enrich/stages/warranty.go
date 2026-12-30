package stages

import (
	_ "embed"
	"slices"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

//go:embed instructions/warranty.md
var warrantyInstructions string

func warranty() enrich.Definition {
	d := fileDefinition(spec.StageWarranty, ai.FeatureEnrichWarranty, warrantyInstructions, []string{"warranty"}, enrich.SettleWarranty)
	d.Owns = append(d.Owns, "warrantyExpires", "warrantyDetails", "lifetimeWarranty")
	d.Limits.MaxTurns = 16
	d.Tools = slices.DeleteFunc(d.Tools, func(name string) bool { return name == "archive_find" })
	return d
}

func warrantySchema() schema {
	return object(schema{
		"termMonths": schema{"type": "integer", "minimum": 1},
		"lifetime":   schema{"type": "boolean"},
		"terms":      nonblank,
		"source":     object(schema{"kind": enum("retrieved"), "url": nonblank}, "kind", "url"),
	}, "lifetime", "terms", "source")
}
