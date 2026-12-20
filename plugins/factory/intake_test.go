package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
)

func TestAutomationCardsCarryWhoBroughtThem(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, nil))

	var viaAgent cardView
	require.NoError(t, e.agent("agt_7", "factory.card-add", map[string]any{"board": b.ID, "title": "from a session"}, &viaAgent))
	assert.Equal(t, "session:agt_7", viaAgent.BroughtBy)
	assert.Equal(t, "Orchestrator: nightly ideas", viaAgent.From)
	assert.Equal(t, "queued", viaAgent.State)
	assert.Equal(t, "analyst", viaAgent.Step)

	var viaCron cardView
	require.NoError(t, e.call("cron", e.ws, "factory.card-add", "", false, map[string]any{"board": b.ID, "title": "nightly", "cronJob": "j1", "from": "Nightly ideas"}, &viaCron))
	assert.Equal(t, "cron:j1", viaCron.BroughtBy)
	assert.Equal(t, "Nightly ideas", viaCron.From)

	var viaTrigger cardView
	require.NoError(t, e.call("triggers", e.ws, "factory.card-add", "", false, map[string]any{"board": b.ID, "title": "on event", "trigger": "t1"}, &viaTrigger))
	assert.Equal(t, "trigger:t1", viaTrigger.BroughtBy)

	mine := e.addCard(e.ws, b.ID, "mine")
	assert.Equal(t, "user:local", mine.BroughtBy)
	assert.Empty(t, mine.From)

	assert.Error(t, e.agent("agt_7", "factory.card-add", map[string]any{"board": b.ID, "title": "forged", "cronJob": "j1"}, nil))
	assert.Error(t, e.call("cron", e.ws, "factory.card-add", "", false, map[string]any{"board": b.ID, "title": "no job"}, nil))
	assert.Error(t, e.call("cron", e.ws, "factory.card-add", "", false, map[string]any{"board": b.ID, "title": "wrong origin", "trigger": "t1"}, nil))
}

func TestAutomationGuardRefusesOffAndOverTheDailyCap(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	require.NoError(t, e.user("factory.automation", map[string]any{"board": b.ID, "perDay": 2}, nil))

	add := func(title string) error {
		return e.agent("agt_7", "factory.card-add", map[string]any{"board": b.ID, "title": title}, nil)
	}
	require.NoError(t, add("one"))
	require.NoError(t, add("two"))
	assert.ErrorContains(t, add("three"), "this board took its 2 automation cards today")
	e.addCard(e.ws, b.ID, "a user card is not counted")

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })
	assert.ErrorContains(t, add("after a restart"), "this board took its 2 automation cards today")

	require.NoError(t, e.user("factory.automation", map[string]any{"board": b.ID, "on": false}, nil))
	assert.ErrorContains(t, add("off"), "this board does not accept cards from automation")

	var cards []cardView
	require.NoError(t, e.agent("agt_7", "factory.cards", map[string]any{"board": b.ID}, &cards))
	assert.Len(t, cards, 3)
}

func TestBoardCommandsOfTheUserRefuseAPlugin(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	assert.ErrorContains(t, e.call("triggers", e.ws, "factory.automation", "", false, map[string]any{"board": b.ID, "on": false}, nil), "only the user")
	assert.ErrorContains(t, e.call("triggers", e.ws, "factory.board-new", "", false, map[string]any{"template": "blank"}, nil), "only the user")
}
