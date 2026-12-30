package stages

import (
	"context"
	_ "embed"
	"maps"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"
)

//go:embed instructions/purchase.md
var purchaseInstructions string

func purchase() enrich.Definition {
	id := maps.Clone(text)
	id["format"] = "uuid"
	claim := object(schema{"lineId": id, "quantity": schema{"type": "number"}}, "lineId", "quantity")
	claims := array(claim)
	claims["maxItems"] = 1
	candidates := array(id)
	candidates["maxItems"] = 200
	candidates["uniqueItems"] = true
	return enrich.Definition{Stage: spec.StagePurchase, Owns: []string{"purchaseFrom", "purchaseDate", "purchasePrice", "attachment:receipt", "attachment:invoice", "attachment:order_confirmation"}, Tools: []string{"item_read", "receipt_search", "receipt_get"}, Limits: enrich.Limits{MaxTurns: 12}, Instructions: purchaseInstructions,
		Schema: encode(object(schema{"state": enum("verified", "unresolved", "not_applicable"), "reason": text, "claims": claims, "candidates": candidates}, "state", "claims", "candidates")),
		Inputs: func(_ context.Context, rc *enrich.RunContext) (enrich.Inputs, error) {
			in := rc.Item
			in.Extra = in.Text
			in.Text = "Purchase evidence"
			if err := addIdentity(&in, rc); err != nil {
				return in, err
			}
			return in, nil
		}}
}
