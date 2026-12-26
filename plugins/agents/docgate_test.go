package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

type gatedDocs struct {
	*fixture
	ws, sid, gate, spec, hold string
}

func startGatedDocs(t *testing.T, sessions []string, steps ...map[string]any) gatedDocs {
	t.Helper()
	g := gatedDocs{hold: filepath.Join(t.TempDir(), "hold")}
	script := append(append([]map[string]any{{"run": writesNote}}, steps...), map[string]any{"wait": g.hold})
	g.fixture = startSeeded(t, nil, map[string]any{"resume": true, "prompt": script}, func(h *testutil.PluginHarness) { h.IsApp = func(int) bool { return true } }, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	repo := newRepo(t)
	g.spec = filepath.Join(repo, "spec.md")
	write(t, g.spec, "# Spec\n")
	g.ws = g.workspace(t, repo)
	g.gate = g.doneGate(t, g.ws, repo, map[string]any{"sessions": sessions})
	g.sid = g.newSession(t, g.ws)
	g.keys(t, g.ws, g.sid, false)
	g.prompt(t, g.ws, g.sid, "write")
	testutil.Eventually(t, func() bool { return len(g.calls(t, "run")) > 0 }, wait)
	return g
}

func (g gatedDocs) agentDoc(t *testing.T, command string) string {
	t.Helper()
	var res struct {
		Note string `json:"note"`
	}
	require.NoError(t, g.runAs(t, g.ws, g.sid, command, map[string]any{"path": g.spec}, &res))
	return res.Note
}

func (g gatedDocs) shown(t *testing.T, topic string) bool {
	t.Helper()
	return g.shownAt(t, topic, g.spec)
}

func (g gatedDocs) shownAt(t *testing.T, topic, path string) bool {
	t.Helper()
	return slices.ContainsFunc(testutil.WaitEvents(t, g.h.Bus, topic, func([]bus.Event) bool { return true }), func(e bus.Event) bool {
		var p struct {
			Path string `json:"path"`
		}
		require.NoError(t, json.Unmarshal(e.Payload, &p))
		return p.Path == path
	})
}

func (g gatedDocs) queued(t *testing.T) bool {
	t.Helper()
	return g.kept(t, "gatedDocs")
}

func (g gatedDocs) kept(t *testing.T, list string) bool {
	t.Helper()
	raw, _, err := g.h.KV.Get(t.Context(), "agents", "session/"+g.ws+"/"+g.sid)
	require.NoError(t, err)
	return strings.Contains(string(raw), `"`+list+`"`)
}

const queuedNote = "queued: shown when this turn is reviewed"

func (f *fixture) keys(t *testing.T, ws, sid string, typing bool) {
	t.Helper()
	item := "session:" + sid
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": ws, "onScreen": []string{item}, "keys": item, "typing": typing}, nil))
}
