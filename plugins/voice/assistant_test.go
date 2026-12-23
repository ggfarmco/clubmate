package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var testCommands = []commandDef{
	{ID: "git.worktree-remove", Plugin: "git", Agent: true, Destructive: true},
	{ID: "git.branch-switch", Plugin: "git", Destructive: true},
	{ID: "session.send", Plugin: "core", Agent: true, Destructive: true},
	{ID: "agents.answer", Plugin: "agents", Agent: true, Destructive: true},
	{ID: "backlog.list", Plugin: "backlog", Agent: true},
}

func phaseOf(t *testing.T, v *voice, uid string) string {
	st, err := v.state(testWorkspace, uid)
	require.NoError(t, err)
	return st.Phase
}

func (c *fakeClock) fire(d time.Duration) {
	c.mu.Lock()
	var due []func()
	for _, t := range c.timers {
		if t.d == d && !t.stopped {
			t.stopped = true
			due = append(due, t.f)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}
