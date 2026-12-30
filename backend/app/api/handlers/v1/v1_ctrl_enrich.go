package v1

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich"
	"github.com/sysadminsmedia/homebox/backend/internal/enrich/sources"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// EnrichSecret carries a write-only research source token.
type EnrichSecret struct {
	Value string `json:"value"`
}

// EnrichAnswerAll applies a choice to matching rename questions.
type EnrichAnswerAll struct {
	Key    string `json:"key"`
	Choice string `json:"choice"`
}

type enrichProblem struct{ code, message string }

func (p enrichProblem) Error() string     { return p.message }
func (p enrichProblem) ErrorCode() string { return p.code }

func enrichError(err error) error {
	problem := func(status int, code, message string) error {
		return validate.NewRequestError(enrichProblem{code, message}, status)
	}
	var ceiling enrich.ErrCeiling
	switch {
	case err == nil:
		return nil
	case errors.Is(err, services.ErrEnrichForbidden), errors.Is(err, repo.ErrCableAccess):
		return problem(http.StatusForbidden, "forbidden", "Enrichment access denied")
	case ent.IsNotFound(err), errors.Is(err, repo.ErrEnrichItemUnavailable):
		return problem(http.StatusNotFound, "not_found", "Not found")
	case errors.Is(err, repo.ErrEnrichVersion):
		return problem(http.StatusConflict, "version_conflict", "Enrichment settings changed")
	case errors.Is(err, repo.ErrLineClaimed):
		return problem(http.StatusConflict, "proposal_changed", "That line is no longer available")
	case errors.Is(err, enrich.ErrProposalChanged):
		return problem(http.StatusConflict, "proposal_changed", err.Error())
	case errors.Is(err, repo.ErrEnrichInvalid), errors.Is(err, enrich.ErrQuestionAction):
		return problem(http.StatusUnprocessableEntity, "invalid", err.Error())
	case errors.Is(err, enrich.ErrNoModel):
		return problem(http.StatusUnprocessableEntity, "no_model", "No model assigned to Identify")
	case errors.Is(err, ai.ErrKey):
		return problem(http.StatusUnprocessableEntity, "seal_key", "Configure HBOX_AI_SEAL_KEY to store source secrets")
	case errors.As(err, &ceiling):
		return problem(http.StatusUnprocessableEntity, "ceiling:"+ceiling.Which, "Enrichment spending limit reached")
	case errors.Is(err, enrich.ErrUnpriced):
		return problem(http.StatusUnprocessableEntity, "unpriced", "A price is required under a spending limit")
	default:
		return err
	}
}

// REST sessions and keys have no delegated OAuth scopes. Cable access also
// depends on the membership and the credential scope installed by SetUserCtx.
func (ctrl *V1Controller) enrichCaller(r *http.Request) (services.EnrichCaller, error) {
	auth := services.NewContext(r.Context())
	who := repo.EnrichInitiator{UserID: auth.UID, CredentialKind: "session", Scopes: []string{}, IdentifierAccess: r.URL.Query().Get("identifiers") == "true"}
	if id, ok := auth.Value(services.ContextWorkloadIdentity).(uuid.UUID); ok {
		who.CredentialKind, who.CredentialID, who.IdentifierAccess = "workload", &id, false
	} else if services.IsAPIKeyAuth(auth) {
		id, ok := auth.Value(services.ContextAPIKeyID).(uuid.UUID)
		if !ok || id == uuid.Nil {
			return services.EnrichCaller{}, services.ErrEnrichForbidden
		}
		who.CredentialKind, who.CredentialID = "api_key", &id
	}
	c := services.EnrichCaller{GroupID: auth.GID, Initiator: who}
	group, err := ctrl.repo.Groups.GroupByID(auth, auth.GID)
	if err != nil || !group.CablesEnabled {
		return c, err
	}
	for _, write := range []bool{true, false} {
		err = ctrl.repo.Groups.CableAccess(auth, auth.GID, write)
		if err == nil {
			c.CableRead = true
			c.Initiator.CableAccess = write
			break
		}
		if !errors.Is(err, repo.ErrCableAccess) {
			return c, err
		}
	}
	return c, nil
}

func enrichCommand[T any](ctrl *V1Controller, status int, fn func(*http.Request, services.EnrichCaller) (T, error)) errchain.HandlerFunc {
	h := adapters.Command(func(r *http.Request) (T, error) {
		c, err := ctrl.enrichCaller(r)
		if err != nil {
			var zero T
			return zero, err
		}
		return fn(r, c)
	}, status)
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		return enrichError(h(w, r))
	})
}

func enrichBody(r *http.Request, in any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(in) != nil || dec.Decode(new(any)) != io.EOF {
		return validate.NewRequestError(enrichProblem{"invalid", "Malformed enrichment request"}, http.StatusBadRequest)
	}
	return nil
}

func enrichByID[T any](ctrl *V1Controller, fn func(context.Context, services.EnrichCaller, uuid.UUID) (T, error)) errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (T, error) {
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			var zero T
			return zero, err
		}
		return fn(r.Context(), c, id)
	})
}

func enrichPage(r *http.Request) (int, int, error) {
	page, size := 1, 50
	for key, dest := range map[string]*int{"page": &page, "pageSize": &size} {
		if raw := r.URL.Query().Get(key); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || n < 1 {
				return 0, 0, repo.ErrEnrichInvalid
			}
			*dest = int(n)
		}
	}
	if size > 200 {
		return 0, 0, repo.ErrEnrichInvalid
	}
	return page, size, nil
}

func enrichPageByID[T any](ctrl *V1Controller, fn func(context.Context, services.EnrichCaller, uuid.UUID, int, int) (T, error)) errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (T, error) {
		var zero T
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return zero, err
		}
		page, size, err := enrichPage(r)
		if err != nil {
			return zero, err
		}
		return fn(r.Context(), c, id, page, size)
	})
}

func (ctrl *V1Controller) enrichControl(fn func(context.Context, services.EnrichCaller, uuid.UUID) error) errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusNoContent, func(r *http.Request, c services.EnrichCaller) (struct{}, error) {
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return struct{}{}, err
		}
		// A state transition alone cannot distinguish a missing batch from an inactive one.
		if _, err = ctrl.svc.Enrich.Batch(r.Context(), c, id); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, fn(r.Context(), c, id)
	})
}

// HandleEnrichSettingsGet godoc
//
//	@Summary	Get enrichment settings (owners only)
//	@Tags		Enrichment
//	@Produce	json
//	@Success	200					{object}	repo.EnrichSettings
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/settings [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSettingsGet() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (repo.EnrichSettings, error) {
		return ctrl.svc.Enrich.Settings(r.Context(), c)
	})
}

// HandleEnrichSettingsPut godoc
//
//	@Summary	Save enrichment settings with the last read version (owners only)
//	@Tags		Enrichment
//	@Produce	json
//	@Accept		json
//	@Param		payload				body		repo.EnrichSettings	true	"Request"
//	@Success	200					{object}	repo.EnrichSettings
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/settings [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSettingsPut() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (repo.EnrichSettings, error) {
		var zero repo.EnrichSettings
		var in repo.EnrichSettings
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		if _, err := ctrl.svc.Enrich.SaveSettings(r.Context(), c, in.Version, in); err != nil {
			return zero, err
		}
		return ctrl.svc.Enrich.Settings(r.Context(), c)
	})
}

func enrichSources() []sources.SourceInfo { return sources.Catalog() }

// HandleEnrichSources godoc
//
//	@Summary	List research sources and prices
//	@Tags		Enrichment
//	@Produce	json
//	@Success	200					{array}		sources.SourceInfo
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/sources [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSources() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(_ *http.Request, _ services.EnrichCaller) ([]sources.SourceInfo, error) {
		return enrichSources(), nil
	})
}

// HandleEnrichSecretPut godoc
//
//	@Summary	Store a source secret
//	@Tags		Enrichment
//	@Produce	json
//	@Param		name	path	string	true	"Source name"
//	@Accept		json
//	@Param		payload				body	EnrichSecret	true	"Request"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/secrets/{name} [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSecretPut() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusNoContent, func(r *http.Request, c services.EnrichCaller) (struct{}, error) {
		var zero struct{}
		var in EnrichSecret
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		return zero, ctrl.svc.Enrich.SetSourceSecret(r.Context(), c, chi.URLParam(r, "name"), in.Value)
	})
}

// HandleEnrichSecretDelete godoc
//
//	@Summary	Delete a source secret
//	@Tags		Enrichment
//	@Produce	json
//	@Param		name				path	string	true	"Source name"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/secrets/{name} [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSecretDelete() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusNoContent, func(r *http.Request, c services.EnrichCaller) (struct{}, error) {
		return struct{}{}, ctrl.svc.Enrich.DeleteSourceSecret(r.Context(), c, chi.URLParam(r, "name"))
	})
}

// HandleEnrichEstimate godoc
//
//	@Summary	Estimate a selection
//	@Tags		Enrichment
//	@Produce	json
//	@Accept		json
//	@Param		payload				body		services.StartInput	true	"Request"
//	@Success	200					{object}	services.Estimate
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/estimate [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichEstimate() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (services.Estimate, error) {
		var zero services.Estimate
		var in services.StartInput
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		return ctrl.svc.Enrich.Estimate(r.Context(), c, in)
	})
}

// HandleEnrichStart godoc
//
//	@Summary	Start an enrichment batch
//	@Tags		Enrichment
//	@Produce	json
//	@Accept		json
//	@Param		payload				body		services.StartInput	true	"Request"
//	@Param		identifiers			query		bool				false	"Include identifiers when permitted"
//	@Success	201					{object}	repo.EnrichBatch
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichStart() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusCreated, func(r *http.Request, c services.EnrichCaller) (repo.EnrichBatch, error) {
		var zero repo.EnrichBatch
		var in services.StartInput
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		// Validate selection before model resolution, including on unconfigured collections.
		if _, _, err := ctrl.repo.Enrich.SelectionCounts(r.Context(), c.GroupID, repo.EnrichBatchCreate{ItemIDs: in.ItemIDs}); err != nil {
			return zero, err
		}
		return ctrl.svc.Enrich.Start(r.Context(), c, in)
	})
}

// HandleEnrichBatches godoc
//
//	@Summary	List enrichment batches
//	@Tags		Enrichment
//	@Produce	json
//	@Param		page				query		int	false	"Page (default 1)"
//	@Param		pageSize			query		int	false	"Rows per page (1 to 200, default 50)"
//	@Success	200					{object}	repo.PaginationResult[repo.EnrichBatch]
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichBatches() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (repo.PaginationResult[repo.EnrichBatch], error) {
		page, size, err := enrichPage(r)
		if err != nil {
			return repo.PaginationResult[repo.EnrichBatch]{}, err
		}
		return ctrl.svc.Enrich.Batches(r.Context(), c, page, size)
	})
}

// HandleEnrichBatch godoc
//
//	@Summary	Get batch progress
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Success	200					{object}	repo.EnrichBatch
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichBatch() errchain.HandlerFunc {
	return enrichByID(ctrl, ctrl.svc.Enrich.Batch)
}

// HandleEnrichRuns godoc
//
//	@Summary	List batch runs
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		page				query		int		false	"Page (default 1)"
//	@Param		pageSize			query		int		false	"Rows per page (1 to 200, default 50)"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{object}	repo.PaginationResult[repo.EnrichRun]
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id}/runs [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichRuns() errchain.HandlerFunc {
	return enrichPageByID(ctrl, ctrl.svc.Enrich.Runs)
}

// HandleEnrichRun godoc
//
//	@Summary	Get a run and its decisions
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{object}	repo.EnrichRun
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/runs/{id} [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichRun() errchain.HandlerFunc {
	return enrichByID(ctrl, ctrl.svc.Enrich.Run)
}

// HandleEnrichAttempts godoc
//
//	@Summary	List attempts for a run
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		page				query		int		false	"Page (default 1)"
//	@Param		pageSize			query		int		false	"Rows per page (1 to 200, default 50)"
//	@Success	200					{object}	repo.PaginationResult[repo.EnrichAttempt]
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/runs/{id}/attempts [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichAttempts() errchain.HandlerFunc {
	return enrichPageByID(ctrl, ctrl.svc.Enrich.Attempts)
}

// HandleEnrichTranscript godoc
//
//	@Summary	Read an attempt transcript
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{array}		repo.EnrichTranscriptEvent
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/attempts/{id}/transcript [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichTranscript() errchain.HandlerFunc {
	return enrichByID(ctrl, ctrl.svc.Enrich.Transcript)
}

// HandleEnrichItemRuns godoc
//
//	@Summary	List earlier runs for an item
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		page				query		int		false	"Page (default 1)"
//	@Param		pageSize			query		int		false	"Rows per page (1 to 200, default 50)"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{object}	repo.PaginationResult[repo.EnrichRun]
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/enrichment/runs [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichItemRuns() errchain.HandlerFunc {
	return enrichPageByID(ctrl, ctrl.svc.Enrich.ItemRuns)
}

// HandleEnrichItemStatus godoc
//
//	@Summary	Get current item enrichment status
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{object}	services.ItemStatus
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/entities/{id}/enrichment [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichItemStatus() errchain.HandlerFunc {
	return enrichByID(ctrl, ctrl.svc.Enrich.ItemStatus)
}

// HandleEnrichUndo godoc
//
//	@Summary	Undo unchanged fields from a run
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path		string	true	"Resource UUID"
//	@Success	200					{object}	enrich.UndoReport
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/runs/{id}/undo [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichUndo() errchain.HandlerFunc {
	return enrichByID(ctrl, ctrl.svc.Enrich.Undo)
}

// HandleEnrichPause godoc
//
//	@Summary	Pause a batch
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path	string	true	"Resource UUID"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id}/pause [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichPause() errchain.HandlerFunc {
	return ctrl.enrichControl(ctrl.svc.Enrich.Pause)
}

// HandleEnrichResume godoc
//
//	@Summary	Resume a batch
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path	string	true	"Resource UUID"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id}/resume [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichResume() errchain.HandlerFunc {
	return ctrl.enrichControl(ctrl.svc.Enrich.Resume)
}

// HandleEnrichCancel godoc
//
//	@Summary	Cancel a batch
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id					path	string	true	"Resource UUID"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id}/cancel [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichCancel() errchain.HandlerFunc {
	return ctrl.enrichControl(ctrl.svc.Enrich.Cancel)
}

// HandleEnrichQuestions godoc
//
//	@Summary	List enrichment questions
//	@Tags		Enrichment
//	@Produce	json
//	@Param		state				query		string	false	"state filter"
//	@Param		batch				query		string	false	"batch filter"
//	@Param		item				query		string	false	"item filter"
//	@Param		key					query		string	false	"key filter"
//	@Param		identifiers			query		bool	false	"Include identifiers when permitted"
//	@Success	200					{array}		repo.EnrichQuestion
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/questions [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichQuestions() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) ([]repo.EnrichQuestion, error) {
		query := r.URL.Query()
		f := repo.EnrichQuestionFilter{State: query.Get("state"), Key: query.Get("key")}
		if raw := query.Get("batch"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, repo.ErrEnrichInvalid
			}
			if _, err = ctrl.svc.Enrich.Batch(r.Context(), c, id); err != nil {
				return nil, err
			}
			f.BatchID = &id
		}
		if raw := query.Get("item"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, repo.ErrEnrichInvalid
			}
			if _, err = ctrl.repo.Entities.GetOneByGroup(r.Context(), c.GroupID, id); err != nil {
				return nil, err
			}
			f.EntityID = &id
		}
		return ctrl.svc.Enrich.Questions(r.Context(), c, f)
	})
}

// HandleEnrichAnswer godoc
//
//	@Summary	Answer one question
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id	path	string	true	"Resource UUID"
//	@Accept		json
//	@Param		payload				body		repo.AnswerInput	true	"Request"
//	@Param		identifiers			query		bool				false	"Include identifiers when permitted"
//	@Success	200					{object}	repo.EnrichQuestion
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/questions/{id}/answer [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichAnswer() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (repo.EnrichQuestion, error) {
		var zero repo.EnrichQuestion
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return zero, err
		}
		var in repo.AnswerInput
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		return ctrl.svc.Enrich.Answer(r.Context(), c, id, in)
	})
}

// HandleEnrichAnswerAll godoc
//
//	@Summary	Answer matching rename questions and return the count
//	@Tags		Enrichment
//	@Produce	json
//	@Param		id	path	string	true	"Resource UUID"
//	@Accept		json
//	@Param		payload				body		EnrichAnswerAll	true	"Request"
//	@Success	200					{integer}	int
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/batches/{id}/answer-all [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichAnswerAll() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (int, error) {
		var zero int
		id, err := adapters.RouteUUID(r, "id")
		if err != nil {
			return zero, err
		}
		var in EnrichAnswerAll
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		return ctrl.svc.Enrich.AnswerAll(r.Context(), c, id, in.Key, in.Choice)
	})
}

// HandleEnrichCacheDelete godoc
//
//	@Summary	Clear the collection's product research cache (owners only)
//	@Tags		Enrichment
//	@Produce	json
//	@Success	200	{integer}	int	"Number of entries removed"
//	@Security	Bearer
//	@Router		/v1/enrichment/cache [delete]
func (ctrl *V1Controller) HandleEnrichCacheDelete() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (int, error) {
		return ctrl.svc.Enrich.ClearProductCache(r.Context(), c)
	})
}

// EnrichSecrets is a write-only set of source credentials.
type EnrichSecrets struct {
	Values map[string]string `json:"values"`
}

// HandleEnrichSecretsPut godoc
//
//	@Summary	Store all source credentials
//	@Tags		Enrichment
//	@Produce	json
//	@Param		name	path	string	true	"Source name"
//	@Accept		json
//	@Param		payload				body	EnrichSecrets	true	"Request"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/sources/{name}/secrets [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSecretsPut() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusNoContent, func(r *http.Request, c services.EnrichCaller) (struct{}, error) {
		var zero struct{}
		var in EnrichSecrets
		if err := enrichBody(r, &in); err != nil {
			return zero, err
		}
		names := sources.Credentials(chi.URLParam(r, "name"))
		if len(names) != len(in.Values) {
			return zero, repo.ErrEnrichInvalid
		}
		for _, name := range names {
			if _, ok := in.Values[name]; !ok {
				return zero, repo.ErrEnrichInvalid
			}
		}
		return zero, ctrl.svc.Enrich.SetSourceSecrets(r.Context(), c, in.Values)
	})
}

// HandleEnrichSecretsDelete godoc
//
//	@Summary	Delete all source credentials
//	@Tags		Enrichment
//	@Produce	json
//	@Param		name				path	string	true	"Source name"
//	@Success	204					"No content"
//	@Failure	400,403,404,409,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/sources/{name}/secrets [delete]
//	@Security	Bearer
func (ctrl *V1Controller) HandleEnrichSecretsDelete() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusNoContent, func(r *http.Request, c services.EnrichCaller) (struct{}, error) {
		return struct{}{}, ctrl.svc.Enrich.DeleteSourceSecrets(r.Context(), c, sources.Credentials(chi.URLParam(r, "name")))
	})
}

// HandleRevaluePreview godoc
//
//	@Summary	Preview stale market estimates
//	@Tags		Enrichment
//	@Produce	json
//	@Success	200		{object}	services.RevaluePreview
//	@Failure	403,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/revalue [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleRevaluePreview() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusOK, func(r *http.Request, c services.EnrichCaller) (services.RevaluePreview, error) {
		return ctrl.svc.Enrich.PreviewRevaluation(r.Context(), c)
	})
}

// HandleStartRevaluation godoc
//
//	@Summary	Revalue stale market estimates
//	@Tags		Enrichment
//	@Accept		json
//	@Produce	json
//	@Param		payload		body		services.RevalueInput	true	"Options"
//	@Success	201			{object}	repo.EnrichBatch
//	@Failure	400,403,422	{object}	validate.ErrorResponse
//	@Router		/v1/enrichment/revalue [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleStartRevaluation() errchain.HandlerFunc {
	return enrichCommand(ctrl, http.StatusCreated, func(r *http.Request, c services.EnrichCaller) (repo.EnrichBatch, error) {
		var in services.RevalueInput
		if err := enrichBody(r, &in); err != nil {
			return repo.EnrichBatch{}, err
		}
		return ctrl.svc.Enrich.StartRevaluation(r.Context(), c, in)
	})
}
