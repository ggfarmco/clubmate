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

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

type countingKV struct {
	data  map[string][]byte
	lists int
	fail  func(op, key string) bool
}

func (k *countingKV) StorageList(_ context.Context, prefix string) ([]string, error) {
	if strings.HasPrefix(prefix, "task/") {
		k.lists++
	}
	var keys []string
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (k *countingKV) StorageGet(_ context.Context, key string, out any) (bool, error) {
	raw, ok := k.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (k *countingKV) StorageSet(_ context.Context, key string, v any) error {
	if k.fail != nil && k.fail("set", key) {
		return errors.New("disk full")
	}
	raw, err := json.Marshal(v)
	k.data[key] = raw
	return err
}

func (k *countingKV) StorageDelete(_ context.Context, key string) error {
	if k.fail != nil && k.fail("delete", key) {
		return errors.New("disk full")
	}
	delete(k.data, key)
	return nil
}

func (k *countingKV) StorageDeletePrefix(_ context.Context, prefix string) error {
	for key := range k.data {
		if strings.HasPrefix(key, prefix) {
			delete(k.data, key)
		}
	}
	return nil
}

func TestTheTaskListIsReadFromStorageOnceAndFollowsWrites(t *testing.T) {
	kv := &countingKV{data: map[string][]byte{}}
	s := &store{h: kv}
	a, _, err := s.add(t.Context(), "ws", Task{Title: "a"})
	require.NoError(t, err)
	_, err = s.snapshot(t.Context(), "ws")
	require.NoError(t, err)
	b, _, err := s.add(t.Context(), "ws", Task{Title: "b", Links: []Link{{Kind: linkBlocks, Task: a.ID}}})
	require.NoError(t, err)
	_, _, err = s.mutate(t.Context(), "ws", a.ID, "", func(t *Task) error {
		t.Title = "a2"
		return nil
	})
	require.NoError(t, err)
	tasks, err := s.list(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, []any{"a2", []Link{{Kind: linkBlockedBy, Task: b.ID}}, "b"}, []any{tasks[0].Title, tasks[0].Links, tasks[1].Title})
	require.NoError(t, s.remove(t.Context(), "ws", b.ID))
	tasks, err = s.list(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, []any{1, 1, 0}, []any{kv.lists, len(tasks), len(tasks[0].Links)})

	kv.fail = func(op, key string) bool { return op == "set" && strings.HasPrefix(key, "task/") }
	_, _, err = s.mutate(t.Context(), "ws", a.ID, "", func(t *Task) error {
		t.Title = "lost"
		return nil
	})
	require.Error(t, err)
	tasks, err = s.list(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, []any{2, "a2"}, []any{kv.lists, tasks[0].Title})
}

func TestSinceReadsStorageOnceUntilAWrite(t *testing.T) {
	kv := &countingKV{data: map[string][]byte{}}
	s := &store{h: kv}
	a, _, err := s.add(t.Context(), "ws", Task{Title: "a"})
	require.NoError(t, err)
	first, err := s.since(t.Context(), "ws", "")
	require.NoError(t, err)
	_, err = s.since(t.Context(), "ws", first.Cursor)
	require.NoError(t, err)
	assert.Equal(t, 1, kv.lists)

	_, _, err = s.mutate(t.Context(), "ws", a.ID, "", func(t *Task) error {
		t.Title = "b"
		return nil
	})
	require.NoError(t, err)

	got, err := s.since(t.Context(), "ws", first.Cursor)
	require.NoError(t, err)
	require.Len(t, got.Tasks, 1)
	assert.Equal(t, []any{1, "b"}, []any{kv.lists, got.Tasks[0].Title})
}

func TestListSinceKeepsCachedOwners(t *testing.T) {
	s := &store{h: &countingKV{data: map[string][]byte{}}}
	b := &backlog{boards: map[string]*boardState{}, store: s}
	_, _, err := s.add(t.Context(), "ws", Task{Title: "a", Description: "d"})
	require.NoError(t, err)
	_, err = s.snapshot(t.Context(), "ws")
	require.NoError(t, err)
	since := ""
	_, err = b.listCmd(t.Context(), pluginsdk.CommandRun{WorkspaceID: "ws"}, commandArgs{Since: &since, Slim: true})
	require.NoError(t, err)

	tasks, err := s.snapshot(t.Context(), "ws")
	require.NoError(t, err)
	assert.Equal(t, []any{1, "d"}, []any{len(tasks[0].Owners), tasks[0].Description})
}

func TestSyncLinksBumpsLinkedTask(t *testing.T) {
	s := &store{h: &countingKV{data: map[string][]byte{}}}
	b, _, err := s.add(t.Context(), "ws", Task{Title: "b"})
	require.NoError(t, err)
	_, _, err = s.add(t.Context(), "ws", Task{Title: "c"})
	require.NoError(t, err)
	a, _, err := s.add(t.Context(), "ws", Task{Title: "a", Links: []Link{{Kind: linkBlocks, Task: b.ID}}})
	require.NoError(t, err)
	before, err := s.since(t.Context(), "ws", "")
	require.NoError(t, err)

	require.NoError(t, s.remove(t.Context(), "ws", a.ID))

	got, err := s.since(t.Context(), "ws", before.Cursor)
	require.NoError(t, err)
	require.Len(t, got.Tasks, 1)
	assert.Equal(t, []any{true, b.ID, 0, []int{a.ID}}, []any{got.Delta, got.Tasks[0].ID, len(got.Tasks[0].Links), got.Removed})
	_, _, err = s.mutate(t.Context(), "ws", a.ID, before.Cursor, func(*Task) error { return nil })
	assert.Equal(t, contract.ReasonStale, pluginsdk.ReasonOf(err))
}

func TestFailedRemoveLeavesNoTombstone(t *testing.T) {
	kv := &countingKV{data: map[string][]byte{}}
	s := &store{h: kv}
	a, _, err := s.add(t.Context(), "ws", Task{Title: "a"})
	require.NoError(t, err)
	before, err := s.since(t.Context(), "ws", "")
	require.NoError(t, err)
	kv.fail = func(op, key string) bool { return op == "delete" && strings.HasPrefix(key, "task/") }

	require.Error(t, s.remove(t.Context(), "ws", a.ID))

	got, err := s.since(t.Context(), "ws", before.Cursor)
	require.NoError(t, err)
	assert.Empty(t, got.Removed)
}

func TestTrackerSaveFailureKeepsTheWrite(t *testing.T) {
	kv := &countingKV{data: map[string][]byte{}}
	s := &store{h: kv}
	a, _, err := s.add(t.Context(), "ws", Task{Title: "a"})
	require.NoError(t, err)
	before, err := s.since(t.Context(), "ws", "")
	require.NoError(t, err)
	kv.fail = func(op, key string) bool { return op == "set" && strings.HasPrefix(key, "delta/") }

	_, _, err = s.mutate(t.Context(), "ws", a.ID, "", func(t *Task) error {
		t.Title = "b"
		return nil
	})
	require.NoError(t, err)

	got, err := s.since(t.Context(), "ws", before.Cursor)
	require.NoError(t, err)
	assert.Equal(t, []any{false, "b"}, []any{got.Delta, got.Tasks[0].Title})
}

func TestATaskThatIsStartingCannotBeClaimed(t *testing.T) {
	s := &store{h: &countingKV{data: map[string][]byte{}}}
	b := &backlog{boards: map[string]*boardState{}, store: s, live: &sessions{}}
	tk, _, err := s.add(t.Context(), "ws", Task{Title: "a", Status: statusTodo})
	require.NoError(t, err)
	_, release, err := s.reserve(t.Context(), "ws", tk.ID, "", func(*Task) error { return nil })
	require.NoError(t, err)
	defer release()

	_, err = b.claimCmd(t.Context(), pluginsdk.CommandRun{WorkspaceID: "ws", Agent: true}, commandArgs{ID: tk.ID, Owner: "codex-1"})

	assert.ErrorContains(t, err, "already getting an agent or a card")
}

type returningKV struct {
	*countingKV
	afterEnds func()
}

func (k *returningKV) StorageList(ctx context.Context, prefix string) ([]string, error) {
	keys, err := k.countingKV.StorageList(ctx, prefix)
	if back := k.afterEnds; back != nil && strings.HasPrefix(prefix, "end/") {
		k.afterEnds = nil
		back()
	}
	return keys, err
}

func TestATaskReturnedDuringASyncStaysReturned(t *testing.T) {
	kv := &returningKV{countingKV: &countingKV{data: map[string][]byte{}}}
	b := newBacklog()
	b.store.h = kv
	card := backlogapi.Card{Board: "fb_1", Card: "fc_1", Number: 3}
	tk := Task{Title: "work", Status: statusIdea}
	tk.toBoard(boardCardOf(card, time.Now().Add(-time.Minute)))
	tk, _, err := b.store.add(t.Context(), "ws", tk)
	require.NoError(t, err)
	card.Task = tk.ID
	kv.afterEnds = func() {
		_, _, err := b.store.mutate(t.Context(), "ws", tk.ID, "", func(t *Task) error {
			t.leaveBoard(t.home(), whyReturned)
			return b.store.setEnd(context.Background(), "ws", backlogapi.End{Card: card.Card, Why: backlogapi.WhyReturned, At: time.Now()})
		})
		require.NoError(t, err)
	}

	_, _, err = b.applySync(t.Context(), "ws", backlogapi.SyncArgs{AsOf: time.Now(), Cards: []backlogapi.Card{card}})

	require.NoError(t, err)
	got, err := b.store.get(t.Context(), "ws", tk.ID)
	require.NoError(t, err)
	assert.Nil(t, got.Board)
	assert.Equal(t, statusIdea, got.Status)
}
