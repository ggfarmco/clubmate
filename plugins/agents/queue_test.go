package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type storeThatFails struct {
	memStore
}

func (storeThatFails) StorageSet(context.Context, string, any) error {
	return errors.New("core going down")
}

func TestQueuedPromptSentAfterAFailedSaveIsNotRestored(t *testing.T) {
	t.Parallel()
	dir, kv := t.TempDir(), memStore{}
	rec := record{ID: "agt_1", Workspace: "ws_1"}
	s := newSession(rec, newEventLog(logPath(dir, rec.ID)), false, func(string, bool) {})
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: "follow up"})
	s.mu.Unlock()
	(&notifier{kv: kv, dir: dir}).persist(t.Context(), s)

	s.mu.Lock()
	_, ok := s.dequeueLocked()
	s.mu.Unlock()
	require.True(t, ok)
	(&notifier{kv: storeThatFails{kv}, dir: dir}).persist(t.Context(), s)
	s.mu.Lock()
	s.recordSentLocked(promptPayload{})
	s.mu.Unlock()

	var stored record
	found, err := kv.StorageGet(t.Context(), sessionStorageKey(rec), &stored)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, stored.Queue, 1)
	queue, unsent := restoredQueue(dir, rec.ID, stored.Queue)
	assert.Empty(t, queue)
	assert.False(t, unsent)
}

func TestGateMessageSentBeforeACrashIsNotQueuedAgain(t *testing.T) {
	t.Parallel()
	dir, kv := t.TempDir(), memStore{}
	msg := gateMessage{Call: "c1", Tail: "again"}
	rec := record{ID: "agt_1", Workspace: "ws_1", Calls: []*callHold{{Hold: &heldTurn{Gate: "g", Last: gateChanges}, Sent: "c1", Message: &msg}}}
	s := newSession(rec, newEventLog(logPath(dir, rec.ID)), false, func(string, bool) {})
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: msg.text(), Queued: true, Gate: true, Message: &msg})
	_, ok := s.dequeueLocked()
	s.mu.Unlock()
	require.True(t, ok)
	(&notifier{kv: kv, dir: dir}).persist(t.Context(), s)
	s.mu.Lock()
	s.recordSentLocked(promptPayload{})
	s.mu.Unlock()
	(&notifier{kv: storeThatFails{kv}, dir: dir}).persist(t.Context(), s)

	var stored record
	found, err := kv.StorageGet(t.Context(), sessionStorageKey(rec), &stored)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, stored.Queue, 1)
	booted := newSession(stored, newEventLog(logPath(dir, rec.ID)), false, func(string, bool) {})
	before := slices.Clone(stored.Queue)
	queue, _ := restoredQueue(dir, rec.ID, stored.Queue)
	booted.restoreQueue(queue)

	booted.settleDelivered(before, queue)
	(&app{}).tellFindings(booted, false)

	assert.Empty(t, queuedCalls(booted))
	assert.True(t, booted.snapshot().Calls[0].Told)
	assert.Empty(t, booted.snapshot().Calls[0].Sent)
}

func TestQueuedMessageTakenByWaitIsNotRestoredBeforeTheSave(t *testing.T) {
	t.Parallel()
	dir, kv := t.TempDir(), memStore{}
	rec := record{ID: "agt_1", Workspace: "ws_1"}
	s := newSession(rec, newEventLog(logPath(dir, rec.ID)), false, func(string, bool) {})
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: "stop", User: true})
	s.mu.Unlock()
	(&notifier{kv: kv, dir: dir}).persist(t.Context(), s)

	msg := s.takeUserPrompts()

	require.NotNil(t, msg)
	assert.Equal(t, "stop", msg.Text)
	var stored record
	found, err := kv.StorageGet(t.Context(), sessionStorageKey(rec), &stored)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, stored.Queue, 1)
	booted := newSession(stored, newEventLog(logPath(dir, rec.ID)), false, func(string, bool) {})
	before := slices.Clone(stored.Queue)
	queue, unsent := restoredQueue(dir, rec.ID, stored.Queue)
	booted.restoreQueue(queue)
	booted.settleDelivered(before, queue)

	assert.False(t, unsent)
	assert.Empty(t, booted.queued())
}

func TestWaitLeavesAPromptHeldBehindAskDocAnswers(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Workspace: "ws_1"}
	s := newSession(rec, newEventLog(logPath(t.TempDir(), rec.ID)), false, func(string, bool) {})
	s.mu.Lock()
	s.enqueueLocked(promptArgs{Text: "and tag 0.9.4", User: true, Queued: true, AskHold: "ask-1"})
	s.enqueueLocked(promptArgs{Text: "stop", User: true})
	s.mu.Unlock()

	msg := s.takeUserPrompts()

	require.NotNil(t, msg)
	assert.Equal(t, "stop", msg.Text)
	queued := s.queued()
	require.Len(t, queued, 1)
	assert.Equal(t, "and tag 0.9.4", queued[0].Text)
}

func TestAWaitDoesNotTakeAClubmateNoticeAsTheUsersMessage(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Workspace: "ws_1"}
	s := newSession(rec, newEventLog(logPath(t.TempDir(), rec.ID)), false, func(string, bool) {})
	s.enqueueLocked(promptArgs{Text: "not delivered", Notice: true})

	assert.Nil(t, s.takeUserPrompts())
	assert.Len(t, s.queued(), 1)
}
