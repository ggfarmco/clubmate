package main_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestQwenStartsOnlyAsAnAgentsChildWithItsModelAtLaunch(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{})
	workspace := f.workspace(t, newRepo(t))

	require.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"agent": "qwen"}, nil), "only an agent session may start this agent, as its child: Qwen (local)")

	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen", "model": "trymirai/Qwen4-35B-A3B-M"}).Session

	rec := f.waitStatus(t, workspace, kid, "idle")
	assert.Equal(t, "qwen", rec.Agent)
	assert.Equal(t, "trymirai/Qwen4-35B-A3B-M", rec.StartModel)
	assert.Empty(t, rec.StartNotice)
	for _, c := range f.calls(t, "session/set_config_option") {
		assert.NotContains(t, string(c.Params), "Qwen4")
	}
}

func TestOnlyDeletingAQwenSessionRemovesItsHome(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{
		"CLUBMATE_AGENTS_COMMAND_QWEN=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"CLUBMATE_QWEN_BASE_URL=http://127.0.0.1:9/v1",
	}, map[string]any{})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"agent": "qwen"}).Session
	f.waitStatus(t, workspace, kid, "idle")
	homes := filepath.Join(f.h.Dirs.PluginState("agents"), "qwen-code", "homes")

	f.close(t, workspace, kid)
	require.DirExists(t, filepath.Join(homes, kid))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": kid}, nil))
	assert.NoDirExists(t, filepath.Join(homes, kid))

	require.NoError(t, os.MkdirAll(filepath.Join(homes, parent), 0o755))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": parent}, nil))
	assert.DirExists(t, filepath.Join(homes, parent))
}
