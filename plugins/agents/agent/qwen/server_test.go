package qwen

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type fakeMirai struct {
	mu      sync.Mutex
	served  string
	started []string
	stopped []int
	live    map[int]bool
	next    int
}

func newFakeMirai(t *testing.T) (*fakeMirai, string) {
	f := &fakeMirai{live: map[int]bool{}, next: 100}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		served := f.served
		f.mu.Unlock()
		if served == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": served}}})
	}))
	t.Cleanup(srv.Close)
	return f, srv.URL + "/v1"
}

func (f *fakeMirai) server(idle time.Duration) *Server {
	return &Server{
		idleAfter: idle,
		start: func(_ context.Context, _, model, _, _ string) (int, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.next++
			f.live[f.next] = true
			f.started = append(f.started, model)
			v, _ := variant(model)
			f.served = "alibaba:qwen4:35b:a3b:mirai:mirai-" + v + ":2"
			return f.next, nil
		},
		alive: func(pid int) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.live[pid]
		},
		stop: func(pid int) {
			f.mu.Lock()
			defer f.mu.Unlock()
			delete(f.live, pid)
			f.stopped = append(f.stopped, pid)
			f.served = ""
		},
	}
}

func (f *fakeMirai) snapshot() ([]string, []int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.started...), append([]int(nil), f.stopped...)
}

func withMirai(t *testing.T) []string {
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "mirai"), []byte("#!/bin/sh\n"), 0o755))
	return []string{"PATH=" + bin, "HOME=" + t.TempDir()}
}

func TestServerStartsOnceAndStopsWhenIdle(t *testing.T) {
	f, url := newFakeMirai(t)
	dir := t.TempDir()
	s := f.server(50 * time.Millisecond)
	env := withMirai(t)

	one, err := s.Acquire(t.Context(), dir, url, ModelS, env)
	require.NoError(t, err)
	two, err := s.Acquire(t.Context(), dir, url, ModelS, env)
	require.NoError(t, err)
	started, _ := f.snapshot()
	assert.Equal(t, []string{ModelS}, started)
	assert.FileExists(t, filepath.Join(dir, serverFile))

	one()
	one()
	testutil.Never(t, func() bool { _, stopped := f.snapshot(); return len(stopped) > 0 }, 200*time.Millisecond)
	two()
	testutil.Eventually(t, func() bool { _, stopped := f.snapshot(); return len(stopped) == 1 }, 5*time.Second)
	assert.NoFileExists(t, filepath.Join(dir, serverFile))
}

func TestServerRunsOneModelAtATime(t *testing.T) {
	f, url := newFakeMirai(t)
	dir := t.TempDir()
	s := f.server(time.Hour)
	env := withMirai(t)

	release, err := s.Acquire(t.Context(), dir, url, ModelS, env)
	require.NoError(t, err)
	_, err = s.Acquire(t.Context(), dir, url, ModelM, env)
	require.ErrorIs(t, err, errOtherModel)

	release()
	_, err = s.Acquire(t.Context(), dir, url, ModelM, env)
	require.NoError(t, err)
	started, stopped := f.snapshot()
	assert.Equal(t, []string{ModelS, ModelM}, started)
	assert.Equal(t, []int{101}, stopped)
}

func TestServerLeavesAServerItDidNotStart(t *testing.T) {
	f, url := newFakeMirai(t)
	f.served = "alibaba:qwen4:35b:a3b:mirai:mirai-s:2"
	s := f.server(10 * time.Millisecond)

	release, err := s.Acquire(t.Context(), t.TempDir(), url, ModelS, withMirai(t))
	require.NoError(t, err)
	release()

	testutil.Never(t, func() bool { started, stopped := f.snapshot(); return len(started)+len(stopped) > 0 }, 200*time.Millisecond)
	_, err = s.Acquire(t.Context(), t.TempDir(), url, ModelM, withMirai(t))
	require.ErrorIs(t, err, errOtherModel)
}

func TestServerAdoptedAfterRestartStopsWhenIdle(t *testing.T) {
	f, url := newFakeMirai(t)
	dir := t.TempDir()
	_, err := f.server(time.Hour).Acquire(t.Context(), dir, url, ModelS, withMirai(t))
	require.NoError(t, err)

	f.server(50 * time.Millisecond).Adopt(dir)

	testutil.Eventually(t, func() bool { _, stopped := f.snapshot(); return len(stopped) == 1 }, 5*time.Second)
	assert.NoFileExists(t, filepath.Join(dir, serverFile))
}

func TestServerWithoutMiraiNamesTheInstall(t *testing.T) {
	f, url := newFakeMirai(t)

	_, err := f.server(time.Hour).Acquire(t.Context(), t.TempDir(), url, ModelS, []string{"PATH=" + t.TempDir(), "HOME=" + t.TempDir()})

	require.ErrorIs(t, err, errNoMirai)
}
