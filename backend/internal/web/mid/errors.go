package mid

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type ErrorResponse struct {
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
	// Code names the reason for clients that choose their own message. Field
	// and Params come with it for errors that implement validate.Problem.
	Code   string            `json:"code,omitempty"`
	Field  string            `json:"field,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

func Errors(log zerolog.Logger) errchain.ErrorHandler {
	return func(h errchain.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := h.ServeHTTP(w, r)
			if err != nil {
				var resp ErrorResponse
				var code int

				traceID, _ := r.Context().Value(middleware.RequestIDKey).(string)
				log.Err(err).
					Ctx(r.Context()).
					Stack().
					Str("req_id", traceID).
					Msg("ERROR occurred")

				switch {
				case validate.IsUnauthorizedError(err):
					code = http.StatusUnauthorized
					resp = ErrorResponse{
						Error: "unauthorized",
					}
				case validate.IsInvalidRouteKeyError(err):
					code = http.StatusBadRequest
					resp = ErrorResponse{
						Error: err.Error(),
					}
				case validate.IsFieldError(err):
					code = http.StatusUnprocessableEntity

					var fieldErrors validate.FieldErrors
					errors.As(err, &fieldErrors) // nolint
					resp = fieldErrorResponse(fieldErrors)
				case validate.IsRequestError(err):
					var requestError *validate.RequestError
					errors.As(err, &requestError) // nolint

					if requestError.Status == 0 {
						code = http.StatusBadRequest
					} else {
						code = requestError.Status
					}
					var fieldErrors validate.FieldErrors
					switch {
					case code == http.StatusInternalServerError:
						resp.Error = "Unknown Error"
					case errors.As(requestError.Err, &fieldErrors):
						resp = fieldErrorResponse(fieldErrors)
					default:
						resp.Error = requestError.Error()
						var p validate.Problem
						var coded interface{ ErrorCode() string }
						if errors.As(requestError.Err, &p) {
							resp.Code, resp.Field, resp.Params = p.ProblemCode(), p.ProblemPath(), p.ProblemParams()
						} else if errors.As(requestError.Err, &coded) {
							resp.Code = coded.ErrorCode()
						}
					}
				case ent.IsNotFound(err):
					resp.Error = "Not Found"
					code = http.StatusNotFound
				default:
					resp.Error = "Unknown Error"
					code = http.StatusInternalServerError
				}

				if err := server.JSON(w, code, resp); err != nil {
					log.Err(err).Ctx(r.Context()).Msg("failed to write response")
				}
			}
		})
	}
}

func fieldErrorResponse(fields validate.FieldErrors) ErrorResponse {
	resp := ErrorResponse{Error: "Validation Error", Fields: make(map[string]string, len(fields))}
	for _, field := range fields {
		resp.Fields[field.Field] = field.Error
	}
	return resp
}
