package providers

import (
	"context"
	"errors"
	"mime"
	"net/http"

	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type LoginForm struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	StayLoggedIn bool   `json:"stayLoggedIn"`
}

type preparedLoginFormKey struct{}

type preparedLoginForm struct {
	form LoginForm
	err  error
}

// PrepareLoginForm decodes a local login request once; the rate limiter and
// provider use the same account identity and the same validation result.
func PrepareLoginForm(r *http.Request) (*http.Request, string) {
	form, err := getLoginForm(r)
	ctx := context.WithValue(r.Context(), preparedLoginFormKey{}, preparedLoginForm{form, err})
	return r.WithContext(ctx), form.Username
}

func getLoginForm(r *http.Request) (LoginForm, error) {
	if prepared, ok := r.Context().Value(preparedLoginFormKey{}).(preparedLoginForm); ok {
		return prepared.form, prepared.err
	}
	loginForm := LoginForm{}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return loginForm, errors.New("invalid content type")
	}

	switch mediaType {
	case "application/x-www-form-urlencoded":
		err := r.ParseForm()
		if err != nil {
			return loginForm, errors.New("failed to parse form")
		}

		loginForm.Username = r.PostFormValue("username")
		loginForm.Password = r.PostFormValue("password")
		loginForm.StayLoggedIn = r.PostFormValue("stayLoggedIn") == "true"
	case "application/json":
		err := server.Decode(r, &loginForm)
		if err != nil {
			log.Err(err).Msg("failed to decode login form")
			return loginForm, errors.New("failed to decode login form")
		}
	default:
		return loginForm, errors.New("invalid content type")
	}


	if loginForm.Username == "" || loginForm.Password == "" {
		return loginForm, validate.NewFieldErrors(
			validate.FieldError{
				Field: "username",
				Error: "username or password is empty",
			},
			validate.FieldError{
				Field: "password",
				Error: "username or password is empty",
			},
		)
	}

	return loginForm, nil
}
