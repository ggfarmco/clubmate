package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestParseItemsTellsTheAgentWhatToFix(t *testing.T) {
	t.Parallel()
	good := itemInput{Kind: itemDecision, Header: "Lists", Question: "How?", Quote: "q", Options: []string{"a", "b"}, Descriptions: []string{"x", "y"}}
	failing := func(edit func(*itemInput)) error {
		in := good
		edit(&in)
		_, err := parseItems([]itemInput{in})
		return err
	}

	_, err := parseItems([]itemInput{good, {Kind: itemOffer, Label: "do", Quote: "q"}})
	require.NoError(t, err)
	assert.ErrorContains(t, failing(func(in *itemInput) { in.Header = "thirteen char" }), "items[0]: header")
	assert.ErrorContains(t, failing(func(in *itemInput) { in.Options = []string{"a"}; in.Descriptions = []string{"x"} }), "2 to 4 options")
	assert.ErrorContains(t, failing(func(in *itemInput) { in.Descriptions = []string{"x"} }), "every option needs a description")
	assert.ErrorContains(t, failing(func(in *itemInput) { in.Quote = " " }), "quote is required")
	assert.ErrorContains(t, failing(func(in *itemInput) { in.Kind = "todo" }), "kind must be")
}

func TestQueueSkipsItemsTheLogNeverKept(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(`{"turn":1,"kind":"session/prompt","payload":{"prompt":[{"type":"text","text":"go"}]}}`+"\n"), 0o600))
	var saved atomic.Bool
	a := &app{registry: newRegistry()}
	a.sessions["s"] = newSession(record{ID: "s", Workspace: "w", Status: statusDone, OpenCount: 1}, newEventLog(path), false, func(kind string, save bool) {
		if kind == changeStatus && save {
			saved.Store(true)
		}
	})

	assert.Empty(t, a.openQueue("w"))
	assert.Zero(t, a.session("s").snapshot().OpenCount)
	testutil.Eventually(t, saved.Load, 10*time.Second)
}

func TestFocusAfterGoesToItsSessionWhenAnotherIsSelected(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState()}
	a.focusNext("ws", focusComposer, "agt_new")
	a.workspaceState("ws").selected = "agt_other"

	focus, sid := a.takeFocusAfter("ws")

	assert.Equal(t, focusComposer, focus)
	assert.Equal(t, "agt_new", sid)
}

func TestOnlyAMessageOfTheUserTakenByWaitAnswersAnItem(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "s", Workspace: "w"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), false, func(string, bool) {})
	s.postOpen([]openItem{{Kind: itemOffer, Label: "add a screen"}}, itemOpen)
	answered := []answeredItem{{ID: "oi-1", Answer: "yes"}}

	s.enqueueLocked(promptArgs{Text: "child is done"})
	assert.Equal(t, "child is done", s.takeUserPrompts().Text)
	require.ErrorIs(t, s.closeOpen(answered, nil), errNoMessage)

	s.enqueueLocked(promptArgs{Text: "do it", User: true})
	assert.Contains(t, s.takeUserPrompts().Text, `oi-1 "add a screen"`)
	assert.NoError(t, s.closeOpen(answered, nil))
}
