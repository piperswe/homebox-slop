package stages

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
)

type recordReader struct{}

func (recordReader) Read(context.Context, string) (sources.Page, error) {
	return sources.Page{URL: "https://example.com/product", Text: "Fictional lamp"}, nil
}

func TestAcceptance_RecordPrivateFieldsStayPrivate(t *testing.T) {
	m := &script{t: t, calls: []ai.ToolCall{
		submit(`{"facts":[{"claim":"forged","page":"P12345678"}]}`),
		submit(`{"state":"verified","reason":"Done","changes":[],"asks":[]}`),
	}}
	rc := &enrich.RunContext{Model: m, Item: enrich.Inputs{Text: "secret description", Extra: "secret previous", Values: map[string]json.RawMessage{"name": encode("Lamp"), "description": encode("secret description")}}}
	rc.Settings.Conventions = "secret conventions"
	rc.Research.Reader = recordReader{}
	rc.Settings.Sources = map[string]repo.EnrichSourceConfig{"fetch": {Enabled: true, Stages: []string{"record"}}}
	d, _ := enrich.Lookup(enrich.StageRecord)
	in, err := d.Inputs(t.Context(), rc)
	require.NoError(t, err)
	result, _, usage, err := enrich.RunStage(t.Context(), m, d, rc, in)
	require.NoError(t, err)
	require.Equal(t, enrich.StateVerified, result.State)
	require.Equal(t, 2, usage.Turns)
	require.Len(t, m.messages, 2)
	require.NotContains(t, string(encode(m.messages[0])), "secret")
	require.Contains(t, string(encode(m.messages[0])), "Lamp")
	require.Contains(t, string(encode(m.messages[1])), "secret description")
	require.NotContains(t, string(encode(m.messages[1])), "forged")
	require.NotContains(t, string(encode(m.tools[1])), "page_read")
	require.NotContains(t, string(encode(m.tools[1])), "web_search")
}
