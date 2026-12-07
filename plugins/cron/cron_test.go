package main_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/automation"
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

func TestAddListRunDelete(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	assert.Regexp(t, `^cj_[0-9a-f]{16}$`, added.ID)
	jobs := f.list(t)
	require.Len(t, jobs, 1)
	assert.Equal(t, added.ID, jobs[0].ID)
	assert.True(t, jobs[0].Enabled)
	next, err := time.Parse(time.RFC3339Nano, jobs[0].NextRun)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(time.Hour), next, time.Minute)

	var r run
	require.NoError(t, f.run(t, "cron.run", map[string]any{"id": added.ID}, &r))
	assert.Equal(t, "ok", r.Status, r.Reason)
	var shown job
	require.NoError(t, f.run(t, "cron.show", map[string]any{"id": added.ID}, &shown))
	assert.Len(t, shown.History, 1)
	assert.Equal(t, jobs[0].NextRun, shown.NextRun)

	key := "job/" + f.workspace + "/" + added.ID
	_, found, err := f.h.KV.Get(t.Context(), "cron", key)
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, f.run(t, "cron.delete", map[string]any{"id": added.ID}, nil))
	assert.Empty(t, f.list(t))
	_, found, err = f.h.KV.Get(t.Context(), "cron", key)
	require.NoError(t, err)
	assert.False(t, found)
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

func TestSectionFollowsUIActions(t *testing.T) {
	f := newFixture(t)
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return n.Type == "tree" && jobItem(n) == nil })
	var added job
	require.NoError(t, f.runAs(t, "agt_0000000000000001", "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return jobItem(n)["icon"] == "clock" })
	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "pause", added.ID)
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return jobItem(n)["icon"] == "pause.circle" })
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/resume", "resume", nil)
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return jobItem(n)["icon"] == "clock" })
	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "delete", added.ID)
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return n.Type == "tree" && jobItem(n) == nil })
}

func TestAddRejectsInvalidTarget(t *testing.T) {
	f := newFixture(t)
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown", map[string]any{"command": "agents.promt"}, `unknown command "agents.promt"`},
		{"not agent", map[string]any{"command": "diagnostics.collect", "args": "{}"}, `command "diagnostics.collect" is not agent-visible`},
		{"schema", map[string]any{"args": "{}"}, "args.message: required"},
		{"argless primitive", map[string]any{"command": "workspace.list", "args": `{"x":1}`}, "args.x: not allowed"},
		{"invalid json", map[string]any{"args": "{"}, "args: invalid JSON"},
		{"cron", map[string]any{"command": "cron.add", "args": "{}"}, `command "cron.add" cannot be scheduled`},
		{"triggers", map[string]any{"command": "triggers.add", "args": "{}"}, `command "triggers.add" cannot be scheduled`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.ErrorContains(t, f.run(t, "cron.add", ping(tt.args), nil), tt.want)
		})
	}
	assert.Empty(t, f.list(t))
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

func TestDueJobFires(t *testing.T) {
	f := newFixture(t)
	at := time.Now().Add(time.Second).Format(time.RFC3339Nano)
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"every": "", "at": at}), nil))

	testutil.Eventually(t, func() bool {
		events, err := f.h.Bus.Read(t.Context(), "notify.posted", 0, 10)
		require.NoError(t, err)
		return len(events) > 0
	}, tickWait)
	testutil.Eventually(t, func() bool { return len(f.list(t)) == 0 }, wait)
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

func TestShowSessionRevealsTheOwner(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	owner := f.newSession(t)
	f.newSession(t)
	var added job
	require.NoError(t, f.runAs(t, owner, "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/reveal")) == 1 })

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/reveal", "reveal", nil)

	f.h.WaitSlot(t, f.workspace, "agents.sidebar", func(n sdui.Node) bool {
		trees := nodesWithType(n, "tree")
		return len(trees) == 1 && trees[0].Props["selected"] == owner
	})
}

func TestShowAsJSONTogglesTheArgs(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.runAs(t, "agt_0000000000000001", "cron.add", ping(nil), &added))
	shown := func(n sdui.Node) bool {
		return len(nodesWhere(n, func(c sdui.Node) bool {
			text, _ := c.Props["text"].(string)
			return strings.Contains(text, "\"args\": {\n    \"message\": \"hi\"\n  }")
		})) == 1
	}
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/json")) == 1 && !shown(n) })

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/json", "json", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", shown)

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/json", "json", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/json")) == 1 && !shown(n) })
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

func formValue(n sdui.Node, id string) any {
	for _, field := range nodesWithID(n, id) {
		return field.Props["value"]
	}
	return nil
}

func nodesWithID(n sdui.Node, id string) []sdui.Node {
	return nodesWhere(n, func(c sdui.Node) bool { return c.ID == id })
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

func jobItem(n sdui.Node) map[string]any {
	items, _ := n.Props["items"].([]any)
	if len(items) < 2 {
		return nil
	}
	item, _ := items[1].(map[string]any)
	return item
}

func TestEditFormSavesThroughTheUpdate(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWithType(n, "flow")) == 1 && len(nodesWithID(n, added.ID+"/edit")) == 1
	})

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/edit", "edit", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/save")) == 1 })
	values := map[string]string{"name": "ping 2", "schedule": "nope", "timezone": "", "args": `{"message":"yo"}`, "missed": "skip"}
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/save", "save", values)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWhere(n, func(c sdui.Node) bool { return c.Props["tone"] == "danger" && c.Type == "text" })) == 1
	})

	values["schedule"] = "every 15m"
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/save", "save", values)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/save")) == 0 })
	var shown struct {
		job
		Args     map[string]string `json:"args"`
		Schedule map[string]string `json:"schedule"`
	}
	require.NoError(t, f.run(t, "cron.show", map[string]any{"id": added.ID}, &shown))
	assert.Equal(t, []string{"ping 2", "skip", "yo", "15m"}, []string{shown.Name, shown.Missed, shown.Args["message"], shown.Schedule["every"]})
}

func TestRunsGroupAndShowTheSelectedRunAsJSON(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	for range 3 {
		require.NoError(t, f.run(t, "cron.run", map[string]any{"id": added.ID}, nil))
	}
	var group sdui.TableRow
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		rows := historyRows(t, n)
		if len(rows) != 1 || !rows[0].HasChildren {
			return false
		}
		group = rows[0]
		return strings.HasPrefix(group.Cells[1].Text, "ok ×3") && strings.HasPrefix(group.Cells[2].Text, "same result: ")
	})

	f.h.Event(t, f.workspace, "cron.main", "history", "expand", group.ID)
	var child sdui.TableRow
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		rows := historyRows(t, n)
		if len(rows) != 4 {
			return false
		}
		child = rows[2]
		return child.Depth == 1
	})
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/strip", "select", child.ID)
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/runJson", "runJson", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWhere(n, func(c sdui.Node) bool {
			text, _ := c.Props["text"].(string)
			return strings.Contains(text, `"at": "`) && strings.Contains(text, child.Cells[0].Text[len(child.Cells[0].Text)-8:])
		})) == 1
	})
}

func historyRows(t *testing.T, n sdui.Node) []sdui.TableRow {
	t.Helper()
	tables := nodesWithType(n, "table")
	if len(tables) != 1 {
		return nil
	}
	raw, err := json.Marshal(tables[0].Props["rows"])
	require.NoError(t, err)
	var rows []sdui.TableRow
	require.NoError(t, json.Unmarshal(raw, &rows))
	return rows
}

func TestJobsInFindsJobsByBranchRepoAndOwner(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	session := f.newSession(t)
	var sessions []struct {
		ID       string `json:"id"`
		Worktree string `json:"worktree"`
	}
	require.NoError(t, f.run(t, "agents.sessions", map[string]any{}, &sessions))
	require.Len(t, sessions, 1)
	here := sessions[0].Worktree
	elsewhere := filepath.Join(filepath.Dir(here), "elsewhere")
	add := func(name, command, args, owner string) {
		t.Helper()
		body := map[string]any{"name": name, "command": command, "args": args, "every": "1h"}
		if owner != "" {
			require.NoError(t, f.runAs(t, owner, "cron.add", body, nil))
			return
		}
		require.NoError(t, f.run(t, "cron.add", body, nil))
	}
	add("by branch", "agents.new", `{"branch":"feat/x","prompt":"go"}`, "")
	add("by repo", "agents.new", `{"repo":"`+here+`","slug":"y","prompt":"go"}`, "")
	add("other repo, same branch", "agents.new", `{"repo":"`+elsewhere+`","branch":"feat/x","prompt":"go"}`, "")
	add("by owner", "agents.prompt", `{"session":"`+session+`","text":"hi"}`, session)
	add("main checkout", "agents.new", `{"prompt":"go"}`, "")
	add("owned branch", "agents.new", `{"branch":"feat/x","prompt":"go"}`, session)

	names := func(args map[string]any) []string {
		t.Helper()
		var out struct {
			Jobs []struct {
				Name string `json:"name"`
			} `json:"jobs"`
		}
		require.NoError(t, f.run(t, "cron.jobs-in", args, &out))
		got := []string{}
		for _, j := range out.Jobs {
			got = append(got, j.Name)
		}
		slices.Sort(got)
		return got
	}

	worktrees := []map[string]string{{"path": here, "branch": "feat/x"}}
	assert.Equal(t, []string{"by owner", "by repo", "owned branch"}, names(map[string]any{"worktrees": worktrees}), "another folder with a same-named branch")
	assert.Equal(t, []string{"by branch", "by owner", "by repo", "main checkout", "owned branch"}, names(map[string]any{"worktrees": worktrees, "first": true}))
	assert.Equal(t, []string{"by branch", "main checkout"}, names(map[string]any{"worktrees": []map[string]string{{"path": t.TempDir(), "branch": "other"}}, "first": true}), "whether or not the branch exists")
	assert.Empty(t, names(map[string]any{"worktrees": []map[string]string{{"path": t.TempDir(), "branch": "feat/x"}}}))
}

func TestJobsInNamesTheWorktreeOfABranchInItsRepo(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	repo, tree := t.TempDir(), t.TempDir()
	require.NoError(t, f.run(t, "cron.add", map[string]any{"name": "nightly", "command": "agents.new", "args": `{"repo":"` + repo + `","branch":"feat/x","prompt":"go"}`, "every": "1h"}, nil))
	require.NoError(t, f.run(t, "cron.add", map[string]any{"name": "bare", "command": "agents.new", "args": `{"branch":"feat/x","prompt":"go"}`, "every": "1h"}, nil))

	in := func(first bool) map[string]string {
		t.Helper()
		var out struct {
			Jobs []struct {
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"jobs"`
		}
		worktrees := []map[string]any{{"path": tree, "branch": "feat/x", "repo": repo, "first": first}}
		require.NoError(t, f.run(t, "cron.jobs-in", map[string]any{"worktrees": worktrees}, &out))
		got := map[string]string{}
		for _, j := range out.Jobs {
			got[j.Name] = j.In
		}
		return got
	}

	assert.Equal(t, map[string]string{"nightly": tree}, in(false))
	assert.Equal(t, map[string]string{"nightly": tree, "bare": tree}, in(true))
}

func TestJobsInNamesAnOwnedJobByItsBranch(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	session := f.newSession(t)
	tree := t.TempDir()
	require.NoError(t, f.runAs(t, session, "cron.add", map[string]any{"name": "owned", "command": "agents.new", "args": `{"branch":"feat/x","prompt":"go"}`, "every": "1h"}, nil))

	var out struct {
		Jobs []struct {
			Name string `json:"name"`
			In   string `json:"in"`
		} `json:"jobs"`
	}
	worktrees := []map[string]any{{"path": tree, "branch": "feat/x", "repo": t.TempDir(), "first": true}}
	require.NoError(t, f.run(t, "cron.jobs-in", map[string]any{"worktrees": worktrees}, &out))

	require.Len(t, out.Jobs, 1)
	assert.Equal(t, tree, out.Jobs[0].In)
}

func TestPauseKeepsItsReason(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))

	require.NoError(t, f.run(t, "cron.pause", map[string]any{"id": added.ID, "reason": "internal-auth left ads"}, nil))

	var shown struct {
		Enabled bool `json:"enabled"`
		Paused  []struct {
			Reason string `json:"reason"`
		} `json:"paused"`
	}
	require.NoError(t, f.run(t, "cron.show", map[string]any{"id": added.ID}, &shown))
	assert.False(t, shown.Enabled)
	require.Len(t, shown.Paused, 1)
	assert.Equal(t, "internal-auth left ads", shown.Paused[0].Reason)
}

func TestCronAgentModelFields(t *testing.T) {
	f := newAgentsFixture(t, map[string]any{})
	var added job
	require.NoError(t, f.run(t, "cron.add", map[string]any{"name": "audit", "command": "agents.new", "args": `{"prompt":"Audit"}`, "every": "1h"}, &added))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/agent")) == 1 })
	shownArgs := func() map[string]string {
		var shown struct {
			Args map[string]string `json:"args"`
		}
		require.NoError(t, f.run(t, "cron.show", map[string]any{"id": added.ID}, &shown))
		return shown.Args
	}

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/agent/e/1", "agentPick", `{"agent":"codex","model":"gpt-6","effort":"high"}`)
	assert.Equal(t, map[string]string{"agent": "codex", "model": "gpt-6", "effort": "high", "prompt": "Audit"}, shownArgs())
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(nodesWithType(n, "flow"))
		return err == nil && strings.Contains(string(raw), "Codex · Gpt-6 · High · new session")
	})

	f.h.Event(t, f.workspace, "cron.main", added.ID+"/edit", "edit", nil)
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/edit/agent/a/0", "agentDraft", `{"agent":"claude"}`)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWhere(n, func(c sdui.Node) bool {
			return c.ID == added.ID+"/edit/agent" && c.Props["label"] == "Claude · Default ⌄"
		})) == 1
	})
	values := map[string]string{"name": "audit", "schedule": "1h", "timezone": "", "prompt": "Audit", "branch": "", "missed": "once"}
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/save", "save", values)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/save")) == 0 })
	assert.Equal(t, map[string]string{"agent": "claude", "prompt": "Audit"}, shownArgs())
}

func selectedJob(n sdui.Node) string {
	trees := nodesWithType(n, "tree")
	if len(trees) != 1 {
		return ""
	}
	selected, _ := trees[0].Props["selected"].(string)
	return selected
}

func cronPID(t *testing.T, f *fixture) int {
	t.Helper()
	for _, st := range f.h.Sup.Statuses() {
		if st.ID == "cron" {
			return st.PID
		}
	}
	return 0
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

func TestDuplicateSelectsTheCopy(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return selectedJob(n) == added.ID })

	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "duplicate", added.ID)

	jobs := f.list(t)
	require.Len(t, jobs, 2)
	copied := jobs[slices.IndexFunc(jobs, func(j job) bool { return j.ID != added.ID })]
	f.h.WaitSlot(t, f.workspace, "cron.sidebar", func(n sdui.Node) bool { return selectedJob(n) == copied.ID })
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, copied.ID+"/edit")) == 1 })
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

func TestOpenJobIsRenderedAgainAfterAPluginRestart(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/json")) == 1 })
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/json", "json", nil)
	sub := f.h.OpenScreen(t, f.workspace, "cron.job", sdui.Params{"id": added.ID})
	before := f.h.WaitScreen(t, sub, func(fr isdui.Frame) bool { return fr.Tree != nil })
	pid := cronPID(t, f)
	require.NotZero(t, pid)

	require.NoError(t, syscall.Kill(pid, syscall.SIGKILL))

	testutil.Eventually(t, func() bool { return cronPID(t, f) != 0 && cronPID(t, f) != pid }, restartWait)
	f.h.WaitScreen(t, sub, func(fr isdui.Frame) bool { return fr.Rev > before.Rev && !fr.Gone && (fr.Stale == nil || !*fr.Stale) })
	f.h.WaitSlotWithin(t, f.workspace, "cron.main", restartWait, func(n sdui.Node) bool {
		return len(nodesWhere(n, func(c sdui.Node) bool {
			text, _ := c.Props["text"].(string)
			return strings.Contains(text, `"message": "hi"`)
		})) == 1
	})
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

func TestSelectingAnotherJobClosesTheEditForm(t *testing.T) {
	f := newFixture(t)
	var first, second job
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "first"}), &first))
	require.NoError(t, f.run(t, "cron.add", ping(map[string]any{"name": "second"}), &second))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, first.ID+"/edit")) == 1 })
	f.h.Event(t, f.workspace, "cron.main", first.ID+"/edit", "edit", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, first.ID+"/save")) == 1 })

	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "select", second.ID)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, second.ID+"/edit")) == 1 })
	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "select", first.ID)

	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWithID(n, first.ID+"/edit")) == 1 && len(nodesWithID(n, first.ID+"/save")) == 0
	})
}

func TestSelectingTheSelectedJobClosesTheEditFormAndDropsTheDraft(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/edit")) == 1 })
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/edit", "edit", nil)
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return len(nodesWithID(n, added.ID+"/save")) == 1 })
	f.h.Event(t, f.workspace, "cron.main", added.ID+"/save", "save", map[string]string{"name": "typed", "schedule": "nope"})
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return formValue(n, "name") == "typed" })

	f.h.Event(t, f.workspace, "cron.sidebar", "jobs", "select", added.ID)

	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool {
		return len(nodesWithID(n, added.ID+"/edit")) == 1 && len(nodesWithID(n, added.ID+"/save")) == 0
	})
	require.NoError(t, f.h.KV.Set(t.Context(), "cron", automation.OpenKey(automation.ActEdit, f.workspace), []byte(`"`+added.ID+`"`)))
	require.NoError(t, f.run(t, "cron.pause", map[string]any{"id": added.ID}, nil))
	f.h.WaitSlot(t, f.workspace, "cron.main", func(n sdui.Node) bool { return formValue(n, "name") == "ping" })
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

func TestShowLogOfAStaleIDOpensTheShownJob(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	sub := f.h.OpenScreen(t, f.workspace, "cron.job", sdui.Params{"id": "cj_gone"})
	f.h.WaitScreen(t, sub, func(fr isdui.Frame) bool { return fr.Tree != nil && headerTitle(t, fr) == "ping" })

	act := map[string]any{"workspaceId": f.workspace, "route": "cron.job", "params": sdui.Params{"id": "cj_gone"}, "nodeId": "history", "action": "showLog", "value": "r1"}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.act", act, nil))

	stored, found, err := f.h.KV.Get(t.Context(), "cron", "runJson/"+f.workspace)
	require.NoError(t, err)
	assert.True(t, found)
	assert.JSONEq(t, `"`+added.ID+`"`, string(stored))
}

func TestJobsPublishedAsActivities(t *testing.T) {
	f := newFixture(t)
	var added job
	require.NoError(t, f.run(t, "cron.add", ping(nil), &added))
	id := "cron:job/" + added.ID
	f.h.WaitActivities(t, f.workspace, "cron", restartWait, func(l []contract.Activity) bool {
		a, ok := testutil.FindActivity(l, id)
		return ok && a.Title == "ping" && a.Kind == contract.ActivityPage
	})
	f.h.WaitRowActivity(t, f.workspace, "cron.sidebar", id)

	require.NoError(t, f.run(t, "cron.delete", map[string]any{"id": added.ID}, nil))

	f.h.WaitActivities(t, f.workspace, "cron", restartWait, func(l []contract.Activity) bool { return len(l) == 0 })
}
