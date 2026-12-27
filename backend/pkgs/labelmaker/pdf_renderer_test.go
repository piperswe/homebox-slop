package labelmaker

import (
	"bytes"
	"image/png"
	"math"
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
