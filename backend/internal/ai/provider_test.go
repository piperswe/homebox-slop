package ai

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
)

func TestScriptedProvider(t *testing.T) {
	for _, op := range []string{opChat, opResponses} {
		t.Run(op, func(t *testing.T) {
			p := &aitest.Provider{Stages: map[string][]aitest.Step{
				"identify": {{Tool: "echo", Arguments: `{"value":"x"}`}, {Text: "identified"}},
				"record":   {{Text: "recorded"}},
			}}
			rt, b := providerFixture(t, op, FeatureEnrichIdentify, p.ServeHTTP, visionProfile)
			e, err := rt.Probe(t.Context(), b.scope, b.revision, FeatureEnrichIdentify, "p1", true)
			require.NoError(t, err)
			require.Equal(t, supportedStatus, e.Status)
			require.Equal(t, 2, p.Count())
			require.Contains(t, string(p.Body(0)), "data:image/jpeg")
			for i, stage := range []string{"identify", "record", "identify"} {
				turn, err := b.Converse(t.Context(), []Message{{Role: roleSystem, Text: "Stage: " + stage}, {Role: roleUser, Text: "record"}}, []ToolSpec{echoTool}, "")
				require.NoError(t, err)
				if i == 0 {
					require.Len(t, turn.Calls, 1)
					require.Equal(t, "echo", turn.Calls[0].Name)
				} else {
					require.Equal(t, []string{"", "recorded", "identified"}[i], turn.Text)
				}
			}
		})
	}
}
