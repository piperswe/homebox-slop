package adapters

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"

	"github.com/pkg/errors"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorilla/schema"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

var queryDecoder = schema.NewDecoder()

func DecodeQuery[T any](r *http.Request) (T, error) {
	var v T
	query := r.URL.Query()
	// Authentication and tenant selection already consume these routing parameters.
	query.Del("access_token")
	query.Del("tenant")
	err := queryDecoder.Decode(&v, query)
	if err != nil {
		return v, validate.NewRequestError(errors.Wrap(err, "query decoding error"), http.StatusBadRequest)
	}

	err = validate.Check(v)
	if err != nil {
		return v, errors.Wrap(err, "validation error")
	}

	return v, runValidator(&v)
}

type Validator interface {
	Validate() error
}

type requestBodyReader struct {
	io.Reader
	failure error
}

func (r *requestBodyReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && r.failure == nil {
		r.failure = err
	}
	return n, err
}

// DecodeJSON distinguishes invalid JSON values from failures reading the
// request stream, including errors returned by custom unmarshaling methods.
func DecodeJSON(r *http.Request, dest any) error {
	if r.Body == nil {
		return validate.NewRequestError(errors.New("request body is required"), http.StatusBadRequest)
	}
	body := requestBodyReader{Reader: r.Body}
	err := json.NewDecoder(&body).Decode(dest)
	if err == nil {
		return nil
	}
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		return validate.NewRequestError(errors.New("request body is too large"), http.StatusRequestEntityTooLarge)
	}
	if body.failure != nil {
		return body.failure
	}
	return validate.NewRequestError(errors.New("invalid JSON request body"), http.StatusBadRequest)
}

func DecodeBody[T any](r *http.Request) (T, error) {
	var val T

	err := DecodeJSON(r, &val)
	if err != nil {
		return val, err
	}

	err = validate.Check(val)
	if err != nil {
		return val, err
	}

	err = runValidator(&val)
	return val, err
}

func runValidator[T any](val *T) error {
	validator, ok := any(*val).(Validator)
	if !ok {
		validator, ok = any(val).(Validator)
	}
	if !ok {
		return nil
	}
	rv := reflect.ValueOf(validator)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return nil
	}
	err := validator.Validate()
	if err == nil || validate.IsFieldError(err) || validate.IsRequestError(err) ||
		validate.IsUnauthorizedError(err) || validate.IsInvalidRouteKeyError(err) {
		return err
	}
	return validate.NewRequestError(errors.Wrap(err, "validation error"), http.StatusBadRequest)
}

func RouteUUID(r *http.Request, key string) (uuid.UUID, error) {
	ID, err := uuid.Parse(chi.URLParam(r, key))
	if err != nil {
		return uuid.Nil, validate.NewRouteKeyError(key)
	}
	return ID, nil
}
