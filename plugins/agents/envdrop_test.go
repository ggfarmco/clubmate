package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
)

func appWithSecrets(t *testing.T, names ...string) *app {
	t.Helper()
	a := &app{stateDir: t.TempDir(), registry: newRegistry()}
	a.storeNames(t, names...)
	return a
}

func (a *app) storeNames(t *testing.T, names ...string) {
	t.Helper()
	a.host = scriptedHost(t, func(method, _ string) any {
		if method == "command.run" && len(names) > 0 {
			return map[string]any{"names": names}
		}
		return "no answer"
	})
	a.wire()
	a.envDrop.refreshStoredNames()
}

func (a *app) launchNames(id string) []string {
	ag, _ := agent.Get(id)
	var out []string
	for _, kv := range agentEnv("ws_1", a.envDrop.droppedFor(ag)...) {
		name, _, _ := strings.Cut(kv, "=")
		out = append(out, name)
	}
	return out
}

func TestAgentEnvDropsStoredSecretNames(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "AWS_PROFILE", "ANTHROPIC_AUTH_TOKEN", "LINEAR_API_KEY"} {
		t.Setenv(name, "dummy")
	}
	a := appWithSecrets(t, "GH_TOKEN", "AWS_PROFILE", "ANTHROPIC_AUTH_TOKEN")

	claude, codex := a.launchNames("claude"), a.launchNames("codex")

	assert.NotContains(t, claude, "GH_TOKEN")
	assert.Subset(t, claude, []string{"LINEAR_API_KEY", "AWS_PROFILE", "ANTHROPIC_AUTH_TOKEN"})
	assert.Contains(t, codex, "LINEAR_API_KEY")
	for _, name := range []string{"GH_TOKEN", "AWS_PROFILE", "ANTHROPIC_AUTH_TOKEN"} {
		assert.NotContains(t, codex, name)
	}
}

func TestNewSecretIsDroppedAtTheNextLaunch(t *testing.T) {
	t.Setenv("GH_TOKEN", "dummy")
	t.Setenv("NPM_TOKEN", "dummy")
	a := appWithSecrets(t, "GH_TOKEN")
	assert.Contains(t, a.launchNames("claude"), "NPM_TOKEN")

	a.storeNames(t, "GH_TOKEN", "NPM_TOKEN", "bad name; rm")
	assert.NotContains(t, a.launchNames("claude"), "NPM_TOKEN")

	restarted := &app{stateDir: a.stateDir}
	restarted.storeNames(t)
	assert.NotContains(t, restarted.launchNames("claude"), "NPM_TOKEN")
	raw, err := os.ReadFile(filepath.Join(a.stateDir, envDropDirName, "claude", unsetFile))
	require.NoError(t, err)
	assert.Equal(t, "unset GH_TOKEN NPM_TOKEN 2>/dev/null || :\n", string(raw))
}

func TestClaudeSessionGetsTheUnsetHook(t *testing.T) {
	rec := record{ID: "agt_1", Agent: "claude", Workspace: "ws_1", Worktree: t.TempDir()}
	lean, restricted := rec, rec
	lean.ParentSession, restricted.StartMode = "agt_0", "plan"
	a := appWithSecrets(t, "GH_TOKEN")
	dir := filepath.Join(a.stateDir, envDropDirName, "claude")
	for _, r := range []record{rec, lean, restricted} {
		params, _ := a.sessionParams(t.Context(), r)
		opts := params.Meta.ClaudeCode.Options
		require.NotEmpty(t, opts.Plugins)
		assert.Equal(t, dir, opts.Plugins[len(opts.Plugins)-1].Path)
		assert.True(t, opts.Settings.EnabledPlugins[envDropPluginID])
		assert.False(t, *opts.Settings.DisableAllHooks)
	}
	none, _ := (&app{stateDir: t.TempDir(), registry: newRegistry(), host: a.host}).sessionParams(t.Context(), rec)
	for _, p := range none.Meta.ClaudeCode.Options.Plugins {
		assert.NotContains(t, p.Path, envDropDirName)
	}

	var hooks hooksFile
	raw, err := os.ReadFile(filepath.Join(dir, toolHookHooks))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &hooks))
	envFile := filepath.Join(t.TempDir(), "env.sh")
	hook := exec.Command("/bin/sh", "-c", hooks.Hooks[envDropEvent][0].Hooks[0].Command)
	hook.Env = []string{"CLAUDE_ENV_FILE=" + envFile, "PATH=/usr/bin:/bin"}
	require.NoError(t, hook.Run())
	shell := func() string {
		cmd := exec.Command("/bin/zsh", "-c", ". '"+envFile+"' && env")
		cmd.Env = []string{"GH_TOKEN=dummy", "NPM_TOKEN=dummy", "HOME=" + t.TempDir()}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return string(out)
	}
	assert.NotContains(t, shell(), "GH_TOKEN")
	assert.Contains(t, shell(), "NPM_TOKEN")
	a.storeNames(t, "NPM_TOKEN")
	assert.NotContains(t, shell(), "NPM_TOKEN")
}

func TestCodexShellHasNoStoredName(t *testing.T) {
	for _, own := range []bool{false, true} {
		home := t.TempDir()
		dotdir := home
		t.Setenv(userZdotdirEnv, "")
		if own {
			dotdir = filepath.Join(home, "zsh")
			require.NoError(t, os.Mkdir(dotdir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(home, ".zshenv"), []byte("export ZDOTDIR="+dotdir+"\nexport GH_TOKEN=back\n"), 0o600))
		}
		for _, file := range []string{".zshenv", ".zprofile", ".zshrc", ".zlogin"} {
			if own && file == ".zshenv" {
				continue
			}
			require.NoError(t, os.WriteFile(filepath.Join(dotdir, file), []byte("export GH_TOKEN=back FROM_"+strings.ToUpper(file[1:])+"=\"${ZDOTDIR-home}\"\n"), 0o600))
		}
		a := appWithSecrets(t, "GH_TOKEN")
		ag, _ := agent.Get("codex")
		env := a.envDrop.profileEnv(ag)
		want := "home"
		if own {
			want = dotdir
		}
		for flags, files := range map[string][]string{"-lc": {"ZPROFILE", "ZLOGIN"}, "-ic": {"ZSHRC"}, "-c": nil} {
			cmd := exec.Command("/bin/zsh", flags, `env; print -r -- "hist=$HISTFILE"`)
			cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=dumb", "GH_TOKEN=dummy"}
			for k, v := range env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			assert.NotContains(t, string(out), "GH_TOKEN", flags)
			assert.NotContains(t, string(out), "hist="+env[zdotdirEnv], flags)
			for _, file := range files {
				assert.Contains(t, string(out), "FROM_"+file+"="+want+"\n", flags)
			}
		}
		entries, err := os.ReadDir(env[zdotdirEnv])
		require.NoError(t, err)
		assert.Len(t, entries, len(profileFiles)+1)
	}
}

func TestCodexKeepsTheUsersOwnZdotdir(t *testing.T) {
	t.Setenv(zdotdirEnv, "/users/own")
	a := appWithSecrets(t, "GH_TOKEN")
	codex, _ := agent.Get("codex")
	claude, _ := agent.Get("claude")
	assert.Equal(t, "/users/own", a.envDrop.profileEnv(codex)[userZdotdirEnv])
	assert.Empty(t, a.envDrop.profileEnv(claude))
	assert.Empty(t, appWithSecrets(t).envDrop.profileEnv(codex))

	t.Setenv(userZdotdirEnv, "/users/own")
	t.Setenv(zdotdirEnv, "/clubmate/wrapper")
	assert.Contains(t, agentEnv("ws_1"), zdotdirEnv+"=/users/own")
}
