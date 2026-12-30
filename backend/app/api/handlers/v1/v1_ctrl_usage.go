package v1

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

func usageError(err error) error {
	if conflict := inventoryConflict(err); conflict != nil {
		return conflict
	}
	switch {
	case errors.Is(err, repo.ErrGarageDisabled), errors.Is(err, repo.ErrGarageEmergencyStop),
		errors.Is(err, repo.ErrGarageRequestConflict), errors.Is(err, repo.ErrGarageIdentity),
		errors.Is(err, repo.ErrUsageRevision), errors.Is(err, repo.ErrServiceReading), errors.Is(err, repo.ErrUsagePrimary),
		errors.Is(err, repo.ErrUsageSource), errors.Is(err, repo.ErrUsageSegment), errors.Is(err, repo.ErrUsageMeterHistory),
		errors.Is(err, garage.ErrInstallationConflict), errors.Is(err, garage.ErrStockConflict):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, garage.ErrUsageInput), errors.Is(err, garage.ErrInstallationInput):
		return validate.NewRequestError(err, http.StatusBadRequest)
	default:
		return err
	}
}

func usagePathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: invalid %s", garage.ErrUsageInput, name)
	}
	return id, nil
}

func usageLimit(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 100 {
		return 0, fmt.Errorf("%w: page size must be between 1 and 100", garage.ErrUsageInput)
	}
	return limit, nil
}

func usagePagination(r *http.Request) (uuid.UUID, int, error) {
	var cursor uuid.UUID
	var err error
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		cursor, err = uuid.Parse(raw)
		if err != nil || cursor == uuid.Nil {
			return uuid.Nil, 0, fmt.Errorf("%w: invalid cursor", garage.ErrUsageInput)
		}
	}
	limit, err := usageLimit(r)
	if err != nil {
		return uuid.Nil, 0, err
	}
	return cursor, limit, nil
}

// HandleMeters godoc
//
//	@Summary	List usage meters for an item
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		cursor	query		string	false	"Cursor from the preceding page"
//	@Param		limit	query		int		false	"Page size, 1 to 100"
//	@Success	200		{object}	repo.MeterList
//	@Router		/v1/entities/{id}/meters [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMeters() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.MeterList, error) {
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.MeterList{}, usageError(err)
		}
		out, err := ctrl.svc.Garage.Meters(services.NewContext(r.Context()), id, cursor, limit, time.Now())
		return out, usageError(err)
	}, http.StatusOK))
}

// HandleMeterCreate godoc
//
//	@Summary	Create a counter or trip meter
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		payload	body		repo.MeterUpdate	true	"Meter and request key"
//	@Success	201		{object}	repo.MeterSummary
//	@Router		/v1/entities/{id}/meters [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMeterCreate() errchain.HandlerFunc {
	return ctrl.saveMeter(http.StatusCreated)
}

// HandleMeterUpdate godoc
//
//	@Summary	Update a meter's display settings or annual use assumption
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		meterId	path		string				true	"Meter ID"
//	@Param		payload	body		repo.MeterUpdate	true	"Meter, revision and request key"
//	@Success	200		{object}	repo.MeterSummary
//	@Router		/v1/entities/{id}/meters/{meterId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMeterUpdate() errchain.HandlerFunc {
	return ctrl.saveMeter(http.StatusOK)
}

func (ctrl *V1Controller) saveMeter(status int) errchain.HandlerFunc {
	return privateGarageResponse(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, update repo.MeterUpdate) (repo.MeterSummary, error) {
		var meterID uuid.UUID
		if status == http.StatusOK {
			var err error
			meterID, err = usagePathID(r, "meterId")
			if err != nil {
				return repo.MeterSummary{}, usageError(err)
			}
		}
		out, err := ctrl.svc.Garage.SaveMeter(services.NewContext(r.Context()), id, meterID, update, time.Now())
		return out, usageError(err)
	}, status))
}

// HandleMeterHistory godoc
//
//	@Summary	Get confirmed readings and estimated usage for one meter
//	@Tags		Garage
//	@Produce	json
//	@Param		id		path		string	true	"Item ID"
//	@Param		meterId	path		string	true	"Meter ID"
//	@Param		cursor	query		string	false	"Cursor from the preceding page"
//	@Param		limit	query		int		false	"Page size, 1 to 100"
//	@Success	200		{object}	repo.UsagePage
//	@Router		/v1/entities/{id}/meters/{meterId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleMeterHistory() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.UsagePage, error) {
		meterID, err := usagePathID(r, "meterId")
		if err != nil {
			return repo.UsagePage{}, usageError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.UsagePage{}, usageError(err)
		}
		out, err := ctrl.svc.Garage.MeterHistory(services.NewContext(r.Context()), id, meterID, cursor, limit, time.Now())
		return out, usageError(err)
	}, http.StatusOK))
}

// HandleReadingCreate godoc
//
//	@Summary	Record a confirmed counter observation or trip
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		meterId	path		string				true	"Meter ID"
//	@Param		payload	body		repo.ReadingUpdate	true	"Observation and request key"
//	@Success	201		{object}	repo.ReadingView
//	@Router		/v1/entities/{id}/meters/{meterId}/readings [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReadingCreate() errchain.HandlerFunc {
	return ctrl.changeReading(false, false, http.StatusCreated)
}

// HandleReadingPreview godoc
//
//	@Summary	Preview a counter observation or trip before recording it
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		meterId	path		string				true	"Meter ID"
//	@Param		payload	body		repo.ReadingUpdate	true	"Proposed observation"
//	@Success	200		{object}	repo.ReadingView
//	@Router		/v1/entities/{id}/meters/{meterId}/readings/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReadingPreview() errchain.HandlerFunc {
	return ctrl.changeReading(false, true, http.StatusOK)
}

// HandleReadingCorrect godoc
//
//	@Summary	Correct a confirmed reading and retain the prior value in the audit trail
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		meterId		path		string				true	"Meter ID"
//	@Param		readingId	path		string				true	"Reading ID"
//	@Param		payload		body		repo.ReadingUpdate	true	"Corrected observation, revision, reason and request key"
//	@Success	200			{object}	repo.ReadingView
//	@Router		/v1/entities/{id}/meters/{meterId}/readings/{readingId} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReadingCorrect() errchain.HandlerFunc {
	return ctrl.changeReading(true, false, http.StatusOK)
}

// HandleReadingCorrectionPreview godoc
//
//	@Summary	Preview a correction without changing recorded history
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string				true	"Item ID"
//	@Param		meterId		path		string				true	"Meter ID"
//	@Param		readingId	path		string				true	"Reading ID"
//	@Param		payload		body		repo.ReadingUpdate	true	"Proposed correction, revision and reason"
//	@Success	200			{object}	repo.ReadingView
//	@Router		/v1/entities/{id}/meters/{meterId}/readings/{readingId}/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReadingCorrectionPreview() errchain.HandlerFunc {
	return ctrl.changeReading(true, true, http.StatusOK)
}

func (ctrl *V1Controller) changeReading(correction, preview bool, status int) errchain.HandlerFunc {
	return privateGarageResponse(adapters.ActionID("id", func(r *http.Request, id uuid.UUID, update repo.ReadingUpdate) (repo.ReadingView, error) {
		meterID, err := usagePathID(r, "meterId")
		if err != nil {
			return repo.ReadingView{}, usageError(err)
		}
		change := repo.UsageReadingChange{ItemID: id, MeterID: meterID, Update: update}
		if correction {
			change.ReadingID, err = usagePathID(r, "readingId")
			if err != nil {
				return repo.ReadingView{}, usageError(err)
			}
		}
		ctx, now := services.NewContext(r.Context()), time.Now()
		if preview {
			out, err := ctrl.svc.Garage.PreviewReading(ctx, change, now)
			return out, usageError(err)
		}
		out, err := ctrl.svc.Garage.RecordReading(ctx, change, now)
		return out, usageError(err)
	}, status))
}

// HandleReadingCorrections godoc
//
//	@Summary	List the corrections to a confirmed reading
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		meterId		path		string	true	"Meter ID"
//	@Param		readingId	path		string	true	"Reading ID"
//	@Param		cursor		query		string	false	"Cursor from the preceding page"
//	@Param		limit		query		int		false	"Page size, 1 to 100"
//	@Success	200			{object}	repo.ReadingCorrectionPage
//	@Router		/v1/entities/{id}/meters/{meterId}/readings/{readingId}/corrections [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleReadingCorrections() errchain.HandlerFunc {
	return privateGarageResponse(adapters.CommandID("id", func(r *http.Request, id uuid.UUID) (repo.ReadingCorrectionPage, error) {
		meterID, err := usagePathID(r, "meterId")
		if err != nil {
			return repo.ReadingCorrectionPage{}, usageError(err)
		}
		readingID, err := usagePathID(r, "readingId")
		if err != nil {
			return repo.ReadingCorrectionPage{}, usageError(err)
		}
		cursor, limit, err := usagePagination(r)
		if err != nil {
			return repo.ReadingCorrectionPage{}, usageError(err)
		}
		out, err := ctrl.svc.Garage.ReadingCorrections(services.NewContext(r.Context()), id, meterID, readingID, cursor, limit)
		return out, usageError(err)
	}, http.StatusOK))
}
