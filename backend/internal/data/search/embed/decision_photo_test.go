package embed

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/gen2brain/webp"
	"github.com/stretchr/testify/require"
)

func TestDecisionPhoto(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, webp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 32))))
	data, err := DecisionPhoto(buf.Bytes())
	require.NoError(t, err)
	_, err = jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	buf.Reset()
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4032, 3024)), nil))
	// Insert an APP1 metadata segment immediately after SOI.
	original := buf.Bytes()
	segment := []byte("\xff\xe1\x00\x0bExif\x00\x00GPS")
	raw := append(append(append([]byte{}, original[:2]...), segment...), original[2:]...)
	data, err = DecisionPhoto(raw)
	require.NoError(t, err)
	require.False(t, bytes.Contains(data, []byte("Exif")))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, 1024, cfg.Width)
	require.Equal(t, 768, cfg.Height)
	_, err = DecisionPhoto(nil)
	require.Error(t, err)
}

func TestDecisionPhotoOrientationAndPadding(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 800, 100)), nil))
	// EXIF IFD0 with orientation 6 (rotate 90 degrees clockwise).
	segment := []byte("\xff\xe1\x00\x22Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	raw := append(append([]byte{0xff, 0xd8}, segment...), buf.Bytes()[2:]...)
	data, err := DecisionPhoto(raw)
	require.NoError(t, err)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, 280, cfg.Width)
	require.Equal(t, 800, cfg.Height)
}
