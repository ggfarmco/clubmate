package main_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type asideView struct {
	State  string         `json:"state"`
	Label  string         `json:"label"`
	Detail string         `json:"detail"`
	Anchor map[string]any `json:"anchor"`
}

type asideResult struct {
	Session  string `json:"session"`
	Reopened bool   `json:"reopened"`
}

func asideScript(steps ...map[string]any) map[string]any {
	modes := map[string]any{"currentModeId": "default", "availableModes": []map[string]any{{"id": "default", "name": "Default"}, {"id": "plan", "name": "Plan"}}}
	return map[string]any{"fork": true, "resume": true, "modes": modes, "prompt": append(steps, map[string]any{"echo": true})}
}

func pairs(kv ...string) []map[string]string {
	out := make([]map[string]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, map[string]string{"key": kv[i], "value": kv[i+1]})
	}
	return out
}

func (f *fixture) promptedParent(t *testing.T, workspace string) record {
	t.Helper()
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "hi")
	f.waitStatus(t, workspace, parent, "done")
	return f.waitRecord(t, workspace, parent, "canAside", func(r record) bool { return r.CanAside })
}

func (f *fixture) aside(t *testing.T, workspace, parent string, anchor ...string) asideResult {
	t.Helper()
	var out asideResult
	require.NoError(t, f.run(t, workspace, "agents.aside", map[string]any{"session": parent, "anchor": pairs(anchor...)}, &out))
	require.NotEmpty(t, out.Session)
	return out
}

func (f *fixture) forkOf(t *testing.T, workspace, aside string) string {
	t.Helper()
	return f.waitRecord(t, workspace, aside, "a fork", func(r record) bool { return r.AgentSessionID != "" }).AgentSessionID
}

func TestAutoCloseWaitsForAsides(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "go")
	hold := filepath.Join(t.TempDir(), "close")
	f := startEnv(t, []string{"CLUBMATE_AGENTS_CLOSE_AFTER=300ms", "CLUBMATE_AGENTS_CLOSE_GATE=" + hold}, asideScript(map[string]any{"match": "aside forked", "wait": gate}),
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	f.forkOf(t, workspace, aside.Session)
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(hold + ".held")
		return err == nil
	}, wait)
	f.prompt(t, workspace, aside.Session, "why?")
	f.waitStatus(t, workspace, aside.Session, "running")
	write(t, hold, "")

	testutil.Never(t, func() bool { return f.session(t, workspace, parent.ID).Status == "closed" }, 2*time.Second)
	write(t, gate, "")
	f.waitStatus(t, workspace, parent.ID, "closed")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, aside.Session).ID == "" }, wait)
}
