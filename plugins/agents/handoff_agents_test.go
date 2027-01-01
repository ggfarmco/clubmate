package main_test

import (
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent/claude"
	"clubmate/plugins/agents/agent/npm"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type handedReply struct {
	Session string `json:"session"`
	Asked   string `json:"asked"`
	Warning string `json:"warning"`
}

func TestAHandoffGoesToThePickedAgentOnceForADoubleClick(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t)}, map[string]any{"resume": true, "prompt": []any{}})
	ws := f.workspace(t, newRepo(t))
	from := f.newSession(t, ws)
	f.prompt(t, ws, from, "the task")
	f.waitStatus(t, ws, from, "done")
	for i, to := range []string{"codex", "codex", "claude"} {
		out := make([]handedReply, 2)
		errs := make([]error, 2)
		var clicks sync.WaitGroup
		for n := range out {
			clicks.Go(func() {
				errs[n] = f.run(t, ws, "agents.handoff", map[string]any{"session": from, "agent": to, "request": "req-" + string(rune('a'+i))}, &out[n])
			})
		}
		clicks.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.Equal(t, out[0].Session, out[1].Session)
		next := f.waitStatus(t, ws, out[0].Session, "done")
		assert.Equal(t, to, next.Agent)
		assert.Equal(t, from, next.HandoffFrom)
		assert.Equal(t, "closed", f.session(t, ws, from).Status)
		assert.Len(t, f.calls(t, "session/prompt"), i+2, "one prompt for each session")
		from = next.ID
	}
}

func TestTheNarrowerModeOfAHandoffStaysInTheNextOne(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t)}, discussScript())
	ws := f.workspace(t, newRepo(t))
	var first child
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"firstMode": "default", "prompt": "the task"}, &first))
	id := first.Session
	assert.Equal(t, "default", f.waitStatus(t, ws, id, "done").Mode)
	for _, args := range []map[string]any{{"agent": "codex"}, {}, {}} {
		var out handedReply
		args["session"] = id
		require.NoError(t, f.run(t, ws, "agents.handoff", args, &out))
		id = out.Session
		assert.Equal(t, "read-only", f.waitStatus(t, ws, id, "done").Mode)
	}
}

func writeScript(t *testing.T, path string, script map[string]any) {
	t.Helper()
	raw, err := json.Marshal(script)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0o600))
}

// The parent has more freedom than its child. The next session takes the freedom of the child, and with no way to it no turn starts.
func TestAHandoffOfAChildKeepsItsNarrowerMode(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "script.json")
	script := discussScript()
	writeScript(t, path, script)
	f := startEnv(t, []string{fakeCodex(t), "FAKEAGENT_SCRIPT=" + path, "CLUBMATE_AGENTS_WAKE_DELAY=1m"}, script)
	ws := f.workspace(t, newRepo(t))
	var parent child
	require.NoError(t, f.run(t, ws, "agents.new", map[string]any{"agent": "codex", "prompt": "the task"}, &parent))
	require.Equal(t, "auto", f.waitStatus(t, ws, parent.Session, "done").Mode)
	kid := f.newChild(t, ws, parent.Session, map[string]any{"agent": "codex", "prompt": "part"})
	f.waitStatus(t, ws, kid.Session, "done")
	require.NoError(t, f.run(t, ws, "agents.mode", map[string]any{"session": kid.Session, "mode": "read-only"}, nil))

	var next, stopped handedReply
	require.NoError(t, f.run(t, ws, "agents.handoff", map[string]any{"session": kid.Session}, &next))
	assert.Equal(t, "read-only", f.waitStatus(t, ws, next.Session, "done").Mode)

	// The notes to the parent about its children come at any time.
	prompts := func() int {
		n := 0
		for _, c := range f.calls(t, "session/prompt") {
			if !strings.Contains(fmt.Sprint(c), "[Clubmate] Child ") {
				n++
			}
		}
		return n
	}
	sent := prompts()
	script["failSetMode"] = true
	writeScript(t, path, script)
	require.NoError(t, f.run(t, ws, "agents.handoff", map[string]any{"session": next.Session}, &stopped))
	assert.Contains(t, f.waitStatus(t, ws, stopped.Session, "error").Error, "read-only")
	assert.Equal(t, sent, prompts(), "no turn starts with more freedom")

	script["failSetMode"] = false
	writeScript(t, path, script)
	for range 2 {
		require.NoError(t, f.run(t, ws, "agents.resume", map[string]any{"session": stopped.Session}, nil))
	}
	assert.Equal(t, "read-only", f.waitStatus(t, ws, stopped.Session, "done").Mode)
	assert.Equal(t, sent+1, prompts(), "the first prompt was kept")
}

// Codex is installed and nobody is signed in. The session that waits for its limit stays, with its wait.
func TestAHandoffToASignedOutAgentKeepsTheSessionAndItsWait(t *testing.T) {
	t.Parallel()
	threads, repo := t.TempDir(), newRepo(t)
	fake := testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakecodex")
	var ws string
	f := startSeeded(t, []string{"CLUBMATE_AGENTS_COMMAND_CODEX=" + fake, "FAKECODEX_DIR=" + threads, "FAKECODEX_LOGIN=yes"}, map[string]any{"resume": true, "prompt": []any{}}, func(h *testutil.PluginHarness) {
		made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
		require.NoError(t, err)
		ws = made.ID
		raw, err := json.Marshal(map[string]any{"id": cutOld, "workspace": ws, "worktree": repo, "agent": "claude", "status": "error", "createdAt": time.Now(), "updatedAt": time.Now(), "limitWait": map[string]any{"at": time.Now().Add(time.Hour)}})
		require.NoError(t, err)
		require.NoError(t, h.KV.Set(t.Context(), "agents", "session/"+ws+"/"+cutOld, raw))
	})
	stays := func() {
		t.Helper()
		var rows []struct {
			ID        string         `json:"id"`
			Status    string         `json:"status"`
			LimitWait map[string]any `json:"limitWait"`
		}
		require.NoError(t, f.run(t, ws, "agents.sessions", map[string]any{}, &rows))
		require.Len(t, rows, 1)
		assert.Equal(t, "error", rows[0].Status)
		assert.NotEmpty(t, rows[0].LimitWait)
	}
	handoff := map[string]any{"session": cutOld, "agent": "codex"}
	require.ErrorContains(t, f.run(t, ws, "agents.handoff", handoff, nil), "not signed in")
	stays()
	form, err := testutil.NewScreenClient(f.h.Client(t)).Open(t.Context(), ws, "agents.handoff-form", sdui.Params{"session": cutOld, "id": "press"})
	require.NoError(t, err)
	assert.Contains(t, string(form.Tree()), "Sign in to Codex on the workspace")

	var next handedReply
	require.NoError(t, os.WriteFile(filepath.Join(threads, "signed-in"), nil, 0o600))
	require.NoError(t, f.run(t, ws, "agents.handoff", handoff, &next))
	assert.Equal(t, "codex", f.waitStatus(t, ws, next.Session, "done").Agent)
}

// The Claude that Clubmate installed answers, as on a Linux server: test mode has the same rule against a Claude in PATH. The setup
// check saw it signed in, and somebody signed out since.
func TestAHandoffAsksTheInstalledClaudeForItsSignIn(t *testing.T) {
	t.Parallel()
	dir, repo := t.TempDir(), newRepo(t)
	bin, answer, log := filepath.Join(dir, "bin"), filepath.Join(dir, "answer"), filepath.Join(dir, "log")
	says := func(text string) { require.NoError(t, os.WriteFile(answer, []byte(text), 0o600)) }
	says(`{"loggedIn":true}`)
	require.NoError(t, os.Mkdir(bin, 0o700))
	node := "#!/bin/sh\n[ \"$1\" = --version ] && echo v22.11.0 && exit\n" +
		"[ \"$2\" = --cli ] && echo \"cli $CLAUDE_CONFIG_DIR\" >>'" + log + "' && exec cat '" + answer + "'\n" +
		"echo \"session $CLAUDE_CONFIG_DIR\" >>'" + log + "'\nexec '" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent") + "'\n"
	require.NoError(t, os.WriteFile(filepath.Join(bin, "node"), []byte(node), 0o700))
	var ws string
	env := []string{"CLUBMATE_AGENTS_COMMAND=", fakeCodex(t), "CLAUDE_CONFIG_DIR=" + dir, "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	f := startSeeded(t, env, map[string]any{"resume": true, "prompt": []any{}}, func(h *testutil.PluginHarness) {
		root := filepath.Join(h.Dirs.PluginState("agents"), claude.Dir)
		pkg := filepath.Join(root, "node_modules", filepath.FromSlash(claude.Package))
		require.NoError(t, os.MkdirAll(pkg, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"version":"`+claude.Version+`","bin":"index.js"}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(root, npm.Marker), []byte(claude.Version+" "+claude.SDK+"@"+claude.SDKVersion), 0o600))
		made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
		require.NoError(t, err)
		ws = made.ID
		raw, err := json.Marshal(map[string]any{"id": cutOld, "workspace": ws, "worktree": repo, "agent": "codex", "status": "error", "createdAt": time.Now(), "updatedAt": time.Now(), "limitWait": map[string]any{"at": time.Now().Add(time.Hour)}})
		require.NoError(t, err)
		require.NoError(t, h.KV.Set(t.Context(), "agents", "session/"+ws+"/"+cutOld, raw))
	})
	f.waitAgentState(t, ws, "claude", "ready")

	handoff := map[string]any{"session": cutOld, "agent": "claude"}
	for _, c := range [][2]string{{"no answer", "could not check the sign-in"}, {`{"loggedIn":false}`, "not signed in"}} {
		says(c[0])
		require.ErrorContains(t, f.run(t, ws, "agents.handoff", handoff, nil), c[1])
		old := f.session(t, ws, cutOld)
		assert.Equal(t, "error", old.Status)
		assert.NotNil(t, old.LimitWait)
	}

	// Signed in again in a terminal: nothing told Clubmate.
	says(`{"loggedIn":true}`)
	var next handedReply
	require.NoError(t, f.run(t, ws, "agents.handoff", handoff, &next))
	assert.Equal(t, "claude", f.waitStatus(t, ws, next.Session, "done").Agent)
	seen, err := os.ReadFile(log)
	require.NoError(t, err)
	assert.Contains(t, string(seen), "cli "+dir+"\nsession "+dir+"\n", "the account of the session is the one that was asked")
}
