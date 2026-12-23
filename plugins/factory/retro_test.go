package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestCardReachingDoneByHandOrByAMoveStartsItsRetro(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	byHand := e.card(b, "qa", "Moved by hand", time.Now())
	byStep := e.card(b, "merge", "Moved by a step", time.Now())

	args := moveArgs{Card: byHand.ID, Step: "done"}
	_, err := moveCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	_, _, err = e.a.advance(t.Context(), testWS, byStep.ID, "done", userLocal, "")
	require.NoError(t, err)

	starts := e.starts(2)
	assert.ElementsMatch(t, []string{byHand.ID, byStep.ID}, []string{starts[0].Card, starts[1].Card})
	assert.Equal(t, []string{"retro", "retro"}, []string{starts[0].Step, starts[1].Step})

	var stale Retro
	testutil.Eventually(t, func() bool { stale, _ = e.a.store.retro(testWS, starts[0].Run); return stale.Started }, waitFor)
	stale.Started = false
	require.NoError(t, e.a.startRetroRun(withAction(t.Context()), testWS, stale))
	assert.Len(t, e.fx.Started(), 2)
}

func TestStepPromptCarriesTheUsersNotesThenLessonsThenOwnNotes(t *testing.T) {
	e := newPullEnv(t)
	dev := e.developer("Dev-1")
	at := time.Now().Add(-48 * time.Hour)
	long := func(kind, source string, n int) []Note {
		var out []Note
		for i := range n {
			at = at.Add(time.Minute)
			name := fmt.Sprintf("%s%02d ", kind, i)
			out = append(out, Note{ID: "fn_" + name[:len(name)-1], Text: name + strings.Repeat("я", 900-len(name)), Source: source, At: at})
		}
		return out
	}
	set := func(notes ...Note) {
		e.host.mu.Lock()
		defer e.host.mu.Unlock()
		if e.host.memNotes == nil {
			e.host.memNotes, e.host.memOps = map[string][]Note{}, map[string]applyReply{}
		}
		e.host.memNotes[dev.ID] = append(e.host.memNotes[dev.ID], notes...)
	}
	names := func(texts []string) []string {
		var out []string
		for _, text := range texts {
			out = append(out, strings.Fields(text)[0])
		}
		return out
	}

	set(long("lesson", "retro #1", 2)...)
	set(long("own", sourceSelf, 13)...)
	var roomy []string
	for _, n := range e.a.promptNotes(t.Context(), testWS, dev.ID) {
		roomy = append(roomy, n.Text)
	}
	assert.Equal(t, []string{"lesson01", "lesson00", "own12", "own11", "own10", "own09", "own08", "own07", "own06", "own05", "own04", "own03", "own02"}, names(roomy))

	fix := memoryNoteArgs{Agent: dev.ID, Note: "fn_lesson00", Text: "corrected by the user"}
	_, err := memoryNoteCommand(e.a, t.Context(), userCmd(fix), fix)
	require.NoError(t, err)
	at = time.Now().Add(time.Hour)
	set(long("new", "retro #2", 14)...)
	set(long("late", sourceSelf, 2)...)
	e.card(e.board(), "dev", "Build it", time.Now())
	e.a.poke(testWS)

	_, memory, ok := strings.Cut(e.starts(1)[0].Prompt, "## Your memory\n- ")
	require.True(t, ok)
	memory, _, _ = strings.Cut(memory, "\n\n")
	carried := strings.Split(memory, "\n- ")
	assert.Equal(t, []string{"corrected", "new13", "new12", "new11", "new10", "new09", "new08", "new07", "new06", "new05", "new04", "new03", "new02", "new01"}, names(carried))
	assert.Len(t, []rune(carried[len(carried)-1]), 900)
	assert.LessOrEqual(t, len([]rune(strings.Join(carried, ""))), 12000)
}

func TestRetroCannotChangeOrRemoveTheUsersNote(t *testing.T) {
	e := newPullEnv(t)
	dev := e.developer("Dev-1")
	c := e.card(e.board(), "merge", "Shipped", time.Now())
	note := func(cmd func(any) pluginsdk.CommandRun, text string) Note {
		args := memoryNoteArgs{Agent: dev.ID, Text: text}
		out, err := memoryNoteCommand(e.a, t.Context(), cmd(args), args)
		require.NoError(t, err)
		return out.(memoryReply).Note
	}
	mine := note(userCmd, "from the user")
	_, _, err := e.a.advance(t.Context(), testWS, c.ID, "done", userLocal, "")
	require.NoError(t, err)
	run := e.starts(1)[0].Run
	e.a.runOf = func(context.Context, string, string) (string, bool) { return run, true }
	before := e.a.promptNotes(t.Context(), testWS, dev.ID)

	add := []string{dev.ID + "|a new lesson"}
	for _, args := range []retroApplyArgs{
		{Card: c.ID, Team: true, Add: add, Change: []string{mine.ID + "|other text"}},
		{Card: c.ID, Team: true, Add: add, Remove: []string{mine.ID}},
	} {
		_, err = retroApplyCommand(e.a, t.Context(), agentCmd(args), args)
		require.ErrorIs(t, err, errUserNote)
		assert.ErrorContains(t, err, mine.ID)
		assert.Equal(t, before, e.a.promptNotes(t.Context(), testWS, dev.ID))
	}

	args := retroApplyArgs{Card: c.ID, Team: true, Add: add}
	_, err = retroApplyCommand(e.a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	assert.Len(t, e.a.promptNotes(t.Context(), testWS, dev.ID), 2)
}
