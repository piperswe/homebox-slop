package services

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
)

// A request stopped by HomeBox's own usage records was not sent, so it is
// worth trying again and is not the provider's failure.
func TestManagedErrorRetriesAccountingFailures(t *testing.T) {
	for _, err := range []error{ai.ErrAccounting, ai.ErrReservation, ai.ErrQuota, ai.ErrBudget, ai.ErrCapacity} {
		require.ErrorIs(t, managedError(err), docextract.ErrBusy, err)
	}
	require.ErrorIs(t, managedError(errors.New("anything else")), docextract.ErrProvider)
}
