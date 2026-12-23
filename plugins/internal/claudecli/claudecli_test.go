package claudecli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/claudecli"
)

func TestTheInstalledCLIAnswersWithoutAClaudeOnPath(t *testing.T) {
	dir := t.TempDir()
	node := filepath.Join(dir, "node")
	require.NoError(t, os.WriteFile(node, []byte("#!/bin/sh\nread -r line\necho \"$1 $2 $3 ${PATH%%:*} $line\"\n"), 0o700))
	t.Setenv("CLUBMATE_TEST_MODE", "1")
	t.Setenv("CLUBMATE_TEST_CLAUDE", "1")
	t.Setenv("PATH", "/usr/bin:/bin")

	var finder claudecli.Finder
	_, err := finder.Ask(t.Context(), claudecli.Haiku, "clean up", "hello\n")
	require.ErrorIs(t, err, claudecli.ErrMissing)

	finder.SetOwn([]string{node, "acp.js", "--cli"})
	out, err := finder.Ask(t.Context(), claudecli.Haiku, "clean up", "hello\n")
	require.NoError(t, err)
	assert.Equal(t, "acp.js --cli -p "+dir+" hello", out)
}
