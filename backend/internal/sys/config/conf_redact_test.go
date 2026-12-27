package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sentinel = redactedValue

func Test_AuthConfig_RedactsAPIKeyPepper(t *testing.T) {
	c := AuthConfig{APIKeyPepper: "super-secret-pepper"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "super-secret-pepper")
	assert.Contains(t, string(out), sentinel)
}

func Test_AuthConfig_EmptyAPIKeyPepperStaysEmpty(t *testing.T) {
	c := AuthConfig{}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), sentinel)
}

func Test_OIDCConf_RedactsClientSecret(t *testing.T) {
	c := OIDCConf{ClientID: "public-client-id", ClientSecret: "shh"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.Contains(t, string(out), "public-client-id")
	assert.NotContains(t, string(out), `"shh"`)
	assert.Contains(t, string(out), sentinel)
}

func Test_MailerConf_RedactsPassword(t *testing.T) {
	c := MailerConf{Host: "smtp.example.com", Username: "u", Password: "pw", From: "f"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), `"pw"`)
	assert.Contains(t, string(out), `"u"`)
	assert.Contains(t, string(out), sentinel)
}

func Test_Database_RedactsPasswordAndPubSubCreds(t *testing.T) {
	c := Database{
		Driver:           "postgres",
		Username:         "homebox",
		Password:         "dbpass",
		Host:             "db",
		Port:             "5432",
		Database:         "homebox",
		PubSubConnString: "postgres://pubuser:pubpass@db:5432/homebox?sslmode=disable",
	}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	s := string(out)
	assert.NotContains(t, s, "dbpass")
	assert.NotContains(t, s, "pubpass")
	assert.Contains(t, s, "pubuser", "username portion should remain visible")
	assert.Contains(t, s, sentinel)
}

func Test_Database_LeavesUncredentialedPubSubAlone(t *testing.T) {
	c := Database{PubSubConnString: "mem://{{ .Topic }}"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.Contains(t, string(out), "mem://")
}

func Test_Storage_RedactsConnStringUserinfo(t *testing.T) {
	c := Storage{ConnString: "s3://AKIA:secret@bucket.example.com/path"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "secret@bucket")
	assert.Contains(t, string(out), "REDACTED")
}

func Test_BarcodeAPIConf_RedactsToken(t *testing.T) {
	c := BarcodeAPIConf{TokenBarcodespider: "token-xyz", TokenDiscogs: "discogs-token", OpenFoodFactsContact: "contact@example.com"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "token-xyz")
	assert.NotContains(t, string(out), "discogs-token")
	assert.Contains(t, string(out), "contact@example.com")
	assert.Contains(t, string(out), sentinel)
}

func Test_OTelConfig_RedactsHeaders(t *testing.T) {
	c := OTelConfig{Headers: "Authorization=Bearer hunter2,X-Other=val"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "hunter2")
	assert.Contains(t, string(out), sentinel)
}

func Test_Config_FullMarshalRedactsAllSecrets(t *testing.T) {
	c := &Config{
		Auth:    AuthConfig{APIKeyPepper: "pepper-secret"},
		OIDC:    OIDCConf{ClientSecret: "oidc-secret"},
		Mailer:  MailerConf{Password: "mailer-secret"},
		Storage: Storage{ConnString: "s3://k:s3secret@b/p"},
		Database: Database{
			Password:         "db-secret",
			PubSubConnString: "postgres://u:pubsecret@h/d",
		},
		Barcode: BarcodeAPIConf{TokenBarcodespider: "bs-secret", TokenDiscogs: "discogs-secret"},
		Otel:    OTelConfig{Headers: "Authorization=Bearer otel-secret"},
	}

	out, err := json.MarshalIndent(c, "", "  ")
	require.NoError(t, err)

	for _, secret := range []string{
		"pepper-secret",
		"oidc-secret",
		"mailer-secret",
		"s3secret",
		"db-secret",
		"pubsecret",
		"bs-secret",
		"discogs-secret",
		"otel-secret",
	} {
		assert.NotContainsf(t, string(out), secret, "expected %q to be redacted in output", secret)
	}
}

func TestNotifierProxyCredentialsRedacted(t *testing.T) {
	raw := "http://fixture-user:fixture-password@proxy.example.test"
	encoded, err := json.Marshal(NotifierConf{ProxyURL: raw})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), raw)
	require.NotContains(t, string(encoded), "fixture-password")
	require.Contains(t, string(encoded), redactedValue)
}

func TestConnectionStringsFailClosedForMalformedAndQueryCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, raw, secret string
	}{
		{"malformed escaped password", "s3://fixture-key:fixture-bad%password@bucket.example.test", "fixture-bad%password"},
		{"unescaped slash in credentials", "s3://fixture-key:fixture-slash/password@bucket.example.test", "fixture-slash"},
		{"ambiguous parsed authority", "s3://fixture-key:987654/path@bucket.example.test", "987654"},
		{"question mark in credentials", "s3://fixture-key:765432?other@bucket.example.test", "765432"},
		{"hash in credentials", "s3://fixture-key:654321#other@bucket.example.test", "654321"},
		{"malformed mem template", "mem://fixture-user:fixture-mem-secret@{{ .Topic }}", "fixture-mem-secret"},
		{"nested endpoint URL credentials", "s3://bucket.example.test?endpoint=https%3A%2F%2Ffixture-user%3Afixture-endpoint-secret%40endpoint.example.test", "fixture-endpoint-secret"},
		{"query token", "postgres://db.example.test/name?access_token=fixture-query-secret", "fixture-query-secret"},
		{"query key can contain secret", "postgres://db.example.test/name?fixture-key-secret=x", "fixture-key-secret"},
		{"template credentials", "postgres://fixture-user:fixture-template-secret@{{ .Topic }}", "fixture-template-secret"},
		{"userinfo without password", "s3://fixture-token-only@bucket.example.test", "fixture-token-only"},
		{"userinfo with empty password", "s3://fixture-empty-pass-token:@bucket.example.test", "fixture-empty-pass-token"},
		{"fragment token", "s3://bucket.example.test/path#fixture-fragment-secret", "fixture-fragment-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Storage: Storage{ConnString: tc.raw}, Database: Database{PubSubConnString: tc.raw}}
			out, err := json.Marshal(cfg)
			require.NoError(t, err)
			require.NotContains(t, string(out), tc.secret)
			require.Contains(t, string(out), "REDACTED")
			require.Equal(t, tc.raw, cfg.Storage.ConnString, "serialization must not alter runtime configuration")
			require.Equal(t, tc.raw, cfg.Database.PubSubConnString)
		})
	}
}

func TestConnectionStringSafeDiagnosticContextIsRetained(t *testing.T) {
	out, err := json.Marshal(Config{Storage: Storage{ConnString: "s3://fixture-owner:fixture-secret@bucket.example.test/data?endpoint=https%3A%2F%2Fsecret.example.test"}, Database: Database{PubSubConnString: "mem://{{ .Topic }}"}})
	require.NoError(t, err)
	require.Contains(t, string(out), "fixture-owner")
	require.Contains(t, string(out), "bucket.example.test")
	require.Contains(t, string(out), "mem://{{ .Topic }}")
	require.NotContains(t, string(out), "fixture-secret")
	require.NotContains(t, string(out), "secret.example.test")
}
