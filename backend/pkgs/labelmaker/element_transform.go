package labelmaker

import (
	"image"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// An affine transform in render pixels. Composition keeps each child corner
// intact until all of its ancestor transforms have been applied.
type elementAffine struct{ a, b, c, d, x, y float64 }

func affineFor(x, y, angle, sx, sy float64) elementAffine {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	if math.Abs(sin) < 1e-10 {
		sin = 0
	}
	if math.Abs(cos) < 1e-10 {
		cos = 0
	}
	return elementAffine{a: cos * sx, b: -sin * sy, c: sin * sx, d: cos * sy, x: x, y: y}
}

func (a elementAffine) then(b elementAffine) elementAffine {
	return elementAffine{
		a: a.a*b.a + a.b*b.c, b: a.a*b.b + a.b*b.d,
		c: a.c*b.a + a.d*b.c, d: a.c*b.b + a.d*b.d,
		x: a.a*b.x + a.b*b.y + a.x, y: a.c*b.x + a.d*b.y + a.y,
	}
}

func (a elementAffine) point(x, y float64) (float64, float64) {
	return a.a*x + a.b*y + a.x, a.c*x + a.d*y + a.y
}

// Rotate clockwise in raster (downward Y) coordinates about an explicit
// object origin. Nearest-neighbour sampling preserves barcode modules.
func drawTransformed(dst *image.RGBA, src image.Image, x, y, originX, originY, angle float64, work *renderWorkBudget) error {
	return drawScaledTransformed(dst, src, x, y, originX, originY, angle, 1, 1, work)
}

func drawScaledTransformed(dst *image.RGBA, src image.Image, x, y, originX, originY, angle, sx, sy float64, work *renderWorkBudget) error {
	b := src.Bounds()
	if angle == 0 && sx == 1 && sy == 1 {
		at := image.Pt(int(math.Round(x-originX)), int(math.Round(y-originY)))
		draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(b.Size())}, src, b.Min, draw.Over)
		return nil
	}
	if err := work.spend(float64(dst.Bounds().Dx()) * float64(dst.Bounds().Dy())); err != nil {
		return err
	}
	ox, oy := float64(b.Min.X)+originX, float64(b.Min.Y)+originY
	a := affineFor(x, y, angle, sx, sy).then(affineFor(-ox, -oy, 0, 1, 1))
	m := f64.Aff3{a.a, a.b, a.x, a.c, a.d, a.y}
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

// A line is a stroked segment in its own coordinate system. Transform the
// complete capsule, not a circle with radius scaled by the largest axis:
// stretching a horizontal segment along X must leave its Y thickness alone.
// Keep the renderer's round end caps, transformed along with the stroke.
type lineGeometry struct {
	ax, ay, bx, by, radius float64
	sx, sy                 float64
	rotation               elementAffine
}

func geometryForLine(e CanvasElement, dpi int) lineGeometry {
	minX, minY := min(e.X1, e.X2), min(e.Y1, e.Y2)
	sx, sy := e.ScaleX, e.ScaleY
	if sx == 0 {
		sx = 1
	}
	if sy == 0 {
		sy = 1
	}
	return lineGeometry{
		ax: scaleSize(e.X1-minX, dpi), ay: scaleSize(e.Y1-minY, dpi),
		bx: scaleSize(e.X2-minX, dpi), by: scaleSize(e.Y2-minY, dpi),
		radius: max(1, scaleSize(e.StrokeWidth, dpi)) / 2,
		sx:     sx, sy: sy, rotation: affineFor(scaleSize(e.Left, dpi), scaleSize(e.Top, dpi), e.Angle, 1, 1),
	}
}

// bounds returns the exact extrema of the transformed segment plus its
// elliptical stroke, including any ancestor transforms used for auto length.
func (g lineGeometry) bounds(parent elementAffine) (left, top, right, bottom float64) {
	a := parent.then(g.rotation).then(affineFor(0, 0, 0, g.sx, g.sy))
	ax, ay := a.point(g.ax, g.ay)
	bx, by := a.point(g.bx, g.by)
	rx, ry := g.radius*math.Hypot(a.a, a.b), g.radius*math.Hypot(a.c, a.d)
	return min(ax, bx) - rx, min(ay, by) - ry, max(ax, bx) + rx, max(ay, by) + ry
}

// contains tests the inverse-transformed pixel against the original capsule.
// No intermediate stroke-sized raster is allocated, including for huge or
// off-label geometry; the caller clips candidate pixels to the label first.
func (g lineGeometry) contains(x, y float64) bool {
	x, y = x-g.rotation.x, y-g.rotation.y
	px, py := (g.rotation.a*x+g.rotation.c*y)/g.sx-g.ax, (g.rotation.b*x+g.rotation.d*y)/g.sy-g.ay
	dx, dy := g.bx-g.ax, g.by-g.ay
	lengthSquared := dx*dx + dy*dy
	var nearest float64
	if lengthSquared > 0 {
		nearest = min(1, max(0, (px*dx+py*dy)/lengthSquared))
	}
	ex, ey := px-nearest*dx, py-nearest*dy
	return ex*ex+ey*ey <= g.radius*g.radius
}
