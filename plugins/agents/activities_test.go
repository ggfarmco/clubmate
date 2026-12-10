package main_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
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

func TestActivityMarksASessionThatWaitsOnAnAskPage(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	asks := func(want bool) func([]contract.Activity) bool {
		return func(l []contract.Activity) bool {
			a, ok := testutil.FindActivity(l, "agents:session/"+session)
			return ok && a.Ask == want
		}
	}
	f.h.WaitActivities(t, workspace, "agents", wait, asks(false))

	_, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	f.h.WaitActivities(t, workspace, "agents", wait, asks(true))
}

func TestGraphAndGatePagesFollowChanges(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	graph := func(title string) {
		writeGraph(t, repo, "mine", `{"title":"`+title+`","nodes":[{"id":"a","prompt":"p","start":true}]}`)
	}
	pages := func(title string, gate string, gated bool) func([]contract.Activity) bool {
		return func(l []contract.Activity) bool {
			g, _ := testutil.FindActivity(l, "agents:page/graph:mine")
			_, ok := testutil.FindActivity(l, "agents:page/gate:"+gate)
			return g.Title == title && ok == gated
		}
	}
	graph("One")
	var added gateListed
	require.NoError(t, f.run(t, workspace, "agents.gate-add", map[string]any{"repo": repo}, &added))
	f.h.WaitActivities(t, workspace, "agents", wait, pages("One", added.ID, true))

	graph("Renamed")
	require.NoError(t, f.run(t, workspace, "agents.gate-delete", map[string]any{"id": added.ID}, nil))

	f.h.WaitActivities(t, workspace, "agents", wait, pages("Renamed", added.ID, false))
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

func TestHandoffKeepsTheOldSessionListedUntilItsSuccessor(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"closeSleep": 500})
	workspace := f.workspace(t, newRepo(t))
	old := f.newSession(t, workspace)
	f.prompt(t, workspace, old, "plan")
	f.waitStatus(t, workspace, old, "done")
	id := "agents:session/" + old
	f.h.WaitActivities(t, workspace, "agents", wait, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, id)
		return ok
	})

	head := f.h.Bus.Head()
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": old}, nil))

	dropped := func(events []bus.Event) (int, bool) {
		for i, e := range events {
			var l contract.Activities
			if e.Seq <= head || e.Topic != contract.TopicActivities || json.Unmarshal(e.Payload, &l) != nil || l.Workspace != workspace || l.Plugin != "agents" {
				continue
			}
			if _, ok := testutil.FindActivity(l.List, id); !ok {
				return i, true
			}
		}
		return 0, false
	}
	events := testutil.WaitEvents(t, f.h.Bus, contract.TopicActivities+",agents.successor", func(events []bus.Event) bool {
		_, ok := dropped(events)
		return ok
	})
	at, _ := dropped(events)
	assert.True(t, slices.ContainsFunc(events[:at], func(e bus.Event) bool {
		var s struct{ Workspace, Old string }
		return e.Topic == "agents.successor" && json.Unmarshal(e.Payload, &s) == nil && s.Workspace == workspace && s.Old == old
	}), "the old session left the activities before agents.successor: %v", events[:at+1])
}
