// Package stages defines the enrichment stages installed at startup.
package stages

import (
	"encoding/json"

	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
)

// RegisterAll installs the implemented stages after enrich.RegisterTools.
func RegisterAll() {
	enrich.Register(identify())
	enrich.Register(record())
	enrich.Register(documents())
	enrich.Register(drivers())
	enrich.Register(purchase())
	enrich.Register(warranty())
	enrich.Register(value())
	enrich.Register(cable())
	enrich.Register(garageStage())
	enrich.Register(verify())
}

const fieldKey = "field"
const manufacturerKey = "manufacturer"
const serialNumberKey = "serialNumber"
const modelKey = "model"
const barcodeKey = "barcode"
const brandKey = "brand"
const properties = "properties"

type schema = map[string]any

var text = schema{"type": "string"}
var nonblank = schema{"type": "string", "pattern": `\S`}

func object(props schema, required ...string) schema {
	s := schema{"type": "object", "additionalProperties": false, properties: props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func array(item schema) schema { return schema{"type": "array", "items": item} }

func enum(values ...string) schema { return schema{"type": "string", "enum": values} }

func encode(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func resultSchema(identifyStage bool) json.RawMessage {
	evidence := object(schema{"kind": nonblank, fieldKey: text, "url": text, "attachmentId": text, "note": text}, "kind")
	field := schema{"type": "string", "pattern": `^(name|aiDescription|tags|custom:.+)$`}
	value := schema{"oneOf": []schema{text, array(nonblank)}}
	kinds := enum("rename", "overwrite", "new_tag")
	if identifyStage {
		field = enum(manufacturerKey, "modelNumber", serialNumberKey, "productBarcode")
		value = nonblank
		kinds = enum("packaging", "overwrite")
	}
	change := object(schema{fieldKey: field, "ref": text, "value": value, "basis": enum("observed", manufacturerKey, "inferred"), "source": evidence, "note": text}, fieldKey, "value", "basis", "source")
	ask := object(schema{"kind": kinds, "subject": text, "evidence": array(evidence), "change": change}, "kind")
	props := schema{"state": enum("verified", "not_applicable", "unresolved", "search_exhausted", "retry"), "reason": text, "changes": array(change), "asks": array(ask), "notes": schema{"type": "object", "additionalProperties": text}}
	s := object(props, "state", "reason")
	if identifyStage {
		identity := object(schema{"level": enum("exact", "family", ""), brandKey: text, modelKey: text, "variant": text, "partNumber": text, "productCode": text, "category": text, "familySharesDrivers": schema{"type": "boolean"}, "settlingMarking": text, "confidence": schema{"type": "number", "minimum": 0, "maximum": 1}, "manufacturerDomain": text, "conflicts": array(object(schema{fieldKey: text, "current": text, "proposed": text}, fieldKey, "current", "proposed"))}, "level")
		props["identity"] = identity
		s["if"] = schema{properties: schema{"state": enum("verified")}}
		s["then"] = schema{"required": []string{"identity"}, properties: schema{"identity": schema{properties: schema{"level": enum("family", "exact")}, "anyOf": []schema{
			{"required": []string{brandKey}, properties: schema{brandKey: nonblank}},
			{"required": []string{modelKey}, properties: schema{modelKey: nonblank}},
		}}}}
	}
	return encode(s)
}
