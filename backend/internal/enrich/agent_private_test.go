package enrich

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/require"
)

func TestPrivateToolInvalidArguments(t *testing.T) {
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal([]byte(`{"type":"object","additionalProperties":false}`), &schema))
	resolved, err := schema.Resolve(nil)
	require.NoError(t, err)
	tool := validatedTool{Tool: Tool{Private: true}, schema: resolved}
	tool.Spec.Name = "receipt_search"
	require.EqualError(t, tool.validate([]byte(`{"canary":true}`)), "Invalid arguments")
}
