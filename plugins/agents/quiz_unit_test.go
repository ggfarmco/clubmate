package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuizExcerptReadsFromTheWorktreeFolder(t *testing.T) {
	t.Parallel()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	sub := filepath.Join(repo, "sub")
	require.NoError(t, os.MkdirAll(sub, 0o700))
	for _, name := range []string{"a.go", "b.go"} {
		require.NoError(t, os.WriteFile(filepath.Join(sub, name), []byte("one\ntwo\nthree\n"), 0o600))
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"}} {
		require.NoError(t, exec.Command("git", append([]string{"-C", repo}, args...)...).Run())
	}
	require.NoError(t, os.Remove(filepath.Join(sub, "b.go")))
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(sub, link))

	for name, file := range map[string]string{"relative": "a.go", "absolute through a symlink": filepath.Join(link, "a.go"), "absolute, gone from the work tree": filepath.Join(sub, "b.go")} {
		spec, err := quizSpecOf(t.Context(), link, quizArgs{Type: quizLine, Question: "q", File: file, From: 2, To: 3, Lines: []int{2}})
		require.NoError(t, err, name)
		assert.Equal(t, []string{"two", "three"}, spec.Lines, name)
		assert.Equal(t, filepath.Base(file), spec.File, name)
	}
}
