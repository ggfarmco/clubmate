package main_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestAPausedLimitJobHoldsItsSessionsAfterARestart(t *testing.T) {
	t.Parallel()
	const held, enabled, failed = "agt_00000000000000a1", "agt_00000000000000a2", "agt_00000000000000a3"
	repo, ws := newRepo(t), ""
	now := time.Now().UTC().Truncate(time.Second)
	f := startSeeded(t, nil, map[string]any{"resume": true}, func(h *testutil.PluginHarness) {
		made, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
		require.NoError(t, err)
		ws = made.ID
		put := func(plugin, key string, v map[string]any) {
			raw, err := json.Marshal(v)
			require.NoError(t, err)
			require.NoError(t, h.KV.Set(t.Context(), plugin, key+ws+"/"+v["id"].(string), raw))
		}
		for i, session := range []string{held, enabled, failed} {
			at := now.Add(-time.Duration(i+1) * time.Hour)
			job := map[string]any{"id": "cj_" + session, "name": "Continue", "workspace": ws, "command": "agents.limit-resume", "args": map[string]any{"at": at}, "enabled": session == enabled, "createdBy": "plugin:agents", "schedule": map[string]any{"at": at}, "nextRun": at, "missed": "once"}
			if session == held {
				job["paused"] = []map[string]any{{"from": at.Add(-time.Hour)}}
			}
			put("cron", "job/", job)
			put("agents", "session/", map[string]any{"id": session, "workspace": ws, "worktree": repo, "agent": "claude", "status": "error", "error": "limit", "agentSessionId": "fake-" + session, "createdAt": now, "updatedAt": now, "turns": 1, "limitWait": map[string]any{"at": at, "job": job["id"], "attempts": 1}})
		}
	}, testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"))
	f.subscribe(t, ws)

	f.waitStatus(t, ws, enabled, "done")
	f.waitStatus(t, ws, failed, "done")
	f.waitRecord(t, ws, held, "a wait held by its job", func(r record) bool { return r.Failure != nil && r.Failure.Badge == "Stopped · Paused in Cron" })
	f.restartPlugin(t, ws)
	testutil.Never(t, func() bool { return f.session(t, ws, held).Status != "error" }, time.Second)

	require.NoError(t, f.run(t, ws, "cron.run", map[string]any{"id": "cj_" + held}, nil))
	f.waitStatus(t, ws, held, "done")
	continued, _ := f.sentTimes(t, "Continue the task")
	assert.Equal(t, 3, continued)
}
