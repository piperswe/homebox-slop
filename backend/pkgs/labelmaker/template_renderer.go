// Package labelmaker provides functionality for generating and printing labels
package labelmaker

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // register GIF decoder for embedded images
	_ "image/jpeg" // register JPEG decoder for embedded images
	"image/png"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anthonynsimon/bild/transform"
	"github.com/boombuler/barcode/qr"
	"github.com/golang/freetype"
	"github.com/golang/freetype/truetype"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// EntityData contains all the data fields available for label rendering.
// Items and locations are both entities and share the same fields; only the
// URLs differ, since the frontend routes them to different pages.
type EntityData struct {
	CableFields     map[string]string `json:"cableFields,omitempty"`
	ID              uuid.UUID         `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	AssetID         string            `json:"assetId"`
	SerialNumber    string            `json:"serialNumber"`
	ModelNumber     string            `json:"modelNumber"`
	Manufacturer    string            `json:"manufacturer"`
	IsLocation      bool              `json:"isLocation"`
	LocationName    string            `json:"locationName"` // The entity itself for locations, otherwise its resolved location
	LocationPath    []string          `json:"locationPath"` // Root-first path to LocationName, inclusive
	Tags            []string          `json:"tags"`
	CustomFields    map[string]string `json:"customFields"`
	PrimaryImageURL *string           `json:"primaryImageUrl,omitempty"`
	ItemCount       float64           `json:"itemCount"` // Quantity of non-archived items located here
	Quantity        float64           `json:"quantity"`
	Notes           string            `json:"notes"`
	ItemURL         string            `json:"itemUrl"`
	LocationURL     string            `json:"locationUrl"`
	AssetURL        string            `json:"assetUrl"` // Stable /a/<asset id> link, set when the entity has an asset ID
}

// URL returns the page URL that matches the entity's kind.
func (e *EntityData) URL() string {
	if e.IsLocation {
		return e.LocationURL
	}
	return e.ItemURL
}

// TemplateData contains the template configuration
type TemplateData struct {
	ID           uuid.UUID              `json:"id"`
	Name         string                 `json:"name"`
	Width        float64                `json:"width"`  // mm
	Height       float64                `json:"height"` // mm
	DPI          int                    `json:"dpi"`
	CanvasData   map[string]interface{} `json:"canvasData"`
	OutputFormat string                 `json:"outputFormat"`
}

// RenderContext contains all data needed to render a label
type RenderContext struct {
	Entity   *EntityData
	Template *TemplateData
}

// CanvasElement represents an element from Fabric.js canvas JSON
type CanvasElement struct {
	Hidden      bool                   `json:"-"`
	Type        string                 `json:"type"`
	Left        float64                `json:"left"`
	Top         float64                `json:"top"`
	Width       float64                `json:"width"`
	Height      float64                `json:"height"`
	ScaleX      float64                `json:"scaleX"`
	ScaleY      float64                `json:"scaleY"`
	Angle       float64                `json:"angle"`
	Text        string                 `json:"text"`
	FontSize    float64                `json:"fontSize"`
	FontFamily  string                 `json:"fontFamily"`
	FontWeight  interface{}            `json:"fontWeight"` // Can be string or number
	Fill        string                 `json:"fill"`
	Stroke      string                 `json:"stroke"`
	StrokeWidth float64                `json:"strokeWidth"`
	TextAlign   string                 `json:"textAlign"`
	OriginX     string                 `json:"originX"` // "left", "center", "right"
	OriginY     string                 `json:"originY"` // "top", "center", "bottom"
	X1          float64                `json:"x1"`      // For lines
	Y1          float64                `json:"y1"`
	X2          float64                `json:"x2"`
	Y2          float64                `json:"y2"`
	Src         string                 `json:"src"`     // Image source (data: URL) for image elements
	Data        map[string]interface{} `json:"data"`    // Custom data (field type, barcode config, etc.)
	Objects     []interface{}          `json:"objects"` // For groups

	// unbounded is set for auto-length labels: text grows rather than wrapping
	// or clipping to its box.
	unbounded bool
	work      *renderWorkBudget
}

// Limits on what a template may ask the renderer to allocate. Templates and
// render-time canvas overrides are user input, so sizes must be bounded.
const (
	maxRenderPixels     = 50_000_000 // ~200 MB RGBA; a 100x150 mm label at 1200 dpi is ~33 MP
	maxImageSourceBytes = 2 << 20    // embedded image payload (the editor caps uploads at 512 KB)
	maxImageSourceDim   = 4096       // declared width/height of an embedded image
)

// TemplateRenderer handles rendering of label templates
type TemplateRenderer struct {
	regularFont *truetype.Font
	boldFont    *truetype.Font
}

// NewTemplateRenderer creates a new template renderer
func NewTemplateRenderer() (*TemplateRenderer, error) {
	regularFont, err := truetype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("failed to parse regular font: %w", err)
	}

	boldFont, err := truetype.Parse(gobold.TTF)
	if err != nil {
		return nil, fmt.Errorf("failed to parse bold font: %w", err)
	}

	return &TemplateRenderer{
		regularFont: regularFont,
		boldFont:    boldFont,
	}, nil
}

// mmToPixels converts millimeters to pixels at the given DPI
func mmToPixels(mm float64, dpi int) int {
	return int((mm / 25.4) * float64(dpi))
}

// screenDPI is the DPI used by the frontend canvas for display
const screenDPI = 96.0

// scaleCoord scales a coordinate from screen DPI to render DPI
func scaleCoord(coord float64, renderDPI int) int {
	return int(coord * float64(renderDPI) / screenDPI)
}

// clampRenderDim keeps a frame dimension taken from the canvas JSON inside
// [0, maxRenderPixels]. A negative value, or one so large that the float-to-int
// conversion wrapped, would otherwise give the rotated-text buffer a "negative"
// size that slips past the pixel budget, or a negative line count to slice by.
func clampRenderDim(px int) int {
	return min(max(px, 0), maxRenderPixels)
}

// scaleSize scales a size value from screen DPI to render DPI
func scaleSize(size float64, renderDPI int) float64 {
	return size * float64(renderDPI) / screenDPI
}

// RenderTemplate renders a label template with entity data
func (r *TemplateRenderer) RenderTemplate(ctx RenderContext) ([]byte, error) {
	return r.renderTemplateWithBudget(ctx, newRenderWorkBudget())
}

func (r *TemplateRenderer) renderTemplateWithBudget(ctx RenderContext, work *renderWorkBudget) ([]byte, error) {
	if ctx.Template == nil {
		return nil, fmt.Errorf("template is required")
	}

	dpi := ctx.Template.DPI
	if dpi <= 0 {
		dpi = 300
	}

	if dpi > 1200 {
		return nil, fmt.Errorf("%w: DPI must not exceed 1200", errRenderLimit)
	}
	width, height, err := checkedRasterDimensions("template", ctx.Template.Width, ctx.Template.Height, dpi, maxRenderPixels)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRenderLimit, err)
	}
	if err := validateCanvasLimits(ctx.Template.CanvasData); err != nil {
		return nil, err
	}
	if IsAutoLength(ctx.Template.CanvasData) {
		width, err = r.autoLengthWidth(ctx.Template.CanvasData, ctx.Entity, dpi, width, work)
		if err != nil {
			return nil, err
		}
	}
	if width <= 0 || width > maxRenderPixels/height {
		return nil, fmt.Errorf("%w: template size", errRenderLimit)
	}
	if err := work.spend(2 * float64(width) * float64(height)); err != nil {
		return nil, err
	}

	// Create blank white image
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)

	// Parse and render canvas elements
	if ctx.Template.CanvasData != nil {
		if border, ok := parseLabelBorder(ctx.Template.CanvasData); ok {
			renderLabelBorder(img, border, dpi)
		}
		err := r.renderCanvasElements(img, ctx.Template.CanvasData, ctx.Entity, dpi, work)
		if err != nil {
			return nil, fmt.Errorf("failed to render canvas elements: %w", err)
		}
	}

	// Encode to PNG
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("failed to encode PNG: %w", err)
	}

	return buf.Bytes(), nil
}

// labelBorder is the optional frame around the printable area. It is stored
// under canvasData["labelBorder"] (sizes in mm) so it travels with the design
// and needs no schema change; the editor draws the same frame on its background.
type labelBorder struct {
	Width float64 // mm
	Inset float64 // mm
	Color color.Color
}

const (
	minLabelBorderWidthMM     = 0.1
	maxLabelBorderWidthMM     = 10.0
	defaultLabelBorderWidthMM = 0.3
	defaultLabelBorderInsetMM = 1.0
)

// parseLabelBorder reads the border settings from canvas data. The second
// result is false when no border should be drawn.
func parseLabelBorder(canvasData map[string]interface{}) (labelBorder, bool) {
	raw, ok := canvasData["labelBorder"].(map[string]interface{})
	if !ok {
		return labelBorder{}, false
	}
	if enabled, _ := raw["enabled"].(bool); !enabled {
		return labelBorder{}, false
	}
	b := labelBorder{Width: defaultLabelBorderWidthMM, Inset: defaultLabelBorderInsetMM, Color: color.Black}
	if v, ok := raw["width"].(float64); ok && v > 0 {
		b.Width = v
	}
	if v, ok := raw["inset"].(float64); ok && v >= 0 {
		b.Inset = v
	}
	if v, ok := raw["color"].(string); ok && v != "" {
		b.Color = parseColor(v)
	}
	b.Width = math.Min(math.Max(b.Width, minLabelBorderWidthMM), maxLabelBorderWidthMM)
	return b, true
}

// renderLabelBorder draws the frame inset from every label edge. The values
// come from user input, so the inset is clamped until the frame fits.
func renderLabelBorder(img *image.RGBA, b labelBorder, dpi int) {
	bounds := img.Bounds()
	w := mmToPixels(b.Width, dpi)
	if w < 1 {
		w = 1
	}
	inset := mmToPixels(b.Inset, dpi)
	maxInset := (min(bounds.Dx(), bounds.Dy()) - w) / 2
	if maxInset < 0 {
		maxInset = 0
	}
	if inset > maxInset {
		inset = maxInset
	}
	rect := bounds.Inset(inset)
	if rect.Empty() {
		return
	}
	fillRect(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+w), b.Color) // top
	fillRect(img, image.Rect(rect.Min.X, rect.Max.Y-w, rect.Max.X, rect.Max.Y), b.Color) // bottom
	fillRect(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+w, rect.Max.Y), b.Color) // left
	fillRect(img, image.Rect(rect.Max.X-w, rect.Min.Y, rect.Max.X, rect.Max.Y), b.Color) // right
}

// renderCanvasElements renders all elements from the canvas data
func (r *TemplateRenderer) renderCanvasElements(img *image.RGBA, canvasData map[string]interface{}, entity *EntityData, dpi int, work *renderWorkBudget) error {
	objects, ok := canvasData["objects"].([]interface{})
	if !ok {
		return nil // No objects to render
	}

	for _, obj := range objects {
		objMap, ok := obj.(map[string]interface{})
		if !ok {
			continue
		}

		elem := parseCanvasElement(objMap)
		if elem.Hidden {
			continue
		}
		elem.unbounded = IsAutoLength(canvasData)
		elem.work = work
		// At most the label's pixels can be touched by a single element.
		if err := work.spend(float64(img.Bounds().Dx()) * float64(img.Bounds().Dy())); err != nil {
			return err
		}
		if err := r.renderElement(img, elem, entity, dpi); err != nil {
			if errors.Is(err, errRenderLimit) {
				return err
			}
			// One bad element must not spoil the label, but say why it is missing
			// (for example a Code 128 whose content needs more modules than the
			// element has pixels).
			log.Debug().Err(err).Str("type", elem.Type).Msg("label template element skipped")
			continue
		}
	}

	return nil
}

// parseCanvasElement parses a canvas element from a map
func parseCanvasElement(m map[string]interface{}) CanvasElement {
	elem := CanvasElement{
		ScaleX:      1,
		ScaleY:      1,
		StrokeWidth: 1,
		OriginX:     "left",
		OriginY:     "top",
	}

	if visible, ok := m["visible"].(bool); ok && !visible {
		elem.Hidden = true
	}
	if v, ok := m["type"].(string); ok {
		elem.Type = v
	}
	if v, ok := m["left"].(float64); ok {
		elem.Left = v
	}
	if v, ok := m["top"].(float64); ok {
		elem.Top = v
	}
	if v, ok := m["width"].(float64); ok {
		elem.Width = v
	}
	if v, ok := m["height"].(float64); ok {
		elem.Height = v
	}
	if v, ok := m["scaleX"].(float64); ok {
		elem.ScaleX = v
	}
	if v, ok := m["scaleY"].(float64); ok {
		elem.ScaleY = v
	}
	if v, ok := m["angle"].(float64); ok {
		elem.Angle = v
	}
	if v, ok := m["text"].(string); ok {
		elem.Text = v
	}
	if v, ok := m["fontSize"].(float64); ok {
		elem.FontSize = v
	}
	if v, ok := m["fontFamily"].(string); ok {
		elem.FontFamily = v
	}
	// fontWeight can be string ("bold", "normal") or number (400, 700)
	if v, ok := m["fontWeight"]; ok {
		elem.FontWeight = v
	}
	if v, ok := m["fill"].(string); ok {
		elem.Fill = v
	}
	if v, ok := m["stroke"].(string); ok {
		elem.Stroke = v
	}
	if v, ok := m["strokeWidth"].(float64); ok {
		elem.StrokeWidth = v
	}
	if v, ok := m["textAlign"].(string); ok {
		elem.TextAlign = v
	}
	switch v := m["originX"].(type) {
	case string:
		elem.OriginX = v
	case float64:
		elem.OriginX = strconv.FormatFloat(v, 'f', -1, 64)
	}
	switch v := m["originY"].(type) {
	case string:
		elem.OriginY = v
	case float64:
		elem.OriginY = strconv.FormatFloat(v, 'f', -1, 64)
	}
	if v, ok := m["x1"].(float64); ok {
		elem.X1 = v
	}
	if v, ok := m["y1"].(float64); ok {
		elem.Y1 = v
	}
	if v, ok := m["x2"].(float64); ok {
		elem.X2 = v
	}
	if v, ok := m["y2"].(float64); ok {
		elem.Y2 = v
	}
	if v, ok := m["src"].(string); ok {
		elem.Src = v
	}
	if v, ok := m["data"].(map[string]interface{}); ok {
		elem.Data = v
	}
	if v, ok := m["objects"].([]interface{}); ok {
		elem.Objects = v
	}

	normalizeOrigin(&elem)

	return elem
}

// normalizeOrigin converts Fabric's originX/originY anchoring into top-left
// coordinates, which is what every render function expects. Fabric 7 defaults
// new objects to a "center" origin, so left/top then point at the middle of
// the object. The offset is rotated by the element angle because Fabric
// rotates objects about their origin point.
func normalizeOrigin(elem *CanvasElement) {
	if strings.EqualFold(elem.Type, "line") {
		elem.Width = math.Abs(elem.X2 - elem.X1)
		elem.Height = math.Abs(elem.Y2 - elem.Y1)
	}
	fx := originFactor(elem.OriginX, "left", "right")
	fy := originFactor(elem.OriginY, "top", "bottom")
	if fx == 0 && fy == 0 {
		return
	}
	dx := -elem.Width * elem.ScaleX * fx
	dy := -elem.Height * elem.ScaleY * fy
	if elem.Angle != 0 {
		rad := elem.Angle * math.Pi / 180
		sin, cos := math.Sin(rad), math.Cos(rad)
		dx, dy = dx*cos-dy*sin, dx*sin+dy*cos
	}
	elem.Left += dx
	elem.Top += dy
	elem.OriginX = "left"
	elem.OriginY = "top"
}

// originFactor maps a Fabric origin keyword (or a 0..1 number) to the fraction
// of the object's extent that lies before the anchor point.
func originFactor(origin, start, end string) float64 {
	switch origin {
	case "", start:
		return 0
	case "center":
		return 0.5
	case end:
		return 1
	}
	if f, err := strconv.ParseFloat(origin, 64); err == nil && f >= 0 && f <= 1 {
		return f
	}
	return 0
}

// renderElement renders a single element onto the image
func (r *TemplateRenderer) renderElement(img *image.RGBA, elem CanvasElement, entity *EntityData, dpi int) error {
	if elem.Hidden {
		return nil
	}
	// First check custom data type - this takes priority for data_field and barcode
	if elem.Data != nil {
		if dataType, ok := elem.Data["type"].(string); ok {
			switch dataType {
			case "data_field":
				return r.renderDataField(img, elem, entity, dpi)
			case "barcode":
				return r.renderBarcode(img, elem, entity, dpi)
			}
		}
	}

	// Normalize type to handle both Fabric.js v5 (lowercase) and v6 (PascalCase)
	elemType := strings.ToLower(elem.Type)

	switch elemType {
	case "itext", "i-text", "text", "textbox":
		return r.renderText(img, elem, entity, dpi)
	case "rect":
		return r.renderRect(img, elem, dpi)
	case "line":
		return r.renderLine(img, elem, dpi)
	case "group":
		return r.renderGroup(img, elem, entity, dpi)
	case "image":
		return r.renderImage(img, elem, dpi)
	}

	return nil
}

// isBoldFont checks if the fontWeight indicates bold
func isBoldFont(fontWeight interface{}) bool {
	if fontWeight == nil {
		return false
	}
	switch v := fontWeight.(type) {
	case string:
		return v == "bold" || v == "700" || v == "800" || v == "900"
	case float64:
		return v >= 700
	case int:
		return v >= 700
	}
	return false
}

// autofitConfig holds the text frame settings extracted from element data.
// A frame (wrap set, or autofit on) keeps the size the editor gave it: text
// wraps or stays on one line inside fixedWidth x fixedHeight and anything past
// the edges is cut off. Elements without these keys are legacy boxes that
// print one unclipped line.
type autofitConfig struct {
	enabled     bool // shrink the font until the text fits the frame
	wrap        bool // wrap at the frame width
	frame       bool // the element is a text frame
	fixedWidth  float64
	fixedHeight float64 // 0 = the frame grows with its text
	maxFontSize float64
}

// textRenderContext holds all computed values needed for text rendering
type textRenderContext struct {
	text                 string
	lines                []string
	fontSize             float64
	scaledFontSize       float64
	frameScaleX          float64
	frameScaleY          float64
	font                 *truetype.Font
	face                 font.Face
	textColor            color.Color
	textAlign            string
	lineHeight           int
	textWidth            int
	textHeight           int
	containerWidth       float64
	scaledContainerWidth int
	frameHeight          int // render pixels; 0 = unbounded
	metrics              font.Metrics
	autofit              autofitConfig
}

// getAutofitConfig extracts autofit settings from element data
func getAutofitConfig(elem CanvasElement) autofitConfig {
	cfg := autofitConfig{}
	if elem.Data == nil {
		return cfg
	}
	if v, ok := elem.Data["autofit"].(bool); ok {
		cfg.enabled = v
	}
	if v, ok := elem.Data["wrap"].(bool); ok {
		cfg.wrap = v
		cfg.frame = true
	}
	if cfg.enabled {
		cfg.frame = true
	}
	if v, ok := elem.Data["fixedWidth"].(float64); ok {
		cfg.fixedWidth = v
	}
	if v, ok := elem.Data["fixedHeight"].(float64); ok {
		cfg.fixedHeight = v
	}
	if v, ok := elem.Data["maxFontSize"].(float64); ok {
		cfg.maxFontSize = v
	}
	return cfg
}

// resolveTextContent replaces placeholders in text with the entity's values
func (r *TemplateRenderer) resolveTextContent(text string, entity *EntityData) (string, error) {
	return r.replaceDataPlaceholders(text, entity)
}

// prepareTextRender computes all values needed for text rendering
func (r *TemplateRenderer) prepareTextRender(elem CanvasElement, text string, dpi int) (textRenderContext, error) {
	if err := validateTextWork(elem, text, dpi); err != nil {
		return textRenderContext{}, err
	}
	ctx := textRenderContext{text: text}

	// Font size with default
	ctx.fontSize = elem.FontSize
	if ctx.fontSize <= 0 {
		ctx.fontSize = 16
	}

	// Autofit configuration. An unbounded box has no frame to fit.
	if !elem.unbounded {
		ctx.autofit = getAutofitConfig(elem)
	}
	fontScale := elem.ScaleY
	if fontScale <= 0 {
		fontScale = 1
	}
	ctx.frameScaleX, ctx.frameScaleY = 1, 1
	if ctx.autofit.frame {
		// Wrap, align, and clip in Fabric's local frame before scaling its ink.
		ctx.frameScaleX, ctx.frameScaleY = math.Abs(elem.ScaleX), fontScale
		if ctx.frameScaleX == 0 {
			ctx.frameScaleX = 1
		}
		fontScale = 1
	}
	if ctx.autofit.fixedWidth <= 0 && elem.Width > 0 {
		ctx.autofit.fixedWidth = elem.Width
	}

	// Font selection
	ctx.font = r.regularFont
	if isBoldFont(elem.FontWeight) {
		ctx.font = r.boldFont
	}

	// Apply autofit if enabled
	if ctx.autofit.enabled && ctx.autofit.fixedWidth > 0 && ctx.autofit.fixedHeight > 0 {
		maxSize := ctx.autofit.maxFontSize
		if maxSize <= 0 {
			maxSize = ctx.fontSize
		}
		ctx.fontSize = r.findOptimalFontSize(text, ctx.font, ctx.autofit.fixedWidth, ctx.autofit.fixedHeight, maxSize, dpi)
	}

	// Scale font size for DPI
	ctx.scaledFontSize = scaleSize(ctx.fontSize*fontScale, dpi)

	// Create font face
	ctx.face = truetype.NewFace(ctx.font, &truetype.Options{
		Size:              ctx.scaledFontSize,
		DPI:               72,
		GlyphCacheEntries: 16,
	})

	// Parse color
	fillColor := elem.Fill
	if fillColor == "" {
		fillColor = "#000000"
	}
	ctx.textColor = parseColor(fillColor)

	// Text metrics
	ctx.metrics = ctx.face.Metrics()
	ctx.lineHeight = (ctx.metrics.Ascent + ctx.metrics.Descent).Round()

	if truncate, _ := elem.Data["truncate"].(bool); truncate && !elem.unbounded && ctx.autofit.fixedWidth > 0 {
		width := scaleCoord(ctx.autofit.fixedWidth, dpi) - 2
		text = fitPrefix(ctx.face, text, width)
		ctx.text = text
	}

	// Word wrapping
	switch {
	case (ctx.autofit.enabled || ctx.autofit.wrap) && ctx.autofit.fixedWidth > 0:
		scaledWidth := scaleCoord(ctx.autofit.fixedWidth, dpi)
		ctx.lines = wrapTextSimple(ctx.face, text, scaledWidth)
	case elem.unbounded:
		ctx.lines = splitLabelLines(text)
	default:
		ctx.lines = splitLabelLines(text)
	}

	ctx.clipTextFrame(dpi)

	// Calculate text dimensions
	ctx.textWidth = 0
	for _, line := range ctx.lines {
		w := measureTextWidth(ctx.face, line)
		if w > ctx.textWidth {
			ctx.textWidth = w
		}
	}
	ctx.textHeight = ctx.lineHeight * len(ctx.lines)

	// Text alignment
	ctx.textAlign = strings.ToLower(elem.TextAlign)
	if ctx.textAlign == "" {
		ctx.textAlign = "left"
	}

	// Container width for alignment
	ctx.containerWidth = ctx.autofit.fixedWidth
	if ctx.containerWidth <= 0 {
		ctx.containerWidth = elem.Width
	}
	ctx.scaledContainerWidth = clampRenderDim(scaleCoord(ctx.containerWidth, dpi))
	if elem.unbounded {
		// Text wider than its box must not spill out of the box's left edge.
		ctx.scaledContainerWidth = max(ctx.scaledContainerWidth, ctx.textWidth)
	}

	return ctx, nil
}

// clipTextFrame drops lines starting below the fixed frame; renderer pixel clipping
// handles any partially visible final line.
func (ctx *textRenderContext) clipTextFrame(dpi int) {
	if ctx.autofit.frame && ctx.autofit.fixedHeight > 0 {
		ctx.frameHeight = clampRenderDim(scaleCoord(ctx.autofit.fixedHeight, dpi))
		if ctx.frameHeight > 0 && ctx.lineHeight > 0 {
			visible := ctx.frameHeight / ctx.lineHeight
			if ctx.frameHeight%ctx.lineHeight != 0 {
				visible++
			}
			if visible < len(ctx.lines) {
				ctx.lines = ctx.lines[:visible]
			}
		}
	}
}

// frameClip returns the pixel rectangle a text frame may draw into, given the
// frame's top-left corner in render pixels. Without a frame it is unbounded.
func (ctx textRenderContext) frameClip(x, y int, unbounded image.Rectangle) image.Rectangle {
	if !ctx.autofit.frame {
		return unbounded
	}
	right := x + ctx.scaledContainerWidth
	bottom := unbounded.Max.Y
	if ctx.frameHeight > 0 {
		bottom = y + ctx.frameHeight
	}
	return unbounded.Intersect(image.Rect(x, y, right, bottom))
}

// calculateAlignedX computes the x position for a line based on text alignment
func calculateAlignedX(align string, containerWidth, lineWidth, baseX int) int {
	switch align {
	case "center":
		if containerWidth > 0 {
			return baseX + (containerWidth-lineWidth)/2
		}
		return baseX
	case "right":
		if containerWidth > 0 {
			return baseX + containerWidth - lineWidth
		}
		return baseX
	default: // "left"
		return baseX
	}
}

// renderTextDirect renders non-rotated text directly onto the image
func (r *TemplateRenderer) renderTextDirect(img *image.RGBA, elem CanvasElement, ctx textRenderContext, dpi int) error {
	c := freetype.NewContext()
	c.SetDPI(72)
	c.SetFont(ctx.font)
	c.SetFontSize(ctx.scaledFontSize)
	baseX := scaleCoord(elem.Left, dpi)
	baseY := scaleCoord(elem.Top, dpi) + ctx.metrics.Ascent.Round()
	c.SetClip(ctx.frameClip(baseX, scaleCoord(elem.Top, dpi), img.Bounds()))
	c.SetDst(img)
	c.SetSrc(image.NewUniform(ctx.textColor))

	for i, line := range ctx.lines {
		lineWidth := measureTextWidth(ctx.face, line)
		x := calculateAlignedX(ctx.textAlign, ctx.scaledContainerWidth, lineWidth, baseX)
		y := baseY + (ctx.lineHeight * i)

		pt := freetype.Pt(x, y)
		if _, err := c.DrawString(line, pt); err != nil {
			return err
		}
	}
	return nil
}

// renderTextTransformed rasterizes the text in local coordinates and composites its frame.
func (r *TemplateRenderer) renderTextTransformed(img *image.RGBA, elem CanvasElement, ctx textRenderContext, dpi int) error {
	// Create temporary image - use container width if alignment matters
	margin := 2
	leftExtent := min(0, calculateAlignedX(ctx.textAlign, ctx.scaledContainerWidth, ctx.textWidth, 0))
	rightExtent := max(ctx.textWidth+leftExtent, ctx.scaledContainerWidth)
	if ctx.textAlign == "left" {
		rightExtent = ctx.textWidth
	}
	tempWidth := rightExtent - leftExtent + margin*2
	tempHeight := ctx.textHeight + margin*2
	baseX := margin - leftExtent
	if ctx.autofit.frame {
		// The frame, not the text, decides the box that gets rotated.
		baseX = margin
		tempWidth = ctx.scaledContainerWidth + margin*2
		if ctx.frameHeight > 0 {
			tempHeight = ctx.frameHeight + margin*2
		}
	}

	// The box size comes from user-supplied canvas JSON, and rotation grows the
	// bounds again, so reject (rather than clamp, which would move the text
	// origin for centre and right alignment) anything beyond the pixel budget
	// before either buffer is allocated.
	theta := math.Abs(elem.Angle * math.Pi / 180)
	sinA, cosA := math.Abs(math.Sin(theta)), math.Abs(math.Cos(theta))
	scaledWidth := float64(tempWidth) * ctx.frameScaleX
	scaledHeight := float64(tempHeight) * ctx.frameScaleY
	rotW := scaledWidth*cosA + scaledHeight*sinA
	rotH := scaledWidth*sinA + scaledHeight*cosA
	if tempWidth <= 0 || tempHeight <= 0 || !(rotW > 0 && rotW <= maxRenderCoordPixels && rotH > 0 && rotH <= maxRenderCoordPixels) ||
		float64(tempWidth)*float64(tempHeight) > maxRenderPixels || rotW*rotH > maxRenderPixels {
		return fmt.Errorf("%w: transformed text %dx%d px", errRenderLimit, tempWidth, tempHeight)
	}
	if err := elem.work.spend(float64(tempWidth)*float64(tempHeight) + rotW*rotH); err != nil {
		return err
	}

	// Create temporary image with transparent background
	tempImg := image.NewRGBA(image.Rect(0, 0, tempWidth, tempHeight))

	// Draw text on temporary image
	c := freetype.NewContext()
	c.SetDPI(72)
	c.SetFont(ctx.font)
	c.SetFontSize(ctx.scaledFontSize)
	c.SetClip(ctx.frameClip(baseX, margin, tempImg.Bounds()))
	c.SetDst(tempImg)
	c.SetSrc(image.NewUniform(ctx.textColor))

	baseY := margin + ctx.metrics.Ascent.Round()

	for i, line := range ctx.lines {
		lineWidth := measureTextWidth(ctx.face, line)

		textX := calculateAlignedX(ctx.textAlign, ctx.scaledContainerWidth, lineWidth, baseX)

		y := baseY + (ctx.lineHeight * i)
		pt := freetype.Pt(textX, y)
		if _, err := c.DrawString(line, pt); err != nil {
			return err
		}
	}

	// Source margin belongs outside the object frame. Transform about
	// the actual top-left point instead of the temporary raster corner.
	return drawScaledTransformed(img, tempImg, float64(scaleCoord(elem.Left, dpi)), float64(scaleCoord(elem.Top, dpi)),
		float64(baseX), float64(margin), elem.Angle, ctx.frameScaleX, ctx.frameScaleY, elem.work)
}

// renderText renders a text element
func (r *TemplateRenderer) renderText(img *image.RGBA, elem CanvasElement, entity *EntityData, dpi int) error {
	// Resolve text content with placeholder replacement
	text, err := r.resolveTextContent(elem.Text, entity)
	if err != nil {
		return err
	}
	return r.renderResolvedText(img, elem, text, dpi)
}

func (r *TemplateRenderer) renderResolvedText(img *image.RGBA, elem CanvasElement, text string, dpi int) error {
	if text == "" {
		return nil
	}

	// Prepare all rendering context
	ctx, err := r.prepareTextRender(elem, text, dpi)
	if err != nil {
		return err
	}
	defer func() { _ = ctx.face.Close() }()

	if elem.Angle == 0 && ctx.frameScaleX == 1 && ctx.frameScaleY == 1 {
		return r.renderTextDirect(img, elem, ctx, dpi)
	}
	return r.renderTextTransformed(img, elem, ctx, dpi)
}

// measureTextWidth calculates the width of text in pixels
func measureTextWidth(face font.Face, text string) int {
	var width int
	for _, ch := range text {
		awidth, ok := face.GlyphAdvance(ch)
		if ok {
			width += awidth.Round()
		}
	}
	return width
}

// splitLabelLines keeps explicit empty lines, including a trailing newline.
func splitLabelLines(text string) []string {
	return strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
}

// wrapTextSimple wraps each paragraph to fit, preserving manual line breaks.
func wrapTextSimple(face font.Face, text string, maxWidth int) []string {
	if text == "" {
		return nil
	}
	if maxWidth <= 0 {
		return splitLabelLines(text)
	}
	var lines []string
	spaceWidth := measureTextWidth(face, " ")
	for _, paragraph := range splitLabelLines(text) {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		var line []string
		width := 0
		for _, word := range words {
			wordWidth := measureTextWidth(face, word)
			if len(line) > 0 && width+spaceWidth+wordWidth > maxWidth {
				lines = append(lines, strings.Join(line, " "))
				line = nil
				width = 0
			}
			if len(line) > 0 {
				width += spaceWidth
			}
			line = append(line, word)
			width += wordWidth
		}
		lines = append(lines, strings.Join(line, " "))
	}
	return lines
}

// calculateTextHeight calculates the total height of wrapped text
func calculateTextHeight(face font.Face, lines []string) int {
	if len(lines) == 0 {
		return 0
	}
	metrics := face.Metrics()
	lineHeight := (metrics.Ascent + metrics.Descent).Round()
	return lineHeight * len(lines)
}

// findOptimalFontSize finds the largest font size that fits text within bounds
func (r *TemplateRenderer) findOptimalFontSize(text string, fontFace *truetype.Font, maxWidth, maxHeight, maxFontSize float64, dpi int) float64 {
	const minFontSize = 6.0

	// Scale bounds from screen DPI to pixels
	// The bounds are in screen pixels (96 DPI), we need to find font size in screen DPI
	// that will fit, then it gets scaled to render DPI later
	widthPx := int(maxWidth)
	heightPx := int(maxHeight)

	// Binary search for optimal font size
	low := minFontSize
	high := maxFontSize
	bestSize := minFontSize

	for high-low > 0.5 {
		mid := (low + high) / 2

		// Create face at this size (in screen coordinates)
		face := truetype.NewFace(fontFace, &truetype.Options{
			Size:              mid,
			DPI:               72,
			GlyphCacheEntries: 16,
		})

		// Wrap text and calculate dimensions
		lines := wrapTextSimple(face, text, widthPx)
		textHeight := calculateTextHeight(face, lines)

		// Check if all lines fit width-wise
		allLinesFit := true
		for _, line := range lines {
			lineWidth := measureTextWidth(face, line)
			if lineWidth > widthPx {
				allLinesFit = false
				break
			}
		}

		_ = face.Close()
		if allLinesFit && textHeight <= heightPx {
			// This size fits, try larger
			bestSize = mid
			low = mid + 0.5
		} else {
			// Too big, try smaller
			high = mid - 0.5
		}
	}

	return bestSize
}

// renderDataField renders a data field element with word wrap and auto-fit support
func (r *TemplateRenderer) renderDataField(img *image.RGBA, elem CanvasElement, entity *EntityData, dpi int) error {
	if elem.Data == nil {
		return nil
	}

	field, _ := elem.Data["field"].(string)
	var value string

	if entity == nil {
		return nil
	}
	value = r.getFieldValue(field, entity)

	if value == "" {
		return nil
	}

	// Field values are data, not templates. A literal placeholder inside a
	// value must not be evaluated a second time.
	return r.renderResolvedText(img, elem, value, dpi)
}

// renderBarcode renders a barcode element
func (r *TemplateRenderer) renderBarcode(img *image.RGBA, elem CanvasElement, entity *EntityData, dpi int) error {
	if elem.Data == nil {
		return nil
	}

	format, _ := elem.Data["format"].(string)
	contentSource, _ := elem.Data["contentSource"].(string)

	content := r.getBarcodeContent(contentSource, entity)
	if len(content) > maxRenderTextBytes {
		return fmt.Errorf("%w: barcode content too long", errRenderLimit)
	}

	if content == "" {
		// Nothing to encode: usually a missing HBOX_OPTIONS_HOSTNAME for URL sources, or a
		// field the item does not have. Skip the element rather than print a placeholder.
		log.Debug().Str("format", format).Str("source", contentSource).
			Msg("label template barcode skipped, content is empty")
		return nil
	}

	// Calculate dimensions
	width := scaleCoord(elem.Width*elem.ScaleX, dpi)
	height := scaleCoord(elem.Height*elem.ScaleY, dpi)

	if width <= 0 || height <= 0 {
		width = 100
		height = 100
	}
	// A huge scale must not drive a huge allocation; anything beyond twice
	// the label is clipped away regardless.
	width, height = capToLabel(width, height, rotationCapBounds(img.Bounds(), elem.Angle))
	if err := elem.work.spend(2 * float64(width) * float64(height)); err != nil {
		return err
	}

	// Generate barcode
	opts := DefaultBarcodeOptions()
	opts.Width, opts.Height = width, height
	// The default is M, while templates deliberately designed for very
	// compact physical media may specify another level.
	switch elem.Data["errorCorrection"] {
	case "L":
		opts.ErrorCorrection = qr.L
	case "Q":
		opts.ErrorCorrection = qr.Q
	case "H":
		opts.ErrorCorrection = qr.H
	}

	barcodeImg, err := GenerateBarcode(BarcodeFormat(format), content, opts)
	if err != nil {
		// Draw placeholder on error
		log.Warn().Err(err).Str("format", format).Str("source", contentSource).
			Msg("label template barcode could not be generated, drawing a placeholder")
		barcodeImg = CreatePlaceholderBarcode(width, height, BarcodeFormat(format))
	}

	return drawTransformed(img, barcodeImg, float64(scaleCoord(elem.Left, dpi)), float64(scaleCoord(elem.Top, dpi)), 0, 0, elem.Angle, elem.work)
}

// renderImage draws an embedded image element (Fabric.js "Image" with a data: URL source).
// Remote URLs are deliberately not fetched: a template is user-supplied JSON and must not
// turn the server into an HTTP client. Unsupported sources render as nothing.
func (r *TemplateRenderer) renderImage(img *image.RGBA, elem CanvasElement, dpi int) error {
	width := scaleCoord(elem.Width*elem.ScaleX, dpi)
	height := scaleCoord(elem.Height*elem.ScaleY, dpi)
	if width <= 0 || height <= 0 {
		return nil
	}
	width, height = capToLabel(width, height, rotationCapBounds(img.Bounds(), elem.Angle))

	x := scaleCoord(elem.Left, dpi)
	y := scaleCoord(elem.Top, dpi)
	dest := image.Rect(x, y, x+width, y+height).Intersect(img.Bounds())
	if elem.Angle == 0 && dest.Empty() {
		return nil
	}

	src, err := decodeImageSourceWithBudget(elem.Src, elem.work)
	if errors.Is(err, errRenderLimit) {
		return err
	}
	if err != nil || src == nil {
		return nil
	}
	// Separable resize can produce an intermediate raster wider or taller
	// than either the source or output, so bound both possible passes.
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	intermediate := max(float64(srcW)*float64(height), float64(srcH)*float64(width))
	if intermediate > maxRenderPixels {
		return fmt.Errorf("%w: image resize intermediate", errRenderLimit)
	}
	if err := elem.work.spend(intermediate + float64(width)*float64(height)); err != nil {
		return err
	}
	resized := transform.Resize(src, width, height, transform.Lanczos)
	return drawTransformed(img, resized, float64(x), float64(y), 0, 0, elem.Angle, elem.work)
}

// capToLabel limits an element's pixel size to twice the label in each
// direction so that scale factors from untrusted canvas JSON cannot request
// arbitrarily large intermediate images.
func capToLabel(width, height int, bounds image.Rectangle) (int, int) {
	if maxW := 2 * bounds.Dx(); width > maxW {
		width = maxW
	}
	if maxH := 2 * bounds.Dy(); height > maxH {
		height = maxH
	}
	if width > 0 && height > maxRenderPixels/width {
		// Limit total intermediate pixels as well as each dimension.
		factor := math.Sqrt(float64(maxRenderPixels) / (float64(width) * float64(height)))
		width = max(1, int(float64(width)*factor))
		height = max(1, min(int(float64(height)*factor), maxRenderPixels/width))
	}
	return width, height
}

// decodeImageSource decodes a data: URL (base64 or percent-encoded) into an image.
func decodeImageSource(src string) (image.Image, error) {
	return decodeImageSourceWithBudget(src, nil)
}

func decodeImageSourceWithBudget(src string, work *renderWorkBudget) (image.Image, error) {
	if !strings.HasPrefix(src, "data:") {
		return nil, fmt.Errorf("unsupported image source")
	}
	comma := strings.Index(src, ",")
	if comma < 0 {
		return nil, fmt.Errorf("malformed data url")
	}
	meta, payload := src[5:comma], src[comma+1:]

	// Refuse oversized encoded input before DecodeString or QueryUnescape
	// allocates. Percent encoding uses at most three bytes per output byte.
	maxEncoded := 3 * maxImageSourceBytes
	if strings.HasSuffix(meta, ";base64") {
		maxEncoded = base64.StdEncoding.EncodedLen(maxImageSourceBytes)
	}
	if len(payload) > maxEncoded {
		return nil, fmt.Errorf("%w: embedded image exceeds %d bytes", errRenderLimit, maxImageSourceBytes)
	}
	if err := work.spend(float64(len(payload))); err != nil {
		return nil, err
	}
	var raw []byte
	var err error
	if strings.HasSuffix(meta, ";base64") {
		raw, err = base64.StdEncoding.DecodeString(payload)
	} else {
		var unescaped string
		unescaped, err = url.QueryUnescape(payload)
		raw = []byte(unescaped)
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > maxImageSourceBytes {
		return nil, fmt.Errorf("embedded image is %d bytes, limit is %d", len(raw), maxImageSourceBytes)
	}

	// Check the declared dimensions before decoding: a tiny PNG can declare a
	// huge canvas and image.Decode would allocate all of it.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageSourceDim || cfg.Height > maxImageSourceDim {
		return nil, fmt.Errorf("embedded image is %dx%d, limit is %dx%d", cfg.Width, cfg.Height, maxImageSourceDim, maxImageSourceDim)
	}

	if err := work.spend(float64(cfg.Width) * float64(cfg.Height)); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	return decoded, err
}

// renderRect renders a rectangle element. Every band is clipped to the image
// first so an element placed far outside the label costs nothing.
func (r *TemplateRenderer) renderRect(img *image.RGBA, elem CanvasElement, dpi int) error {
	x := scaleCoord(elem.Left, dpi)
	y := scaleCoord(elem.Top, dpi)
	width := scaleCoord(elem.Width*elem.ScaleX, dpi)
	height := scaleCoord(elem.Height*elem.ScaleY, dpi)
	if elem.Angle != 0 {
		if width <= 0 || height <= 0 || float64(width)*float64(height) > maxRenderPixels {
			return fmt.Errorf("%w: rotated rectangle", errRenderLimit)
		}
		if err := elem.work.spend(float64(width) * float64(height)); err != nil {
			return err
		}
		tile := image.NewRGBA(image.Rect(0, 0, width, height))
		local := elem
		local.Left, local.Top, local.Angle = 0, 0, 0
		if err := r.renderRect(tile, local, dpi); err != nil {
			return err
		}
		return drawTransformed(img, tile, float64(x), float64(y), 0, 0, elem.Angle, elem.work)
	}
	rect := image.Rect(x, y, x+width, y+height)
	if rect.Intersect(img.Bounds()).Empty() {
		return nil
	}

	// Draw fill if not transparent
	if elem.Fill != "" && elem.Fill != "transparent" {
		fillRect(img, rect, parseColor(elem.Fill))
	}

	// Draw stroke if present
	if elem.Stroke != "" && elem.Stroke != "transparent" {
		strokeColor := parseColor(elem.Stroke)
		sw := scaleCoord(elem.StrokeWidth, dpi)
		if sw < 1 {
			sw = 1
		}
		fillRect(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+sw), strokeColor) // top
		fillRect(img, image.Rect(rect.Min.X, rect.Max.Y-sw, rect.Max.X, rect.Max.Y), strokeColor) // bottom
		fillRect(img, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+sw, rect.Max.Y), strokeColor) // left
		fillRect(img, image.Rect(rect.Max.X-sw, rect.Min.Y, rect.Max.X, rect.Max.Y), strokeColor) // right
	}

	return nil
}

// fillRect paints the part of rect that lies inside img.
func fillRect(img *image.RGBA, rect image.Rectangle, c color.Color) {
	if visible := rect.Intersect(img.Bounds()); !visible.Empty() {
		draw.Draw(img, visible, &image.Uniform{C: c}, image.Point{}, draw.Src)
	}
}

// renderLine renders a line element
func (r *TemplateRenderer) renderLine(img *image.RGBA, elem CanvasElement, dpi int) error {
	geometry := geometryForLine(elem, dpi)

	strokeColor := parseColor(elem.Stroke)
	if elem.Stroke == "" {
		strokeColor = color.Black
	}

	// Clip the affine stroke to the label before visiting pixels, even for
	// enormous thicknesses or endpoints far outside the label.
	l, t, rr, b := geometry.bounds(affineFor(0, 0, 0, 1, 1))
	bounds := img.Bounds()
	left := int(max(float64(bounds.Min.X), min(float64(bounds.Max.X), math.Floor(l))))
	right := int(max(float64(bounds.Min.X), min(float64(bounds.Max.X), math.Ceil(rr+1))))
	top := int(max(float64(bounds.Min.Y), min(float64(bounds.Max.Y), math.Floor(t))))
	bottom := int(max(float64(bounds.Min.Y), min(float64(bounds.Max.Y), math.Ceil(b+1))))
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			if geometry.contains(float64(x), float64(y)) {
				img.Set(x, y, strokeColor)
			}
		}
	}

	return nil
}

// renderGroup renders a group element (which may contain a barcode)
func (r *TemplateRenderer) renderGroup(img *image.RGBA, elem CanvasElement, entity *EntityData, dpi int) error {
	// Check if this group is a barcode
	if elem.Data != nil {
		if dataType, ok := elem.Data["type"].(string); ok && dataType == "barcode" {
			return r.renderBarcode(img, elem, entity, dpi)
		}
	}

	// Fabric group geometry positions children relative to its centre, but
	// the saved frame is not a clipping path. Allocate the union of child
	// extents, allowing e.g. longer resolved data fields to draw outside it.
	if elem.ScaleX <= 0 || elem.ScaleY <= 0 {
		return nil
	}
	var bounds contentBox
	children := make([]CanvasElement, 0, len(elem.Objects))
	for _, raw := range elem.Objects {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		child := parseCanvasElement(m)
		if child.Hidden {
			continue
		}
		child.Left += elem.Width / 2
		child.Top += elem.Height / 2
		child.work = elem.work
		child.unbounded = elem.unbounded
		if err := r.accumulateBounds(child, entity, dpi, affineFor(0, 0, 0, 1, 1), &bounds); err != nil {
			return err
		}
		children = append(children, child)
	}
	if !bounds.visible {
		return nil
	}
	const margin = 2 // Allow glyph overhang and the edge of a stroked line.
	box := image.Rect(int(math.Floor(bounds.left))-margin, int(math.Floor(bounds.top))-margin,
		int(math.Ceil(bounds.right))+margin, int(math.Ceil(bounds.bottom))+margin)
	pixels := float64(box.Dx()) * float64(box.Dy())
	scaledPixels := pixels * elem.ScaleX * elem.ScaleY
	if pixels <= 0 || max(pixels, scaledPixels) > maxRenderPixels {
		return fmt.Errorf("%w: group raster", errRenderLimit)
	}
	if err := elem.work.spend(pixels); err != nil {
		return err
	}
	tile := image.NewRGBA(box)
	for _, child := range children {
		if err := elem.work.spend(pixels); err != nil {
			return err
		}
		if err := r.renderElement(tile, child, entity, dpi); err != nil {
			return err
		}
	}
	return drawScaledTransformed(img, tile, float64(scaleCoord(elem.Left, dpi)), float64(scaleCoord(elem.Top, dpi)),
		float64(-box.Min.X), float64(-box.Min.Y), elem.Angle, elem.ScaleX, elem.ScaleY, elem.work)
}

// formatNumber renders a quantity without trailing zeros (1, 1.5, 0.25).
func formatNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// fieldValues returns every named field for an entity. Keys are the field
// names used by data fields, {{placeholders}} and barcode sources; several
// aliases are kept so templates saved before items and locations merged into
// entities keep rendering.
var cableFields = [...]string{"cable_connector_a", "cable_connector_b", "cable_connector_pair", "cable_direction", "cable_length", "cable_family", "cable_data_rate", "cable_power", "cable_claimed_data_rate", "cable_verified_data_rate", "cable_claimed_power", "cable_verified_power", "cable_test_status", "cable_last_tested", "cable_capability_summary", "cable_configuration", "cable_target_device", "cable_channels", "wire_gauge", "wire_remaining_length"}

func fieldValues(entity *EntityData) map[string]string {
	path := strings.Join(entity.LocationPath, " > ")
	tags := strings.Join(entity.Tags, ", ")
	now := time.Now()

	values := map[string]string{
		"name":          entity.Name,
		"item_name":     entity.Name,
		"description":   entity.Description,
		"asset_id":      entity.AssetID,
		"serial_number": entity.SerialNumber,
		"model_number":  entity.ModelNumber,
		"manufacturer":  entity.Manufacturer,
		"location":      entity.LocationName,
		"location_name": entity.LocationName,
		"location_path": path,
		"path":          path,
		"tags":          tags,
		"labels":        tags, // legacy alias
		"quantity":      formatNumber(entity.Quantity),
		"item_count":    formatNumber(entity.ItemCount),
		"notes":         entity.Notes,
		"id":            entity.ID.String(),
		"item_url":      entity.ItemURL,
		"location_url":  entity.LocationURL,
		"asset_url":     entity.AssetURL,
		"url":           entity.URL(),
		"current_date":  now.Format("2006-01-02"),
		"current_time":  now.Format("15:04"),
	}
	for _, key := range cableFields {
		values[key] = entity.CableFields[key]
	}
	return values
}

// replaceDataPlaceholders replaces tokens from the original template only;
// embedded values are never interpreted as additional placeholders. Bound
// the replacement as it grows, before allocating an oversized result.
func (r *TemplateRenderer) replaceDataPlaceholders(text string, entity *EntityData) (string, error) {
	if len(text) > maxRenderTextBytes {
		return "", fmt.Errorf("%w: label text exceeds %d bytes", errRenderLimit, maxRenderTextBytes)
	}
	if entity == nil {
		return text, nil
	}
	fields := fieldValues(entity)
	var result strings.Builder
	prev := 0
	for _, match := range placeholderTokenPattern.FindAllStringIndex(text, -1) {
		token := text[match[0]:match[1]]
		field := token[2 : len(token)-2]
		value, ok := fields[field]
		if !ok {
			if key, custom := strings.CutPrefix(field, "custom_"); custom {
				value, ok = entity.CustomFields[key]
			}
		}
		if !ok && !placeholderPattern.MatchString(token) {
			// Non-placeholder braces (including spaces) stay literal unless
			// they were an exact custom field key.
			value = token
		}
		if result.Len()+match[0]-prev > maxRenderTextBytes ||
			len(value) > maxRenderTextBytes-result.Len()-(match[0]-prev) {
			return "", fmt.Errorf("%w: expanded label text exceeds %d bytes", errRenderLimit, maxRenderTextBytes)
		}
		result.WriteString(text[prev:match[0]])
		result.WriteString(value)
		prev = match[1]
	}
	if len(text)-prev > maxRenderTextBytes-result.Len() {
		return "", fmt.Errorf("%w: expanded label text exceeds %d bytes", errRenderLimit, maxRenderTextBytes)
	}
	result.WriteString(text[prev:])
	return result.String(), nil
}

var (
	placeholderPattern      = regexp.MustCompile(`^\{\{[A-Za-z0-9_]+\}\}$`)
	placeholderTokenPattern = regexp.MustCompile(`\{\{[^{}]+\}\}`)
)

// getFieldValue returns the value for a specific field name
func (r *TemplateRenderer) getFieldValue(field string, entity *EntityData) string {
	if entity == nil {
		return ""
	}

	if value, ok := fieldValues(entity)[field]; ok {
		return value
	}

	// Check custom fields
	if key, ok := strings.CutPrefix(field, "custom_"); ok {
		return entity.CustomFields[key]
	}

	return ""
}

// getBarcodeContent returns the content for a barcode based on source type
func (r *TemplateRenderer) getBarcodeContent(source string, entity *EntityData) string {
	// Empty is a genuinely empty fixed value, not an implicit page URL.
	if source == "" {
		return ""
	}
	if entity != nil {
		if value, ok := fieldValues(entity)[source]; ok {
			return value
		}
	} else {
		// Named entity sources remain empty without an entity; typed constants
		// do not need an entity to render.
		if _, ok := fieldValues(&EntityData{})[source]; ok {
			return ""
		}
	}
	// Any other source is a fixed literal, including braces if typed by the user.
	return source
}

// parseColor parses a color string (hex or named) into a color.Color
func parseColor(s string) color.Color {
	if s == "" {
		return color.Black
	}

	// Handle hex colors
	if strings.HasPrefix(s, "#") {
		s = s[1:]
		var r, g, b uint8

		switch len(s) {
		case 3:
			_, _ = fmt.Sscanf(s, "%1x%1x%1x", &r, &g, &b)
			r *= 17
			g *= 17
			b *= 17
		case 6:
			_, _ = fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b)
		default:
			return color.Black
		}

		return color.RGBA{R: r, G: g, B: b, A: 255}
	}

	// Handle named colors
	switch strings.ToLower(s) {
	case "black":
		return color.Black
	case "white":
		return color.White
	case "red":
		return color.RGBA{R: 255, G: 0, B: 0, A: 255}
	case "green":
		return color.RGBA{R: 0, G: 128, B: 0, A: 255}
	case "blue":
		return color.RGBA{R: 0, G: 0, B: 255, A: 255}
	case "gray", "grey":
		return color.RGBA{R: 128, G: 128, B: 128, A: 255}
	default:
		return color.Black
	}
}

// RenderPreview renders a template preview with sample data
func (r *TemplateRenderer) RenderPreview(template *TemplateData) ([]byte, error) {
	sample := &EntityData{
		ID:           uuid.New(),
		Name:         "Sample Item",
		Description:  "This is a sample item for preview",
		AssetID:      "000-001",
		SerialNumber: "SN123456789",
		ModelNumber:  "MODEL-X100",
		Manufacturer: "Acme Corp",
		LocationName: "Storage Room",
		LocationPath: []string{"Building A", "Floor 2", "Storage Room"},
		Tags:         []string{"Electronics", "Office"},
		CustomFields: map[string]string{
			"color": "Blue",
			"size":  "Medium",
		},
		ItemCount:   1,
		Quantity:    1,
		Notes:       "Sample notes for preview",
		ItemURL:     "https://example.com/item/sample",
		LocationURL: "https://example.com/location/sample",
		AssetURL:    "https://example.com/a/000-001",
	}

	return r.RenderTemplate(RenderContext{
		Entity:   sample,
		Template: template,
	})
}

// fitPrefix keeps the font size and leaves a visible indication of omitted text.
func fitPrefix(face font.Face, text string, width int) string {
	text = strings.Join(strings.Fields(text), " ")
	if font.MeasureString(face, text).Ceil() <= width {
		return text
	}
	suffix := "…"
	used := font.MeasureString(face, suffix)
	if used.Ceil() > width {
		return ""
	}
	for i, ch := range text {
		advance, _ := face.GlyphAdvance(ch)
		used += advance
		if used.Ceil() > width {
			return strings.TrimSpace(text[:i]) + suffix
		}
	}
	return text
}
