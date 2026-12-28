package labelmaker

import (
	"testing"

	"github.com/boombuler/barcode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateBarcode(t *testing.T) {
	opts := BarcodeOptions{Width: 469, Height: 156}

	tests := []struct {
		name    string
		format  BarcodeFormat
		content string
		wantErr bool
	}{
		{"code128 short", BarcodeCode128, "SN123", false},
		// Needs more modules than the box has pixels; must shrink, not fail
		{"code128 long url", BarcodeCode128, "https://homebox.example.com/item/7aefa6d0-909b-48c6-b625-545a792ec07a", false},
		{"qr url", BarcodeQR, "https://homebox.example.com/item/7aefa6d0-909b-48c6-b625-545a792ec07a", false},
		// Asset IDs are formatted with a dash and are shorter than EAN/UPC data
		{"ean13 asset id", BarcodeEAN13, "000-001", false},
		{"ean8 asset id", BarcodeEAN8, "000-001", false},
		{"upca asset id", BarcodeUPCA, "000-001", false},
		{"ean13 full", BarcodeEAN13, "123456789012", false},
		{"ean13 not numeric", BarcodeEAN13, "SN123", true},
		{"ean8 too long", BarcodeEAN8, "123456789", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := GenerateBarcode(tc.format, tc.content, opts)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, opts.Width, img.Bounds().Dx())
			assert.Equal(t, opts.Height, img.Bounds().Dy())
		})
	}
}

func TestNormalizeNumeric(t *testing.T) {
	got, err := normalizeNumeric("000-123", 7)
	require.NoError(t, err)
	assert.Equal(t, "0000123", got)

	got, err = normalizeNumeric("12345678", 7)
	require.NoError(t, err)
	assert.Equal(t, "12345678", got)

	_, err = normalizeNumeric("12a", 7)
	require.Error(t, err)
}

func TestUPCARetainsSuppliedValidCheckDigit(t *testing.T) {
	valid, err := generateUPCA("012345678905")
	require.NoError(t, err)
	require.Equal(t, "0012345678905", valid.Content())
	calculated, err := generateUPCA("01234567890")
	require.NoError(t, err)
	require.Equal(t, valid.Content(), calculated.Content())
	_, err = generateUPCA("012345678904")
	require.Error(t, err, "invalid supplied checksum must not be silently changed")
}

func TestLinearBarcodePrinterModuleWidths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		format   BarcodeFormat
		content  string
		modules  int
		generate func(string) (barcode.Barcode, error)
	}{
		{BarcodeCode128, "12", 57, generateCode128},
		{BarcodeCode128, "123", 68, generateCode128},
		{BarcodeCode128, "12345", 79, generateCode128},
		{BarcodeCode128, "ABC-12345678", 134, generateCode128},
		{BarcodeCode39, "Garage shelf", 311, generateCode39},
		{BarcodeCode39, "ABC-12345678", 181, generateCode39},
	}
	for _, tc := range cases {
		t.Run(string(tc.format)+"/"+tc.content, func(t *testing.T) {
			encoded, err := tc.generate(tc.content)
			require.NoError(t, err)
			require.Equal(t, tc.modules, encoded.Bounds().Dx())
		})
	}
}
