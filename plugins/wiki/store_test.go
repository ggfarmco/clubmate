package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/wikiroot"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "wiki-git")
	if err != nil {
		panic(err)
	}
	config := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(config, []byte("[maintenance]\n\tauto = false\n[user]\n\tname = t\n\temail = t@t\n[commit]\n\tgpgsign = false\n"), 0o600); err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", config)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(tempDir(t), "app")
	writeFile(t, filepath.Join(repo, "pkg/sdui/node.go"), "package sdui\n")
	writeFile(t, filepath.Join(repo, "a.go"), "package a\n")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "init")
	return repo
}

func newProject(t *testing.T) (wikiroot.Project, string) {
	t.Helper()
	t.Setenv("CLUBMATE_WIKI_DIR", tempDir(t))
	repo := newRepo(t)
	p, err := wikiroot.Ensure(t.Context(), repo)
	require.NoError(t, err)
	return p, repo
}

func commits(t *testing.T, dir string) int {
	t.Helper()
	var n int
	_, err := fmt.Sscan(git(t, dir, "rev-list", "--count", "HEAD"), &n)
	require.NoError(t, err)
	return n - 1
}

func pagesMeta(t *testing.T, dir string) map[string]Meta {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, metaFile))
	require.NoError(t, err)
	var m map[string]Meta
	require.NoError(t, json.Unmarshal(data, &m))
	return m
}

func TestPagePathRejected(t *testing.T) {
	p, _ := newProject(t)
	outside := tempDir(t)
	require.NoError(t, os.Symlink(outside, filepath.Join(p.Dir, "out")))
	s := Open(p, time.Now)

	for page, want := range map[string]string{
		"../x.md":                      "bad page path",
		"/etc/x.md":                    "bad page path",
		"a/../../b.md":                 "bad page path",
		".git/x.md":                    "bad page path",
		"out/x.md":                     "bad page path",
		"x.go":                         "not a page",
		".GIT/x.md":                    "bad page path",
		".Git/hooks/x.md":              "bad page path",
		".git /x.md":                   "bad page path",
		".git./x.md":                   "bad page path",
		"git~1/x.md":                   "bad page path",
		".git::$INDEX_ALLOCATION/x.md": "bad page path",
		".g\u200cit/x.md":              "bad page path",
	} {
		_, err := s.Write(t.Context(), WriteReq{Page: page, Content: "# x\n", Summary: "x", By: "you"})
		assert.EqualError(t, err, want, page)
	}
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(p.Dir), "x.md"))
}

func TestConcurrentWritersKeepBothCommits(t *testing.T) {
	p, _ := newProject(t)
	stores := []*Store{Open(p, time.Now), Open(p, time.Now)}
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := range 20 {
		wg.Go(func() {
			_, errs[i] = stores[i%2].Write(t.Context(), WriteReq{Page: fmt.Sprintf("p%d.md", i), Content: "# x\n", Summary: "x", By: "you"})
		})
	}
	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, 20, commits(t, p.Dir))
	assert.Len(t, pagesMeta(t, p.Dir), 20)
	git(t, p.Dir, "fsck", "--no-progress")
}

func TestWriteKeepsUnreadableMeta(t *testing.T) {
	dir := tempDir(t)
	git(t, dir, "init", "-q")
	s := Open(wikiroot.Project{Dir: dir, Checkout: dir}, time.Now)
	writeFile(t, filepath.Join(dir, metaFile), "{broken")
	_, err := s.Write(t.Context(), WriteReq{Page: "a.md", Content: "# A\n", By: "x"})
	require.NoError(t, err)
	kept, err := os.ReadFile(filepath.Join(dir, metaFile+".corrupt"))
	require.NoError(t, err)
	assert.Equal(t, "{broken", string(kept))
}
