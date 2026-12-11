package graphs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltinTrustHashUnchanged(t *testing.T) {
	golden := map[string]string{
		"builtin/review-gate.json":                    "71688ce38c52b4e56b67cc69f94230ca9df68f19bd28c2a026ad6ee664e6b5e6",
		"../../../.clubmate/graphs/nightly.json":      "aebd6a7fa94c89339192bb49baa55e4797f9598984211d1aef33e21fc7a29bf2",
		"../../../.clubmate/graphs/design-check.json": "fd6314b7998ae15ce4dac3d363880f5d4e0d57b3aee38293c4e470e2acee1d4a",
	}
	for path, want := range golden {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		g, err := parseGraph(strings.TrimSuffix(filepath.Base(path), ".json"), data)
		require.NoError(t, err)
		assert.Equal(t, want, stepsHash(g), path)
	}
}
