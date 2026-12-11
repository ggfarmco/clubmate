package main_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type match struct {
	Path      string `json:"path"`
	AbsPath   string `json:"absPath"`
	Positions []int  `json:"positions"`
	Line      int    `json:"line"`
}

type result struct {
	Matches   []match `json:"matches"`
	Truncated bool    `json:"truncated"`
	Capped    bool    `json:"capped"`
	Indexing  bool    `json:"indexing"`
}

func TestIndexWalksBrokenNestedRepo(t *testing.T) {
	dir := tempDir(t)
	write(t, dir, "a.go", "")
	write(t, dir, "broken/.git", "gitdir: /nonexistent\n")
	write(t, dir, "broken/b.go", "")
	h, id := start(t, dir)

	got := searchFiles(t, h, id, map[string]any{"query": ""})

	assert.ElementsMatch(t, []string{"a.go", "broken/b.go"}, paths(got))
}

func start(t *testing.T, folders ...string) (*testutil.PluginHarness, string) {
	t.Helper()
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/search", "plugins/search/plugin.json"))
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", folders)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		_, ok := h.Sup.Conn("search")
		return ok
	}, 5*time.Second)
	return h, p.ID
}

func searchFiles(t *testing.T, h *testutil.PluginHarness, workspaceID string, args map[string]any) result {
	t.Helper()
	c := h.Client(t)
	var out result
	var err error
	ok := testutil.Poll(func() bool {
		out = result{}
		err = c.Call(t.Context(), "command.run", map[string]any{"id": "search.files", "workspaceId": workspaceID, "args": args}, &out)
		return err != nil || !out.Indexing
	}, 10*time.Second)
	require.NoError(t, err)
	require.True(t, ok, "search.files still indexing")
	return out
}

func paths(r result) []string {
	out := make([]string, 0, len(r.Matches))
	for _, m := range r.Matches {
		out = append(out, m.Path)
	}
	return out
}

func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
