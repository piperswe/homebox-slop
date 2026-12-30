package inbox

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestInbox_EntriesHaveOneToFiveActions(t *testing.T) {
	for n := 1; n <= 5; n++ {
		choices := []map[string]string{}
		for i := range n {
			choices = append(choices, map[string]string{"ID": string(rune('a' + i)), "Label": "Choice"})
		}
		b, err := json.Marshal(choices)
		require.NoError(t, err)
		e, err := Question(repo.EnrichQuestion{Choices: b})
		require.NoError(t, err)
		require.Len(t, e.Actions, n)
	}
}
