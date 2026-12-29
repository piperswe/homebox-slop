package repo

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestReducedThumbnail(t *testing.T) {
	r := &AttachmentRepo{thumbnail: config.Thumbnail{Width: 80, Height: 50, MaxPixels: 640 * 480}}
	var src bytes.Buffer
	require.NoError(t, jpeg.Encode(&src, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil))
	small, _, err := r.decodeThumbnailSource("sample.jpg", bytes.NewReader(src.Bytes()), int64(src.Len()))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 80, 60), small.Bounds())
	for orientation := uint16(1); orientation <= 8; orientation++ {
		small, err := r.decodeJPEG(src.Bytes(), orientation)
		require.NoError(t, err)
		want := image.Rect(0, 0, 66, 50)
		if orientation >= 5 {
			want = image.Rect(0, 0, 37, 50)
		}
		require.Equal(t, want, r.scaleThumbnail(small, orientation).Bounds())
	}
	r.thumbnail.MaxPixels--
	_, _, err = r.decodeThumbnailSource("sample.jpg", bytes.NewReader(src.Bytes()), int64(src.Len()))
	require.Error(t, err)
}

func TestThumbnailCache(t *testing.T) {
	var cache thumbnailCache
	data := []byte("rendered")
	cache.put("group-a/digest", data)
	data[0] = 0
	require.Equal(t, "rendered", string(cache.get("group-a/digest")))
	require.Nil(t, cache.get("group-b/digest"))
	cache.put("oversized", make([]byte, 129<<10))
	require.Nil(t, cache.get("oversized"))
}

func BenchmarkReducedThumbnail(b *testing.B) {
	r := &AttachmentRepo{thumbnail: config.Thumbnail{Width: 500, Height: 500}}
	var src bytes.Buffer
	if err := jpeg.Encode(&src, image.NewRGBA(image.Rect(0, 0, 4000, 3000)), nil); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		img, err := r.decodeJPEG(src.Bytes(), 6)
		if err != nil {
			b.Fatal(err)
		}
		r.scaleThumbnail(img, 6)
	}
}

func TestReducedJPEGKeepsOriginalAspect(t *testing.T) {
	r := &AttachmentRepo{thumbnail: config.Thumbnail{Width: 80, Height: 50}}
	var src bytes.Buffer
	require.NoError(t, jpeg.Encode(&src, image.NewRGBA(image.Rect(0, 0, 641, 200)), nil))
	img, err := r.decodeJPEG(src.Bytes(), 1)
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 80, 24), r.scaleThumbnail(img, 1).Bounds())
}
