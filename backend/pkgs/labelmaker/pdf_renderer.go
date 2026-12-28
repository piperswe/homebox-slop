package labelmaker

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"

	"codeberg.org/go-pdf/fpdf"
	"github.com/rs/zerolog/log"
)

// PDFPageSize represents common paper sizes
type PDFPageSize string

const (
	PDFPageLetter PDFPageSize = "Letter"
	PDFPageA4     PDFPageSize = "A4"
	PDFPageCustom PDFPageSize = "Custom"

	sheetDPI             = 300
	rgbaBytesPerPixel    = 4
	maxSheetImageBytes   = 48 << 20 // Keeps the outer RGBA page below 48 MiB; Letter and A4 remain supported.
	maxSheetRenderPixels = maxSheetImageBytes / rgbaBytesPerPixel
)

// PDFRenderOptions configures PDF output
type PDFRenderOptions struct {
	PageSize      PDFPageSize
	PageWidth     float64 // mm (for custom size)
	PageHeight    float64 // mm (for custom size)
	Orientation   string  // "P" for portrait, "L" for landscape
	MarginTop     float64 // mm
	MarginBottom  float64 // mm
	MarginLeft    float64 // mm
	MarginRight   float64 // mm
	LabelSpacingX float64 // mm spacing between labels horizontally
	LabelSpacingY float64 // mm spacing between labels vertically
	LabelsPerRow  int     // 0 = auto-calculate
	LabelsPerCol  int     // 0 = auto-calculate
	ShowCutGuides bool    // Draw light borders around labels for cutting (disable for pre-cut sheets)
	SkipLabels    int     // Leave this many positions empty on the first sheet (partially used label sheets)
}

// DefaultPDFOptions returns sensible defaults for PDF generation
func DefaultPDFOptions() PDFRenderOptions {
	return PDFRenderOptions{
		PageSize:      PDFPageLetter,
		Orientation:   "P",
		MarginTop:     10,
		MarginBottom:  10,
		MarginLeft:    10,
		MarginRight:   10,
		LabelSpacingX: 5,
		LabelSpacingY: 5,
		LabelsPerRow:  0, // auto
		LabelsPerCol:  0, // auto
	}
}

// getPageDimensions returns page width and height in mm
func getPageDimensions(opts PDFRenderOptions) (width, height float64) {
	switch opts.PageSize {
	case PDFPageLetter:
		width, height = 215.9, 279.4 // 8.5 x 11 inches in mm
	case PDFPageA4:
		width, height = 210, 297
	case PDFPageCustom:
		width, height = opts.PageWidth, opts.PageHeight
	default:
		width, height = 215.9, 279.4 // default to letter
	}

	if opts.Orientation == "L" {
		width, height = height, width
	}

	return width, height
}

// RenderToPDFWithSheetLayout renders labels to PDF using Avery-style sheet layout if available
func (r *TemplateRenderer) RenderToPDFWithSheetLayout(template *TemplateData, items []*EntityData, opts PDFRenderOptions, sheetLayout *SheetLayout) ([]byte, error) {
	if sheetLayout == nil && template != nil && IsAutoLength(template.CanvasData) {
		return r.renderTapePDF(template, items)
	}
	if sheetLayout != nil {
		if template != nil && IsAutoLength(template.CanvasData) {
			return nil, fmt.Errorf("auto-length tape labels cannot be placed on a fixed-size sheet")
		}
		return r.renderPDFWithSheetLayout(template, items, opts, sheetLayout)
	}
	return r.RenderToPDF(template, items, opts)
}

// ErrSheetArtworkFit reports that a saved design cannot fit the physical stock.
var ErrSheetArtworkFit = errors.New("saved label does not fit the sheet cell")

type sheetArtwork struct {
	cellWidth, cellHeight float64
	width, height         float64
	clockwise             bool
}

func resolveSheetArtwork(template *TemplateData, layout *SheetLayout) (sheetArtwork, error) {
	artwork := sheetArtwork{
		cellWidth: template.Width, cellHeight: template.Height,
		width: template.Width, height: template.Height,
	}
	if layout.stockWidth == 0 && layout.stockHeight == 0 {
		return artwork, nil
	}
	artwork.cellWidth, artwork.cellHeight = layout.stockWidth, layout.stockHeight
	if template.Width == layout.stockWidth && template.Height == layout.stockHeight {
		return artwork, nil
	}
	if template.Width == layout.stockHeight && template.Height == layout.stockWidth {
		artwork.width, artwork.height, artwork.clockwise = template.Height, template.Width, true
		return artwork, nil
	}
	if template.Width > layout.stockWidth || template.Height > layout.stockHeight {
		return sheetArtwork{}, fmt.Errorf("%w: artwork %gx%g mm, stock %gx%g mm", ErrSheetArtworkFit,
			template.Width, template.Height, layout.stockWidth, layout.stockHeight)
	}
	return artwork, nil
}

func (a sheetArtwork) position(layout *SheetLayout, column, row int) (x, y float64) {
	return layout.MarginLeft + float64(column)*(a.cellWidth+layout.GutterH) + (a.cellWidth-a.width)/2,
		layout.MarginTop + float64(row)*(a.cellHeight+layout.GutterV) + (a.cellHeight-a.height)/2
}

func rotateSheetArtwork(source image.Image) image.Image {
	bounds := source.Bounds()
	rotated := image.NewNRGBA(image.Rect(0, 0, bounds.Dy(), bounds.Dx()))
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			rotated.Set(bounds.Dy()-1-y, x, source.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return rotated
}

func rotatedSheetPNG(data []byte, work *renderWorkBudget) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err := work.spend(2 * float64(cfg.Width) * float64(cfg.Height)); err != nil {
		return nil, err
	}
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, rotateSheetArtwork(source)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// renderPDFWithSheetLayout renders labels using exact Avery-style sheet layout
func (r *TemplateRenderer) renderPDFWithSheetLayout(template *TemplateData, items []*EntityData, opts PDFRenderOptions, layout *SheetLayout) ([]byte, error) {
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}
	if layout.Columns <= 0 || layout.Rows <= 0 || layout.Columns > maxSheetSlots/layout.Rows {
		return nil, fmt.Errorf("%w: invalid sheet layout (%d columns, %d rows)", errRenderLimit, layout.Columns, layout.Rows)
	}

	artwork, err := resolveSheetArtwork(template, layout)
	if err != nil {
		return nil, err
	}

	work, err := batchRenderBudget(items)
	if err != nil {
		return nil, err
	}

	// Create PDF with custom page size matching the sheet
	pdf := fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: "P",
		UnitStr:        "mm",
		SizeStr:        "",
		Size:           fpdf.SizeType{Wd: layout.PageWidth, Ht: layout.PageHeight},
	})
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)

	labelsPerPage := layout.Columns * layout.Rows

	// Render labels page by page
	skipped := 0
	skip := normalizeSkip(opts.SkipLabels, labelsPerPage)
	for i, item := range items {
		pos := i + skip
		// Add new page if needed
		if i == 0 || pos%labelsPerPage == 0 {
			pdf.AddPage()
		}

		// Calculate position on page
		posInPage := pos % labelsPerPage
		col := posInPage % layout.Columns
		row := posInPage / layout.Columns

		x, y := artwork.position(layout, col, row)

		// A nil entry leaves its slot empty
		if item == nil {
			continue
		}

		// Render label to image
		imgData, err := r.renderTemplateWithBudget(RenderContext{
			Entity:   item,
			Template: template,
		}, work)
		if err != nil {
			if errors.Is(err, errRenderLimit) {
				return nil, err
			}
			log.Warn().Err(err).Int("index", i).Msg("failed to render label template, skipping")
			skipped++
			continue
		}

		if artwork.clockwise {
			imgData, err = rotatedSheetPNG(imgData, work)
			if err != nil {
				return nil, fmt.Errorf("failed to rotate sheet label %d: %w", i+1, err)
			}
		}

		// Register image with PDF
		imgName := fmt.Sprintf("label_%d", i)
		pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(imgData))

		// Place image on PDF
		pdf.ImageOptions(imgName, x, y, artwork.width, artwork.height, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		// Light border around the label for cutting on plain paper
		if opts.ShowCutGuides {
			pdf.SetDrawColor(200, 200, 200)
			pdf.Rect(x-(artwork.cellWidth-artwork.width)/2, y-(artwork.cellHeight-artwork.height)/2, artwork.cellWidth, artwork.cellHeight, "D")
		}
	}

	if skipped > 0 {
		log.Warn().Int("skipped", skipped).Int("total", len(items)).Msg("some labels were skipped during PDF generation")
	}

	// Output PDF to buffer
	var buf bytes.Buffer
	err = pdf.Output(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}

	return buf.Bytes(), nil
}

// normalizeSkip clamps a requested skip count to a valid offset within one sheet.
func normalizeSkip(skip, labelsPerPage int) int {
	if skip <= 0 || labelsPerPage <= 0 {
		return 0
	}
	return skip % labelsPerPage
}

// RenderToPDF renders multiple labels to a multi-page PDF
func (r *TemplateRenderer) RenderToPDF(template *TemplateData, items []*EntityData, opts PDFRenderOptions) ([]byte, error) {
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}

	work, err := batchRenderBudget(items)
	if err != nil {
		return nil, err
	}

	// Continuous tape labels have their own actual page size, regardless of
	// whether callers reached this method via the sheet-layout wrapper.
	if IsAutoLength(template.CanvasData) {
		return r.renderTapePDF(template, items)
	}
	if opts.Orientation == "" {
		opts.Orientation = "P"
	}
	if opts.PageSize == "" {
		opts.PageSize = PDFPageLetter
	}
	switch opts.PageSize {
	case PDFPageLetter, PDFPageA4:
	case PDFPageCustom:
		if !(opts.PageWidth > 0) || !(opts.PageHeight > 0) || math.IsInf(opts.PageWidth, 0) || math.IsInf(opts.PageHeight, 0) {
			return nil, fmt.Errorf("custom PDF page size requires positive width and height")
		}
	default:
		return nil, fmt.Errorf("unsupported PDF page size %q", opts.PageSize)
	}
	// Get page dimensions
	pageWidth, pageHeight := getPageDimensions(opts)

	// Calculate usable area
	usableWidth := pageWidth - opts.MarginLeft - opts.MarginRight
	usableHeight := pageHeight - opts.MarginTop - opts.MarginBottom

	// Label dimensions
	labelWidth := template.Width
	labelHeight := template.Height

	// Calculate labels per row/column if not specified
	labelsPerRow := opts.LabelsPerRow
	labelsPerCol := opts.LabelsPerCol

	if labelsPerRow <= 0 {
		labelsPerRow = int((usableWidth + opts.LabelSpacingX) / (labelWidth + opts.LabelSpacingX))
		if labelsPerRow <= 0 {
			labelsPerRow = 1
		}
	}

	if labelsPerCol <= 0 {
		labelsPerCol = int((usableHeight + opts.LabelSpacingY) / (labelHeight + opts.LabelSpacingY))
		if labelsPerCol <= 0 {
			labelsPerCol = 1
		}
	}

	if labelsPerRow > maxSheetSlots/labelsPerCol {
		return nil, fmt.Errorf("%w: invalid PDF label grid", errRenderLimit)
	}
	labelsPerPage := labelsPerRow * labelsPerCol

	// Create PDF
	var pdf *fpdf.Fpdf
	if opts.PageSize == PDFPageCustom {
		pdf = fpdf.NewCustom(&fpdf.InitType{OrientationStr: opts.Orientation, UnitStr: "mm",
			Size: fpdf.SizeType{Wd: opts.PageWidth, Ht: opts.PageHeight}})
	} else {
		pdf = fpdf.New(opts.Orientation, "mm", string(opts.PageSize), "")
	}
	pdf.SetMargins(opts.MarginLeft, opts.MarginTop, opts.MarginRight)
	pdf.SetAutoPageBreak(false, opts.MarginBottom)

	// Render each label as an image and place on PDF
	skip := normalizeSkip(opts.SkipLabels, labelsPerPage)
	for i, item := range items {
		pos := i + skip
		// Add new page if needed
		if i == 0 || pos%labelsPerPage == 0 {
			pdf.AddPage()
		}

		// Calculate position on page
		posInPage := pos % labelsPerPage
		col := posInPage % labelsPerRow
		row := posInPage / labelsPerRow

		x := opts.MarginLeft + float64(col)*(labelWidth+opts.LabelSpacingX)
		y := opts.MarginTop + float64(row)*(labelHeight+opts.LabelSpacingY)

		// A nil entry leaves its slot empty
		if item == nil {
			continue
		}

		// Render label to image
		imgData, err := r.renderTemplateWithBudget(RenderContext{
			Entity:   item,
			Template: template,
		}, work)
		if err != nil {
			if errors.Is(err, errRenderLimit) {
				return nil, err
			}
			// Skip this label on error but continue with others
			continue
		}

		// Register image with PDF
		imgName := fmt.Sprintf("label_%d", i)
		pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(imgData))

		// Place image on PDF
		pdf.ImageOptions(imgName, x, y, labelWidth, labelHeight, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		// Draw a light border around the label for cutting guides (optional)
		if opts.ShowCutGuides {
			pdf.SetDrawColor(200, 200, 200)
			pdf.Rect(x, y, labelWidth, labelHeight, "D")
		}
	}

	// Output PDF to buffer
	var buf bytes.Buffer
	err = pdf.Output(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}

	return buf.Bytes(), nil
}

// RenderFirstItemToImage renders the first item from a list to an image.
// Note: Despite accepting multiple items, only the first item is rendered.
// This is a simplified implementation; use RenderToPDF for multiple labels.
func (r *TemplateRenderer) RenderFirstItemToImage(template *TemplateData, items []*EntityData) ([]byte, error) {
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}

	return r.RenderTemplate(RenderContext{
		Entity:   items[0],
		Template: template,
	})
}

// checkedRasterDimensions converts a physical size to pixels and checks the
// complete raster before image.NewRGBA performs its size arithmetic.
func checkedRasterDimensions(kind string, widthMM, heightMM float64, dpi, maxPixels int) (int, int, error) {
	if !(widthMM > 0) || !(heightMM > 0) {
		return 0, 0, fmt.Errorf("%s size %gx%g mm renders to an empty image", kind, widthMM, heightMM)
	}
	// Bound each float before conversion as well as the combined pixel count;
	// this rejects non-finite or out-of-range values without relying on the
	// implementation-specific result of converting them to int.
	maxDimensionMM := float64(maxPixels) * 25.4 / float64(dpi)
	if widthMM > maxDimensionMM || heightMM > maxDimensionMM {
		return 0, 0, fmt.Errorf("%s size %gx%g mm at %d dpi exceeds the renderer limit of %d pixels", kind, widthMM, heightMM, dpi, maxPixels)
	}
	width := mmToPixels(widthMM, dpi)
	height := mmToPixels(heightMM, dpi)
	if width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("%s size %gx%g mm renders to an empty image", kind, widthMM, heightMM)
	}
	// Divide before multiplying so even malformed dimensions cannot overflow
	// an int and bypass the aggregate pixel budget.
	if width > maxPixels/height {
		return 0, 0, fmt.Errorf("%s size %gx%g mm at %d dpi exceeds the renderer limit of %d pixels", kind, widthMM, heightMM, dpi, maxPixels)
	}
	return width, height, nil
}

func sheetImageDimensions(layout *SheetLayout) (int, int, error) {
	return checkedRasterDimensions("sheet", layout.PageWidth, layout.PageHeight, sheetDPI, maxSheetRenderPixels)
}

// RenderToSheet renders multiple labels arranged on a sheet (for Avery-style labels)
// A single PNG cannot represent multiple sheets; use RenderToSheets or PDF.
func (r *TemplateRenderer) RenderToSheet(template *TemplateData, items []*EntityData, layout *SheetLayout) ([]byte, error) {
	return r.RenderToSheetWithSkip(template, items, layout, 0)
}

// RenderToSheetWithSkip leaves the requested first-sheet slots blank.
func (r *TemplateRenderer) RenderToSheetWithSkip(template *TemplateData, items []*EntityData, layout *SheetLayout, skip int) ([]byte, error) {
	work, err := batchRenderBudget(items)
	if err != nil {
		return nil, err
	}
	return r.renderSheetWithBudget(template, items, layout, skip, work)
}

func (r *TemplateRenderer) renderSheetWithBudget(template *TemplateData, items []*EntityData, layout *SheetLayout, skip int, work *renderWorkBudget) ([]byte, error) {
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}
	if layout == nil {
		return nil, fmt.Errorf("sheet layout is required")
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}
	if layout.Columns <= 0 || layout.Rows <= 0 || layout.Columns > maxSheetSlots/layout.Rows {
		return nil, fmt.Errorf("%w: invalid sheet layout (%d columns, %d rows)", errRenderLimit, layout.Columns, layout.Rows)
	}

	if IsAutoLength(template.CanvasData) {
		return nil, fmt.Errorf("auto-length tape labels cannot be placed on a fixed-size sheet")
	}
	artwork, err := resolveSheetArtwork(template, layout)
	if err != nil {
		return nil, err
	}
	labelsPerPage := layout.Columns * layout.Rows
	skip = normalizeSkip(skip, labelsPerPage)
	if len(items) > labelsPerPage-skip {
		return nil, fmt.Errorf("requested labels exceed one PNG sheet; use PDF for all labels")
	}
	// Render directly at the sheet's native DPI instead of resampling a
	// differently sized raster and making individual barcode modules uneven.
	sheetTemplate := *template
	sheetTemplate.DPI = sheetDPI
	// Calculate and bound the full sheet allocation at 300 DPI before allocating.
	sheetWidthPx, sheetHeightPx, err := sheetImageDimensions(layout)
	if err != nil {
		return nil, err
	}
	labelWidthPx, labelHeightPx, err := checkedRasterDimensions("sheet label", template.Width, template.Height, sheetDPI, maxSheetRenderPixels)
	if err != nil {
		return nil, err
	}
	placedWidth, placedHeight := labelWidthPx, labelHeightPx
	if artwork.clockwise {
		placedWidth, placedHeight = placedHeight, placedWidth
	}
	if placedWidth > sheetWidthPx || placedHeight > sheetHeightPx {
		return nil, fmt.Errorf("sheet label size %gx%g mm does not fit page size %gx%g mm", artwork.width, artwork.height, layout.PageWidth, layout.PageHeight)
	}

	if err := work.spend(2 * float64(sheetWidthPx) * float64(sheetHeightPx)); err != nil {
		return nil, err
	}
	// Create a new image for the sheet
	sheetImg := image.NewRGBA(image.Rect(0, 0, sheetWidthPx, sheetHeightPx))

	// Fill with white background
	draw.Draw(sheetImg, sheetImg.Bounds(), image.White, image.Point{}, draw.Src)

	numLabels := len(items)

	// Render and place each label
	for i := 0; i < numLabels; i++ {
		pos := i + skip
		col := pos % layout.Columns
		row := pos / layout.Columns
		// Convert full physical positions instead of accumulating rounding
		// error from separately rounded label pitch and margins.
		left, top := artwork.position(layout, col, row)
		x := int(math.Round(left * sheetDPI / 25.4))
		y := int(math.Round(top * sheetDPI / 25.4))

		// A nil entry leaves its slot empty
		if items[i] == nil {
			continue
		}

		// Render the label
		labelData, err := r.renderTemplateWithBudget(RenderContext{
			Entity:   items[i],
			Template: &sheetTemplate,
		}, work)
		if err != nil {
			return nil, fmt.Errorf("failed to render sheet label %d: %w", i+1, err)
		}

		// Bound the additional sheet-compositing buffers before decode/scale.
		cfg, err := png.DecodeConfig(bytes.NewReader(labelData))
		if err != nil {
			return nil, err
		}
		if err := work.spend(float64(cfg.Width)*float64(cfg.Height) + float64(labelWidthPx)*float64(labelHeightPx)); err != nil {
			return nil, err
		}
		// Decode the label PNG
		labelImg, err := png.Decode(bytes.NewReader(labelData))
		if err != nil {
			return nil, fmt.Errorf("failed to decode sheet label %d: %w", i+1, err)
		}

		// Rendering at sheetDPI makes the PNG exactly the slot size.
		// Never distort a mismatch to fit a fixed rectangle.
		if labelImg.Bounds().Dx() != labelWidthPx || labelImg.Bounds().Dy() != labelHeightPx {
			return nil, fmt.Errorf("rendered label dimensions do not match the fixed sheet slot")
		}

		if artwork.clockwise {
			labelImg = rotateSheetArtwork(labelImg)
		}
		// Draw label onto sheet
		destRect := image.Rect(x, y, x+labelImg.Bounds().Dx(), y+labelImg.Bounds().Dy())
		draw.Draw(sheetImg, destRect, labelImg, labelImg.Bounds().Min, draw.Over)
	}

	// Encode to PNG
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheetImg); err != nil {
		return nil, fmt.Errorf("failed to encode sheet image: %w", err)
	}

	return buf.Bytes(), nil
}

// RenderToSheets renders multiple labels arranged on multiple sheets
// Returns a slice of PNG data, one for each sheet
func (r *TemplateRenderer) RenderToSheets(template *TemplateData, items []*EntityData, layout *SheetLayout) ([][]byte, error) {
	if template == nil {
		return nil, fmt.Errorf("template is required")
	}
	if layout == nil {
		return nil, fmt.Errorf("sheet layout is required")
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("at least one item is required")
	}
	if layout.Columns <= 0 || layout.Rows <= 0 || layout.Columns > maxSheetSlots/layout.Rows {
		return nil, fmt.Errorf("%w: invalid sheet layout (%d columns, %d rows)", errRenderLimit, layout.Columns, layout.Rows)
	}

	work, err := batchRenderBudget(items)
	if err != nil {
		return nil, err
	}
	labelsPerPage := layout.Columns * layout.Rows
	numSheets := (len(items) + labelsPerPage - 1) / labelsPerPage

	sheets := make([][]byte, 0, numSheets)

	for sheet := 0; sheet < numSheets; sheet++ {
		startIdx := sheet * labelsPerPage
		endIdx := startIdx + labelsPerPage
		if endIdx > len(items) {
			endIdx = len(items)
		}

		sheetItems := items[startIdx:endIdx]
		sheetData, err := r.renderSheetWithBudget(template, sheetItems, layout, 0, work)
		if err != nil {
			return nil, fmt.Errorf("failed to render sheet %d: %w", sheet+1, err)
		}

		sheets = append(sheets, sheetData)
	}

	return sheets, nil
}
