package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func writePNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
	return buf.Bytes()
}

func TestImageCommandServesOnlyNamedImages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	named, unnamed := filepath.Join(dir, "named.png"), filepath.Join(dir, "other.png")
	data := writePNG(t, named, 2, 2)
	writePNG(t, unnamed, 2, 2)
	a := namingApp(t, dir, named)
	run := pluginsdk.CommandRun{WorkspaceID: "ws"}

	res, err := a.imageCommand(t.Context(), run, imageArgs{Session: "s1", Path: named})
	require.NoError(t, err)
	assert.Equal(t, imageResult{MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(data)}, res)

	_, err = a.imageCommand(t.Context(), run, imageArgs{Session: "s1", Path: unnamed})
	assert.ErrorIs(t, err, errImageUnnamed)

	secret := filepath.Join(dir, "id_rsa")
	require.NoError(t, os.WriteFile(secret, []byte("PRIVATE KEY"), 0o600))
	require.NoError(t, os.Remove(named))
	require.NoError(t, os.Symlink(secret, named))
	_, err = a.imageCommand(t.Context(), run, imageArgs{Session: "s1", Path: named})
	assert.ErrorIs(t, err, errNotImage)

	require.NoError(t, os.Remove(named))
	require.NoError(t, os.WriteFile(named, []byte("PRIVATE KEY"), 0o600))
	_, err = a.imageCommand(t.Context(), run, imageArgs{Session: "s1", Path: named})
	assert.ErrorIs(t, err, errNotImage)
}

func TestImageCommandSideKeepsTheNamedCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	named, unnamed := filepath.Join(dir, "named.png"), filepath.Join(dir, "other.png")
	writePNG(t, named, 2, 2)
	writePNG(t, unnamed, 2, 2)
	a := namingApp(t, dir, named)

	_, err := a.imageCommand(t.Context(), pluginsdk.CommandRun{WorkspaceID: "ws"}, imageArgs{Session: "s1", Path: unnamed, Side: 100})

	assert.ErrorIs(t, err, errImageUnnamed)
}

func TestRotatedJPEGThumbIsUpright(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.jpg")
	src := solidImage(400, 200, color.RGBA{R: 255, A: 255})
	draw.Draw(src, image.Rect(200, 0, 400, 200), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	require.NoError(t, os.WriteFile(path, exifJPEG(t, src, 6), 0o600))
	a := namingApp(t, dir, path)

	res, err := a.imageCommand(t.Context(), pluginsdk.CommandRun{WorkspaceID: "ws"}, imageArgs{Session: "s1", Path: path, Side: 64})
	require.NoError(t, err)

	r, ok := res.(imageResult)
	require.True(t, ok)
	data, err := base64.StdEncoding.DecodeString(r.Data)
	require.NoError(t, err)
	thumb, err := jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 64, 128), thumb.Bounds())
	top, _, _, _ := thumb.At(32, 8).RGBA()
	_, _, bottom, _ := thumb.At(32, 120).RGBA()
	assert.Greater(t, top, uint32(0xC000))
	assert.Greater(t, bottom, uint32(0xC000))
	ref := imageRef(path, dir)
	assert.Equal(t, [2]int{200, 400}, [2]int{ref.Width, ref.Height})
}

func TestThumbCacheStaysWithinByteBudget(t *testing.T) {
	t.Parallel()
	var c thumbCache
	big := imageResult{Data: strings.Repeat("a", maxThumbBytes/2+1)}
	c.put(thumbKey{path: "a"}, big)
	c.put(thumbKey{path: "b"}, big)
	c.put(thumbKey{path: "huge"}, imageResult{Data: strings.Repeat("a", maxThumbBytes+1)})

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

	att, err := attachedImage(path)
	require.NoError(t, err)

	data, err := base64.StdEncoding.DecodeString(att.Data)
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 200, 400), img.Bounds())
	assert.Equal(t, 1, exifOrientation(data))
}

func namingApp(t *testing.T, dir string, paths ...string) *app {
	t.Helper()
	text := "Look:"
	for _, p := range paths {
		text += " `" + p + "`"
	}
	chunk, err := json.Marshal(map[string]any{"turn": 1, "kind": kindUpdate, "payload": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}})
	require.NoError(t, err)
	lines := []string{`{"turn":1,"kind":"session/prompt","payload":{"prompt":[{"type":"text","text":"go"}]}}`, string(chunk), `{"turn":1,"kind":"turn_end","payload":{"stopReason":"end_turn"}}`}
	log := filepath.Join(t.TempDir(), "s1.jsonl")
	require.NoError(t, os.WriteFile(log, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return docsApp(t, newSession(record{ID: "s1", Workspace: "ws", Worktree: dir}, newEventLog(log), false, func(string, bool) {}))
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
