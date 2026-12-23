package graphs

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltinGraphsParse(t *testing.T) {
	entries, err := builtinGraphs.ReadDir(builtinDir)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, e := range entries {
		data, err := builtinGraphs.ReadFile(builtinPath(strings.TrimSuffix(e.Name(), graphExt)))
		require.NoError(t, err)
		_, err = parseGraph(strings.TrimSuffix(e.Name(), graphExt), data)
		assert.NoError(t, err, e.Name())
	}
}
