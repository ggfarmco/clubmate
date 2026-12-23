package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

const twoSessionsManifest = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true},{"id":"agents.plugin-ask","title":"Ask","hidden":true},{"id":"agents.plugin-ask-withdraw","title":"Forget","hidden":true},{"id":"agents.prompt","title":"Prompt","hidden":true}]},"echoResults":{"agents.sessions":[{"id":"agt_7","title":"First writer","status":"running"},{"id":"agt_8","title":"Second writer","status":"running"}],"agents.plugin-ask":{"state":"answered","answer":"yes","session":"agt_7"},"agents.plugin-ask-withdraw":null,"agents.prompt":null}}`

type editedBoard struct {
	boardView

	Edit       int          `json:"edit"`
	Pending    *editedBoard `json:"pending"`
	Automation struct {
		PerDay int `json:"perDay"`
	} `json:"automation"`
}

func (e env) board(id string) editedBoard {
	var b editedBoard
	require.NoError(e.t, e.agent("agt_7", "factory.board", map[string]any{"board": id}, &b))
	return b
}

func (e env) restartFactory() {
	starts := len(testutil.WaitEvents(e.t, e.h.Bus, "factory.ready", func([]bus.Event) bool { return true }))
	require.NoError(e.t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(e.t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > starts })
}

func TestASecondWriteOnAnOldEditChangesNothing(t *testing.T) {
	e := newEnvWith(t, twoSessionsManifest)
	id := e.newBoard(e.ws, "development").ID
	for _, role := range []string{"analyst", "architect", "developer", "qa", "security"} {
		require.NoError(t, e.call("", e.ws, "factory.fill", "", false, map[string]any{"board": id, "role": role, "filler": "user:local"}, nil))
	}
	write := func(session string, edit, perDay int) error {
		return e.agent(session, "factory.board-write", map[string]any{"board": id, "edit": edit, "perDay": perDay}, nil)
	}
	refused := func(edit, now int) {
		before := e.board(id)
		err := write("agt_8", edit, 99)
		require.ErrorContains(t, err, "changed since edit")
		assert.ErrorContains(t, err, "First writer")
		assert.ErrorContains(t, err, "agt_7")
		assert.Equal(t, now, before.Edit)
		assert.Equal(t, before, e.board(id))
	}

	require.ErrorContains(t, e.agent("agt_7", "factory.board-write", map[string]any{"board": id, "perDay": 5}, nil), "give edit")
	draft := e.board(id).Edit
	require.NoError(t, write("agt_7", draft, 5))
	refused(draft, draft+1)

	require.NoError(t, e.call("", e.ws, "factory.board-on", "", false, map[string]any{"board": id}, nil))
	live := e.board(id).Edit
	require.NoError(t, write("agt_7", live, 6))
	e.restartFactory()
	refused(live, live+1)
	require.Equal(t, 6, e.board(id).Pending.Automation.PerDay)
	require.Equal(t, 5, e.board(id).Automation.PerDay)

	switchOn := func(then func()) {
		var asked struct {
			Status string `json:"status"`
		}
		require.NoError(t, e.agent("agt_7", "factory.board-on", map[string]any{"board": id, "edit": e.board(id).Edit}, &asked))
		require.Equal(t, "pending", asked.Status)
		then()
		e.restartFactory()
		testutil.Eventually(t, func() bool {
			open, err := e.h.KV.List(t.Context(), "factory", "boardask/")
			return err == nil && len(open) == 0
		}, 10*time.Second)
	}
	switchOn(func() { require.NoError(t, write("agt_7", live+1, 7)) })
	require.Equal(t, 5, e.board(id).Automation.PerDay)
	switchOn(func() {})
	require.Equal(t, 7, e.board(id).Automation.PerDay)
}
