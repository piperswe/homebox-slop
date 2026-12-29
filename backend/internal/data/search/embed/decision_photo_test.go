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
