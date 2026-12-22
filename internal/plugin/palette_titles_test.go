package plugin_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var titleNames = []string{"Mac", "Keep", "Awake", "Finder", "Neovim", "VS", "Code", "I'm"}

func TestPaletteTitlesAreInSentenceCase(t *testing.T) {
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	shown := 0
	for _, path := range paths {
		for _, c := range loadBundled(t, path).Contributes.Commands {
			if c.Hidden {
				continue
			}
			shown++
			for i, word := range strings.Fields(c.Title) {
				first := []rune(word)[0]
				assert.False(t, i > 0 && unicode.IsUpper(first) && !slices.Contains(titleNames, word), "%s: %q is not in sentence case at %q", c.ID, c.Title, word)
			}
		}
	}
	assert.Greater(t, shown, 10)
}
