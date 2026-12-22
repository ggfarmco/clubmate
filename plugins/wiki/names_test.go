package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestNamesListPagesAndCommitNothing(t *testing.T) {
	e := newPluginEnv(t)
	require.NoError(t, e.run("wiki.write", "agt_1", map[string]any{"page": "gates/tool-call.md", "content": "# Гейт\n\nBody words.\n", "sources": []string{"a.go"}, "summary": "x"}, nil))
	require.NoError(t, e.run("wiki.write", "agt_1", map[string]any{"page": ".agents/trap.md", "content": "# Trap\n", "summary": "x"}, nil))
	var page struct {
		Path string `json:"path"`
	}
	require.NoError(t, e.run("wiki.read", "", map[string]any{"page": "gates/tool-call.md"}, &page))
	dir := filepath.Dir(filepath.Dir(page.Path))
	writeFile(t, filepath.Join(dir, "hand.md"), "# By hand\n")
	head := git(t, dir, "rev-parse", "HEAD")

	var got contract.Names
	require.NoError(t, e.run("wiki.names", "", map[string]any{}, &got))

	names := map[string]contract.Name{}
	for _, n := range got.Items {
		assert.Positive(t, n.At, n.Activity)
		names[n.Activity] = contract.Name{Title: n.Title, State: n.State, Service: n.Service, Path: n.Path}
	}
	assert.Equal(t, map[string]contract.Name{
		"wiki:page/app/gates/tool-call.md": {Title: "Гейт", State: "gates", Path: filepath.Join(dir, "gates/tool-call.md")},
		"wiki:page/app/.agents/trap.md":    {Title: "Trap", State: ".agents", Service: true, Path: filepath.Join(dir, ".agents/trap.md")},
		"wiki:page/app/hand.md":            {Title: "By hand", Path: filepath.Join(dir, "hand.md")},
	}, names)
	assert.Equal(t, head, git(t, dir, "rev-parse", "HEAD"))
	assert.Equal(t, "?? hand.md", git(t, dir, "status", "--porcelain"))
}
