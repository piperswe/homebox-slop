package labelmaker

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"math"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"github.com/rs/zerolog/log"
)

// Auto length is for continuous tape: the label is as long as its content
// needs, with the template width as the minimum. It is a template setting kept
// in canvasData so it needs no schema change.
const autoLengthKey = "autoLength"

// maxAutoLengthMM bounds how much tape one label can use.
const maxAutoLengthMM = 1000.0

// IsAutoLength reports whether a template's width follows its content.
func IsAutoLength(canvasData map[string]interface{}) bool {
	enabled, _ := canvasData[autoLengthKey].(bool)
	return enabled
}

// autoLengthWidth returns the width in pixels for an auto-length label: the
// rightmost content edge plus a margin equal to the leftmost element's offset,
// and never less than minWidth.
func (r *TemplateRenderer) autoLengthWidth(canvasData map[string]interface{}, entity *EntityData, dpi, minWidth int, work *renderWorkBudget) (int, error) {
	objects, _ := canvasData["objects"].([]interface{})

	left, right := math.Inf(1), 0.0
	for _, obj := range objects {
		objMap, ok := obj.(map[string]interface{})
		if !ok {
			continue
		}
		elem := parseCanvasElement(objMap)
		if elem.Hidden {
			continue
		}
		elem.unbounded = true
		elem.work = work

		minX, _, maxX, _, ok, err := r.contentBounds(elem, entity, dpi)
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		left = min(left, minX)
		right = max(right, maxX)
	}

	width := float64(minWidth)
	if right > 0 {
		width = max(width, math.Ceil(right+max(left, 0)))
	}
	if width > float64(mmToPixels(maxAutoLengthMM, dpi)) {
		return 0, fmt.Errorf("label would be longer than %g mm", maxAutoLengthMM)
	}
	return int(width), nil
}

// contentBounds excludes hidden descendants as well as hidden top-level
// objects. A group's local frame is centred just like its drawn children.
func (r *TemplateRenderer) contentBounds(elem CanvasElement, entity *EntityData, dpi int) (minX, minY, maxX, maxY float64, ok bool, err error) {
	if elem.Hidden {
		return 0, 0, 0, 0, false, nil
	}
	if strings.EqualFold(elem.Type, "line") {
		ax, ay, bx, by := transformedLine(elem, dpi)
		radius := float64(max(1, scaleCoord(elem.StrokeWidth*max(math.Abs(elem.ScaleX), math.Abs(elem.ScaleY)), dpi))) / 2
		return min(ax, bx) - radius, min(ay, by) - radius, max(ax, bx) + radius, max(ay, by) + radius, true, nil
	}
	angle := elem.Angle * math.Pi / 180
	sin, cos := math.Sincos(angle)
	x, y := scaleSize(elem.Left, dpi), scaleSize(elem.Top, dpi)
	add := func(px, py float64) {
		tx, ty := x+px*cos-py*sin, y+px*sin+py*cos
		if !ok {
			minX, minY, maxX, maxY, ok = tx, ty, tx, ty, true
			return
		}
		minX, minY, maxX, maxY = min(minX, tx), min(minY, ty), max(maxX, tx), max(maxY, ty)
	}
	dataType, _ := elem.Data["type"].(string)
	if strings.EqualFold(elem.Type, "group") && dataType != "barcode" && dataType != "data_field" {
		for _, raw := range elem.Objects {
			m, valid := raw.(map[string]interface{})
			if !valid {
				continue
			}
			child := parseCanvasElement(m)
			child.work = elem.work
			l, t, right, b, visible, err := r.contentBounds(child, entity, dpi)
			if err != nil {
				return 0, 0, 0, 0, false, err
			}
			if !visible {
				continue
			}
			for _, p := range [][2]float64{{l, t}, {right, t}, {l, b}, {right, b}} {
				add((p[0]+scaleSize(elem.Width/2, dpi))*elem.ScaleX, (p[1]+scaleSize(elem.Height/2, dpi))*elem.ScaleY)
			}
		}
		return minX, minY, maxX, maxY, ok, nil
	}
	w, h, visible, err := r.elementExtent(elem, entity, dpi)
	if err != nil || !visible {
		return 0, 0, 0, 0, false, err
	}
	for _, p := range [][2]float64{{0, 0}, {w, 0}, {0, h}, {w, h}} {
		add(p[0], p[1])
	}
	return minX, minY, maxX, maxY, ok, nil
}

// elementExtent is the unrotated size, in render pixels, of what an element
// draws. ok is false when it draws nothing.
func (r *TemplateRenderer) elementExtent(elem CanvasElement, entity *EntityData, dpi int) (w, h float64, ok bool, err error) {
	dataType, _ := elem.Data["type"].(string)
	elemType := strings.ToLower(elem.Type)
	box := func() (float64, float64, bool, error) {
		return float64(scaleCoord(elem.Width*elem.ScaleX, dpi)),
			float64(scaleCoord(elem.Height*elem.ScaleY, dpi)), true, nil
	}
	text := func(s string) (float64, float64, bool, error) {
		if s == "" {
			return 0, 0, false, nil
		}
		ctx, err := r.prepareTextRender(elem, s, dpi)
		if err != nil {
			return 0, 0, false, err
		}
		defer func() { _ = ctx.face.Close() }()
		width := ctx.textWidth
		if ctx.textAlign != "left" {
			width = max(width, ctx.scaledContainerWidth)
		}
		return float64(width), float64(ctx.textHeight), true, nil
	}

	switch dataType {
	case "barcode":
		source, _ := elem.Data["contentSource"].(string)
		if r.getBarcodeContent(source, entity) == "" {
			return 0, 0, false, nil
		}
		return box()
	case "data_field":
		field, _ := elem.Data["field"].(string)
		return text(r.getFieldValue(field, entity))
	}

	switch elemType {
	case "itext", "i-text", "text", "textbox":
		content, err := r.resolveTextContent(elem.Text, entity)
		if err != nil {
			return 0, 0, false, err
		}
		return text(content)
	case "rect", "image", "group":
		return box()
	case "line":
		return box()
	}
	return 0, 0, false, nil
}

// renderTapePDF puts each auto-length label on a page of its own size, since
// their lengths differ and a grid would overlap them.
func (r *TemplateRenderer) renderTapePDF(template *TemplateData, items []*EntityData) ([]byte, error) {
	dpi := template.DPI
	if dpi <= 0 {
		dpi = 300
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)

	work, err := batchRenderBudget(items)
	if err != nil {
		return nil, err
	}
	pages := 0
	for i, item := range items {
		if item == nil {
			continue
		}
		data, err := r.renderTemplateWithBudget(RenderContext{Entity: item, Template: template}, work)
		if err != nil {
			if errors.Is(err, errRenderLimit) {
				return nil, err
			}
			log.Warn().Err(err).Int("index", i).Msg("failed to render label template, skipping")
			continue
		}
		size, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to read rendered label: %w", err)
		}

		width := float64(size.Width) * 25.4 / float64(dpi)
		pdf.AddPageFormat("P", fpdf.SizeType{Wd: width, Ht: template.Height})
		name := fmt.Sprintf("label_%d", i)
		options := fpdf.ImageOptions{ImageType: "PNG"}
		pdf.RegisterImageOptionsReader(name, options, bytes.NewReader(data))
		pdf.ImageOptions(name, 0, 0, width, template.Height, false, options, 0, "")
		pages++
	}
	if pages == 0 {
		return nil, fmt.Errorf("no labels could be rendered")
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}
	return buf.Bytes(), nil
}
