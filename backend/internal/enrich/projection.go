package enrich

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

// Projection is constructed by the runner, never passed to a stage. Caller
// contains the intersection of starting and current rights. VehicleGuard
// holds just VIN and frame so even an authorized serial cannot expose them.
type Projection struct {
	Stage        Stage
	Model        Model
	Caller       repo.EnrichInitiator
	Vehicle      bool
	VehicleGuard Guard
	Guard        Guard // full run guard, including observations from earlier runs
}

// Allows intersects the requirement row, effective binding and caller.
func (p Projection) Allows(class string) bool {
	if p.Model == nil || p.Stage == StageCable && !p.Caller.CableAccess {
		return false
	}
	if class == "serials" && (p.Caller.CredentialKind == "workload" || p.Vehicle && !p.Caller.IdentifierAccess) {
		return false
	}
	return slices.Contains(stageRequirement(p.Stage).Data, class) && p.Model.Allows(class)
}

var vehicleField = regexp.MustCompile(`(?i)\bvin\b|vehicle[ _-]*identification|frame[ _-]*(number|no|#)`)

type projectedField struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Type  string    `json:"type"`
	Value string    `json:"value"`
}

// Project builds both the prompt and the evaluated values from an allowlist.
// Never marshal EntityOut: it includes paths, related items and private data.
func Project(item repo.EntityOut, p Projection) (Inputs, error) {
	in := Inputs{Revision: item.UpdatedAt, Values: make(map[string]json.RawMessage)}
	guard := itemGuard(item)
	safe := func(s string) bool {
		return p.VehicleGuard.Check(s) == nil && guard.Check(s) == nil && p.Guard.Check(s) == nil
	}
	fields := map[string]any{}
	for class, value := range map[string]string{
		"name": item.Name, "description": item.Description, "manufacturer": item.Manufacturer,
		"modelNumber": item.ModelNumber, "notes": item.Notes,
	} {
		if p.Allows(class) && safe(value) {
			fields[class] = value
		}
	}
	if p.Allows("entityType") && item.EntityType != nil && safe(item.EntityType.Name) {
		fields["entityType"] = item.EntityType.Name
	}
	if p.Allows("serials") && p.VehicleGuard.Check(item.SerialNumber) == nil {
		fields["serialNumber"] = item.SerialNumber
	}
	p.addCollections(fields, item, safe)
	if p.Allows("purchaseSeller") && safe(item.PurchaseFrom) {
		fields["purchaseFrom"] = item.PurchaseFrom
	}
	if p.Allows("purchaseDate") {
		fields["purchaseDate"] = item.PurchaseDate
	}
	if p.Allows("purchasePrice") {
		fields["purchasePrice"] = map[string]any{"amount": item.PurchasePrice, "known": item.PurchasePrice != 0 || item.PurchasePriceKnown}
	}
	for key, v := range fields {
		raw, err := json.Marshal(v)
		if err != nil {
			return Inputs{}, err
		}
		in.Values[key] = raw
	}
	text, err := json.Marshal(in.Values)
	if err != nil {
		return Inputs{}, err
	}
	in.Text = string(text)
	if p.Stage == StageRecord && p.Allows("description") && safe(item.AIDescription) {
		in.Extra = item.AIDescription
		in.Values["aiDescription"], err = json.Marshal(item.AIDescription)
	}
	return in, err
}

func itemGuard(item repo.EntityOut) Guard { return runGuard(item, "", "") }

func runGuard(item repo.EntityOut, vin, frame string) Guard {
	var secrets []string
	for _, f := range item.Fields {
		if privateField.MatchString(f.Name) || vehicleField.MatchString(f.Name) {
			secrets = append(secrets, f.PrintableValue())
		}
	}
	return NewGuard(item.SerialNumber, item.AssetID.String(), vin, frame, secrets, nil)
}

func (p Projection) addCollections(fields map[string]any, item repo.EntityOut, safe func(string) bool) {
	if p.Allows("customFields") {
		if safe(item.ProductBarcode) {
			fields["productBarcode"] = item.ProductBarcode
		}
		for _, f := range item.Fields {
			value := f.PrintableValue()
			if privateField.MatchString(f.Name) || vehicleField.MatchString(f.Name) || !safe(f.Name) || !safe(value) {
				continue
			}
			fields["custom:"+f.ID.String()] = projectedField{f.ID, f.Name, f.Type, value}
		}
	}
	if p.Allows("tags") {
		tags := make(map[uuid.UUID]string)
		for _, tag := range item.Tags {
			if safe(tag.Name) {
				tags[tag.ID] = tag.Name
			}
		}
		fields["tags"] = tags
	}
}
