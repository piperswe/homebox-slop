package docextract

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os/exec"
	"testing"

	"codeberg.org/go-pdf/fpdf"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestReviewMixedPDFPreservesEmbeddedScan(t *testing.T) {
	for _, binary := range []string{"pdfinfo", "pdftotext", "pdftoppm", "pdfimages"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip("install Poppler to verify mixed PDF capture")
		}
	}
	scan := image.NewRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(scan, scan.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(scan, image.Rect(20, 20, 80, 80), image.Black, image.Point{}, draw.Src)
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, scan))
	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.SetFont("Helvetica", "", 12)
	pdf.AddPage()
	pdf.Cell(100, 10, "A text-only page with enough embedded text")
	pdf.AddPage()
	pdf.Cell(100, 10, "A mixed page with sufficient embedded header text")
	opt := fpdf.ImageOptions{ImageType: "PNG"}
	pdf.RegisterImageOptionsReader("synthetic-scan", opt, bytes.NewReader(pngData.Bytes()))
	pdf.ImageOptions("synthetic-scan", 30, 60, 60, 60, false, opt, 0, "")
	pdf.AddPage()
	pdf.Cell(100, 10, "Unselected private synthetic note")
	pdf.ImageOptions("synthetic-scan", 30, 60, 60, 60, false, opt, 0, "")
	var original bytes.Buffer
	require.NoError(t, pdf.Output(&original))
	kind, count, err := Describe(t.Context(), original.Bytes(), GarageLimits)
	require.NoError(t, err)
	require.Equal(t, 3, count)
	selected, err := Selected(count, []int{1, 2})
	require.NoError(t, err)
	pages, err := Prepare(t.Context(), original.Bytes(), kind, selected, GarageLimits)
	require.NoError(t, err)
	require.Len(t, pages, 2)
	require.Contains(t, pages[0].Text, "text-only page")
	require.Empty(t, pages[0].JPEG)
	require.Equal(t, 2, pages[1].Number)
	require.Empty(t, pages[1].Text)
	require.NotEmpty(t, pages[1].JPEG)
	rendered, format, err := image.Decode(bytes.NewReader(pages[1].JPEG))
	require.NoError(t, err)
	require.Equal(t, "jpeg", format)
	require.LessOrEqual(t, max(rendered.Bounds().Dx(), rendered.Bounds().Dy()), MaxImageEdge)
	require.LessOrEqual(t, len(pages[1].JPEG), MaxRenderedBytes)
	// Sample the centre of the embedded scan (60,90 mm) on a Letter page.
	dark := color.GrayModel.Convert(rendered.At(rendered.Bounds().Dx()*60*10/2159, rendered.Bounds().Dy()*90*10/2794)).(color.Gray)
	white := color.GrayModel.Convert(rendered.At(rendered.Bounds().Dx()*20*10/2159, rendered.Bounds().Dy()*90*10/2794)).(color.Gray)
	require.Less(t, dark.Y, uint8(32))
	require.Greater(t, white.Y, uint8(224))

	// The real provider serializer includes only selected page evidence and
	// rejects a text-only model instead of silently dropping the scan.
	vision := provider{model: config.CaptureModel{Vision: true}}
	payload, err := vision.payload(FieldsTask("invoice", "", []string{totalKind}), pages)
	require.NoError(t, err)
	require.Contains(t, string(payload), "Source page 1")
	require.Contains(t, string(payload), "Source page 2")
	require.Contains(t, string(payload), "data:image/jpeg;base64,")
	require.NotContains(t, string(payload), "Source page 3")
	require.NotContains(t, string(payload), "Unselected private synthetic note")
	textOnly := provider{}
	_, err = textOnly.payload(FieldsTask("invoice", "", []string{totalKind}), pages)
	require.ErrorIs(t, err, ErrModel)
}

func TestReviewTransparentPNGKeepsDarkContentVisible(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int
	}{{"original-size", 120}, {"resized", 2400}} {
		t.Run(tc.name, func(t *testing.T) {
			size := tc.size
			source := image.NewNRGBA(image.Rect(0, 0, size, size))
			draw.Draw(source, image.Rect(size/4, size/4, size/2, size/2), image.Black, image.Point{}, draw.Src)
			draw.Draw(source, image.Rect(size/2, size/2, 3*size/4, 3*size/4), image.NewUniform(color.NRGBA{A: 128}), image.Point{}, draw.Src)
			var data bytes.Buffer
			require.NoError(t, png.Encode(&data, source))
			pages, err := Prepare(t.Context(), data.Bytes(), "image", []int{1}, GarageLimits)
			require.NoError(t, err)
			require.Len(t, pages, 1)
			rendered, format, err := image.Decode(bytes.NewReader(pages[0].JPEG))
			require.NoError(t, err)
			require.Equal(t, "jpeg", format)
			edge := min(size, MaxImageEdge)
			require.Equal(t, edge, rendered.Bounds().Dx())
			require.Equal(t, edge, rendered.Bounds().Dy())
			gray := func(x, y int) uint8 { return color.GrayModel.Convert(rendered.At(x, y)).(color.Gray).Y }
			require.Greater(t, gray(edge/8, edge/8), uint8(224))
			require.Less(t, gray(3*edge/8, 3*edge/8), uint8(32))
			require.InDelta(t, 127, gray(5*edge/8, 5*edge/8), 8)
			require.LessOrEqual(t, len(pages[0].JPEG), MaxRenderedBytes)
		})
	}
}
