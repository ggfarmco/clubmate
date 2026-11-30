package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepairsBlameTheLandingWhoseLinesAFixChangedAndSurviveARestart(t *testing.T) {
	t.Parallel()
	repo := gitRepo(t)
	commit := func(subject string, files map[string]string) string {
		t.Helper()
		for name, body := range files {
			require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600))
		}
		for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", subject}} {
			out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
			require.NoError(t, err, string(out))
		}
		out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	commit("chore: base", map[string]string{"a.go": "one\n"})
	landed := commit("feat: x", map[string]string{"x.go": "1\n2\n3\n", "notes.md": "a\n", "a b.go": "p\nq\n", "x.lua": "-- c\nk\nend\n"})
	commit("docs: y", map[string]string{"x.go": "1\n2\nthree\n"})
	later := commit("feat: y", map[string]string{"x.lua": "-- c\nk\nfinish\n"})
	fix := commit("fix(x): two", map[string]string{"x.go": "1\ntwo\nthree\n"})
	spaced := commit("fix: spaced", map[string]string{"a b.go": "p\nQ\n"})
	lua := commit("fix: lua", map[string]string{"x.lua": "k\ndone\n"})
	commit("fix: notes", map[string]string{"notes.md": "b\n"})
	dir := t.TempDir()
	store := newRepairStore(dir)

	require.NoError(t, store.scanScope(t.Context(), repairScope{repo: repo, into: "main", since: time.Now().Add(-time.Hour)}))

	assert.Equal(t, map[string][]string{landed: slices.Sorted(slices.Values([]string{fix, spaced, lua})), later: {lua}}, store.repairsOf())
	assert.Equal(t, store.repairsOf(), newRepairStore(dir).repairsOf())
}
