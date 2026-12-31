package main_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestPromptImageIsServedAndComesBackFromTheLog(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "image": true, "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20))))
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	require.NoError(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": session, "text": "look", "attachments": []any{map[string]any{"kind": "image", "name": "a.png", "mimeType": "image/png", "data": data}}}, nil))

	images := func() []sdui.ImageRef {
		var out struct {
			Entries []struct {
				Kind   string          `json:"kind"`
				Images []sdui.ImageRef `json:"images"`
			} `json:"entries"`
		}
		require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session, "compact": true}, &out))
		for _, en := range out.Entries {
			if en.Kind == "user" {
				return en.Images
			}
		}
		return nil
	}
	testutil.Eventually(t, func() bool { return len(images()) == 1 }, wait)
	ref := images()[0]
	require.Equal(t, 40, ref.Width)
	require.Equal(t, 20, ref.Height)
	var got struct {
		Data string `json:"data"`
	}
	require.NoError(t, f.run(t, workspace, "agents.image", map[string]any{"session": session, "path": ref.Path}, &got))
	require.Equal(t, data, got.Data)

	f.waitStatus(t, workspace, session, "done")
	require.NoError(t, os.RemoveAll(filepath.Dir(ref.Path)))
	f.restartPlugin(t, workspace)
	testutil.Eventually(t, func() bool { return len(images()) == 1 }, wait)
	require.Equal(t, ref, images()[0])
}
