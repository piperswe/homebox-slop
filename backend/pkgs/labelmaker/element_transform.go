package labelmaker

import (
	"image"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// Rotate clockwise in raster (downward Y) coordinates about an explicit
// object origin. Nearest-neighbour sampling preserves barcode modules.
func drawTransformed(dst *image.RGBA, src image.Image, x, y, originX, originY, angle float64, work *renderWorkBudget) error {
	b := src.Bounds()
	if angle == 0 {
		at := image.Pt(int(math.Round(x-originX)), int(math.Round(y-originY)))
		draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(b.Size())}, src, b.Min, draw.Over)
		return nil
	}
	sin, cos := math.Sincos(angle * math.Pi / 180)
	// For exact right angles, avoid tiny floating point offsets changing pixels.
	if math.Abs(sin) < 1e-10 {
		sin = 0
	}
	if math.Abs(cos) < 1e-10 {
		cos = 0
	}
	if err := work.spend(float64(dst.Bounds().Dx()) * float64(dst.Bounds().Dy())); err != nil {
		return err
	}
	ox, oy := float64(b.Min.X)+originX, float64(b.Min.Y)+originY
	m := f64.Aff3{cos, -sin, x - cos*ox + sin*oy, sin, cos, y - sin*ox - cos*oy}
	xdraw.NearestNeighbor.Transform(dst, m, src, b, draw.Over, nil)
	return nil
}

func rotationCapBounds(bounds image.Rectangle, angle float64) image.Rectangle {
	if angle == 0 {
		return bounds
	}
	side := max(bounds.Dx(), bounds.Dy())
	return image.Rect(0, 0, side, side)
}

// Fabric line endpoint numbers refer to the original endpoint geometry, not
// canvas offsets. Normalize to local top-left before scaling and rotation.
func transformedLine(e CanvasElement, dpi int) (float64, float64, float64, float64) {
	minX, minY := min(e.X1, e.X2), min(e.Y1, e.Y2)
	sx, sy := e.ScaleX, e.ScaleY
	if sx == 0 {
		sx = 1
	}
	if sy == 0 {
		sy = 1
	}
	sin, cos := math.Sincos(e.Angle * math.Pi / 180)
	point := func(x, y float64) (float64, float64) {
		x, y = (x-minX)*sx, (y-minY)*sy
		return scaleSize(e.Left+x*cos-y*sin, dpi), scaleSize(e.Top+x*sin+y*cos, dpi)
	}
	x1, y1 := point(e.X1, e.Y1)
	x2, y2 := point(e.X2, e.Y2)
	return x1, y1, x2, y2
}

func resizeNearest(src image.Image, width, height int) image.Image {
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	xdraw.NearestNeighbor.Scale(out, out.Bounds(), src, src.Bounds(), draw.Src, nil)
	return out
}
