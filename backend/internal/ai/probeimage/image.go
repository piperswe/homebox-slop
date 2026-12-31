// Package probeimage draws synthetic six-digit vision challenges. The offline
// fixture provider reads them using the same fixed 5 by 7 bitmap font.
package probeimage

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
)

var digits = [10][7]byte{
	{14, 17, 19, 21, 25, 17, 14},
	{4, 12, 4, 4, 4, 4, 14},
	{14, 17, 1, 2, 4, 8, 31},
	{30, 1, 1, 14, 1, 1, 30},
	{2, 6, 10, 18, 31, 2, 2},
	{31, 16, 16, 30, 1, 1, 30},
	{14, 16, 16, 30, 17, 17, 14},
	{31, 1, 2, 4, 8, 8, 8},
	{14, 17, 17, 14, 17, 17, 14},
	{14, 17, 17, 15, 1, 1, 14},
}

const cell = 8

// Draw renders six ASCII digits as a JPEG, preserving leading zeros.
func Draw(code string) []byte {
	if len(code) != 6 {
		return nil
	}
	img := image.NewGray(image.Rect(0, 0, cell*37, cell*9))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for i, r := range code {
		if r < '0' || r > '9' {
			return nil
		}
		for y, row := range digits[r-'0'] {
			for x := range 5 {
				if row&(16>>x) == 0 {
					continue
				}
				for j := range cell {
					for k := range cell {
						img.SetGray((1+6*i+x)*cell+j, (1+y)*cell+k, color.Gray{})
					}
				}
			}
		}
	}
	var out bytes.Buffer
	if jpeg.Encode(&out, img, nil) != nil {
		return nil
	}
	return out.Bytes()
}

// Read recognizes a synthetic challenge for the offline provider.
func Read(data []byte) (string, bool) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 37*cell || cfg.Height != 9*cell {
		return "", false
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return "", false
	}
	var code []byte
	for i := range 6 {
		var glyph [7]byte
		for y := range glyph {
			for x := range 5 {
				r, _, _, _ := img.At((1+6*i+x)*cell+4, (1+y)*cell+4).RGBA()
				if r < 32768 {
					glyph[y] |= 16 >> x
				}
			}
		}
		for n, digit := range digits {
			if glyph == digit {
				code = append(code, '0'+byte(n))
				break
			}
		}
	}
	return string(code), len(code) == 6
}
