package main

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/gitrepo"
)

type slowStorage struct {
	mu     sync.Mutex
	gate   chan struct{}
	began  chan struct{}
	writes []string
	values map[string]string
}

func (s *slowStorage) StorageGet(_ context.Context, key string, out any) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal([]byte(v), out)
}

func (s *slowStorage) StorageSet(_ context.Context, key string, v any) error {
	select {
	case s.began <- struct{}{}:
	default:
	}
	<-s.gate
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, key+"="+string(raw))
	s.values[key] = string(raw)
	return nil
}

func TestUIStoreWritesBehindInOrderAndReadsItsPendingValue(t *testing.T) {
	host := &slowStorage{gate: make(chan struct{}), began: make(chan struct{}, 1), values: map[string]string{}}
	store := newUIStore(host)

	require.NoError(t, store.set("previous/w", "a"))
	select {
	case <-host.began:
	case <-time.After(testutil.Timeout(5 * time.Second)):
		require.Fail(t, "the first write did not start")
	}
	require.NoError(t, store.set("selected/w", "b"))
	require.NoError(t, store.set("previous/w", "b"))
	require.NoError(t, store.set("selected/w", "c"))

	var selected string
	found, err := store.get(t.Context(), "selected/w", &selected)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "c", selected)

	close(host.gate)
	ctx, cancel := context.WithTimeout(t.Context(), testutil.Timeout(5*time.Second))
	defer cancel()
	require.NoError(t, store.flush(ctx))
	host.mu.Lock()
	defer host.mu.Unlock()
	assert.Equal(t, map[string]string{"previous/w": `"b"`, "selected/w": `"c"`}, host.values)
	assert.Equal(t, []string{`previous/w="a"`, `selected/w="c"`, `previous/w="b"`}, host.writes)
}

func TestFolderCacheAnswersAMemberWithoutGitAndConfirmsAMissFresh(t *testing.T) {
	opens := 0
	trees := []gitrepo.Worktree{{Path: "/r", Real: "/r"}, {Path: "/r/.worktrees/a", Real: "/r/.worktrees/a"}}
	cache := folderCache{open: func(context.Context, string) (*gitrepo.Folder, error) {
		opens++
		return &gitrepo.Folder{Repo: "/r", Real: "/r", Trees: trees, Checkout: trees[0]}, nil
	}}

	assert.True(t, cache.member(t.Context(), []string{"/r"}, "/r/.worktrees/a"))
	assert.True(t, cache.member(t.Context(), []string{"/r"}, "/r/.worktrees/a"))
	assert.Equal(t, 1, opens)

	trees = append(trees, gitrepo.Worktree{Path: "/r/.worktrees/b", Real: "/r/.worktrees/b"})
	assert.True(t, cache.member(t.Context(), []string{"/r"}, "/r/.worktrees/b"))
	assert.Equal(t, 2, opens)
	assert.False(t, cache.member(t.Context(), []string{"/r"}, "/r/.worktrees/none"))
}
