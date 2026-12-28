package currencies

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfiguredCurrencyCodesAreCaseInsensitive(t *testing.T) {
	input := []Currency{{Code: "uSd", Name: "Fixture dollars", Local: "Fixture local", Symbol: "$", Decimals: 3}}
	registry := NewCurrencyService(input)
	for _, code := range []string{"USD", "usd", "uSd"} {
		require.True(t, registry.IsSupported(code), code)
		decimals, found := registry.Decimals(code)
		require.True(t, found, code)
		require.Equal(t, 3, decimals, code)
	}
	require.Equal(t, []Currency{{Code: "USD", Name: "Fixture dollars", Local: "Fixture local", Symbol: "$", Decimals: 3}}, registry.Slice())
	require.Equal(t, "uSd", input[0].Code, "do not mutate the supplied currency configuration")
	require.False(t, registry.IsSupported(" usd "), "case normalization must not silently change whitespace semantics")
}

func TestLastCustomCurrencyOverrideUsesCanonicalCodeAndPrecision(t *testing.T) {
	base, err := CollectionCurrencies(CollectDefaults())
	require.NoError(t, err)
	data, err := CollectionCurrencies(
		CollectDefaults(),
		CollectJSON(strings.NewReader(`[{"code":"usd","name":"Fixture currency","decimals":3},{"code":"uSd","name":"Final fixture currency","decimals":4}]`)),
	)
	require.NoError(t, err)
	registry := NewCurrencyService(data)
	require.Len(t, registry.Slice(), len(NewCurrencyService(base).Slice()))
	for _, code := range []string{"USD", "usd", "uSd"} {
		precision, found := registry.Decimals(code)
		require.True(t, found)
		require.Equal(t, 4, precision)
	}
	count := 0
	for _, currency := range registry.Slice() {
		if strings.EqualFold(currency.Code, "USD") {
			count++
			require.Equal(t, Currency{Code: "USD", Name: "Final fixture currency", Decimals: 4}, currency)
		}
	}
	require.Equal(t, 1, count)
}

func TestCollectJSONRequiresExactlyOneCompleteDocument(t *testing.T) {
	for _, suffix := range []string{" trailing garbage", ` [{"code":"ABC"}]`, "{}", "null", "42"} {
		t.Run(suffix, func(t *testing.T) {
			data, err := CollectJSON(strings.NewReader(`[{"code":"USD","decimals":2}]` + suffix))()
			require.Error(t, err)
			require.Nil(t, data, "must not partially accept the first array")
		})
	}
	data, err := CollectJSON(strings.NewReader(" [{\"code\":\"USD\",\"decimals\":2}] \n\t\r "))()
	require.NoError(t, err)
	require.Equal(t, []Currency{{Code: "USD", Decimals: 2}}, data)
	data, err = CollectJSON(strings.NewReader("null \t"))()
	require.NoError(t, err)
	require.Nil(t, data, "preserve previously accepted null config")
}

func TestCurrencyPrecisionClampsRemainUnchanged(t *testing.T) {
	data, err := CollectJSON(strings.NewReader(`[{"code":"ABC","decimals":-1},{"code":"DEF","decimals":99}]`))()
	require.NoError(t, err)
	require.Equal(t, MinDecimals, data[0].Decimals)
	require.Equal(t, MaxDecimals, data[1].Decimals)
	registry := NewCurrencyService([]Currency{{Code: "abc", Decimals: -1}, {Code: "dEf", Decimals: 99}})
	lo, ok := registry.Decimals("ABC")
	require.True(t, ok)
	require.Equal(t, MinDecimals, lo)
	hi, ok := registry.Decimals("def")
	require.True(t, ok)
	require.Equal(t, MaxDecimals, hi)
}

func TestDefaultGBPUsesUnitedKingdom(t *testing.T) {
	defaults, err := CollectDefaults()()
	require.NoError(t, err)
	for _, currency := range NewCurrencyService(defaults).Slice() {
		if currency.Code == "GBP" {
			require.Equal(t, "United Kingdom", currency.Local)
			return
		}
	}
	t.Fatal("GBP missing from the default currencies")
}

func TestCollectJSONDefaultsOmittedPrecision(t *testing.T) {
	currencies, err := CollectJSON(strings.NewReader("[{\"code\":\"USD\"},{\"code\":\"JPY\",\"decimals\":0}]"))()
	require.NoError(t, err)
	require.Equal(t, 2, currencies[0].Decimals)
	require.Zero(t, currencies[1].Decimals)
}
