package capture

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFieldsTask_MatchesFormerInvoiceSchema(t *testing.T) {
	want, err := os.ReadFile("../../docextract/testdata/invoice_schema.golden.json")
	require.NoError(t, err)
	got, err := json.Marshal(InvoiceTask().Schema)
	require.NoError(t, err)
	require.Equal(t, want, got)
}
