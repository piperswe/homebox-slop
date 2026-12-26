package v1

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func energyError(err error) error {
	switch {
	case errors.Is(err, repo.ErrEnergyTimestamp), errors.Is(err, repo.ErrEnergyExpenseInUse):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, garage.ErrEnergyInput), errors.Is(err, garage.ErrOwnershipCost):
		return validate.NewRequestError(err, http.StatusBadRequest)
	case errors.Is(err, services.ErrEnergyStation):
		return validate.NewRequestError(err, http.StatusForbidden)
	case errors.Is(err, garage.ErrUsageInput):
		return usageError(err)
	default:
		return serviceError(err)
	}
}

// HandleEnergyHistory godoc
//
//	@Summary	Read fuel and charging history, observed costs and trends
//	@Tags		Garage
//	@Produce	json
//	@Param		id				path		string	true	"Vehicle item ID"
//	@Param		stream			query		string	false	"fuel or charging"
//	@Param		from			query		string	false	"Inclusive first collection-local date"
//	@Param		through			query		string	false	"Inclusive last collection-local date"
//	@Param		cursor			query		string	false	"Cursor from the preceding page"
//	@Param		limit			query		int		false	"Page size, 1 to 100"
//	@Param		includeStations	query		bool	false	"Show privately stored station names for collection members"
//	@Success	200				{object}	repo.EnergyPage
//	@Router		/v1/entities/{id}/energy [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergyHistory() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.EnergyPage, error) {
		cursor, size, err := usagePagination(r)
		if err != nil {
			return repo.EnergyPage{}, energyError(err)
		}
		q := r.URL.Query()
		period := garage.EnergyPeriod{From: q.Get("from"), Through: q.Get("through"), Stream: garage.EnergyStream(q.Get("stream"))}
		out, err := ctrl.svc.Garage.EnergyHistory(services.NewContext(r.Context()), id, period, cursor, size, q.Get("includeStations") == "true")
		return out, energyError(err)
	}, http.StatusOK))
}

// HandleEnergyGet godoc
//
//	@Summary	Read a fuel stop or charge session
//	@Tags		Garage
//	@Produce	json
//	@Param		id				path		string	true	"Vehicle item ID"
//	@Param		eventId			path		string	true	"Energy event ID"
//	@Param		includeStations	query		bool	false	"Show the privately stored station name for a collection member"
//	@Success	200				{object}	repo.EnergyEventView
//	@Router		/v1/entities/{id}/energy/{eventId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergyGet() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.EnergyEventView, error) {
		eventID, err := usagePathID(r, "eventId")
		if err != nil {
			return repo.EnergyEventView{}, energyError(err)
		}
		out, err := ctrl.svc.Garage.EnergyEvent(services.NewContext(r.Context()), id, eventID, r.URL.Query().Get("includeStations") == "true")
		return out, energyError(err)
	}, http.StatusOK))
}

// HandleEnergySources godoc
//
//	@Summary	List matching existing expenses and distance readings available to link
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Vehicle item ID"
//	@Param		stream	query		string	true	"fuel or charging"
//	@Param		at		query		string	true	"Observation timestamp in RFC 3339"
//	@Success	200		{object}	repo.EnergySources
//	@Router		/v1/entities/{id}/energy/sources [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergySources() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.EnergySources, error) {
		q := r.URL.Query()
		at, err := time.Parse(time.RFC3339, q.Get("at"))
		if err != nil {
			return repo.EnergySources{}, energyError(fmt.Errorf("%w: provide an RFC 3339 timestamp", garage.ErrEnergyInput))
		}
		out, err := ctrl.svc.Garage.EnergySources(services.NewContext(r.Context()), id, garage.EnergyStream(q.Get("stream")), at)
		return out, energyError(err)
	}, http.StatusOK))
}

// HandleEnergyCreate godoc
//
//	@Summary	Record a fuel stop or charge session with one expense
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Vehicle item ID"
//	@Param		payload	body		repo.EnergyUpdate	true	"Observation and optional existing expense or manual price"
//	@Success	201		{object}	repo.EnergyEventView
//	@Router		/v1/entities/{id}/energy [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergyCreate() errchain.HandlerFunc {
	return ctrl.saveEnergy(false, http.StatusCreated)
}

// HandleEnergyUpdate godoc
//
//	@Summary	Correct an energy observation or link to a matching expense
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Vehicle item ID"
//	@Param		eventId	path		string				true	"Energy event ID"
//	@Param		payload	body		repo.EnergyUpdate	true	"Observation with current revision and request key"
//	@Success	200		{object}	repo.EnergyEventView
//	@Router		/v1/entities/{id}/energy/{eventId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergyUpdate() errchain.HandlerFunc {
	return ctrl.saveEnergy(true, http.StatusOK)
}

func (ctrl *V1Controller) saveEnergy(edit bool, status int) errchain.HandlerFunc {
	return privateGarageResponse(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, in repo.EnergyUpdate) (repo.EnergyEventView, error) {
		var eventID uuid.UUID
		if edit {
			var err error
			eventID, err = usagePathID(r, "eventId")
			if err != nil {
				return repo.EnergyEventView{}, energyError(err)
			}
		}
		out, err := ctrl.svc.Garage.SaveEnergy(services.NewContext(r.Context()), id, eventID, in, time.Now())
		return out, energyError(err)
	}, status))
}

// HandleEnergyRemove godoc
//
//	@Summary	Remove an observation, retain its expense and mark the resulting gap
//	@Tags		Garage
//	@Param		id					path	string	true	"Vehicle item ID"
//	@Param		eventId				path	string	true	"Energy event ID"
//	@Param		expectedRevision	query	int		true	"Current event revision"
//	@Param		requestKey			query	string	true	"Unique retry key"
//	@Success	204
//	@Router		/v1/entities/{id}/energy/{eventId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnergyRemove() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (any, error) {
		eventID, err := usagePathID(r, "eventId")
		if err != nil {
			return nil, energyError(err)
		}
		revision, err := strconv.Atoi(r.URL.Query().Get("expectedRevision"))
		if err != nil {
			return nil, energyError(fmt.Errorf("%w: provide the current event revision", garage.ErrEnergyInput))
		}
		in := repo.EnergyRemoval{ExpectedRevision: revision, RequestKey: r.URL.Query().Get("requestKey")}
		return nil, energyError(ctrl.svc.Garage.RemoveEnergy(services.NewContext(r.Context()), id, eventID, in, time.Now()))
	}, http.StatusNoContent))
}
