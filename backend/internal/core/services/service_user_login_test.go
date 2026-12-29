package services

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// TestLogin_EndToEnd verifies that after the account-enumeration timing fix,
// legitimate login still works and every rejection path returns the same generic
// error, regardless of whether the account exists.
func TestLogin_EndToEnd(t *testing.T) {
	ctx := context.Background()

	const password = "correct-horse-battery-staple"
	reg := UserRegistration{
		Name:     fk.Str(8),
		Email:    fk.Email(),
		Password: password,
	}
	_, err := tSvc.User.RegisterUser(ctx, reg)
	require.NoError(t, err)

	t.Run("valid credentials succeed", func(t *testing.T) {
		tok, err := tSvc.User.Login(ctx, reg.Email, password, false)
		require.NoError(t, err)
		assert.NotEmpty(t, tok.Raw)
	})

	t.Run("wrong password is rejected with generic error", func(t *testing.T) {
		_, err := tSvc.User.Login(ctx, reg.Email, "wrong-password", false)
		require.Error(t, err)
		assert.ErrorIs(t, err, ErrorInvalidLogin)
	})

	t.Run("nonexistent user is rejected with the same generic error", func(t *testing.T) {
		_, err := tSvc.User.Login(ctx, "does-not-exist@example.test", "any-password", false)
		require.Error(t, err)
		assert.ErrorIs(t, err, ErrorInvalidLogin)
	})
}

func recordCredentialSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		require.NoError(t, provider.Shutdown(context.Background()))
	})
	return recorder
}

func TestLoginRejectedPathsPerformPasswordComparison(t *testing.T) {
	ctx := t.Context()
	passwordOnly := newTestUserWithPassword(t, "comparison-fixture-password")
	group, err := tRepos.Groups.GroupCreate(ctx, "Passwordless fixture", uuid.Nil)
	require.NoError(t, err)
	passwordless := uuid.NewString() + "@example.invalid"
	_, err = tRepos.Users.Create(ctx, repo.UserCreate{
		Name: "Passwordless account", Email: passwordless, DefaultGroupID: group.ID,
	})
	require.NoError(t, err)

	for _, tc := range []struct {
		name, email string
		dummy       bool
	}{
		{"missing identity", uuid.NewString() + "@example.invalid", true},
		{"passwordless identity", passwordless, true},
		{"wrong password", passwordOnly.Email, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := recordCredentialSpans(t)
			_, err := tSvc.User.Login(ctx, tc.email, "test-incorrect-password", false)
			require.ErrorIs(t, err, ErrorInvalidLogin)

			parents := map[trace.SpanID]string{}
			var comparison sdktrace.ReadOnlySpan
			for _, span := range recorder.Ended() {
				parents[span.SpanContext().SpanID()] = span.Name()
				require.NotEqual(t, "hasher.CheckPasswordHash.bcrypt", span.Name())
				if span.Name() == "hasher.CheckPasswordHash" {
					require.Nil(t, comparison)
					comparison = span
				}
			}
			require.NotNil(t, comparison)
			wantParent := "service.UserService.Login"
			if tc.dummy {
				wantParent += ".timingDummy"
			}
			require.Equal(t, wantParent, parents[comparison.Parent().SpanID()])
			attrs := make(map[attribute.Key]attribute.Value)
			for _, attr := range comparison.Attributes() {
				attrs[attr.Key] = attr.Value
			}
			require.Equal(t, attribute.BoolValue(true), attrs["password.argon2.decode_ok"])
			require.Equal(t, attribute.BoolValue(true), attrs["password.argon2.compare_ok"])
			require.Equal(t, attribute.BoolValue(false), attrs["password.match"])
			require.Equal(t, attribute.StringValue("rejected_argon2_mismatch_and_not_bcrypt"), attrs["password.outcome"])
		})
	}
}
