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
	"clubmate/plugins/factory/internal/dayretro"
)

func TestADoneCardStartsNoRetroAndTheUserStartsOneByHand(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	byHand := e.card(b, "qa", "Moved by hand", time.Now())
	byStep := e.card(b, "merge", "Moved by a step", time.Now())

	args := moveArgs{Card: byHand.ID, Step: "done"}
	_, err := moveCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	_, _, err = e.a.advance(t.Context(), testWS, byStep.ID, "done", userLocal, "")
	require.NoError(t, err)
	assert.Empty(t, e.a.store.retroList(testWS))

	start := e.teamRetro(byHand)
	assert.Equal(t, []string{byHand.ID, "retro"}, []string{start.Card, start.Step})
	var stale Retro
	testutil.Eventually(t, func() bool { stale, _ = e.a.store.retro(testWS, start.Run); return stale.Started }, waitFor)
	stale.Started = false
	require.NoError(t, e.a.startRetroRun(withAction(t.Context()), testWS, stale))
	assert.Len(t, e.fx.Started(), 1)
}

func (e *pullEnv) teamRetro(c Card) StepStart {
	args := retroArgs{Card: c.ID}
	_, err := retroCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	e.a.poke(testWS)
	return e.starts(1)[0]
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
	run := e.teamRetro(c).Run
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

func TestAFullMemoryOfOneAgentDoesNotStopTheRetroOfTheOthers(t *testing.T) {
	e := newPullEnv(t)
	c := e.card(e.board(), "merge", "Shipped", time.Now())
	dev, qa := e.developer("Dev-1"), e.developer("Dev-2")
	at := time.Now().Add(-48 * time.Hour)
	full := func(source string, chars int) []Note {
		var out []Note
		for i := range maxMemory {
			at = at.Add(time.Second)
			out = append(out, Note{ID: fmt.Sprintf("fn_%s%d", source[:3], i), Text: fmt.Sprintf("%03d%s", i, strings.Repeat("x", chars)), Source: source, At: at})
		}
		return out
	}
	theirs := full(sourceUser, 1)
	own := full(sourceSelf, 497)
	own[0].Source = sourceUser
	e.host.mu.Lock()
	e.host.memNotes, e.host.memOps = map[string][]Note{dev.ID: theirs, qa.ID: own}, map[string]applyReply{}
	e.host.mu.Unlock()
	require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
	_, err := e.a.record(t.Context(), testWS, c, []Entry{{Kind: entryPost, By: agentAddress(qa.ID), Text: "built"}})
	require.NoError(t, err)
	_, _, err = e.a.advance(t.Context(), testWS, c.ID, "done", userLocal, "")
	require.NoError(t, err)
	start := e.teamRetro(c)
	assert.Contains(t, start.Prompt, own[1].ID)
	assert.NotContains(t, start.Prompt, theirs[0].ID)

	err = e.a.store.addRetro(t.Context(), testWS, Retro{Run: "fs_own", Card: c.ID, Agent: qa.ID, Started: true})
	require.NoError(t, err)
	e.a.runOf = func(context.Context, string, string) (string, bool) { return "fs_own", true }
	mine := memoryNoteArgs{Agent: qa.ID, Text: "written while the retro ran"}
	_, err = memoryNoteCommand(e.a, t.Context(), agentCmd(mine), mine)
	require.NoError(t, err)
	e.a.runOf = func(context.Context, string, string) (string, bool) { return start.Run, true }

	args := retroApplyArgs{Card: c.ID, Team: true, Add: []string{dev.ID + "|no room", qa.ID + "|a lesson"}, Change: []string{own[2].ID + "|now a lesson"}}
	out, err := retroApplyCommand(e.a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	assert.Equal(t, []string{"Dev-1: no room"}, out.(retroApplyReply).Refused)
	assert.Equal(t, theirs, e.host.memNotes[dev.ID])
	var left []string
	for _, n := range e.host.memNotes[qa.ID] {
		left = append(left, n.Text)
	}
	assert.Subset(t, left, []string{own[0].Text, "now a lesson", "a lesson", mine.Text, own[maxMemory-1].Text})
	assert.NotContains(t, left, own[10].Text)
	assert.Less(t, len(left), 30)
}

func TestUndoAndMarkReadTakeEveryCopyOfADailyLesson(t *testing.T) {
	e := newPullEnv(t)
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	at := time.Now()
	notes := func(agent string) []Note {
		var out []Note
		for _, id := range []string{"undone", "read", "own"} {
			out = append(out, Note{ID: "fn_" + id + agent, Text: id, Source: "retro 24 Dec", At: at, New: true})
		}
		return out
	}
	e.host.mu.Lock()
	e.host.memNotes, e.host.memOps = map[string][]Note{one.ID: notes("1"), two.ID: notes("2")}, map[string]applyReply{}
	e.host.mu.Unlock()
	lesson := func(key string) dayretro.Lesson {
		return dayretro.Lesson{Key: key, Role: "dev", Text: key, Notes: map[string]string{one.ID: "fn_" + key + "1", two.ID: "fn_" + key + "2"}}
	}
	require.NoError(t, e.kv.StorageSet(t.Context(), "day/"+testWS+"/fd_1", dayretro.Day{ID: "fd_1", At: at, Stage: dayretro.StageDone, Lessons: []dayretro.Lesson{lesson("undone"), lesson("read")}}))
	e.a.stopWork()
	e.a = e.start()

	undo := retroUndoArgs{Agent: one.ID, Note: "fn_undone1"}
	_, err := retroUndoCommand(e.a, t.Context(), userCmd(undo), undo)
	require.NoError(t, err)
	for _, note := range []string{"fn_read1", "fn_own1"} {
		read := retroAcceptArgs{Agent: one.ID, Note: note}
		_, err = retroAcceptCommand(e.a, t.Context(), userCmd(read), read)
		require.NoError(t, err)
	}

	e.host.mu.Lock()
	defer e.host.mu.Unlock()
	fresh := func(agent string) map[string]bool {
		out := map[string]bool{}
		for _, n := range e.host.memNotes[agent] {
			out[n.Text] = n.New
		}
		return out
	}
	assert.Equal(t, map[string]bool{"read": false, "own": false}, fresh(one.ID))
	assert.Equal(t, map[string]bool{"read": false, "own": true}, fresh(two.ID))
}
