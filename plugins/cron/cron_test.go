package main_test

import (
	"maps"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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

type fixture struct {
	h         *testutil.PluginHarness
	workspace string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	h := testutil.NewPluginHarness(t, cronDir(t))
	return ready(t, &fixture{h: h, workspace: h.CreateWorkspace(t, "demo").ID})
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
	var ran run
	require.NoError(t, f.run(t, "cron.run", map[string]any{"id": before[0].ID}, &ran))
	assert.Equal(t, run{Status: "ok"}, ran, "a job that names no author runs as the owner's")
}
