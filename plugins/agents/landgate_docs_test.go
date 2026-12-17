package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDocsOnlyRefusesEmbeddedMarkdown(t *testing.T) {
	t.Parallel()
	repo := unitRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "voice", "texts"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "voice", "embed.go"), []byte("package voice\n\n//go:embed prompt.md all:texts/*.md \"\\U00000041gent.md\"\nvar prompt string\n"), 0o600))
	base := carryCommit(t, repo, "main", "README.md", "old\n")
	landed := map[string]bool{}
	for _, file := range []string{"README.md", "voice/prompt.md", "voice/texts/a.md", "voice/Agent.md", "REVIEW.md"} {
		tip := carryCommit(t, repo, base, file, "new\n")
		landed[file] = docsOnly(t.Context(), repo, base, carryGit(t, repo, "rev-parse", tip+"^{tree}"))
	}

	assert.Equal(t, map[string]bool{"README.md": true, "voice/prompt.md": false, "voice/texts/a.md": false, "voice/Agent.md": false, "REVIEW.md": false}, landed)
}
