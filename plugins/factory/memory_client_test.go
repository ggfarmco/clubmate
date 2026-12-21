package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
)

var oldNotes = []Note{
	{ID: "fn_a", Text: "run the linter", Source: "you", At: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)},
	{ID: "fn_b", Text: "use the store", Source: "retro #1", Run: "fs_1", At: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), New: true, Prev: "old text", PrevSource: "you"},
}

func (e *pullEnv) seedStoredNotes(agent string, notes []Note) {
	e.t.Helper()
	e.a.stopWork()
	e.kv.mu.Lock()
	defer e.kv.mu.Unlock()
	var stored map[string]any
	require.NoError(e.t, json.Unmarshal(e.kv.data[agentKey(testWS, agent)], &stored))
	stored["memory"] = notes
	delete(stored, "memoryMigrated")
	raw, err := json.Marshal(stored)
	require.NoError(e.t, err)
	e.kv.data[agentKey(testWS, agent)] = raw
}

func (e *pullEnv) migrations() int {
	n := 0
	for _, call := range e.host.sentTo(cmdid.MemoryApply) {
		if op, _ := call.Args.(map[string]any)["opId"].(string); strings.HasPrefix(op, migratePrefix) {
			n++
		}
	}
	return n
}

func (e *pullEnv) waitMoved(agent string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		ag, _ := e.a.store.agent(testWS, agent)
		return ag.NotesMoved
	}, waitFor)
}

func TestNotesMigrateOnceAtStart(t *testing.T) {
	e := newPullEnv(t)
	dev := e.developer("Dev")
	e.seedStoredNotes(dev.ID, oldNotes)

	e.a = e.start()
	e.waitMoved(dev.ID)
	assert.Equal(t, oldNotes, e.memory(dev.ID))

	args := memoryNoteArgs{Agent: dev.ID, Note: "fn_a", Remove: true}
	_, err := memoryNoteCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	e.restart()
	e.restart()
	assert.Equal(t, oldNotes[1:], e.memory(dev.ID))
	assert.Equal(t, 1, e.migrations())
}

func TestMigrationWaitsForMemoryPlugin(t *testing.T) {
	e := newPullEnv(t)
	dev := e.developer("Dev")
	e.seedStoredNotes(dev.ID, oldNotes)
	e.host.setMemoryDown(true)

	e.a = e.start()
	args := memoryNoteArgs{Agent: dev.ID, Text: "one more"}
	_, err := memoryNoteCommand(e.a, t.Context(), userCmd(args), args)
	require.ErrorIs(t, err, errMemoryNotReady)
	view, err := agentsCommand(e.a, t.Context(), agentCmd(nil))
	require.NoError(t, err)
	assert.Equal(t, oldNotes, view.([]agentView)[0].Memory)

	e.host.setMemoryDown(false)
	e.a.memoryReady()
	e.waitMoved(dev.ID)
	assert.Equal(t, oldNotes, e.memory(dev.ID))
}

func TestStepPromptWithoutMemoryPlugin(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	two := 2
	dev := e.agent(agentWriteArgs{Name: "Dev", Roles: []string{"Developer"}, CardsAtOnce: &two})
	e.addNote(dev.ID, "run the linter")
	e.card(b, "dev", "With memory", time.Now())
	e.a.poke(testWS)
	assert.Contains(t, e.starts(1)[0].Prompt, "## Your memory\n- run the linter")

	e.host.setMemoryDown(true)
	c := e.card(b, "dev", "Without memory", time.Now())
	e.a.poke(testWS)
	e.started(c.ID)
	last := e.fx.Started()[len(e.fx.Started())-1]
	assert.Equal(t, c.ID, last.Card)
	assert.NotContains(t, last.Prompt, "## Your memory")
}

func TestRetroApplyRetryAfterCrashAppliesOnce(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	c := e.card(b, "done", "Pick a store", time.Now())
	stale := e.addNote(dev.ID, "stale fact")
	run := e.startRetro(dev, c)
	args := retroApplyArgs{Agent: dev.ID, Card: c.ID, Add: []string{"new fact"}, Remove: []string{stale.ID}}

	e.kv.mu.Lock()
	e.kv.failPrefix = retroKey(testWS, "")
	e.kv.mu.Unlock()
	_, err := e.applyRetro(run, args)
	require.ErrorContains(t, err, "storage is down")
	e.kv.mu.Lock()
	e.kv.failPrefix = ""
	e.kv.mu.Unlock()

	reply, err := e.applyRetro(run, args)
	require.NoError(t, err)
	assert.Equal(t, 2, reply.Changed)
	notes := e.memory(dev.ID)
	require.Len(t, notes, 1)
	assert.Equal(t, "new fact", notes[0].Text)
	assert.Equal(t, "removed: stale fact", e.lastEntry(c.ID).Why)
}

func TestMemoryErrorTellsRefusalsFromOutages(t *testing.T) {
	assert.ErrorIs(t, memoryError(errors.New(`unknown command: "memory.notes"`)), errMemoryNotReady)
	assert.NotErrorIs(t, memoryError(errors.New("invalid_params: at most 600 ops")), errMemoryNotReady)
}

func TestNoteChangeDoesNotWaitForeverForAnother(t *testing.T) {
	c := newNoteCache()
	unlock, err := c.lockWrites(t.Context())
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	_, err = c.lockWrites(ctx)
	require.ErrorIs(t, err, errMemoryNotReady)
	unlock()
	_, err = c.lockWrites(t.Context())
	require.NoError(t, err)
}
