package repo

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pngHeader builds a PNG signature plus a valid IHDR chunk declaring w x h. That is
// all image.DecodeConfig reads, so it stands in for a decompression bomb without
// generating one.
func pngHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")

	data := make([]byte, 13)
	binary.BigEndian.PutUint32(data[0:4], w)
	binary.BigEndian.PutUint32(data[4:8], h)
	data[8] = 8 // bit depth
	data[9] = 0 // grayscale

	chunk := append([]byte("IHDR"), data...)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.Write(chunk)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk))

	return buf.Bytes()
}

// avifDimensionHeader creates only the dimension property boxes read by
// avif.DecodeConfig. No encoded image or pixel buffer is generated or decoded.
func avifDimensionHeader(width, height uint32) []byte {
	box := func(kind string, payload []byte) []byte {
		out := make([]byte, 8+len(payload))
		binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
		copy(out[4:8], kind)
		copy(out[8:], payload)
		return out
	}
	dimensions := make([]byte, 12)
	binary.BigEndian.PutUint32(dimensions[4:8], width)
	binary.BigEndian.PutUint32(dimensions[8:12], height)
	return box("meta", append(make([]byte, 4), box("iprp", box("ipco", box("ispe", dimensions)))...))
}

func TestCheckThumbnailSourceDimensions(t *testing.T) {
	const limit = 120_000_000

	t.Run("rejects oversized declared dimensions", func(t *testing.T) {
		err := checkThumbnailSourceDimensions("image/png", pngHeader(30000, 30000), limit)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceed")
	})

	t.Run("rejects pixel count overflow", func(t *testing.T) {
		// Exercise only the header guard, never the full decoder. The unsigned
		// 32-bit dimensions exceed the signed 64-bit multiplication range.
		err := checkThumbnailSourceDimensions("image/avif", avifDimensionHeader(4_000_000_000, 4_000_000_000), limit)
		require.Error(t, err)
	})

	t.Run("accepts exact pixel limit", func(t *testing.T) {
		require.NoError(t, checkThumbnailSourceDimensions("image/avif", avifDimensionHeader(12_000, 10_000), limit))
	})

	t.Run("rejects above pixel limit", func(t *testing.T) {
		require.ErrorContains(t, checkThumbnailSourceDimensions("image/avif", avifDimensionHeader(12_001, 10_000), limit), "exceed")
	})

	t.Run("rejects zero dimensions", func(t *testing.T) {
		require.ErrorContains(t, checkThumbnailSourceDimensions("image/avif", avifDimensionHeader(0, 48), limit), "invalid dimensions")
	})

	t.Run("accepts normal image", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 48))))
		assert.NoError(t, checkThumbnailSourceDimensions("image/png", buf.Bytes(), limit))
	})

	t.Run("unsupported types pass through", func(t *testing.T) {
		assert.NoError(t, checkThumbnailSourceDimensions("application/pdf", []byte("%PDF"), limit))
	})

	t.Run("disabled when limit is zero", func(t *testing.T) {
		assert.NoError(t, checkThumbnailSourceDimensions("image/png", pngHeader(30000, 30000), 0))
	})
}
