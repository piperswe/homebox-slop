package v1

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/sysadminsmedia/homebox/backend/internal/ai"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
	"github.com/sysadminsmedia/homebox/backend/internal/web/adapters"
)

// AIVersion is the optimistic concurrency token for all owner edits.
type AIVersion struct {
	Version int64 `json:"version"`
}

// AIDraft is the uncommitted connection and profile configuration.
type AIDraft struct {
	AIVersion
	Draft ai.Settings `json:"draft"`
}

// AICredential has no corresponding read DTO.
type AICredential struct {
	AIVersion
	Secret string `json:"secret"`
}

// AIRefresh requests one credential-scoped listing.
type AIRefresh struct {
	Draft bool `json:"draft"`
	Force bool `json:"force"`
}

// AIQueued distinguishes a new job from an existing refresh or backoff.
type AIQueued struct {
	Queued bool `json:"queued"`
}

// AIOverride requires an audit reason, including on reset.
type AIOverride struct {
	AIVersion
	Field  string `json:"field"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

// AIProbe requires explicit consent before sending synthetic inputs.
type AIProbe struct {
	AIVersion
	Feature  string   `json:"feature"`
	Consent  bool     `json:"consent"`
	Profiles []string `json:"profiles"`
}

// AIPlan selects the saved draft or previous approved revision.
type AIPlan struct {
	AIVersion
	Rollback bool `json:"rollback"`
}

func aiError(err error) error {
	// A named problem holds no submitted data, so it may reach the owner in
	// place of the bare sentinel. The status still follows the sentinel.
	var named *ai.Problem
	problem := func(sentinel error) error {
		if errors.As(err, &named) {
			return named
		}
		return sentinel
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ai.ErrConflict):
		return validate.NewRequestError(problem(ai.ErrConflict), http.StatusConflict)
	case errors.Is(err, ai.ErrPolicy):
		return validate.NewRequestError(problem(ai.ErrPolicy), http.StatusForbidden)
	case errors.Is(err, ai.ErrMissing):
		return validate.NewRequestError(problem(ai.ErrMissing), http.StatusNotFound)
	case errors.Is(err, ai.ErrInvalid):
		return validate.NewRequestError(problem(ai.ErrInvalid), http.StatusUnprocessableEntity)
	case errors.Is(err, ai.ErrProbeBudget):
		return validate.NewRequestError(problem(err), http.StatusBadRequest)
	case errors.Is(err, ai.ErrProbe), errors.Is(err, ai.ErrConnectionTimeout):
		return validate.NewRequestError(problem(err), http.StatusUnprocessableEntity)
	case errors.Is(err, ai.ErrQuota), errors.Is(err, ai.ErrCapacity), errors.Is(err, ai.ErrBudget):
		return validate.NewRequestError(err, http.StatusTooManyRequests)
	case errors.Is(err, ai.ErrAccounting):
		return validate.NewRequestError(ai.ErrAccounting, http.StatusServiceUnavailable)
	case errors.Is(err, ai.ErrReservation):
		return validate.NewRequestError(ai.ErrReservation, http.StatusServiceUnavailable)
	default:
		return validate.NewRequestError(ai.ErrProvider, http.StatusServiceUnavailable)
	}
}

func aiAction[I, O any](ctrl *V1Controller, fn func(*http.Request, *ai.Runtime, services.Context, ai.Scope, string, I) (O, error)) errchain.HandlerFunc {
	h := adapters.Command(func(r *http.Request) (O, error) {
		var input I
		var zero O
		if ctrl.svc.AI == nil {
			return zero, aiError(ai.ErrPolicy)
		}
		if r.Method != http.MethodGet {
			dec := json.NewDecoder(r.Body)
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
				return zero, aiError(ai.ErrInvalid)
			}
		}
		auth := services.NewContext(r.Context())
		result, err := fn(r, ctrl.svc.AI, auth, ai.Scope{Group: auth.GID, Actor: auth.UID}, chi.URLParam(r, "id"), input)
		return result, aiError(err)
	}, http.StatusOK)
	return privateGarageResponse(func(w http.ResponseWriter, r *http.Request) error {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		return h(w, r)
	})
}

// HandleAIState godoc
//
//	@Summary	Get AI configuration and migration preview
//	@Tags		AI
//	@Produce	json
//	@Success	200	{object}	ai.Administration
//	@Router		/v1/groups/ai [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIState() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, _ struct{}) (ai.Administration, error) {
		return rt.Administration(ctx, scope)
	})
}

// HandleAIProviders godoc
//
//	@Summary	Get provider descriptors and available features
//	@Tags		AI
//	@Produce	json
//	@Success	200	{object}	ai.Setup
//	@Router		/v1/groups/ai/providers [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIProviders() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, _ services.Context, scope ai.Scope, _ string, _ struct{}) (ai.Setup, error) {
		return rt.Setup(scope), nil
	})
}

// HandleAIDraft godoc
//
//	@Summary	Save a draft
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body		AIDraft	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/draft [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIDraft() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, in AIDraft) (AIVersion, error) {
		v, err := rt.SaveDraft(ctx, scope, in.Version, in.Draft)
		return AIVersion{v}, err
	})
}

// HandleAICredential godoc
//
//	@Summary	Rotate a draft credential
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string			true	"Scoped resource ID"
//	@Param		input	body		AICredential	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/connections/{id}/credentials [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAICredential() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, in AICredential) (AIVersion, error) {
		v, err := rt.SetCredential(ctx, scope, in.Version, id, in.Secret)
		return AIVersion{v}, err
	})
}

// HandleAIDisable godoc
//
//	@Summary	Immediately disable a connection
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string		true	"Scoped resource ID"
//	@Param		input	body		AIVersion	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/connections/{id}/disable [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIDisable() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, in AIVersion) (AIVersion, error) {
		v, err := rt.Disable(ctx, scope, in.Version, id)
		return AIVersion{v}, err
	})
}

// HandleAIModels godoc
//
//	@Summary	Read a connection catalog
//	@Tags		AI
//	@Produce	json
//	@Param		id		path		string	true	"Scoped resource ID"
//	@Param		draft	query		boolean	false	"Catalog scope and pagination"
//	@Param		offset	query		int		false	"Catalog scope and pagination"
//	@Param		limit	query		int		false	"Catalog scope and pagination"
//	@Success	200		{object}	ai.Catalog
//	@Router		/v1/groups/ai/connections/{id}/models [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIModels() errchain.HandlerFunc {
	return aiAction(ctrl, func(r *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, _ struct{}) (ai.Catalog, error) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit == 0 {
			limit = 100
		}
		return rt.Models(ctx, scope, id, q.Get("draft") == "true", offset, limit)
	})
}

// HandleAIRefresh godoc
//
//	@Summary	Refresh a connection catalog
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string		true	"Scoped resource ID"
//	@Param		input	body		AIRefresh	true	"Request"
//	@Success	200		{object}	AIQueued
//	@Router		/v1/groups/ai/connections/{id}/models [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIRefresh() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, in AIRefresh) (AIQueued, error) {
		queued, err := rt.RefreshModels(ctx, scope, id, in.Draft, in.Force)
		return AIQueued{queued}, err
	})
}

// HandleAIOverride godoc
//
//	@Summary	Set or reset a capability override
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string		true	"Scoped resource ID"
//	@Param		input	body		AIOverride	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/profiles/{id}/overrides [put]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIOverride() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, in AIOverride) (AIVersion, error) {
		v, err := rt.SetOverride(ctx, scope, in.Version, id, in.Field, in.Value, in.Reason)
		return AIVersion{v}, err
	})
}

// HandleAIProbe godoc
//
//	@Summary	Test a model with synthetic inputs
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		id		path		string	true	"Scoped resource ID"
//	@Param		input	body		AIProbe	true	"Request"
//	@Success	200		{object}	ai.Evidence
//	@Router		/v1/groups/ai/profiles/{id}/probe [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIProbe() errchain.HandlerFunc {
	return aiTest(ctrl, func(ctx context.Context, rt *ai.Runtime, scope ai.Scope, id string, in AIProbe) (ai.Evidence, error) {
		return rt.Probe(ctx, scope, in.Version, in.Feature, id, in.Consent)
	})
}

// aiTest runs a capability test under a deadline known before the first
// provider call: every request running into its connection
// timeout. The response gets the same time, whatever the server's write
// timeout, and a test that could not finish in time is refused up front.
func aiTest[O any](ctrl *V1Controller, run func(context.Context, *ai.Runtime, ai.Scope, string, AIProbe) (O, error)) errchain.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, id string, in AIProbe) (O, error) {
			var zero O
			if !in.Consent {
				return zero, ai.ErrPolicy
			}
			ids := in.Profiles
			if id != "" {
				ids = []string{id}
			}
			budget, err := rt.ProbeBudget(ctx, scope, in.Version, in.Feature, ids)
			if err != nil {
				return zero, err
			}
			if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(budget)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return zero, err
			}
			bounded, cancel := context.WithTimeout(ctx, budget)
			defer cancel()
			return run(bounded, rt, scope, id, in)
		})(w, r)
	}
}

// HandleAICompare godoc
//
//	@Summary	Compare profiles on synthetic inputs
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body	AIProbe	true	"Request"
//	@Success	200		{array}	ai.Evidence
//	@Router		/v1/groups/ai/compare [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAICompare() errchain.HandlerFunc {
	return aiTest(ctrl, func(ctx context.Context, rt *ai.Runtime, scope ai.Scope, _ string, in AIProbe) ([]ai.Evidence, error) {
		return rt.Compare(ctx, scope, in.Version, in.Feature, in.Profiles, in.Consent)
	})
}

// HandleAIPlan godoc
//
//	@Summary	Preview a publication or rollback
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body		AIPlan	true	"Request"
//	@Success	200		{object}	ai.Impact
//	@Router		/v1/groups/ai/plan [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIPlan() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, in AIPlan) (ai.Impact, error) {
		return rt.Plan(ctx, scope, in.Version, in.Rollback)
	})
}

// HandleAIApply godoc
//
//	@Summary	Approve a checked publication
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body		ai.Approval	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/apply [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIApply() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, in ai.Approval) (AIVersion, error) {
		v, err := rt.Apply(ctx, scope, in, false)
		return AIVersion{v}, err
	})
}

// HandleAIRollback godoc
//
//	@Summary	Restore the previous approved revision
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body		ai.Approval	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/rollback [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIRollback() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, in ai.Approval) (AIVersion, error) {
		v, err := rt.Apply(ctx, scope, in, true)
		return AIVersion{v}, err
	})
}

// HandleAIUsage godoc
//
//	@Summary	Get aggregate usage
//	@Tags		AI
//	@Produce	json
//	@Param		from		query	string	false	"Usage filter"
//	@Param		to			query	string	false	"Usage filter"
//	@Param		principal	query	string	false	"Usage filter"
//	@Success	200			{array}	ai.Usage
//	@Router		/v1/groups/ai/usage [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIUsage() errchain.HandlerFunc {
	return aiAction(ctrl, func(r *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, _ struct{}) ([]ai.Usage, error) {
		q := r.URL.Query()
		scope.Actor = uuid.Nil
		if v := q.Get("principal"); v != "" {
			parsed, err := uuid.Parse(v)
			if err != nil {
				return nil, ai.InvalidMember()
			}
			scope.Actor = parsed
		}
		return rt.UsageRange(ctx, scope, q.Get("from"), q.Get("to"))
	})
}

// HandleAIJob godoc
//
//	@Summary	Control an index build
//	@Tags		AI
//	@Produce	json
//	@Accept		json
//	@Param		input	body		ai.JobCommand	true	"Request"
//	@Success	200		{object}	AIVersion
//	@Router		/v1/groups/ai/index/jobs [post]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIJob() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, in ai.JobCommand) (AIVersion, error) {
		v, err := rt.Command(ctx, scope, in)
		return AIVersion{v}, err
	})
}

// HandleAIProgress godoc
//
//	@Summary	Get index job progress
//	@Tags		AI
//	@Produce	json
//	@Success	200	{object}	ai.JobProgress
//	@Router		/v1/groups/ai/index/jobs [get]
//	@Security	Bearer
func (ctrl *V1Controller) HandleAIProgress() errchain.HandlerFunc {
	return aiAction(ctrl, func(_ *http.Request, rt *ai.Runtime, ctx services.Context, scope ai.Scope, _ string, _ struct{}) (ai.JobProgress, error) {
		return rt.Job(ctx, scope.Group)
	})
}
