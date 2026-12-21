package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func (e *pullEnv) addNote(agent, text string) Note {
	args := memoryNoteArgs{Agent: agent, Text: text}
	out, err := memoryNoteCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	return out.(memoryReply).Note
}

func (e *pullEnv) startRetro(agent Agent, card Card) string {
	args := retroArgs{Agent: agent.ID, Card: card.ID}
	out, err := retroCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	run := out.(retroReply).Run
	testutil.Eventually(e.t, func() bool {
		rec, _ := e.a.store.retro(testWS, run)
		return rec.Started
	}, waitFor)
	return run
}

func (e *pullEnv) applyRetro(run string, args retroApplyArgs) (retroApplyReply, error) {
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	out, err := retroApplyCommand(e.a, e.t.Context(), cmd, args)
	if err != nil {
		return retroApplyReply{}, err
	}
	return out.(retroApplyReply), nil
}

func (e *pullEnv) memory(agent string) []Note {
	notes, err := e.a.notesOf(e.t.Context(), testWS, agent)
	require.NoError(e.t, err)
	return notes
}

func TestDoneRunsOneRetroPerAgentAndOneForTheTeam(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	qa := e.agent(agentWriteArgs{Name: "QA", Roles: []string{"QA"}})
	e.agent(agentWriteArgs{Name: "Idle", Roles: []string{"Security"}})
	c := e.card(b, "done", "Ship it", time.Now())
	unlock := e.a.store.lock(testWS)
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: agentAddress(dev.ID)}))
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_qa", Step: "qa", Agent: agentAddress(qa.ID)}))
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_an", Step: "analyst", Agent: "model:codex/gpt-5.5"}))
	unlock()

	require.NoError(t, e.a.startRetros(t.Context(), testWS, c))
	require.NoError(t, e.a.startRetros(t.Context(), testWS, c))

	starts := e.starts(3)
	var owners []string
	for _, rec := range e.a.store.retroList(testWS) {
		owners = append(owners, rec.Agent)
	}
	assert.ElementsMatch(t, []string{dev.ID, qa.ID, ""}, owners)
	for _, s := range starts {
		assert.Equal(t, StepStart{Workspace: testWS, Card: c.ID, Step: "retro", Kind: "review", Size: "S"}, StepStart{Workspace: s.Workspace, Card: s.Card, Step: s.Step, Kind: s.Kind, Size: s.Size})
	}
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 3 }, quietTime)
}

func TestRetroLineAndNoteSourceOpenItsTranscript(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	run := e.startRetro(dev, c)
	link := Link{
		Session: "agt_" + run,
		Mac:     sdui.Action{Do: sdui.DoEvent, Action: actionRevealSession, Value: run},
		Phone:   sdui.Action{Do: sdui.DoEvent, Action: actionOpenSession, Value: run},
	}
	e.fx.Set(func(f *fakeExecutor) { f.Links[run] = link })

	_, err := e.applyRetro(run, retroApplyArgs{Agent: dev.ID, Card: c.ID, Add: []string{"run the linter first"}})
	require.NoError(t, err)

	line := e.lastEntry(c.ID)
	assert.Equal(t, Entry{Kind: entryRetro, By: agentAddress(dev.ID), Step: "retro", Run: run}, Entry{Kind: line.Kind, By: line.By, Step: line.Step, Run: line.Run})
	note := e.memory(dev.ID)[0]
	assert.Equal(t, "retro #1", note.Source)
	assert.Equal(t, run, note.Run)
	mac, text := e.a.transcriptAction(note.Run)
	assert.Equal(t, link.Mac, mac)
	assert.Empty(t, text)
	phone, _ := e.a.transcriptActionFor(line.Run, true)
	assert.Equal(t, link.Phone, phone)

	e.fx.Set(func(f *fakeExecutor) { delete(f.Links, run) })
	gone, text := e.a.transcriptAction(note.Run)
	assert.Equal(t, sdui.Action{}, gone)
	assert.Equal(t, "transcript not available", text)
}

func TestRetroAppliesAtOnceAndUndoRestores(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	old, stale := e.addNote(dev.ID, "old fact"), e.addNote(dev.ID, "stale fact")
	run := e.startRetro(dev, c)

	reply, err := e.applyRetro(run, retroApplyArgs{
		Agent: dev.ID, Card: c.ID,
		Add:    []string{"new fact"},
		Change: []string{old.ID + "|updated fact"},
		Remove: []string{stale.ID},
	})
	require.NoError(t, err)

	assert.Equal(t, 3, reply.Changed)
	notes := e.memory(dev.ID)
	require.Len(t, notes, 2)
	assert.Equal(t, Note{ID: old.ID, Text: "updated fact", Source: "retro #1", Run: run, At: notes[0].At, Prev: "old fact", PrevSource: "you"}, notes[0])
	assert.True(t, notes[1].New)
	assert.Equal(t, "new fact", notes[1].Text)
	assert.Equal(t, "removed: stale fact", e.lastEntry(c.ID).Why)
	assert.Equal(t, "changed 3 notes · Developer 1 new", e.lastEntry(c.ID).Text)
	_, err = e.applyRetro(run, retroApplyArgs{Agent: dev.ID, Card: c.ID})
	require.ErrorIs(t, err, errRetroApplied)

	for _, id := range []string{notes[1].ID, old.ID} {
		args := retroUndoArgs{Agent: dev.ID, Note: id}
		_, err = retroUndoCommand(e.a, t.Context(), userCmd(args), args)
		require.NoError(t, err)
	}
	restored := e.memory(dev.ID)
	require.Len(t, restored, 1)
	assert.Equal(t, Note{ID: old.ID, Text: "old fact", Source: "you", At: restored[0].At}, restored[0])
}

func TestRetrosOfACardPostOneRowThatOpensTheCard(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Ship it", time.Now())
	unlock := e.a.store.lock(testWS)
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: agentAddress(dev.ID)}))
	unlock()
	require.NoError(t, e.a.startRetros(t.Context(), testWS, c))
	e.starts(2)
	var own, team string
	for _, rec := range e.a.store.retroList(testWS) {
		if rec.Team {
			team = rec.Run
			continue
		}
		own = rec.Run
	}

	_, err := e.applyRetro(own, retroApplyArgs{Card: c.ID, Add: []string{"one", "two"}})
	require.NoError(t, err)
	testutil.Never(t, func() bool { return len(e.host.posted()) > 0 }, quietTime)
	e.restart()
	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: team})

	testutil.Eventually(t, func() bool {
		rec, _ := e.a.store.retro(testWS, e.a.store.retroList(testWS)[0].Run)
		return rec.Posted
	}, waitFor)
	e.restart()
	testutil.Never(t, func() bool { return len(e.host.posted()) > 1 }, quietTime)
	assert.Equal(t, []hostPost{{Method: "notify.post", Params: map[string]any{
		"workspaceId": testWS, "title": "Factory", "kind": "info",
		"message": "Nothing to do: the agents updated 2 memory notes after card #1 Ship it",
		"open":    map[string]string{"section": "factory", "page": "card:" + c.ID},
	}}}, e.host.posted())
}

func TestMemoryNotesSurviveARestart(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	note := e.addNote(dev.ID, "first")
	args := memoryNoteArgs{Agent: dev.ID, Note: note.ID, Text: "first, edited"}
	_, err := memoryNoteCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	e.startRetro(dev, c)
	before := e.memory(dev.ID)

	e.restart()

	after := e.memory(dev.ID)
	require.Len(t, after, 1)
	assert.Equal(t, "first, edited", after[0].Text)
	assert.Equal(t, before[0].ID, after[0].ID)
	assert.True(t, before[0].At.Equal(after[0].At))
	recs := e.a.store.retroList(testWS)
	require.Len(t, recs, 1)
	assert.True(t, recs[0].Started)
	testutil.Never(t, func() bool { return len(e.fx.Started()) > 1 }, quietTime)
}

func TestMemoryAndRetroCommandsRefuseTheWrongCaller(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	other := e.agent(agentWriteArgs{Name: "QA", Roles: []string{"QA"}})
	c := e.card(b, "done", "Pick a store", time.Now())
	unlock := e.a.store.lock(testWS)
	require.NoError(t, e.a.store.setPastLocked(t.Context(), testWS, c.ID, pastRun{Run: "fs_dev", Step: "dev", Agent: agentAddress(dev.ID)}))
	unlock()
	e.fx.Set(func(f *fakeExecutor) { f.Callers["agt_dev"] = "fs_dev" })
	own := e.addNote(dev.ID, "mine")

	adds := memoryNoteArgs{Agent: dev.ID, Text: "learned: run the linter"}
	cmd := agentCmd(adds)
	cmd.Caller = "agt_dev"
	out, err := memoryNoteCommand(e.a, t.Context(), cmd, adds)
	require.NoError(t, err)
	assert.Equal(t, Note{ID: out.(memoryReply).Note.ID, Text: "learned: run the linter", Source: "own note", Run: "fs_dev", At: out.(memoryReply).Note.At}, out.(memoryReply).Note)

	for name, args := range map[string]memoryNoteArgs{
		"edit":       {Agent: dev.ID, Note: own.ID, Text: "changed"},
		"remove":     {Agent: dev.ID, Note: own.ID, Remove: true},
		"other team": {Agent: other.ID, Text: "not mine"},
	} {
		cmd := agentCmd(args)
		cmd.Caller = "agt_dev"
		_, err := memoryNoteCommand(e.a, t.Context(), cmd, args)
		require.ErrorIs(t, err, errUserOnlyMemory, name)
	}
	_, err = retroCommand(e.a, t.Context(), agentCmd(retroArgs{Card: c.ID}), retroArgs{Card: c.ID})
	require.ErrorIs(t, err, errUserOnlyRetro)
	undo := retroUndoArgs{Agent: dev.ID, Note: own.ID}
	_, err = retroUndoCommand(e.a, t.Context(), agentCmd(undo), undo)
	require.ErrorIs(t, err, errUserOnlyUndo)
	apply := retroApplyArgs{Card: c.ID, Add: []string{"x"}}
	_, err = retroApplyCommand(e.a, t.Context(), agentCmd(apply), apply)
	require.ErrorIs(t, err, errNotRetroRun)
}

func TestCardReachingDoneByHandOrByAMoveStartsItsRetros(t *testing.T) {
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
}

func TestRetroThatEndsWithoutApplyingLeavesAMarkOnTheCard(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Ship it", time.Now())
	run := e.startRetro(dev, c)

	e.fx.Push(ExecEvent{Kind: execEnded, Workspace: testWS, Card: c.ID, Run: run})

	testutil.Eventually(t, func() bool {
		entries := e.a.tl.list(testWS, c.ID, 0, 1000)
		return len(entries) > 0 && entries[len(entries)-1].Text == markRetroNoChange
	}, waitFor)
	rec, _ := e.a.store.retro(testWS, run)
	assert.True(t, rec.Done)
}
