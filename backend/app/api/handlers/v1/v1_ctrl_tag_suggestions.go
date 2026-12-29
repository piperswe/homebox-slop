package v1

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/core/decisions"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

// HandleSuggestionModel godoc
//
//	@Summary	Get the configured tag decision model
//	@Tags		Tags
//	@Produce	json
//	@Success	200	{object}	services.TagModel
//	@Router		/v1/tags/suggestions [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleSuggestionModel() errchain.HandlerFunc {
	return privateGarageResponse(adapters.Command(func(r *http.Request) (services.TagModel, error) {
		return ctrl.svc.TagSuggestions.EffectiveModel(services.NewContext(r.Context())), nil
	}, http.StatusOK))
}

// HandleTagSuggestions godoc
//
//	@Summary	Suggest existing collection tags without changing the item
//	@Tags		Tags
//	@Accept		multipart/form-data
//	@Produce	json
//	@Param		draft	formData	string	true	"JSON with name, description, manufacturer, modelNumber, selected tag IDs and optional itemId"
//	@Param		photos	formData	file	false	"Up to three draft photos for a vision model"
//	@Success	200		{array}		string
//	@Router		/v1/tags/suggestions [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleTagSuggestions() errchain.HandlerFunc {
	return ctrl.tagDecision(false)
}

// HandleTagReview godoc
//
//	@Summary	Review selected collection tags without changing the item
//	@Tags		Tags
//	@Accept		multipart/form-data
//	@Produce	json
//	@Param		draft	formData	string	true	"Tag draft with selected IDs and displayed flow"
//	@Param		photos	formData	file	false	"Up to three draft photos"
//	@Success	200		{array}		string
//	@Router		/v1/tags/review [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleTagReview() errchain.HandlerFunc { return ctrl.tagDecision(true) }

func (ctrl *V1Controller) tagDecision(review bool) errchain.HandlerFunc {
	handle := adapters.Command(func(r *http.Request) ([]uuid.UUID, error) {
		in, photos, err := readTagDraft(r)
		if err != nil {
			return nil, err
		}
		ids, err := ctrl.svc.TagSuggestions.Decide(services.NewContext(r.Context()), in, photos, review)
		switch {
		case errors.Is(err, repo.ErrTagNotFound):
			return nil, tagError(err)
		case errors.Is(err, decisions.ErrProvider):
			return nil, validate.NewRequestError(err, http.StatusBadGateway)
		case errors.Is(err, services.ErrDecisionCapacity):
			return nil, validate.NewRequestError(err, http.StatusUnprocessableEntity)
		case err != nil:
			return nil, captureError(err)
		}
		return ids, nil
	}, http.StatusOK)
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Now().Add(30 * time.Second))
		_ = rc.SetWriteDeadline(time.Now().Add(35 * time.Second))
		r.Body = http.MaxBytesReader(w, r.Body, 7<<20)
		return handle(w, r.WithContext(mid.WithCaptureWriteDeadline(r.Context(), w)))
	})
}

func readTagDraft(r *http.Request) (services.TagDraft, [][]byte, error) {
	var in services.TagDraft
	bad := validate.NewRequestError(errors.New("invalid tag draft"), http.StatusBadRequest)
	large := validate.NewRequestError(errors.New("tag draft too large"), http.StatusRequestEntityTooLarge)
	if err := r.ParseMultipartForm(7 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return in, nil, large
		}
		return in, nil, bad
	}
	form := r.MultipartForm
	defer func() { _ = form.RemoveAll() }()
	if len(form.Value["draft"]) != 1 || len(form.Value["draft"][0]) > 64<<10 || json.Unmarshal([]byte(form.Value["draft"][0]), &in) != nil {
		return in, nil, bad
	}
	var photos [][]byte
	if len(form.File["photos"]) > 3 {
		return in, nil, large
	}
	for _, part := range form.File["photos"] {
		if part.Size > 2<<20 {
			return in, nil, large
		}
		f, err := part.Open()
		if err != nil {
			return in, nil, bad
		}
		data, err := io.ReadAll(io.LimitReader(f, 2<<20))
		_ = f.Close()
		if err != nil {
			return in, nil, bad
		}
		photos = append(photos, data)
	}
	return in, photos, nil
}
