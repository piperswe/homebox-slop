package v1

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// Issue 1613: a failure of HomeBox's own usage records is neither a limit
// that was reached nor the provider's fault, and says so.
func TestAIErrorNamesAccountingFailures(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		want   error
	}{
		{fmt.Errorf("stopped: %w", ai.ErrAccounting), http.StatusServiceUnavailable, ai.ErrAccounting},
		{fmt.Errorf("stopped: %w", ai.ErrReservation), http.StatusServiceUnavailable, ai.ErrReservation},
		{ai.ErrQuota, http.StatusTooManyRequests, ai.ErrQuota},
		{errors.New("anything else"), http.StatusServiceUnavailable, ai.ErrProvider},
	} {
		var out *validate.RequestError
		require.ErrorAs(t, aiError(tc.err), &out)
		require.Equal(t, tc.status, out.Status)
		require.ErrorIs(t, out.Err, tc.want)
		require.NotErrorIs(t, aiError(tc.err), ai.ErrPolicy)
	}
}
