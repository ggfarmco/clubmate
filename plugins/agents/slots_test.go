package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

type slotAnswer struct {
	State   string `json:"state"`
	Request string `json:"request"`
	Kind    string `json:"kind"`
	Place   int    `json:"place"`
	Of      int    `json:"of"`
	Why     string `json:"why"`
	Text    string `json:"text"`
}

type slotsView struct {
	Enabled bool `json:"enabled"`
	Paused  *struct {
		Label string `json:"label"`
	} `json:"paused"`
	Kinds []struct {
		ID      string `json:"id"`
		InUse   int    `json:"inUse"`
		Line    string `json:"line"`
		Holders []struct {
			ID      string `json:"id"`
			Session string `json:"session"`
			PID     int    `json:"pid"`
		} `json:"holders"`
		Waiters []struct {
			Request string `json:"request"`
			Session string `json:"session"`
			Place   int    `json:"place"`
		} `json:"waiters"`
	} `json:"kinds"`
}

var slotTags = []string{"tagone", "tagtwo", "tagthree"}

func slotScript(dir string) map[string]any {
	var steps []map[string]any
	for _, tag := range slotTags {
		call := tag + "-call"
		steps = append(steps,
			map[string]any{"match": tag, "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": call, "title": "make test", "kind": "execute", "status": "pending", "rawInput": map[string]any{"command": "make test"}}},
			map[string]any{"match": tag, "wait": filepath.Join(dir, tag)},
			map[string]any{"match": tag, "update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": call, "status": "completed"}},
		)
	}
	steps = append(steps, map[string]any{"wait": filepath.Join(dir, "end")})
	return map[string]any{"prompt": steps}
}

func slotEnv(t *testing.T, extra ...string) ([]string, string) {
	t.Helper()
	host := filepath.Join(t.TempDir(), "host.json")
	write(t, host, `{"cpu": 10, "memFreeGB": 32}`)
	return append([]string{"CLUBMATE_AGENTS_SLOT_POLL=300ms", "CLUBMATE_AGENTS_SLOT_SILENT=2s", "CLUBMATE_AGENTS_SLOT_TICK=100ms", "CLUBMATE_AGENTS_SLOT_HOST=" + host}, extra...), host
}

func testKind(max int) map[string]any {
	return map[string]any{"id": "test", "label": "Tests", "max": max, "cpu": 0, "memFreeGB": 0, "settle": 0, "count": "processes", "patterns": []string{`\bmake\s+test\b`, `\bgo\s+test\b`}}
}

func (f *fixture) acquire(t *testing.T, workspace, session, call, command, request string) slotAnswer {
	t.Helper()
	var out slotAnswer
	require.NoError(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.slot-acquire", "workspaceId": workspace, "caller": session, "args": map[string]any{"call": call, "command": command, "request": request}}, &out))
	return out
}

func (f *fixture) slots(t *testing.T, workspace string) slotsView {
	t.Helper()
	var out slotsView
	require.NoError(t, f.run(t, workspace, "agents.slots", map[string]any{}, &out))
	return out
}

func (f *fixture) runningSlotSession(t *testing.T, workspace, tag, title string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"title": title}, &out))
	f.prompt(t, workspace, out.Session, tag)
	f.waitStatus(t, workspace, out.Session, "running")
	return out.Session
}

func TestStoredLongKindIDKeepsWorkingAndSettingsRefusesOnlyANewLongID(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	env, _ := slotEnv(t, "CLUBMATE_AGENTS_SLOT_SILENT=1m")
	f := startEnv(t, env, slotScript(dir))
	workspace := f.workspace(t, newRepo(t))
	long := testKind(1)
	long["id"], long["label"] = "integration", "Integration"
	stored, err := json.Marshal(map[string]any{"enabled": true, "maxWait": 480, "kinds": []any{long}})
	require.NoError(t, err)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.KV.Set(t.Context(), "agents", "slots.config", stored))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.slots", map[string]any{}, nil) == nil }, restartWait)
	require.Equal(t, "integration", f.slots(t, workspace).Kinds[0].ID)

	one := f.runningSlotSession(t, workspace, "tagone", "One")
	two := f.runningSlotSession(t, workspace, "tagtwo", "Two")
	require.Equal(t, "granted", f.acquire(t, workspace, one, "tagone-call", "make test", "").State)
	require.Equal(t, "wait", f.acquire(t, workspace, two, "tagtwo-call", "make test", "").State)
	testutil.Eventually(t, func() bool {
		var list []struct {
			ID      string `json:"id"`
			Landing *struct {
				Words string `json:"words"`
			} `json:"landing"`
		}
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
		return slices.ContainsFunc(list, func(r struct {
			ID      string `json:"id"`
			Landing *struct {
				Words string `json:"words"`
			} `json:"landing"`
		}) bool {
			return r.ID == two && r.Landing != nil && r.Landing.Words == "integration"
		})
	}, wait)

	save := func(kind, id string) (bool, string) {
		page, err := f.h.ScreenClient(t).Open(t.Context(), "", "agents.settings", sdui.Params{"kind": kind})
		require.NoError(t, err)
		fields := findPageAction(t, page.Tree(), "slots-save").Value.(map[string]any)
		var root sdui.Node
		require.NoError(t, json.Unmarshal(page.Tree(), &root))
		var collect func(sdui.Node)
		collect = func(n sdui.Node) {
			if n.Type == "form" && n.ID != "slots-sheet" {
				return
			}
			if n.Type == "textField" || n.Type == "select" {
				fields[n.ID], _ = n.Props["value"].(string)
			}
			for _, child := range n.Children {
				collect(child)
			}
		}
		collect(root)
		require.Len(t, fields, 9)
		fields["id"], fields["label"] = id, "Integration tests"
		if kind == "+" {
			fields["patterns"] = "make lint"
		}
		result, err := page.Act(t.Context(), "slots-sheet", "slots-save", fields)
		if err != nil {
			return false, err.Error()
		}
		return result.OK, result.Message
	}
	var cfg struct {
		Kinds []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"kinds"`
	}
	ok, msg := save("integration", "integration")
	require.True(t, ok, msg)
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	assert.Equal(t, []string{"integration", "Integration tests"}, []string{cfg.Kinds[0].ID, cfg.Kinds[0].Label})

	ok, msg = save("integration", "integrations")
	require.False(t, ok)
	assert.Contains(t, msg, "Rename it to 9 characters or fewer.")
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	assert.Equal(t, "integration", cfg.Kinds[0].ID)
	ok, msg = save("+", "lint")
	require.True(t, ok, msg)
	require.NoError(t, f.run(t, workspace, "agents.slot-config", map[string]any{}, &cfg))
	require.Len(t, cfg.Kinds, 2)

}
