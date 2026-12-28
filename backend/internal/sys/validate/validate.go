// Package validate provides a wrapper around the go-playground/validator package
package validate

import (
	"reflect"
	"strconv"

	"github.com/go-playground/validator/v10"
)

var validate *validator.Validate

func init() { // nolint
	validate = validator.New()
	validate.RegisterAlias("entity_field_type", "oneof=text number boolean time")

	// Ent's MaxLen checks bytes, unlike the built-in string max tag.
	if err := validate.RegisterValidation("max_bytes", func(fl validator.FieldLevel) bool {
		limit, err := strconv.Atoi(fl.Param())
		if err != nil || limit < 0 {
			return false
		}
		field := fl.Field()
		switch field.Kind() {
		case reflect.String:
			return len(field.String()) <= limit
		case reflect.Slice, reflect.Array:
			return field.Type().Elem().Kind() == reflect.Uint8 && field.Len() <= limit
		default:
			return false
		}
	}); err != nil {
		panic(err)
	}

	// Use the same classified service registry and URL syntax as the delivery
	// policy. A second allowlist drifts when supported services are added.
	err := validate.RegisterValidation("shoutrrr", func(fl validator.FieldLevel) bool {
		if fl.Field().Kind() != reflect.String {
			return false
		}
		_, _, err := parseNotifierURL(fl.Field().String())
		return err == nil
	})

	if err != nil {
		panic(err)
	}
}

// Check a struct for validation errors and returns any errors the occur. This
// wraps the validate.Struct() function and provides some error wrapping. When
// a validator.ValidationErrors is returned, it is wrapped transformed into a
// FieldErrors array and returned.
func Check(val any) error {
	err := validate.Struct(val)
	if err != nil {
		verrors, ok := err.(validator.ValidationErrors) // nolint - we know it's a validator.ValidationErrors
		if !ok {
			return err
		}

		fields := make(FieldErrors, 0, len(verrors))
		for _, verr := range verrors {
			field := FieldError{
				Field: verr.Field(),
				Error: verr.Error(),
			}

			fields = append(fields, field)
		}
		return fields
	}

	return nil
}
