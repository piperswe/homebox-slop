package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage/capture"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const maxCaptureCommandBytes = 256 << 10

func captureError(err error) error {
	switch {
	case errors.Is(err, docextract.ErrFile), errors.Is(err, docextract.ErrPages), errors.Is(err, capture.ErrCSV),
		errors.Is(err, services.ErrCaptureReview), errors.Is(err, repo.ErrInvalidAttachmentReference), errors.Is(err, repo.ErrCaptureSourceRead):
		return validate.NewRequestError(err, http.StatusBadRequest)
	case errors.Is(err, services.ErrCaptureConsent), errors.Is(err, repo.ErrCaptureAlreadyUsed),
		errors.Is(err, repo.ErrInvoiceMatchesChanged), errors.Is(err, repo.ErrCaptureSourceChanged), errors.Is(err, repo.ErrCaptureDraftLimit):
		return validate.NewRequestError(err, http.StatusConflict)
	case errors.Is(err, docextract.ErrBusy):
		return validate.NewRequestError(err, http.StatusTooManyRequests)
	case errors.Is(err, docextract.ErrProvider), errors.Is(err, docextract.ErrOutput):
		return validate.NewRequestError(err, http.StatusBadGateway)
	case errors.Is(err, docextract.ErrModel), errors.Is(err, docextract.ErrPDF):
		return validate.NewRequestError(err, http.StatusUnprocessableEntity)
	default:
		return serviceError(err)
	}
}

func withCaptureItem[R any](r *http.Request, draft bool, call func(services.Context, uuid.UUID, uuid.UUID, time.Time) (R, error)) (R, error) {
	var zero R
	itemID, err := usagePathID(r, "id")
	if err != nil {
		return zero, captureError(err)
	}
	var draftID uuid.UUID
	if draft {
		draftID, err = usagePathID(r, "recordId")
		if err != nil {
			return zero, captureError(err)
		}
	}
	value, err := call(services.NewContext(r.Context()), itemID, draftID, time.Now())
	return value, captureError(err)
}

func captureAction[T, R any](draft bool, status int, call func(services.Context, uuid.UUID, uuid.UUID, T, time.Time) (R, error)) errchain.HandlerFunc {
	handle := adapters.Action(func(r *http.Request, input T) (R, error) {
		return withCaptureItem(r, draft, func(ctx services.Context, itemID, draftID uuid.UUID, now time.Time) (R, error) {
			return call(ctx, itemID, draftID, input, now)
		})
	}, status)
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, maxCaptureCommandBytes)
		return handle(w, r.WithContext(mid.WithCaptureWriteDeadline(r.Context(), w)))
	})
}

func captureQuery[R any](draft bool, status int, call func(services.Context, uuid.UUID, uuid.UUID, time.Time) (R, error)) errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (R, error) {
		return withCaptureItem(r, draft, call)
	}, status))
}

// HandleCaptureOptions godoc
//
//	@Summary	Available Garage capture models
//	@Tags		Garage
//	@Produce	json
//	@Success	200	{object}	services.CaptureOptions
//	@Router		/v1/garage/capture [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCaptureOptions() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (services.CaptureOptions, error) {
		return ctrl.svc.Garage.EffectiveCaptureOptions(services.NewContext(r.Context())), nil
	}, http.StatusOK))
}

// HandlePreviewCapture godoc
//
//	@Summary	Preview the source, destination and pages before consenting
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		input	body		services.CaptureSelection	true	"Source and task"
//	@Success	200		{object}	services.CapturePreview
//	@Router		/v1/entities/{id}/capture/preview [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandlePreviewCapture() errchain.HandlerFunc {
	return captureAction(false, http.StatusOK, func(ctx services.Context, itemID, _ uuid.UUID, input services.CaptureSelection, _ time.Time) (services.CapturePreview, error) {
		return ctrl.svc.Garage.PreviewCapture(ctx, itemID, input)
	})
}

// HandleRunCapture godoc
//
//	@Summary	Prepare a review draft after explicit consent
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string				true	"Item ID"
//	@Param		input	body		services.CaptureRun	true	"Exact preview selection and consent"
//	@Success	201		{object}	services.CaptureDraftView
//	@Router		/v1/entities/{id}/capture [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRunCapture() errchain.HandlerFunc {
	return captureAction(false, http.StatusCreated, func(ctx services.Context, itemID, _ uuid.UUID, input services.CaptureRun, now time.Time) (services.CaptureDraftView, error) {
		return ctrl.svc.Garage.RunCapture(ctx, itemID, input, now)
	})
}

// HandleCaptureCSV godoc
//
//	@Summary	Dry-run a CSV import with column mapping
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"Item ID"
//	@Param		input	body		services.CaptureCSVInput	true	"Original CSV and column mapping"
//	@Success	201		{object}	services.CaptureDraftView
//	@Router		/v1/entities/{id}/capture/csv [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCaptureCSV() errchain.HandlerFunc {
	return captureAction(false, http.StatusCreated, func(ctx services.Context, itemID, _ uuid.UUID, input services.CaptureCSVInput, now time.Time) (services.CaptureDraftView, error) {
		return ctrl.svc.Garage.PrepareCaptureCSV(ctx, itemID, input, now)
	})
}

// HandleCaptureDrafts godoc
//
//	@Summary	List current draft references
//	@Tags		Garage
//	@Produce	json
//	@Param		id	path	string	true	"Item ID"
//	@Success	200	{array}	repo.CaptureDraftSummary
//	@Router		/v1/entities/{id}/capture [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCaptureDrafts() errchain.HandlerFunc {
	return captureQuery(false, http.StatusOK, func(ctx services.Context, itemID, _ uuid.UUID, now time.Time) ([]repo.CaptureDraftSummary, error) {
		return ctrl.svc.Garage.CaptureDrafts(ctx, itemID, now)
	})
}

// HandleCaptureDraft godoc
//
//	@Summary	Review a scoped capture draft
//	@Tags		Garage
//	@Produce	json
//	@Param		id			path		string	true	"Item ID"
//	@Param		recordId	path		string	true	"Draft ID"
//	@Success	200			{object}	services.CaptureDraftView
//	@Router		/v1/entities/{id}/capture/{recordId} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCaptureDraft() errchain.HandlerFunc {
	return captureQuery(true, http.StatusOK, ctrl.svc.Garage.CaptureDraft)
}

// HandleConfirmCapture godoc
//
//	@Summary	Confirm selected corrected records from a capture draft
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string							true	"Item ID"
//	@Param		recordId	path		string							true	"Draft ID"
//	@Param		input		body		services.CaptureConfirmation	true	"Reviewed choices and request key"
//	@Success	200			{object}	services.CaptureAcceptance
//	@Router		/v1/entities/{id}/capture/{recordId}/confirm [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleConfirmCapture() errchain.HandlerFunc {
	return captureAction(true, http.StatusOK, ctrl.svc.Garage.ConfirmCapture)
}

// HandleDismissCapture godoc
//
//	@Summary	Dismiss a capture draft
//	@Tags		Garage
//	@Param		id			path	string	true	"Item ID"
//	@Param		recordId	path	string	true	"Draft ID"
//	@Success	204
//	@Router		/v1/entities/{id}/capture/{recordId} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleDismissCapture() errchain.HandlerFunc {
	return captureQuery(true, http.StatusNoContent, func(ctx services.Context, itemID, draftID uuid.UUID, _ time.Time) (struct{}, error) {
		return struct{}{}, ctrl.svc.Garage.DismissCaptureDraft(ctx, itemID, draftID)
	})
}

// HandleCaptureMatches godoc
//
//	@Summary	Compare invoice candidates without creating work or costs
//	@Tags		Garage
//	@Accept		json
//	@Produce	json
//	@Param		id			path		string					true	"Item ID"
//	@Param		recordId	path		string					true	"Draft ID"
//	@Param		search		body		services.InvoiceSearch	true	"Reviewed invoice fields"
//	@Success	200			{object}	repo.InvoiceCandidates
//	@Router		/v1/entities/{id}/capture/{recordId}/matches [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleCaptureMatches() errchain.HandlerFunc {
	return captureAction(true, http.StatusOK, ctrl.svc.Garage.CaptureMatches)
}
