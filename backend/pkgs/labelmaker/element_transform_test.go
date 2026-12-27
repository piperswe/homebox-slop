package labelmaker

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	transformTestAngle   = "angle"
	transformTestBarcode = "barcode"
)

func renderGeometry(t *testing.T, r *TemplateRenderer, auto bool, objects ...interface{}) image.Image {
	t.Helper()
	tpl := &TemplateData{Width: 40, Height: 40, DPI: 96, CanvasData: map[string]interface{}{keyObjects: objects, autoLengthKey: auto}}
	out, err := r.RenderTemplate(RenderContext{Template: tpl, Entity: &EntityData{AssetID: "000-123"}})
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	return img
}

func TestHiddenObjectsDoNotRenderOrExtendTape(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	visible := canvasObject("rect", 20, 20, 30, 15, map[string]interface{}{"fill": black})
	hidden := canvasObject("rect", 300, 20, 80, 15, map[string]interface{}{"fill": black, "visible": false})
	for _, auto := range []bool{false, true} {
		base := renderGeometry(t, r, auto, visible)
		got := renderGeometry(t, r, auto, visible, hidden)
		require.Equal(t, base, got)
	}
	hidden["visible"] = true
	require.Greater(t, renderGeometry(t, r, true, visible, hidden).Bounds().Dx(), renderGeometry(t, r, true, visible).Bounds().Dx())
}

func TestClockwiseRectangleAndGroupGeometry(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	rect := canvasObject("Rect", 90, 30, 40, 10, map[string]interface{}{"fill": black, transformTestAngle: 90.0})
	got, ok := inkBounds(renderGeometry(t, r, false, rect))
	require.True(t, ok)
	require.Equal(t, image.Rect(80, 30, 90, 70), got)
	group := canvasObject("Group", 90, 30, 40, 10, map[string]interface{}{
		transformTestAngle: 90.0, keyObjects: []interface{}{
			canvasObject("Rect", -20, -5, 40, 10, map[string]interface{}{"fill": black}),
		},
	})
	got, ok = inkBounds(renderGeometry(t, r, false, group))
	require.True(t, ok)
	require.Equal(t, image.Rect(80, 30, 90, 70), got)
}

func TestFabricLineUsesLocalEndpointsAndTransforms(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	line := canvasObject("Line", 100, 20, 40, 0, map[string]interface{}{
		transformTestAngle: 90.0, "scaleX": 2.0, "strokeWidth": 2.0, "x1": 200.0, "y1": 80.0, "x2": 240.0, "y2": 80.0,
	})
	got, ok := inkBounds(renderGeometry(t, r, false, line))
	require.True(t, ok)
	require.InDelta(t, 98, got.Min.X, 2)
	require.InDelta(t, 20, got.Min.Y, 2)
	require.InDelta(t, 100, got.Max.Y, 3)
	require.LessOrEqual(t, got.Dx(), 5)
}

func TestRotatedBarcodeInkFollowsAnchor(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	barcode := canvasObject("Group", 100, 75, 130, 24, map[string]interface{}{
		transformTestAngle: 90.0, "originX": "center", "originY": "center",
		"data": map[string]interface{}{"type": transformTestBarcode, "format": "code128", "contentSource": "asset_id"},
	})
	got, ok := inkBounds(renderGeometry(t, r, false, barcode))
	require.True(t, ok)
	require.Greater(t, got.Dy(), got.Dx())
	require.Greater(t, got.Min.X, 85)
	require.Less(t, got.Max.X, 115)
	require.Less(t, got.Max.Y, 141)
}

func TestGroupDoesNotClipContentOutsideSavedFrame(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	group := canvasObject("Group", 10, 10, 20, 20, map[string]interface{}{
		keyObjects: []interface{}{
			canvasObject("Textbox", -10, -10, 20, 20, map[string]interface{}{"text": "LONGER LABEL TEXT", "fontSize": 14.0, "fill": black}),
		},
	})
	ink, ok := inkBounds(renderGeometry(t, r, false, group))
	require.True(t, ok)
	require.Greater(t, ink.Max.X, 60, "unframed content overflows the group's saved frame")
}

func TestNestedRotationsMeasureComposedCorners(t *testing.T) {
	r, err := NewTemplateRenderer()
	require.NoError(t, err)
	group := canvasObject("Group", 100, 100, 40, 40, map[string]interface{}{
		transformTestAngle: -45.0, keyObjects: []interface{}{
			canvasObject("Rect", 0, 0, 40, 40, map[string]interface{}{transformTestAngle: 45.0, "originX": "center", "originY": "center", "fill": black}),
		},
	})
	elem := parseCanvasElement(group)
	left, _, right, _, visible, err := r.contentBounds(elem, nil, 96)
	require.NoError(t, err)
	require.True(t, visible)
	require.InDelta(t, 40, right-left, 1, "opposing rotations leave a square axis-aligned")
}
