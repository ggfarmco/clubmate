package main_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

func postKinds(t *testing.T, events []bus.Event, session string) []string {
	t.Helper()
	var out []string
	for _, e := range events {
		var p struct{ Session, Kind string }
		require.NoError(t, json.Unmarshal(e.Payload, &p))
		if p.Session == session {
			out = append(out, p.Kind)
		}
	}
	return out
}

func (f *fixture) waitPosts(t *testing.T, session string) []string {
	t.Helper()
	var got []string
	testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool {
		got = postKinds(t, events, session)
		return len(got) > 0
	})
	return got
}

func TestChildPermissionReachesUserWhenItsParentCloses(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "run it", "permission": permissionScript()}}}, testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	lead := f.newSession(t, workspace)
	parent := f.newChild(t, workspace, lead, map[string]any{"branch": "mid", "prompt": "work"}).Session
	f.waitStatus(t, workspace, parent, "done")
	kid := f.newChild(t, workspace, parent, map[string]any{"branch": "kid", "prompt": "run it"}).Session
	assert.True(t, f.waitStatus(t, workspace, kid, "waiting").AsksParent)

	require.NoError(t, f.run(t, workspace, "agents.stop-root", map[string]any{"path": f.session(t, workspace, parent).Worktree}, nil))

	assert.Equal(t, []string{"permission"}, f.waitPosts(t, kid))
	assert.True(t, f.session(t, workspace, kid).NeedsYou)
}

func TestChildPermissionHoldSurvivesRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "run it", "permission": permissionScript()},
		{"match": "cut off", "permission": permissionScript()},
	}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "run it"}).Session
	assert.True(t, f.waitStatus(t, workspace, kid, "waiting").AsksParent)
	f.waitSaved(t, workspace)

	f.editStoredRecord(t, workspace, kid, func(rec map[string]any) {
		require.Contains(t, rec, "permAskedAt")
		rec["permAskedAt"] = time.Now().Add(-3 * time.Minute).UTC()
	})

	f.waitRecord(t, workspace, kid, "needs you", func(r record) bool { return r.NeedsYou && !r.AsksParent })
	assert.Equal(t, []string{"permission"}, f.waitPosts(t, kid))
}
