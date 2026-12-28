package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/currencies"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestStartupCurrencyConfigCanonicalOverrideAndCompleteJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "currencies.json")
	cfg := &config.Config{Options: config.Options{CurrencyConfig: path}}
	collect := func(t *testing.T, content string) ([]currencies.Currency, error) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte(content), 0600))
		collectors, err := loadCurrencies(cfg)
		require.NoError(t, err)
		// This is exactly how startup validates and loads the configured data.
		return currencies.CollectionCurrencies(collectors...)
	}
	data, err := collect(t, `[{"code":"usd","name":"Fixture currency","decimals":3}]`+" \n\t")
	require.NoError(t, err)
	registry := currencies.NewCurrencyService(data)
	precision, ok := registry.Decimals("USD")
	require.True(t, ok)
	require.Equal(t, 3, precision)
	count := 0
	for _, item := range registry.Slice() {
		if strings.EqualFold(item.Code, "usd") {
			count++
			require.Equal(t, "USD", item.Code)
			require.Equal(t, 3, item.Decimals)
		}
	}
	require.Equal(t, 1, count)
	for _, content := range []string{
		`[{"code":"usd","decimals":3}] trailing garbage`,
		`[{"code":"usd","decimals":3}][{"code":"usd","decimals":4}]`,
	} {
		data, err := collect(t, content)
		require.Error(t, err)
		require.Nil(t, data)
	}
}
