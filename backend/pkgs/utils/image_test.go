package utils

import (
	"image"
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExifTransposeAndTransverse(t *testing.T) {
	// A non-square, non-zero-origin image distinguishes all positions.
	img := image.NewRGBA(image.Rect(5, 7, 8, 9))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			img.SetRGBA(5+x, 7+y, color.RGBA{R: uint8(1 + x + 3*y), A: 255})
		}
	}
	for _, tt := range []struct {
		orientation uint16
		want        []uint8
	}{
		{5, []uint8{1, 4, 2, 5, 3, 6}},
		{7, []uint8{6, 3, 5, 2, 4, 1}},
	} {
		got := ApplyOrientation(img, tt.orientation)
		assert.Equal(t, image.Rect(0, 0, 2, 3), got.Bounds())
		var actual []uint8
		for y := 0; y < 3; y++ {
			for x := 0; x < 2; x++ {
				r, _, _, _ := got.At(x, y).RGBA()
				actual = append(actual, uint8(r>>8))
			}
		}
		assert.Equal(t, tt.want, actual, "orientation %d", tt.orientation)
	}
}
