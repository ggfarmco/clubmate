package uistate

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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

func TestStoreWritesBehindInOrderAndReadsItsPendingValue(t *testing.T) {
	host := &slowStorage{gate: make(chan struct{}), began: make(chan struct{}, 1), values: map[string]string{}}
	store := New(host)

	require.NoError(t, store.Set("previous/w", "a"))
	select {
	case <-host.began:
	case <-time.After(testutil.Timeout(5 * time.Second)):
		require.Fail(t, "the first write did not start")
	}
	require.NoError(t, store.Set("selected/w", "b"))
	require.NoError(t, store.Set("previous/w", "b"))
	require.NoError(t, store.Set("selected/w", "c"))

	var selected string
	found, err := store.Get(t.Context(), "selected/w", &selected)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "c", selected)

	close(host.gate)
	ctx, cancel := context.WithTimeout(t.Context(), testutil.Timeout(5*time.Second))
	defer cancel()
	require.NoError(t, store.Flush(ctx))
	host.mu.Lock()
	defer host.mu.Unlock()
	assert.Equal(t, map[string]string{"previous/w": `"b"`, "selected/w": `"c"`}, host.values)
	assert.Equal(t, []string{`previous/w="a"`, `selected/w="c"`, `previous/w="b"`}, host.writes)
}
