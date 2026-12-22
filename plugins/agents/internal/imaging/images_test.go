package imaging

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThumbCacheStaysWithinByteBudget(t *testing.T) {
	t.Parallel()
	var c Thumbs
	big := Result{Data: strings.Repeat("a", maxThumbBytes/2+1)}
	c.put(thumbKey{path: "a"}, big)
	c.put(thumbKey{path: "b"}, big)
	c.put(thumbKey{path: "huge"}, Result{Data: strings.Repeat("a", maxThumbBytes+1)})

	_, hasA := c.get(thumbKey{path: "a"})
	_, hasB := c.get(thumbKey{path: "b"})
	_, hasHuge := c.get(thumbKey{path: "huge"})
	assert.False(t, hasA)
	assert.True(t, hasB)
	assert.False(t, hasHuge)
	assert.LessOrEqual(t, c.bytes, maxThumbBytes)
}

func TestAttachedSmallRotatedJPEGIsUpright(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(path, exifJPEG(t, solidImage(400, 200, color.RGBA{R: 255, A: 255}), 6), 0o600))

	data, _, err := Prepare(path)
	require.NoError(t, err)

	img, err := jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 200, 400), img.Bounds())
	assert.Equal(t, 1, exifOrientation(data))
}

func solidImage(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func exifJPEG(t *testing.T, img image.Image, orientation byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	seg := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00")
	seg = append(seg, orientation, 0, 0, 0, 0, 0, 0)
	n := len(seg) + 2
	out := buf.Bytes()
	return slices.Concat(out[:2], []byte{0xFF, 0xE1, byte(n >> 8), byte(n)}, seg, out[2:])
}
