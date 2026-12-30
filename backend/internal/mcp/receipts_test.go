package mcp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

func TestPrivateReceiptTools(t *testing.T) {
	env := &tools.Env{}
	all := tools.AllTools(env)
	reg := buildCodemodeRegistry(all, true)
	var output bytes.Buffer
	old := log.Logger
	log.Logger = zerolog.New(&output)
	defer func() { log.Logger = old }()
	count := 0
	for _, tool := range all {
		if !strings.HasPrefix(tool.Name, "receipts_") {
			continue
		}
		count++
		require.True(t, tool.Private)
		require.NotContains(t, reg.byName, tool.Name)
		if !tool.Write {
			continue
		}
		for _, raw := range []string{`{"canary":true}`, `{"filename":"canary","contentBase64":"?"}`, `{"filename":"canary","contentBase64":"` + strings.Repeat("A", 8<<20+4) + `"}`} {
			res, err := toolHandler(env, tool)(t.Context(), &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{Arguments: json.RawMessage(raw)}})
			require.NoError(t, err)
			require.True(t, res.IsError)
			require.Equal(t, "Invalid arguments", res.Content[0].(*sdkmcp.TextContent).Text)
		}
	}
	require.Equal(t, 3, count)
	require.NotContains(t, output.String(), "canary")
	require.Contains(t, output.String(), "receipts_upload")
}
