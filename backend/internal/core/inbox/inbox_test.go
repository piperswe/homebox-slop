package inbox

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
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

// A serial question whose values were withheld cannot be answered unseen, so
// its only action opens the item, where identifiers can be shown.
func TestInbox_WithheldSerialQuestionOpensItem(t *testing.T) {
	choices := json.RawMessage(`[{"ID":"apply","Label":"Apply"},{"ID":"keep","Label":"Keep"}]`)
	id := uuid.New()
	e, err := Question(repo.EnrichQuestion{EntityID: id, Subject: "serialNumber", Choices: choices})
	require.NoError(t, err)
	require.Equal(t, []Action{{ID: "open", Label: "inbox.actions.open", Kind: "open", Href: "/item/" + id.String()}}, e.Actions)
	e, err = Question(repo.EnrichQuestion{EntityID: id, Subject: "serialNumber", Change: json.RawMessage(`{"field":"serialNumber"}`), Choices: choices})
	require.NoError(t, err)
	require.Len(t, e.Actions, 2)
	e, err = Question(repo.EnrichQuestion{EntityID: id, Subject: "name", Choices: choices})
	require.NoError(t, err)
	require.Len(t, e.Actions, 2)
}

func TestInboxValue(t *testing.T) {
	e, err := Question(repo.EnrichQuestion{Stage: "value", Kind: "value_note", Prompt: "Few offers", Proposed: json.RawMessage(`{"amount":0,"currency":"USD","justification":"Limited evidence"}`), Choices: json.RawMessage(`[{"ID":"apply"}]`)})
	require.NoError(t, err)
	require.True(t, e.RequiresNote)
	require.Equal(t, "Few offers", e.Statement)
	require.Equal(t, "0 USD · Limited evidence", e.Detail)
}

func TestInbox_CompareOnItem(t *testing.T) {
	for _, q := range []repo.EnrichQuestion{{Kind: "receipt_choice"}, {Kind: "overwrite", Subject: "warranty", Stage: "warranty"}} {
		q.EntityID = uuid.New()
		q.Proposed = json.RawMessage(`{"terms":"private"}`)
		q.Choices = json.RawMessage(`[{"ID":"line1","Label":"one"}]`)
		e, err := Question(q)
		require.NoError(t, err)
		require.Empty(t, e.Detail)
		require.Len(t, e.Actions, 1)
		require.Equal(t, "open", e.Actions[0].Kind)
		require.Contains(t, e.Actions[0].Href, q.EntityID.String())
	}
}
