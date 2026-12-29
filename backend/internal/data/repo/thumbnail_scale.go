package repo

import (
	"bytes"
	"image"
	"image/jpeg"
	"sync"

	jpegscaled "github.com/m8rge/go-scaled-jpeg"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"golang.org/x/image/draw"
)

// The blob key includes the collection and immutable content digest. Keep only
// small compressed results. Each attachment still owns its own thumbnail row.
type thumbnailCache struct {
	mu      sync.Mutex
	entries map[string][]byte
}

func (c *thumbnailCache) get(key string) []byte {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *thumbnailCache) put(key string, rendered []byte) {
	if c == nil || len(rendered) > 128<<10 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string][]byte)
	}
	if len(c.entries) >= 32 {
		for old := range c.entries {
			delete(c.entries, old)
			break
		}
	}
	c.entries[key] = bytes.Clone(rendered)
}

// Orientations 5–8 interchange the display axes. Scale in source coordinates
// so the orientation transform only has to copy thumbnail-sized images.
func (r *AttachmentRepo) thumbnailSize(w, h int, orientation uint16) (int, int) {
	mw, mh := r.thumbnail.Width, r.thumbnail.Height
	if orientation >= 5 && orientation <= 8 {
		mw, mh = mh, mw
	}
	return calculateThumbnailDimensions(w, h, mw, mh)
}

// Scaled IDCT rounds each dimension independently. Retain the exact
// destination computed from the original aspect ratio.
type reducedJPEG struct {
	image.Image
	target image.Point
}

func (r *AttachmentRepo) decodeJPEG(data []byte, orientation uint16) (image.Image, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := r.thumbnailSize(cfg.Width, cfg.Height, orientation)
	for _, factor := range []int{8, 4, 2} {
		if cfg.Width/factor >= w && cfg.Height/factor >= h {
			img, err := jpegscaled.Decode(bytes.NewReader(data), jpegscaled.DecodeOptions{DCTSizeScaled: 8 / factor})
			if err == nil {
				return reducedJPEG{img, image.Pt(w, h)}, nil
			}
			break
		}
	}
	return jpeg.Decode(bytes.NewReader(data))
}

func (r *AttachmentRepo) scaleThumbnail(img image.Image, orientation uint16) image.Image {
	bounds := img.Bounds()
	w, h := r.thumbnailSize(bounds.Dx(), bounds.Dy(), orientation)
	if reduced, ok := img.(reducedJPEG); ok {
		img = reduced.Image
		w, h = reduced.target.X, reduced.target.Y
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Rect, img, bounds, draw.Src, nil)
	return utils.ApplyOrientation(dst, orientation)
}
