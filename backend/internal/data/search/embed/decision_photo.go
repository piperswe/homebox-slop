package embed

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif" // Register GIF originals.
	"image/jpeg"

	"github.com/evanoberholster/imagemeta"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Register stored thumbnails.
)

// DecisionPhoto always renders pixels into a new JPEG to drop EXIF and GPS metadata.
func DecisionPhoto(data []byte) ([]byte, error) {
	src, err := decodeBoundedImage(data)
	if err != nil {
		return nil, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if edge := max(w, h); edge > 1024 {
		w = max(1, w*1024/edge)
		h = max(1, h*1024/edge)
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(280, w), max(280, h)))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	offset := image.Pt((dst.Bounds().Dx()-w)/2, (dst.Bounds().Dy()-h)/2)
	draw.ApproxBiLinear.Scale(dst, image.Rect(0, 0, w, h).Add(offset), src, src.Bounds(), draw.Over, nil)
	var out image.Image = dst
	if meta, err := imagemeta.Decode(bytes.NewReader(data)); err == nil {
		out = utils.ApplyOrientation(dst, uint16(meta.IFD0.Orientation))
	}
	var buf bytes.Buffer
	for _, quality := range []int{82, 65, 45, 25, 12} {
		buf.Reset()
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if buf.Len() <= 216<<10 {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("decision photo too large")
}
