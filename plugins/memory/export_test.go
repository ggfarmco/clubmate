package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

func TestExportWritesOneSectionPerScopeTheRepoMayRead(t *testing.T) {
	a := newTestApp(t)
	repo := newRepo(t)
	a.h.workspaces = []pluginsdk.Workspace{{ID: testWS, Folders: []pluginsdk.Folder{{Path: repo}}}}
	opened := make(chan string, 1)
	a.h.handle = func(id, _ string, args any) (any, error) {
		opened <- args.(map[string]string)["path"]
		return nil, nil
	}
	a.write("", writeArgsFor("user-fact", "user", "User fact"))
	a.write("", writeArgsFor("repo-fact", "repo:"+repo, "Repo fact"))
	a.write("", writeArgsFor("other-fact", "repo:/other", "Other repo fact"))
	gone := a.write("", writeArgsFor("gone-fact", "user", "Gone fact"))
	require.NoError(t, a.run(cmdid.MemoryForget, "", map[string]any{"id": gone.Fact.ID, "reason": "x"}, nil))

	var out exportOut
	require.NoError(t, a.run(cmdid.MemoryExport, "", map[string]any{}, &out))
	assert.Equal(t, out.Path, <-opened)
	raw, err := os.ReadFile(out.Path)
	require.NoError(t, err)
	text := string(raw)
	assert.Contains(t, text, "## user\n")
	assert.Contains(t, text, "## repo:"+repo+"\n")
	assert.Contains(t, text, "### Repo fact")
	assert.NotContains(t, text, "Gone fact")
	assert.NotContains(t, text, "Other repo fact")
	assert.Empty(t, git(t, repo, "status", "--porcelain"))
}
