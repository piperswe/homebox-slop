package v1

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseTokenExchangeRequestReadsEntireBoundedJSON(t *testing.T) {
	const body = `{"grant_type":"test"}`
	for name, fixture := range map[string]struct {
		suffix string
		valid  bool
	}{
		"whitespace":    {suffix: " \n\t\r ", valid: true},
		"second value":  {suffix: " {}"},
		"trailing junk": {suffix: " garbage"},
		"oversized":     {suffix: strings.Repeat(" ", maxTokenExchangeBody)},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/users/token-exchange", strings.NewReader(body+fixture.suffix))
			req.Header.Set("Content-Type", "application/json")
			in, err := parseTokenExchangeRequest(req)
			if fixture.valid {
				require.NoError(t, err)
				require.Equal(t, "test", in.GrantType)
			} else {
				require.Error(t, err)
			}
		})
	}
}
