package validate

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type notifierValidationFixture struct {
	URL string `validate:"required,shoutrrr"`
}

func TestNotifierSchemaRejectsMalformedAndCustomURLs(t *testing.T) {
	for _, raw := range []string{
		"slack+https://synthetic", "smtp+https://127.0.0.1/", "generic+ftp://127.0.0.1/x",
		"slack://", "slack://%zz", "slack://synthetic?token=%zz", "SLAC\u212a://synthetic", "generic://", "generic+https:///x",
	} {
		t.Run(raw, func(t *testing.T) {
			require.Error(t, Check(notifierValidationFixture{raw}))
			require.Error(t, ValidateNotifierURL(raw, &config.NotifierConf{}))
		})
	}
}

func TestNotifierSchemaAllowsClassifiedServices(t *testing.T) {
	for _, raw := range []string{
		"mqtt://127.0.0.1:1883/fixture", "mqtts://127.0.0.1:8883/fixture",
		"hangouts://127.0.0.1/fixture", "lark://synthetic", "pagerduty://synthetic",
		"signal://127.0.0.1:8080/fixture", "logger://", "notifiarr://synthetic",
		"twilio://synthetic", "wecom://synthetic",
		"generic://http://127.0.0.1/fixture", "GENERIC+HTTP://127.0.0.1/fixture",
		"generic+https://127.0.0.1/fixture?fixture=a;b", "teams://?host=https%3A%2F%2F127.0.0.1%2Ffixture",
	} {
		t.Run(raw, func(t *testing.T) { require.NoError(t, Check(notifierValidationFixture{raw})) })
	}
}

func TestMaxBytesUsesActualLength(t *testing.T) {
	type fixture struct {
		Data []byte `validate:"max_bytes=20"`
	}
	require.NoError(t, Check(fixture{make([]byte, 20)}))
	require.Error(t, Check(fixture{make([]byte, 21)}))
	require.NoError(t, Check(struct {
		Data [3]byte `validate:"max_bytes=3"`
	}{}))
	require.Error(t, Check(struct {
		Data int `validate:"max_bytes=20"`
	}{}))
	require.Error(t, Check(struct {
		Data []int `validate:"max_bytes=20"`
	}{}))
	require.NoError(t, Check(struct {
		Data string `validate:"max_bytes=4"`
	}{"éé"}))
	require.Error(t, Check(struct {
		Data string `validate:"max_bytes=3"`
	}{"éé"}))
}
