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

	landedAt := map[string]time.Time{landed: time.Now(), later: time.Now()}

	got := store.repairsOf(landedAt)

	assert.Equal(t, map[string]repairHit{landed: {Fixes: slices.Sorted(slices.Values([]string{fix, spaced, lua})), Weight: 2.5}, later: {Fixes: []string{lua}, Weight: 0.5}}, got)
	assert.Equal(t, got, newRepairStore(dir).repairsOf(landedAt))
}

func TestRepairsCountOnlyFixesWithinTheWindowAndIgnoreAnOldCacheFile(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	store := newRepairStore(dir)
	require.NoError(t, store.put("soon", at.Add(time.Hour), []string{"l1", "other"}))
	require.NoError(t, store.put("late", at.Add(repairWindow+time.Hour), []string{"l1"}))
	landedAt := map[string]time.Time{"l1": at}

	assert.Equal(t, map[string]repairHit{"l1": {Fixes: []string{"soon"}, Weight: 1}}, store.repairsOf(landedAt))

	old := newRepairStore(t.TempDir())
	require.NoError(t, os.MkdirAll(filepath.Dir(old.path), 0o700))
	require.NoError(t, os.WriteFile(old.path, []byte(`{"soon":["l1"]}`), 0o600))
	assert.Empty(t, old.repairsOf(landedAt))
	assert.False(t, old.known("soon"))
}

func TestRepairsBlameEveryHunkOfAFileInOneRun(t *testing.T) {
	t.Parallel()
	repo := gitRepo(t)
	commit := func(subject, body string) string {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(repo, "a.go"), []byte(body), 0o600))
		for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", subject}} {
			out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
			require.NoError(t, err, string(out))
		}
		out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	first := commit("feat: top", "a\nb\nc\nd\ne\nf\ng\n")
	second := commit("feat: bottom", "a\nb\nc\nd\ne\nf\nG\n")
	fix := commit("fix: both", "A\nb\nc\nd\ne\nf\nH\n")

	got, err := blameChanged(t.Context(), repo, second, fix)

	require.NoError(t, err)
	assert.Equal(t, slices.Sorted(slices.Values([]string{first, second})), got)
}

func TestRepairsForgetFixesOlderThanTheScanWindow(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	store := newRepairStore(dir)
	require.NoError(t, store.put("old", now.Add(-time.Hour), []string{"l1"}))
	require.NoError(t, store.put("new", now.Add(time.Hour), []string{"l1"}))

	store.prune(now)

	assert.False(t, store.known("old"))
	assert.True(t, store.known("new"))
	reread := newRepairStore(dir)
	assert.False(t, reread.known("old"))
	assert.True(t, reread.known("new"))
}
