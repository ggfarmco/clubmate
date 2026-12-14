package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestUserAndAgentMessagesCarryTheTimeTheyWereSent(t *testing.T) {
	t.Parallel()
	before := time.Now().UTC().Truncate(time.Second)
	f := start(t, taskReply)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "file it")
	f.waitStatus(t, workspace, session, "done")
	main := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool { return len(cardsOf(n, "message")) == 2 })

	for _, m := range cardsOf(main, "message") {
		raw, ok := m.Props["at"].(string)
		require.True(t, ok, "%s has no at", m.ID)
		at, err := time.Parse(time.RFC3339, raw)
		require.NoError(t, err)
		assert.False(t, at.Before(before), m.ID)
		assert.False(t, at.After(time.Now().UTC()), m.ID)
	}
}
