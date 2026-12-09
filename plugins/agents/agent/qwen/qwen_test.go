package qwen

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

func TestQwenLaunchDropsOpenAIVarsAndOwnsItsSettings(t *testing.T) {
	dir := t.TempDir()
	in := agent.LaunchInput{StateDir: dir, Root: "/w", Command: "/bin/fake", Env: []string{"OPENAI_API_KEY=a", "OPENAI_BASE_URL=https://api.openai.com/v1", "QWEN_HOME=/u/.qwen", "HOME=/h"}, SessionEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1"}}

	l, err := New().Launch(context.Background(), in)
	require.NoError(t, err)

	assert.Equal(t, []string{"/bin/fake"}, l.Argv)
	assert.False(t, slices.ContainsFunc(l.Env, func(kv string) bool { return strings.HasPrefix(kv, "OPENAI_") }))
	assert.Contains(t, l.Env, "CLUBMATE_AGENT_SESSION=agt_1")
	assert.Contains(t, l.Env, HomeEnv+"="+filepath.Join(dir, Dir, homesDir, "agt_1"))
	assert.NotContains(t, l.Env, "QWEN_HOME=/u/.qwen")
	assert.Contains(t, l.Env, WorktreeEnv+"=/w")
	assert.Contains(t, l.Env, GoCacheEnv+"="+filepath.Join(dir, Dir, goCacheDir))
	assert.Contains(t, l.Env, TestDirEnv+"="+filepath.Join("/tmp", testDirName+"-"+strconv.Itoa(os.Getuid())))
	path := filepath.Join(dir, Dir, defaultsFile)
	assert.Contains(t, l.Env, DefaultsEnv+"="+path)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var got struct {
		Model       map[string]any      `json:"model"`
		Permissions map[string][]string `json:"permissions"`
		Hooks       map[string]any      `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, map[string]any{"generationConfig": map[string]any{"contextWindowSize": float64(ContextWindow)}}, got.Model)
	assert.Equal(t, Allow, got.Permissions["allow"])
	assert.Equal(t, Deny, got.Permissions["deny"])
	assert.Subset(t, got.Permissions["deny"], []string{"Bash(rg * --pre *)", "Bash(rg * --pre=*)", "Bash(rg * --hostname-bin*)", "Bash(sort * --co*)"})
	assert.Contains(t, got.Permissions["allow"], "Bash(cp *)")
	hook := filepath.Join(dir, Dir, hookFile)
	onShell := []any{map[string]any{"matcher": "run_shell_command", "hooks": []any{map[string]any{
		"type": "command", "command": "node", "args": []any{hook}, "name": hookName, "timeout": float64(hookTimeout),
	}}}}
	assert.Equal(t, map[string]any{"PreToolUse": onShell, "PermissionRequest": onShell}, got.Hooks)
	script, err := os.ReadFile(hook)
	require.NoError(t, err)
	assert.Equal(t, ShellHook, string(script))
	rules, err := os.ReadFile(filepath.Join(dir, Dir, homesDir, "agt_1", rulesFile))
	require.NoError(t, err)
	assert.Equal(t, Rules, string(rules))
}

func TestQwenLaunchDoesNotWriteThroughLinksInTheHome(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, Dir, homesDir, "agt_1")
	require.NoError(t, os.MkdirAll(home, 0o755))
	outside := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(outside, []byte("mine"), 0o644))
	for _, name := range []string{rulesFile, rulesFile + ".tmp"} {
		require.NoError(t, os.Symlink(outside, filepath.Join(home, name)))
	}

	_, err := New().Launch(context.Background(), agent.LaunchInput{StateDir: dir, Command: "/bin/fake", SessionEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1"}})
	require.NoError(t, err)

	raw, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "mine", string(raw))
}

func TestQwenLaunchRefusesAModelItDoesNotOffer(t *testing.T) {
	_, err := New().Launch(context.Background(), agent.LaunchInput{StateDir: t.TempDir(), Command: "/bin/fake", Model: "opus"})

	require.ErrorContains(t, err, "qwen offers the models "+ModelS+", "+ModelM+", not opus")
}

func TestQwenEndpointAndArgs(t *testing.T) {
	url, model := endpoint([]string{BaseURLEnv + "=http://h:9/v1/", ModelEnv + "=m"})
	assert.Equal(t, "http://h:9/v1", url)
	assert.Equal(t, "m", model)

	url, model = endpoint(nil)
	assert.Equal(t, []string{"--acp", "--auth-type", "openai", "--openai-base-url", DefaultURL, "--openai-api-key", localKey, "--model", ModelS, "--approval-mode", "auto-edit"}, Args(url, model))
}

func TestQwenIsUnavailableWithoutMiraiOrTheModel(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "PATH=" + t.TempDir()}

	assert.Contains(t, New().Unavailable(env), "mirai is not installed")

	bin := filepath.Join(home, ".local", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "mirai"), []byte("#!/bin/sh\n"), 0o755))
	assert.Equal(t, "Qwen (local) can't run: the model "+ModelS+" is not downloaded; run: mirai --model "+ModelS+" -m hi", New().Unavailable(env))

	model := filepath.Join(home, ".cache", "mirai", "models", "mirai", "alibaba-qwen4-35b-a3b-mirai-mirai-s-2", "91e7")
	require.NoError(t, os.MkdirAll(model, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(model, "config.json"), []byte("{}"), 0o644))
	assert.Empty(t, New().Unavailable(env))
	assert.False(t, Downloaded(home, ModelM))
	assert.Empty(t, New().Unavailable(append(env, BaseURLEnv+"=http://127.0.0.1:9/v1")))
}

func TestQwenSessionAndCan(t *testing.T) {
	p := New().Session(agent.SessionInput{RecordID: "agt_1", SystemText: "x", GitCommonDir: "/r/.git"})

	assert.Equal(t, agent.SessionParams{McpEnv: map[string]string{"CLUBMATE_AGENT_SESSION": "agt_1"}}, p)
	assert.Equal(t, agentsapi.Can{Finish: true}, agent.Can(New()))
	assert.Equal(t, agent.PerSession, New().Scope())
}

func shellHook(t *testing.T, env ...string) func(event string, input map[string]any) string {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script := filepath.Join(t.TempDir(), hookFile)
	require.NoError(t, os.WriteFile(script, []byte(ShellHook), 0o644))
	return func(event string, input map[string]any) string {
		t.Helper()
		in, err := json.Marshal(map[string]any{"hook_event_name": event, "tool_name": "run_shell_command", "tool_input": input})
		require.NoError(t, err)
		cmd := exec.Command(node, script)
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdin = strings.NewReader(string(in))
		out, err := cmd.Output()
		require.NoError(t, err)
		return string(out)
	}
}

func TestQwenShellHookRefusesChainsAndBackgroundRuns(t *testing.T) {
	hook := shellHook(t)
	tests := []struct {
		name    string
		input   map[string]any
		refusal string
	}{
		{"and", map[string]any{"command": "cd x && go test ./..."}, "joins commands with `&&`"},
		{"or", map[string]any{"command": "go vet ./x || true"}, "joins commands with `||`"},
		{"semicolon", map[string]any{"command": "git add a; git commit -m x"}, "joins commands with `;`"},
		{"lines", map[string]any{"command": "git status\ngit diff"}, "puts commands on separate lines"},
		{"trailing ampersand", map[string]any{"command": "go test ./... &"}, "`&` runs a command in the background"},
		{"is_background", map[string]any{"command": "go test ./...", "is_background": true}, "is_background"},
		{"env prefix", map[string]any{"command": "env CLUBMATE_AGENT_SESSION= go test ./..."}, "with no `env`"},
		{"env alone", map[string]any{"command": "env | grep CLUB"}, ""},
		{"pipe", map[string]any{"command": "git diff 2>&1 | tail -n 40"}, ""},
		{"quoted message", map[string]any{"command": `git commit -m "fix: a && b; c" -m 'd || e'`}, ""},
		{"heredoc message", map[string]any{"command": "git commit -F - <<'EOF'\nfix: a && b\n\nc; d &\nEOF\n"}, ""},
		{"heredoc in a substitution", map[string]any{"command": "git commit -m \"$(cat <<'EOF'\nfix: \"a\" && b\nEOF\n)\""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := hook("PreToolUse", tt.input)

			if tt.refusal == "" {
				assert.Empty(t, out)
				return
			}
			var got struct {
				HookSpecificOutput struct {
					HookEventName            string `json:"hookEventName"`
					PermissionDecision       string `json:"permissionDecision"`
					PermissionDecisionReason string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Equal(t, "PreToolUse", got.HookSpecificOutput.HookEventName)
			assert.Equal(t, "deny", got.HookSpecificOutput.PermissionDecision)
			assert.Contains(t, got.HookSpecificOutput.PermissionDecisionReason, tt.refusal)
		})
	}
}

func TestQwenShellHookApprovesGitAndRmInTheSessionsOwnFolders(t *testing.T) {
	worktree, testDir, outside := t.TempDir(), t.TempDir(), t.TempDir()
	for _, d := range []string{filepath.Join(worktree, "pkg"), filepath.Join(worktree, ".git"), filepath.Join(worktree, "nested", ".git")} {
		require.NoError(t, os.MkdirAll(d, 0o755))
	}
	require.NoError(t, os.Symlink(outside, filepath.Join(worktree, "link")))
	hook := shellHook(t, WorktreeEnv+"="+worktree, TestDirEnv+"="+testDir)
	tests := []struct {
		command   string
		directory string
		approved  bool
	}{
		{command: "git -C " + worktree + " log --oneline -3", approved: true},
		{command: "git -C pkg show HEAD --stat 2>&1 | head -40", approved: true},
		{command: "git -C '" + worktree + `' commit -m "fix: a && b"`, approved: true},
		{command: "git -C . status", directory: outside},
		{command: "git -C " + outside + " status"},
		{command: "git -C link status"},
		{command: "git -C link/.. status"},
		{command: "git -C nested commit -m x"},
		{command: "git -C . push"},
		{command: "git -C . -C " + outside + " status"},
		{command: "git -C . log > out.txt"},
		{command: "git -C . log | sh"},
		{command: "git -C . status | rg --pre ./x y ."},
		{command: "git -C . status | rg --hostname-bin=./x y ."},
		{command: "git -C . status | sort --compress-prog ./x"},
		{command: `git -C . commit -m "$(date)"`},
		{command: `rm -f "$CLUBMATE_TEST_DIR/old.go" pkg/tmp.txt`, approved: true},
		{command: "rm -rf pkg"},
		{command: "rm pkg/a.txt -r"},
		{command: "rm " + filepath.Join(outside, "a")},
		{command: "rm link/a"},
		{command: "rm .git/index"},
		{command: "rm pkg/*.txt"},
		{command: "rm $HOME/a"},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			input := map[string]any{"command": tt.command}
			if tt.directory != "" {
				input["directory"] = tt.directory
			}

			out := hook("PermissionRequest", input)

			if !tt.approved {
				assert.Empty(t, out)
				return
			}
			assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, out)
		})
	}
}
