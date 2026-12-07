package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

func TestActivitiesPublishedOnChange(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"after": []map[string]any{{"permission": permissionScript()}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.h.WaitActivities(t, workspace, "agents", wait, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, "agents:page/open")
		return ok
	})

	session := f.newSession(t, workspace)
	id := "agents:session/" + session
	f.h.WaitActivities(t, workspace, "agents", wait, func(l []contract.Activity) bool {
		a, ok := testutil.FindActivity(l, id)
		return ok && a.Kind == contract.ActivitySession && a.Model == "claude" && a.Root == repo && a.Word == "session"
	})
	f.h.WaitRowActivity(t, workspace, "agents.sidebar", id)
	f.prompt(t, workspace, session, "go")
	f.h.WaitActivities(t, workspace, "agents", wait, func(l []contract.Activity) bool {
		a, _ := testutil.FindActivity(l, id)
		return a.State == contract.StateNeedsYou
	})
	f.close(t, workspace, session)
	f.h.WaitActivities(t, workspace, "agents", wait, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, id)
		return len(l) > 0 && !ok
	})
}

func TestSuggestSessionsOfRootFirst(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo, other := newRepo(t), newRepo(t)
	p, err := f.h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo, other})
	require.NoError(t, err)
	f.subscribe(t, p.ID)
	f.newSession(t, p.ID)
	var there struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, p.ID, "agents.new", map[string]any{"worktree": other}, &there))
	f.h.WaitActivities(t, p.ID, "agents", wait, func(l []contract.Activity) bool {
		a, _ := testutil.FindActivity(l, "agents:session/"+there.Session)
		return a.Root == other
	})

	var got map[string][]string
	require.NoError(t, f.h.Client(t).Call(t.Context(), "activities.suggest", map[string]any{"workspace": p.ID, "root": other}, &got))

	assert.Equal(t, []string{"agents:session/" + there.Session}, got["suggested"])
}
