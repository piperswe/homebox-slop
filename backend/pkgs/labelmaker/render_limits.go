package labelmaker

import (
	"errors"
	"fmt"
	"math"
)

// Keep the aggregate work for a whole label request bounded, including each
// label in a batch and all temporary images. Individual raster dimensions are
// checked separately before allocation.
const (
	maxRenderWork        = 250_000_000
	maxRenderElements    = 256
	maxRenderDepth       = 16
	maxRenderTextBytes   = 4096
	maxRenderFontPixels  = 1024
	maxRenderCoordPixels = 10_000_000
	maxRenderLabels      = 1000
	maxSheetSlots        = 5000 // 50 columns x 100 rows, the sheet layout schema limit.
)

var errRenderLimit = errors.New("label rendering exceeds the renderer limit")

type renderWorkBudget struct {
	remaining float64
}

func newRenderWorkBudget() *renderWorkBudget {
	return &renderWorkBudget{remaining: maxRenderWork}
}

func (b *renderWorkBudget) spend(units float64) error {
	if units < 0 || math.IsNaN(units) || math.IsInf(units, 0) {
		return errRenderLimit
	}
	if b == nil {
		return nil
	}
	if units > b.remaining {
		return errRenderLimit
	}
	b.remaining -= units
	return nil
}

// Validate the entire object tree up front, even if some objects are not
// visible or of a currently unsupported group type. Future rendering of
// nested groups will inherit the same bounds.
func validateCanvasLimits(canvas map[string]interface{}) error {
	objects, _ := canvas["objects"].([]interface{})
	count := 0
	var walk func([]interface{}, int) error
	walk = func(nodes []interface{}, depth int) error {
		if depth > maxRenderDepth || len(nodes) > maxRenderElements-count {
			return fmt.Errorf("%w: too many or too deeply nested canvas elements", errRenderLimit)
		}
		count += len(nodes)
		for _, node := range nodes {
			m, ok := node.(map[string]interface{})
			if !ok {
				continue
			}
			e := parseCanvasElement(m)
			if err := validateElementGeometry(e); err != nil {
				return err
			}
			if len(e.Objects) > 0 {
				if err := walk(e.Objects, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(objects, 1)
}

func validateElementGeometry(e CanvasElement) error {
	for _, n := range []float64{e.Left, e.Top, e.Width, e.Height, e.ScaleX, e.ScaleY, e.Angle, e.X1, e.X2, e.Y1, e.Y2, e.FontSize, e.StrokeWidth, e.Width * e.ScaleX, e.Height * e.ScaleY} {
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > maxRenderCoordPixels {
			return fmt.Errorf("%w: invalid element geometry", errRenderLimit)
		}
	}
	for _, key := range []string{"fixedWidth", "fixedHeight", "maxFontSize"} {
		if n, ok := e.Data[key].(float64); ok && (math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > maxRenderCoordPixels) {
			return fmt.Errorf("%w: invalid text frame geometry", errRenderLimit)
		}
	}
	return nil
}

func validateTextWork(elem CanvasElement, text string, dpi int) error {
	if len(text) > maxRenderTextBytes {
		return fmt.Errorf("%w: label text exceeds %d bytes", errRenderLimit, maxRenderTextBytes)
	}
	fontSize := elem.FontSize
	if fontSize <= 0 {
		fontSize = 16
	}
	if cfg := getAutofitConfig(elem); cfg.enabled && cfg.maxFontSize > 0 {
		fontSize = max(fontSize, cfg.maxFontSize)
	}
	scaled := scaleSize(fontSize*max(1, elem.ScaleY), dpi)
	if !(scaled > 0) || scaled > maxRenderFontPixels {
		return fmt.Errorf("%w: font exceeds %d pixels", errRenderLimit, maxRenderFontPixels)
	}
	// Rasterizing glyphs costs substantially more than measuring advances.
	// Charge a conservative upper bound before constructing the font face.
	return elem.work.spend(float64(len(text)) * (scaled*scaled + 128))
}

func batchRenderBudget(items []*EntityData) (*renderWorkBudget, error) {
	if len(items) > maxRenderLabels {
		return nil, fmt.Errorf("%w: too many labels", errRenderLimit)
	}
	return newRenderWorkBudget(), nil
}
