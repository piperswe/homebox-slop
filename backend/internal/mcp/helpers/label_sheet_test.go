package helpers

import (
	"bytes"
	"compress/zlib"
	"image/png"
	"io"
	"testing"
	"unicode/utf16"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

func pdfStreams(pdf []byte) []byte {
	var out bytes.Buffer
	for _, part := range bytes.Split(pdf, []byte("endstream")) {
		_, data, ok := bytes.Cut(part, []byte("stream\n"))
		if !ok {
			continue
		}
		if r, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
			_, _ = io.Copy(&out, r)
		}
	}
	return out.Bytes()
}

func utf16BE(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u>>8), byte(u))
	}
	return out
}

func TestLabelSheetPrintsCaptions(t *testing.T) {
	pdf, err := GenerateLabelSheetPDF([]LabelEntry{
		{URL: "https://hb.example/item/1", Caption: "Böhrer Ключ", Kind: "item"},
		{URL: "https://hb.example/item/2", Caption: "工具 🛠 " + string(bytes.Repeat([]byte("long "), 80)), Kind: "item"},
	}, 5, "Étage Кир")
	require.NoError(t, err)
	assert.Contains(t, string(pdfStreams(pdf)), string(utf16BE("Böhrer Ключ")))
	assert.Contains(t, string(pdfStreams(pdf)), string(utf16BE("Étage Кир")))
}

func TestPrintableTextReplacesMissingGlyphs(t *testing.T) {
	font, err := sfnt.Parse(goregular.TTF)
	require.NoError(t, err)
	assert.Equal(t, "Böhrer ?? ? x", printableText(font, "Böhrer 工具 🛠\nx"))
}

func TestQRQuietZoneFourModules(t *testing.T) {
	q, err := qrcode.New("https://hb.example/item/1", qrcode.Medium)
	require.NoError(t, err)
	q.DisableBorder = true
	data, err := encodeQRWithQuietZone(q, 4, 400)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	scale := img.Bounds().Dx() / (len(q.Bitmap()) + 8)
	edge := scale * 4
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if x < edge || y < edge || x >= img.Bounds().Dx()-edge || y >= img.Bounds().Dy()-edge {
				r, g, b, _ := img.At(x, y).RGBA()
				if r != 0xffff || g != 0xffff || b != 0xffff {
					t.Fatalf("quiet zone is not white at (%d,%d)", x, y)
				}
			}
		}
	}
}
