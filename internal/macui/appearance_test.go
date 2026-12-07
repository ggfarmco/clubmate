package macui_test

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTestAppearanceFollowsTheLaunchArgumentOnly(t *testing.T) {
	in := start(t, "macui-appearance", "")
	require.NoError(t, os.WriteFile(filepath.Join(in.dir, "state", "ghostty.conf"), []byte("theme = Catppuccin Latte\n"), 0o600))

	for _, tc := range []struct {
		name string
		args []string
		dark bool
	}{
		{"aqua", []string{"-NSRequiresAquaSystemAppearance", "YES"}, false},
		{"dark", []string{"-NSRequiresAquaSystemAppearance", "YES", "-AppleInterfaceStyle", "Dark"}, true},
	} {
		out, err := in.script(nil, append([]string{"relaunch", in.name, appPath(t), "--"}, tc.args...)...)
		require.NoError(t, err, string(out))
		var shot string
		in.eventually(tc.name+" window is shown", func() bool {
			out, err := in.run("--json", "ui", "snapshot", "--out", filepath.Join(in.dir, "snapshots", tc.name))
			var snap struct {
				Windows []struct {
					Kind string `json:"kind"`
					PNG  string `json:"png"`
				} `json:"windows"`
			}
			if err != nil || json.Unmarshal(out, &snap) != nil {
				return false
			}
			for _, w := range snap.Windows {
				if w.Kind == "window" {
					shot = w.PNG
				}
			}
			return shot != ""
		})
		require.NotEmpty(t, shot)
		require.Equal(t, tc.dark, isDark(t, shot), tc.name)
	}
}

func isDark(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	require.NoError(t, err)
	b := img.Bounds()
	var sum, n uint32
	for y := b.Min.Y; y < b.Max.Y; y += b.Dy() / 16 {
		for x := b.Min.X; x < b.Max.X; x += b.Dx() / 16 {
			r, g, bl, _ := img.At(x, y).RGBA()
			sum += (r*299 + g*587 + bl*114) / 1000
			n++
		}
	}
	return sum/n < 0x8000
}
