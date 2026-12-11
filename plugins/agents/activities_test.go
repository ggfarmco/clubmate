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
