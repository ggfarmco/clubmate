package main_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	restartWait = 15 * time.Second
	wait        = 10 * time.Second
	tickWait    = 35 * time.Second
)

type job struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
	Missed  string `json:"missed"`
	NextRun string `json:"nextRun"`
	History []run  `json:"history"`
}

type run struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type agentSession struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type fixture struct {
	h         *testutil.PluginHarness
	workspace string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	h := testutil.NewPluginHarness(t, cronDir(t))
	return ready(t, &fixture{h: h, workspace: h.CreateWorkspace(t, "demo").ID})
}

func newAgentsFixture(t *testing.T, script map[string]any) *fixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	raw, err := json.Marshal(script)
	require.NoError(t, err)
	scriptPath := filepath.Join(t.TempDir(), "script.json")
	require.NoError(t, os.WriteFile(scriptPath, raw, 0o600))
	t.Setenv("CLUBMATE_AGENTS_COMMAND", testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"))
	t.Setenv("FAKEAGENT_SCRIPT", scriptPath)
	t.Setenv("FAKEAGENT_LOG", filepath.Join(t.TempDir(), "fake.jsonl"))
	h := testutil.NewPluginHarness(t, cronDir(t), testutil.BuildPluginDir(t, "clubmate/plugins/agents", "plugins/agents/plugin.json"))
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{newRepo(t)})
	require.NoError(t, err)
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": p.ID}, nil))
	f := ready(t, &fixture{h: h, workspace: p.ID})
	testutil.Eventually(t, func() bool { return f.run(t, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
	return f
}

func cronDir(t *testing.T) string {
	t.Helper()
	return testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json")
}

func ready(t *testing.T, f *fixture) *fixture {
	t.Helper()
	testutil.Eventually(t, func() bool { return f.run(t, "cron.list", map[string]any{}, nil) == nil }, restartWait)
	return f
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.go"), []byte("one\n"), 0o600))
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@t"},
		{"add", "."},
		{"commit", "-qm", "init"},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return repo
}

func (f *fixture) newSession(t *testing.T) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, "agents.new", map[string]any{}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func (f *fixture) waitStatus(t *testing.T, session, status string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		var sessions []agentSession
		require.NoError(t, f.run(t, "agents.sessions", map[string]any{}, &sessions))
		i := slices.IndexFunc(sessions, func(s agentSession) bool { return s.ID == session })
		return i >= 0 && sessions[i].Status == status
	}, wait)
}

func (f *fixture) run(t *testing.T, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": f.workspace, "args": args}, out)
}

func (f *fixture) runAs(t *testing.T, caller, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": f.workspace, "args": args, "agent": true, "caller": caller}, out)
}

func (f *fixture) list(t *testing.T) []job {
	t.Helper()
	var out struct {
		Jobs []job `json:"jobs"`
	}
	require.NoError(t, f.run(t, "cron.list", map[string]any{}, &out))
	return out.Jobs
}

func ping(extra map[string]any) map[string]any {
	args := map[string]any{"name": "ping", "command": "notify.post", "args": `{"message":"hi"}`, "every": "1h"}
	maps.Copy(args, extra)
	return args
}

func TestLegacyShortIDLoads(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	workspace := h.CreateWorkspace(t, "demo").ID
	legacy := "cj_0123abcd"
	raw, err := json.Marshal(map[string]any{
		"id": legacy, "name": "ping", "workspace": workspace, "command": "notify.post",
		"args": json.RawMessage(`{"message":"hi"}`), "enabled": true, "missed": "skip",
		"schedule": map[string]string{"every": "1h"}, "nextRun": time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, h.KV.Set(t.Context(), "cron", "job/"+workspace+"/"+legacy, raw))
	h.Start(t, cronDir(t))
	f := ready(t, &fixture{h: h, workspace: workspace})

	var r run
	require.NoError(t, f.run(t, "cron.run", map[string]any{"id": legacy}, &r))
	assert.Equal(t, "ok", r.Status, r.Reason)
	require.NoError(t, f.run(t, "cron.delete", map[string]any{"id": legacy}, nil))
	assert.Empty(t, f.list(t))
}

func TestCronRenamesStoredGraphCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	workspace := h.CreateWorkspace(t, "demo").ID
	id := "cj_0123456789abcdef"
	raw, err := json.Marshal(map[string]any{
		"id": id, "name": "nightly", "workspace": workspace, "command": "graphs.run",
		"args": json.RawMessage(`{"graph":"nightly"}`), "enabled": true, "missed": "skip",
		"schedule": map[string]string{"every": "24h"}, "nextRun": time.Now().Add(time.Hour),
	})
	require.NoError(t, err)
	key := "job/" + workspace + "/" + id
	require.NoError(t, h.KV.Set(t.Context(), "cron", key, raw))
	h.Start(t, cronDir(t))
	f := ready(t, &fixture{h: h, workspace: workspace})
	var shown job
	require.NoError(t, f.run(t, "cron.show", map[string]any{"id": id}, &shown))
	assert.Equal(t, "agents.graph-run", shown.Command)
	stored, _, err := h.KV.Get(t.Context(), "cron", key)
	require.NoError(t, err)
	assert.Contains(t, string(stored), `"command":"agents.graph-run"`)
}

func TestAddStoresAliasAsItsCommand(t *testing.T) {
	h := testutil.NewPluginHarness(t, cronDir(t), testutil.EchoPluginDirAs(t, `{"id":"alpha","name":"alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"alpha.say","title":"Say","agent":true,"aliases":["graphs.say"]}]}}`))
	f := ready(t, &fixture{h: h, workspace: h.CreateWorkspace(t, "demo").ID})
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"command": "graphs.say", "args": "{}"}), &added))
	assert.Equal(t, "alpha.say", added.Command)
}

func TestAgentCannotManageForeignJob(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.runAs(t, "agt_a", "cron.add", ping(nil), &added))
	assert.Equal(t, "skip", added.Missed)
	id := map[string]any{"id": added.ID}
	assert.ErrorContains(t, f.runAs(t, "agt_b", "cron.pause", id, nil), "job "+added.ID+" belongs to another agent session")
	require.NoError(t, f.run(t, "cron.pause", id, nil))
	require.NoError(t, f.runAs(t, "agt_a", "cron.resume", id, nil))
	assert.True(t, f.list(t)[0].Enabled)
	var mine job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &mine))
	assert.ErrorContains(t, f.runAs(t, "", "cron.pause", map[string]any{"id": mine.ID}, nil), "belongs to another agent session")
}

func TestJobsSurviveRestart(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.run(t, "cron.add", ping(nil), nil))
	before := f.list(t)
	var pid int
	for _, st := range f.h.Sup.Statuses() {
		if st.ID == "cron" {
			pid = st.PID
		}
	}
	require.NotZero(t, pid)
	require.NoError(t, syscall.Kill(pid, syscall.SIGKILL))
	var out struct {
		Jobs []job `json:"jobs"`
	}
	testutil.Eventually(t, func() bool {
		pids := f.h.Sup.PIDs()
		return len(pids) > 0 && !slices.Contains(pids, pid) && f.run(t, "cron.list", map[string]any{}, &out) == nil
	}, restartWait)
	assert.Equal(t, before, out.Jobs)
}

func TestReminderSkippedWhileTargetRunning(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{"prompt": []map[string]any{{"match": "hold", "sleep": 4000}}})
	session := f.newSession(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", map[string]any{"name": "remind", "command": "agents.prompt", "args": `{"session":"` + session + `","text":"check"}`, "every": "1h"}, &added))
	id := map[string]any{"id": added.ID}

	require.NoError(t, f.run(t, "agents.prompt", map[string]any{"session": session, "text": "hold"}, nil))
	f.waitStatus(t, session, "running")
	var skipped, ran run
	require.NoError(t, f.run(t, "cron.run", id, &skipped))
	assert.Equal(t, run{Status: "skipped", Reason: "busy"}, skipped)

	f.waitStatus(t, session, "done")
	require.NoError(t, f.run(t, "cron.run", id, &ran))
	assert.Equal(t, run{Status: "ok"}, ran)
}

func TestOwnReminderFiresWhileItShowsTheSessionRunning(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	session := f.newSession(t)
	require.NoError(t, f.run(t, "agents.prompt", map[string]any{"session": session, "text": "first"}, nil))
	f.waitStatus(t, session, "done")
	var added job
	require.NoError(t, f.runAs(t, session, "cron.add", map[string]any{"name": "ci", "command": "agents.prompt", "args": `{"session":"` + session + `","text":"check"}`, "in": "10h"}, &added))
	f.waitStatus(t, session, "running")

	var fired run
	require.NoError(t, f.run(t, "cron.run", map[string]any{"id": added.ID}, &fired))

	assert.Equal(t, run{Status: "ok"}, fired)
}

func TestOwnerClosedDeletesJobs(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	session := f.newSession(t)
	require.NoError(t, f.runAs(t, session, "cron.add", ping(nil), nil))
	var kept job
	require.NoError(t, f.runAs(t, session, "cron.add", ping(map[string]any{"owner": "none"}), &kept))
	require.Len(t, f.list(t), 2)

	require.NoError(t, f.run(t, "agents.close", map[string]any{"session": session}, nil))

	testutil.Eventually(t, func() bool {
		jobs := f.list(t)
		return len(jobs) == 1 && jobs[0].ID == kept.ID
	}, wait)
}

func TestOnlyRealWorkspaceDeletionDropsJobs(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	key := "job/" + f.workspace + "/" + added.ID
	stored := func() bool {
		_, found, err := f.h.KV.Get(t.Context(), "cron", key)
		require.NoError(t, err)
		return found
	}

	_, err := f.h.Bus.Publish(t.Context(), "workspace.deleted", "plugin:spoof", json.RawMessage(`{"workspace":"`+f.workspace+`"}`))
	require.NoError(t, err)
	testutil.Never(t, func() bool { return !stored() }, time.Second)

	require.NoError(t, f.h.Svc.DeleteWorkspace(t.Context(), f.workspace))
	testutil.Eventually(t, func() bool { return !stored() }, wait)
}

func nodesWithType(n sdui.Node, typ string) []sdui.Node {
	return nodesWhere(n, func(c sdui.Node) bool { return c.Type == typ })
}

func nodesWhere(n sdui.Node, match func(sdui.Node) bool) []sdui.Node {
	var out []sdui.Node
	if match(n) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesWhere(c, match)...)
	}
	return out
}

func selectedJob(n sdui.Node) string {
	trees := nodesWithType(n, "tree")
	if len(trees) != 1 {
		return ""
	}
	selected, _ := trees[0].Props["selected"].(string)
	return selected
}

func headerTitle(t *testing.T, frame isdui.Frame) string {
	t.Helper()
	var tree sdui.Node
	require.NoError(t, json.Unmarshal(frame.Tree, &tree))
	headers := nodesWithType(tree, "header")
	if len(headers) == 0 {
		return ""
	}
	title, _ := headers[0].Props["title"].(string)
	return title
}

func TestTwoOpenJobsRenderIndependently(t *testing.T) {
	f := newFixture(t)
	var first, second job
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "first"}), &first))
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "second"}), &second))
	a := f.h.OpenScreen(t, f.workspace, "cron.job", sdui.Params{"id": first.ID})
	b := f.h.OpenScreen(t, f.workspace, "cron.job", sdui.Params{"id": second.ID})

	f.h.WaitScreen(t, a, func(fr isdui.Frame) bool { return fr.Tree != nil && headerTitle(t, fr) == "first" })
	f.h.WaitScreen(t, b, func(fr isdui.Frame) bool { return fr.Tree != nil && headerTitle(t, fr) == "second" })
}

func TestOldSelectionIsMigrated(t *testing.T) {
	f := newFixture(t)
	var first, second job
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "first"}), &first))
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "second"}), &second))
	require.NoError(t, f.h.KV.Set(t.Context(), "cron", "selected/"+f.workspace, json.RawMessage(`"`+second.ID+`"`)))

	require.NoError(t, f.h.Sup.Restart("cron"))

	f.h.WaitSlotWithin(t, f.workspace, "cron.sidebar", restartWait, func(n sdui.Node) bool { return selectedJob(n) == second.ID })
	testutil.Eventually(t, func() bool {
		_, found, err := f.h.KV.Get(t.Context(), "cron", "selected/"+f.workspace)
		require.NoError(t, err)
		return !found
	}, wait)
	stored, found, err := f.h.KV.Get(t.Context(), "@core", "legacy/"+f.workspace+"/cron.sidebar")
	require.NoError(t, err)
	assert.True(t, found)
	assert.JSONEq(t, `"`+second.ID+`"`, string(stored))
}

func TestLegacySeedRefusesAnotherPlugin(t *testing.T) {
	f := newFixture(t)
	seed := map[string]string{"workspaceId": f.workspace, "slot": "cron.sidebar", "row": "cj_x"}

	err := f.h.PluginCall(t, "backlog", "ui.legacy.seed", seed)

	require.ErrorContains(t, err, "not a list slot of this plugin")
	_, found, err := f.h.KV.Get(t.Context(), "@core", "legacy/"+f.workspace+"/cron.sidebar")
	require.NoError(t, err)
	assert.False(t, found)
}
