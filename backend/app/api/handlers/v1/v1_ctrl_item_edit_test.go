package v1

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func TestDetailEditValidation(t *testing.T) {
	var svc services.GarageService
	_, err := svc.SaveDetail(services.Context{}, uuid.New(), repo.DetailEdit{Item: &repo.EntityUpdate{Quantity: -1}}, nil, time.Now())
	require.True(t, validate.IsFieldError(detailEditError(err)))
	var mapped *validate.RequestError
	require.ErrorAs(t, detailEditError(&ent.ValidationError{Name: "notes"}), &mapped)
	require.Equal(t, http.StatusUnprocessableEntity, mapped.Status)
}
