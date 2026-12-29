package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

// argSchema is a tool's input schema, resolved once and reused across requests.
type argSchema struct {
	source   string
	resolved *jsonschema.Resolved
	// nullable lists the properties where an explicit null means something
	// ("clear this"). For every other property null is the same as absent.
	nullable map[string]bool
}

var argSchemas sync.Map // tool name -> *argSchema

func schemaFor(tool tools.ToolDef) (*argSchema, error) {
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return nil, err
	}
	source := string(raw)
	if cached, ok := argSchemas.Load(tool.Name); ok && cached.(*argSchema).source == source {
		return cached.(*argSchema), nil
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return nil, err
	}
	out := &argSchema{source: source, resolved: resolved, nullable: map[string]bool{}}
	escapePointer := strings.NewReplacer("~", "~0", "/", "~1")
	for name := range schema.Properties {
		property := jsonschema.Schema{
			Ref:         "#/properties/" + escapePointer.Replace(name),
			Defs:        schema.Defs,
			Definitions: schema.Definitions,
			Properties:  schema.Properties,
		}
		validator, err := property.Resolve(nil)
		if err != nil {
			return nil, err
		}
		out.nullable[name] = validator.Validate(nil) == nil
	}
	argSchemas.Store(tool.Name, out)
	return out, nil
}

// parseArguments decodes raw tool arguments and validates them against the
// tool's input schema.
func parseArguments(tool tools.ToolDef, raw json.RawMessage) (map[string]any, error) {
	args := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
	}
	if args == nil {
		args = map[string]any{}
	}

	schema, err := schemaFor(tool)
	if err != nil {
		return nil, fmt.Errorf("unusable input schema: %w", err)
	}
	if !tool.StrictNulls {
		for name, value := range args {
			if nullable, declared := schema.nullable[name]; value == nil && declared && !nullable {
				delete(args, name)
			}
		}
	}
	if err := schema.resolved.Validate(args); err != nil {
		return nil, err
	}
	return args, nil
}
