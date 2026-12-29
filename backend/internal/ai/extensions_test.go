package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtensionPermissions(t *testing.T) {
	g := testGrant()
	fields := map[string]string{"reasoning": "object", "reasoning.effort": "string"}
	g.Extensions = map[string]map[string]string{opResponses: fields}
	p := Profile{Operation: opResponses, Extensions: `{"reasoning":{"effort":"high"}}`}
	got, err := extensions(p, g)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"reasoning": map[string]any{"effort": "high"}}, got)
	for _, name := range []string{"base_url", "Tools", "headers", "apiKey", "max_output_tokens", "schema", "mOdEl", "provider", "extra-headers", "data_collection"} {
		fields["reasoning."+name] = "string"
		p.Extensions = `{"reasoning":{"` + name + `":"bad"}}`
		_, err = extensions(p, g)
		require.ErrorIs(t, err, ErrInvalid)
	}
	for _, bad := range []string{`{"reasoning":{"effort":"low","effort":"high"}}`, `{"reasoning":{"effort":1}}`, `{} {}`, `{"unknown":true}`, `{"reasoning":[]}`, `null`} {
		p.Extensions = bad
		_, err = extensions(p, g)
		require.ErrorIs(t, err, ErrInvalid)
	}
}
