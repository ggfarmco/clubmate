package main_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestMemoryPluginServesOnlyTheWorkspaceTheUserSwitchedOn(t *testing.T) {
	t.Parallel()
	home, repo, own := t.TempDir(), newRepo(t), newRepo(t)
	escaped := regexp.MustCompile(`[^a-zA-Z0-9]`)
	memoryDir := func(repo string) string {
		return filepath.Join(home, ".claude", "projects", escaped.ReplaceAllString(repo, "-"), "memory")
	}
	for dir, key := range map[string]string{memoryDir(repo): "shared-rule", memoryDir(own): "own-rule"} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
		write(t, filepath.Join(dir, key+".md"), "---\nname: "+key+"\ndescription: RULE "+key+"\nmetadata:\n  type: feedback\n---\n\nBody\n")
	}
	f := startEnv(t, []string{"HOME=" + home}, map[string]any{}, testutil.BuildPluginDir(t, "clubmate/plugins/memory", "plugins/memory/plugin.json"))
	create := func(name string, repos ...string) string {
		ws, err := f.h.Svc.CreateWorkspace(t.Context(), name, repos)
		require.NoError(t, err)
		f.subscribe(t, ws.ID)
		return ws.ID
	}
	on, off := create("clubmate", repo), create("acme", repo, own)
	require.Error(t, f.run(t, on, "memory.engine", map[string]any{"engine": "plugin"}, nil))
	testutil.Eventually(t, func() bool {
		return f.run(t, "", "memory.engine", map[string]any{"engine": "plugin", "in": "Clubmate"}, nil) == nil
	}, wait)
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "memory-engine")
		return err == nil && regexp.MustCompile(on).Match(raw)
	}, wait)

	search := func(ws, caller string) error {
		return f.runAs(t, ws, caller, "memory.search", map[string]any{"query": "rule"}, nil)
	}
	quiet, loud := f.newSession(t, off), f.newSession(t, on)
	for _, s := range [][2]string{{off, quiet}, {on, loud}} {
		f.prompt(t, s[0], s[1], "hello "+s[1])
		f.waitStatus(t, s[0], s[1], "done")
	}
	assert.NotContains(t, string(f.waitCall(t, "session/prompt", promptHas("hello "+quiet)).Params), "[Clubmate memory]")
	assert.Contains(t, string(f.waitCall(t, "session/prompt", promptHas("hello "+loud)).Params), "RULE shared-rule")
	assert.False(t, noAutoMemory(f.waitCall(t, "session/new", promptHas(quiet))))
	assert.True(t, noAutoMemory(f.waitCall(t, "session/new", promptHas(loud))))
	require.NoError(t, search(on, loud))
	require.ErrorContains(t, search(off, quiet), "memory.engine is files in this workspace")
	require.Error(t, search(on, quiet))
}
