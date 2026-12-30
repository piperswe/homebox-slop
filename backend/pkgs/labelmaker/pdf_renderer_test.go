package labelmaker

import (
	"bytes"
	"compress/zlib"
	"image/color"
	"image/png"
	"io"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const sheetBarcodeType = "barcode"

func TestRenderPDFLeavesNilSlotsEmpty(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)

	template := &TemplateData{
		Name:   "asset tag",
		Width:  66.675,
		Height: 25.4,
		DPI:    150,
		CanvasData: map[string]interface{}{
			keyObjects: []interface{}{
				map[string]interface{}{"type": "Textbox", "left": 4.0, "top": 4.0, "width": 200.0, "height": 30.0, "text": "{{asset_id}}", frameKeyFont: 16.0},
			},
		},
	}

	// Two used slots, then two labels
	entities := []*EntityData{nil, nil, {AssetID: "000-001"}, {AssetID: "000-002"}}

	layout := &SheetLayout{PageWidth: 215.9, PageHeight: 279.4, Columns: 3, Rows: 10, MarginTop: 12.7, MarginLeft: 4.8, GutterH: 3.2}
	pdf, err := renderer.RenderToPDFWithSheetLayout(template, entities, DefaultPDFOptions(), layout)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF")))

	pdf, err = renderer.RenderToPDF(template, entities, DefaultPDFOptions())
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pdf, []byte("%PDF")))
}

func TestPDFPageSizeAgreesWithLayout(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)
	template := &TemplateData{Width: 10, Height: 10, DPI: 96, CanvasData: map[string]interface{}{}}
	entities := []*EntityData{{}}
	for _, c := range []struct {
		opts PDFRenderOptions
		box  string
	}{
		{PDFRenderOptions{}, "/MediaBox [0 0 612.00 792.00]"},
		{PDFRenderOptions{PageSize: PDFPageA4}, "/MediaBox [0 0 595.28 841.89]"},
		{PDFRenderOptions{PageSize: PDFPageCustom, PageWidth: 101.6, PageHeight: 152.4}, "/MediaBox [0 0 288.00 432.00]"},
		{PDFRenderOptions{PageSize: PDFPageCustom, PageWidth: 101.6, PageHeight: 152.4, Orientation: "L"}, "/MediaBox [0 0 432.00 288.00]"},
	} {
		pdf, err := renderer.RenderToPDF(template, entities, c.opts)
		require.NoError(t, err)
		require.Contains(t, string(pdf), c.box)
	}
	_, err = renderer.RenderToPDF(template, entities, PDFRenderOptions{PageSize: PDFPageCustom})
	require.ErrorContains(t, err, "positive width and height")
}

// The print page says how many labels a page has room for, and offers that many
// positions to start at. packedPageCapacity in frontend/lib/label-printing.ts
// calculates it, with the same numbers in its test.
func TestPackedPageCapacity(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)
	for _, c := range []struct {
		width, height, offsetX, offsetY float64
		page                            PDFPageSize
		capacity                        int
	}{
		{66.7, 25.4, 0, 0, PDFPageLetter, 16},
		{66.7, 25.4, 0, 25, PDFPageLetter, 14},
		{66.7, 25.4, 0, 0, PDFPageA4, 18},
		{62, 29, -5, 0, PDFPageLetter, 21},
		{250, 300, 0, 0, PDFPageLetter, 1},
	} {
		template := &TemplateData{Width: c.width, Height: c.height, DPI: 72, CanvasData: map[string]interface{}{}}
		opts := DefaultPDFOptions()
		opts.PageSize = c.page
		opts.MarginLeft += c.offsetX
		opts.MarginTop += c.offsetY
		for extra, pages := range []string{"/Count 1\n", "/Count 2\n"} {
			items := make([]*EntityData, c.capacity+extra)
			for i := range items {
				items[i] = &EntityData{}
			}
			pdf, err := renderer.RenderToPDF(template, items, opts)
			require.NoError(t, err)
			require.Contains(t, string(pdf), pages, "%+v with %d labels", c, len(items))
		}
	}
}

func TestSheetSkipAndNativeDPIAvoidResampling(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)
	template := &TemplateData{Width: 30, Height: 20, DPI: 180, CanvasData: map[string]interface{}{
		"objects": []interface{}{canvasObject("Group", 20, 10, 46, 46, map[string]interface{}{
			"data": map[string]interface{}{"type": sheetBarcodeType, testBarcodeFormatKey: "qr", testBarcodeContentSourceKey: "asset_id"},
		})},
	}}
	entity := &EntityData{AssetID: "000-123"}
	layout := &SheetLayout{PageWidth: 65, PageHeight: 45, Columns: 2, Rows: 2, MarginLeft: 1, MarginTop: 1, GutterH: 1, GutterV: 1}
	data, err := renderer.RenderToSheetWithSkip(template, []*EntityData{entity}, layout, 1)
	require.NoError(t, err)
	sheet, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	direct := *template
	direct.DPI = sheetDPI
	labelData, err := renderer.RenderTemplate(RenderContext{Template: &direct, Entity: entity})
	require.NoError(t, err)
	label, err := png.Decode(bytes.NewReader(labelData))
	require.NoError(t, err)
	x, y := int(math.Round((layout.MarginLeft+template.Width+layout.GutterH)*sheetDPI/25.4)), int(math.Round(layout.MarginTop*sheetDPI/25.4))
	firstX := int(math.Round(layout.MarginLeft * sheetDPI / 25.4))
	for dy := 0; dy < label.Bounds().Dy(); dy++ {
		for dx := 0; dx < label.Bounds().Dx(); dx++ {
			lr, lg, lb, la := label.At(dx, dy).RGBA()
			sr, sg, sb, sa := sheet.At(x+dx, y+dy).RGBA()
			if lr != sr || lg != sg || lb != sb || la != sa {
				t.Fatalf("sheet differs from native-DPI label at (%d,%d)", dx, dy)
			}
			fr, fg, fb, _ := sheet.At(firstX+dx, y+dy).RGBA()
			if fr != 0xffff || fg != 0xffff || fb != 0xffff {
				t.Fatalf("skipped slot not blank at (%d,%d)", dx, dy)
			}
		}
	}
	_, err = renderer.RenderToSheetWithSkip(template, []*EntityData{entity, entity, entity, entity}, layout, 1)
	require.ErrorContains(t, err, "exceed one PNG sheet")
	template.CanvasData[autoLengthKey] = true
	_, err = renderer.RenderToSheet(template, []*EntityData{entity}, layout)
	require.ErrorContains(t, err, "auto-length")
	_, err = renderer.RenderToPDFWithSheetLayout(template, []*EntityData{entity}, DefaultPDFOptions(), layout)
	require.ErrorContains(t, err, "auto-length")
}

func TestCorrectedPhysicalPresets(t *testing.T) {
	avery := GetPresetByKey("avery_5168")
	require.NotNil(t, avery)
	require.InDelta(t, 88.9, avery.Width, 1e-9)
	require.InDelta(t, 127.0, avery.Height, 1e-9)
	require.InDelta(t, 12.7, avery.SheetLayout.MarginLeft, 1e-9)
	require.InDelta(t, 12.7, avery.SheetLayout.MarginTop, 1e-9)
	require.InDelta(t, 12.7, avery.SheetLayout.GutterH, 1e-9)
	require.InDelta(t, avery.SheetLayout.PageWidth-avery.SheetLayout.MarginLeft, avery.SheetLayout.MarginLeft+2*avery.Width+avery.SheetLayout.GutterH, 1e-8)
	require.InDelta(t, avery.SheetLayout.PageHeight-avery.SheetLayout.MarginTop, avery.SheetLayout.MarginTop+2*avery.Height, 1e-8)
	dymo := GetPresetByKey("dymo_30346")
	require.NotNil(t, dymo)
	require.InDelta(t, 12.7, dymo.Width, 1e-8)
	require.InDelta(t, 47.625, dymo.Height, 1e-8)
}

func TestPresetSheetKeepsStockPitchAndRotatesSavedArtwork(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)
	template := &TemplateData{Width: 10, Height: 20, DPI: sheetDPI, CanvasData: map[string]interface{}{
		keyObjects: []interface{}{canvasObject("Rect", 3, 4, 10, 11, map[string]interface{}{"fill": "#000000"})},
	}}
	entity := &EntityData{}
	slots := []*EntityData{entity, entity, entity}
	layout := (SheetLayout{PageWidth: 54, PageHeight: 28, Columns: 2, Rows: 2, MarginLeft: 2.25, MarginTop: 1.5,
		GutterH: 4, GutterV: 2}).WithStockSize(20, 10)
	data, err := renderer.RenderToSheetWithSkip(template, slots, &layout, 1)
	require.NoError(t, err)
	sheet, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	labelData, err := renderer.RenderTemplate(RenderContext{Template: template, Entity: entity})
	require.NoError(t, err)
	label, err := png.Decode(bytes.NewReader(labelData))
	require.NoError(t, err)
	dark := 0
	for y := range label.Bounds().Dy() {
		for x := range label.Bounds().Dx() {
			r, _, _, _ := label.At(x, y).RGBA()
			if r < 0xffff {
				dark++
			}
			for _, slot := range [][2]float64{{26.25, 1.5}, {2.25, 13.5}, {26.25, 13.5}} {
				baseX := int(math.Round(slot[0] * sheetDPI / 25.4))
				baseY := int(math.Round(slot[1] * sheetDPI / 25.4))
				atX, atY := baseX+label.Bounds().Dy()-1-y, baseY+x
				got, _, _, _ := sheet.At(atX, atY).RGBA()
				if got != r {
					t.Fatalf("rotated pixel at (%d, %d) = %d, want %d", atX, atY, got, r)
				}
			}
		}
	}
	require.Positive(t, dark, "the asymmetric artwork must visibly render")
	first := color.NRGBAModel.Convert(sheet.At(50, 50))
	require.Equal(t, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, first, "the first stock slot stays blank")

	options := DefaultPDFOptions()
	options.SkipLabels = 1
	pdf, err := renderer.RenderToPDFWithSheetLayout(template, slots, options, &layout)
	require.NoError(t, err)
	pageContents := pdfDrawingCommands(t, pdf)
	// Millimetres are converted to PDF points. Image placement is measured from the bottom edge.
	require.Contains(t, pageContents, "56.69291 0 0 28.34646 74.40945 46.77165 cm")
	require.Contains(t, pageContents, "56.69291 0 0 28.34646 6.37795 12.75591 cm")
	require.Contains(t, pageContents, "56.69291 0 0 28.34646 74.40945 12.75591 cm")
	require.Equal(t, 3, strings.Count(pageContents, " Do Q"))

	template.Width, template.Height = 16, 8
	artwork, err := resolveSheetArtwork(template, &layout)
	require.NoError(t, err)
	x, y := artwork.position(&layout, 1, 1)
	require.InDelta(t, 28.25, x, 1e-9)
	require.InDelta(t, 14.5, y, 1e-9)
	template.Width = 21
	_, err = renderer.RenderToSheet(template, slots, &layout)
	require.ErrorIs(t, err, ErrSheetArtworkFit)
	_, err = renderer.RenderToPDFWithSheetLayout(template, slots, options, &layout)
	require.ErrorIs(t, err, ErrSheetArtworkFit)
	custom := SheetLayout{PageWidth: 54, PageHeight: 28, Columns: 2, Rows: 2}
	_, err = renderer.RenderToSheet(template, slots, &custom)
	require.NoError(t, err)
}

func pdfDrawingCommands(t *testing.T, pdf []byte) string {
	t.Helper()
	for _, match := range regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`).FindAllSubmatch(pdf, -1) {
		data := match[1]
		if stream, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
			data, err = io.ReadAll(stream)
			require.NoError(t, err)
			require.NoError(t, stream.Close())
		}
		if bytes.Contains(data, []byte(" Do Q")) {
			return string(data)
		}
	}
	t.Fatal("no image drawing commands in generated PDF")
	return ""
}

func TestRotatedPresetFootprintFitsAFullPage(t *testing.T) {
	renderer, err := NewTemplateRenderer()
	require.NoError(t, err)
	artwork := &TemplateData{Width: 40, Height: 25, DPI: sheetDPI}
	layout := (SheetLayout{PageWidth: 25, PageHeight: 40, Columns: 1, Rows: 1}).WithStockSize(25, 40)
	entities := []*EntityData{{}}
	_, err = renderer.RenderToSheet(artwork, entities, &layout)
	require.NoError(t, err)
	_, err = renderer.RenderToPDFWithSheetLayout(artwork, entities, DefaultPDFOptions(), &layout)
	require.NoError(t, err)
	artwork.Width += 0.0005
	_, err = renderer.RenderToSheet(artwork, entities, &layout)
	require.ErrorIs(t, err, ErrSheetArtworkFit)
	_, err = renderer.RenderToPDFWithSheetLayout(artwork, entities, DefaultPDFOptions(), &layout)
	require.ErrorIs(t, err, ErrSheetArtworkFit)
}
