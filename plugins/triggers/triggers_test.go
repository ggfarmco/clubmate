package main_test

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const wait = 15 * time.Second

type trigger struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	History []struct {
		Topic  string `json:"topic"`
		Status string `json:"status"`
		Reason string `json:"reason"`
		Chain  struct {
			CronJob  string `json:"cronJob"`
			CronName string `json:"cronName"`
		} `json:"chain"`
	} `json:"history"`
}

type fixture struct {
	h         *testutil.PluginHarness
	workspace string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	h := testutil.NewPluginHarness(t,
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
	)
	f := &fixture{h: h, workspace: h.CreateWorkspace(t, "demo").ID}
	testutil.Eventually(t, func() bool {
		return f.run(t, "triggers.list", map[string]any{}, nil) == nil && f.run(t, "cron.list", map[string]any{}, nil) == nil
	}, wait)
	return f
}

func TestTriggerRenamesStoredGraphCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := testutil.NewHarness(t)
	workspace := h.CreateWorkspace(t, "demo").ID
	id := "tr_0123456789abcdef"
	raw, err := json.Marshal(map[string]any{"id": id, "name": "after tidy", "workspace": workspace, "on": "event.tidy.done", "command": "graphs.run", "args": json.RawMessage(`{"graph":"nightly"}`), "enabled": true})
	require.NoError(t, err)
	key := "trigger/" + workspace + "/" + id
	require.NoError(t, h.KV.Set(t.Context(), "triggers", key, raw))
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	f := &fixture{h: h, workspace: workspace}
	var shown struct {
		Command string `json:"command"`
	}
	testutil.Eventually(t, func() bool { return f.run(t, "triggers.show", map[string]any{"id": id}, &shown) == nil }, wait)
	assert.Equal(t, "agents.graph-run", shown.Command)
	stored, _, err := h.KV.Get(t.Context(), "triggers", key)
	require.NoError(t, err)
	assert.Contains(t, string(stored), `"command":"agents.graph-run"`)
}

func (f *fixture) run(t *testing.T, command string, args, out any) error {
	t.Helper()
	return f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": command, "workspaceId": f.workspace, "args": args}, out)
}

func TestCronEmitFiresTrigger(t *testing.T) {
	f := newFixture(t)
	var added trigger
	require.NoError(t, f.run(t, "triggers.add", map[string]any{
		"name":    "relay",
		"on":      "event.ping",
		"match":   `{"n":"7"}`,
		"command": "notify.post",
		"args":    `{"message":"n={{payload.n}}"}`,
	}, &added))
	var job struct {
		ID string `json:"id"`
	}
	require.NoError(t, f.run(t, "cron.add", map[string]any{
		"name":    "tick",
		"command": "triggers.emit",
		"args":    `{"name":"ping","payload":"{\"n\":\"7\"}"}`,
		"every":   "1h",
	}, &job))
	require.NoError(t, f.run(t, "cron.run", map[string]any{"id": job.ID}, nil))

	var shown trigger
	testutil.Eventually(t, func() bool {
		require.NoError(t, f.run(t, "triggers.show", map[string]any{"id": added.ID}, &shown))
		return len(shown.History) > 0
	}, wait)
	assert.Equal(t, "event.ping", shown.History[0].Topic)
	assert.Equal(t, "ok", shown.History[0].Status, shown.History[0].Reason)
	assert.Equal(t, []string{job.ID, "tick"}, []string{shown.History[0].Chain.CronJob, shown.History[0].Chain.CronName})
	assert.ErrorContains(t, f.run(t, "triggers.emit", map[string]any{"name": "ping", "cronJob": job.ID}, nil), "only the cron plugin may set cronJob")
	var events []struct {
		Payload struct {
			Message string `json:"message"`
		} `json:"payload"`
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "bus.read", map[string]any{"pattern": "notify.posted"}, &events))
	require.Len(t, events, 1)
	assert.Equal(t, "n=7", events[0].Payload.Message)

	f.h.WaitSlot(t, f.workspace, "triggers.sidebar", func(n sdui.Node) bool { return triggerIcon(n) == "bolt" })
	f.h.Event(t, f.workspace, "triggers.sidebar", "triggers", "pause", added.ID)
	f.h.WaitSlot(t, f.workspace, "triggers.sidebar", func(n sdui.Node) bool { return triggerIcon(n) == "pause.circle" })
	f.h.Event(t, f.workspace, "triggers.main", added.ID+"/resume", "resume", nil)
	f.h.WaitSlot(t, f.workspace, "triggers.sidebar", func(n sdui.Node) bool { return triggerIcon(n) == "bolt" })
}

func TestAddRejectsLoopsAndCatchAll(t *testing.T) {
	f := newFixture(t)
	base := map[string]any{"name": "x", "on": "event.ping", "command": "notify.post", "args": `{"message":"hi"}`}
	tests := []struct {
		name  string
		field string
		value string
		want  string
	}{
		{"own command", "command", "triggers.emit", `command "triggers.emit" cannot be run by a trigger`},
		{"cron command", "command", "cron.add", `command "cron.add" cannot be run by a trigger`},
		{"catch-all", "on", "*", `"*" is not allowed`},
		{"bad match", "match", `{"a..b":1}`, `match: bad field path "a..b"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := maps.Clone(base)
			args[tt.field] = tt.value
			assert.ErrorContains(t, f.run(t, "triggers.add", args, nil), tt.want)
		})
	}
}

func triggerIcon(n sdui.Node) string {
	items, _ := n.Props["items"].([]any)
	if len(items) < 2 {
		return ""
	}
	item, _ := items[1].(map[string]any)
	icon, _ := item["icon"].(string)
	return icon
}

func TestAddIgnoresRunFromOtherCallers(t *testing.T) {
	f := newFixture(t)
	var added struct {
		Run      string `json:"run"`
		RunTitle string `json:"runTitle"`
	}
	require.NoError(t, f.run(t, "triggers.add", map[string]any{
		"name":     "fake edge",
		"on":       "event.ping",
		"command":  "notify.post",
		"args":     `{"message":"hi"}`,
		"run":      "agt_0000000000000001",
		"runTitle": "Spoofed",
	}, &added))
	assert.Empty(t, added.Run)
	assert.Empty(t, added.RunTitle)
}

func TestAddRejectsLimitOutOfRange(t *testing.T) {
	f := newFixture(t)
	base := map[string]any{"name": "x", "on": "event.ping", "command": "notify.post", "args": `{"message":"hi"}`}
	var added map[string]any
	args := maps.Clone(base)
	args["limit"] = 0
	require.NoError(t, f.run(t, "triggers.add", args, &added))
	assert.NotContains(t, added, "limit")
	for _, limit := range []int{61, -1} {
		args["limit"] = limit
		assert.ErrorContains(t, f.run(t, "triggers.add", args, nil), "limit: 1–60 runs a minute")
	}
}

func TestAddFromAPluginRecordsIt(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.h.PluginCall(t, "remote", "command.run", map[string]any{"id": "triggers.add", "workspaceId": f.workspace, "args": map[string]any{
		"name": "Push to phone", "on": "notify.posted", "command": "notify.post", "args": `{"message":"hi"}`, "owner": "none",
	}}))
	var list struct {
		Triggers []struct {
			ID        string `json:"id"`
			Owner     string `json:"owner"`
			CreatedBy string `json:"createdBy"`
		} `json:"triggers"`
	}
	require.NoError(t, f.run(t, "triggers.list", map[string]any{}, &list))
	require.Len(t, list.Triggers, 1)
	added := list.Triggers[0]
	assert.Equal(t, []string{"plugin:remote", ""}, []string{added.CreatedBy, added.Owner})
	require.NoError(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{
		"id": "triggers.update", "workspaceId": f.workspace, "agent": true, "caller": "agt_0000000000000001",
		"args": map[string]any{"id": added.ID, "name": "Push more"},
	}, nil))
}

func TestTriggerAgentModelFields(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("CLUBMATE_AGENTS_COMMAND", testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"))
	t.Setenv("FAKEAGENT_LOG", filepath.Join(t.TempDir(), "fake.jsonl"))
	h := testutil.NewPluginHarness(t,
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/agents", "plugins/agents/plugin.json"),
	)
	f := &fixture{h: h, workspace: h.CreateWorkspace(t, "demo").ID}
	testutil.Eventually(t, func() bool {
		return f.run(t, "triggers.list", map[string]any{}, nil) == nil && f.run(t, "agents.sessions", map[string]any{}, nil) == nil
	}, wait)
	var added trigger
	require.NoError(t, f.run(t, "triggers.add", map[string]any{"name": "review", "on": "event.ping", "command": "agents.new", "args": `{"prompt":"Review"}`}, &added))
	h.WaitSlot(t, f.workspace, "triggers.main", func(n sdui.Node) bool { return len(findNodes(n, added.ID+"/agent")) == 1 })

	h.Event(t, f.workspace, "triggers.main", added.ID+"/agent/m/0", "agentPick", `{"agent":"codex","model":"gpt-6","effort":"high"}`)
	var shown struct {
		Args map[string]string `json:"args"`
	}
	require.NoError(t, f.run(t, "triggers.show", map[string]any{"id": added.ID}, &shown))
	assert.Equal(t, map[string]string{"agent": "codex", "model": "gpt-6", "effort": "high", "prompt": "Review"}, shown.Args)
	h.WaitSlot(t, f.workspace, "triggers.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), "Start an agent · Codex · Gpt-6 · High · new session")
	})
}

func findNodes(n sdui.Node, id string) []sdui.Node {
	var out []sdui.Node
	if n.ID == id {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, findNodes(c, id)...)
	}
	return out
}

func TestTriggersPublishedAsActivities(t *testing.T) {
	f := newFixture(t)
	var added struct {
		ID string `json:"id"`
	}
	require.NoError(t, f.run(t, "triggers.add", map[string]any{"name": "ping", "on": "event.ping", "command": "notify.post", "args": `{"message":"hi"}`}, &added))
	id := "triggers:trigger/" + added.ID
	f.h.WaitActivities(t, f.workspace, "triggers", wait, func(l []contract.Activity) bool {
		a, ok := testutil.FindActivity(l, id)
		return ok && a.Title == "ping"
	})
	f.h.WaitRowActivity(t, f.workspace, "triggers.sidebar", id)

	require.NoError(t, f.run(t, "triggers.delete", map[string]any{"id": added.ID}, nil))

	f.h.WaitActivities(t, f.workspace, "triggers", wait, func(l []contract.Activity) bool { return len(l) == 0 })
}
