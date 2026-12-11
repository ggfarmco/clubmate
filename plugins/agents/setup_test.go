package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestParseLoginKnowsOnlyAnAnswer(t *testing.T) {
	t.Parallel()
	for out, want := range map[string][2]bool{
		`{"loggedIn": true}`:  {true, true},
		`{"loggedIn": false}`: {false, true},
		`{"authMethod": "x"}`: {false, false},
		`error: unknown`:      {false, false},
	} {
		in, known := parseLogin([]byte(out))
		assert.Equal(t, want, [2]bool{in, known}, out)
	}
}

func TestInstallBackoffWaitsLongerAfterEachFailure(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), retryFile)
	fail := true
	var banners []bool
	install := func(_ context.Context, _ string, banner bool) (string, error) {
		banners = append(banners, banner)
		if fail {
			return "", errors.New("npm")
		}
		return "/acp/index.js", nil
	}
	restart := func() func(context.Context, string) (string, error) {
		return installBackoff{path: path, now: func() time.Time { return now }}.guard(install)
	}

	_, err := restart()(t.Context(), "node")
	require.Error(t, err)
	_, err = restart()(t.Context(), "node")
	require.ErrorIs(t, err, errInstallWait)
	now = now.Add(retryFirst)
	_, err = restart()(t.Context(), "node")
	require.Error(t, err)
	now = now.Add(retryFirst)
	_, err = restart()(t.Context(), "node")
	require.ErrorIs(t, err, errInstallWait)
	now = now.Add(3 * retryFirst)
	fail = false
	script, err := restart()(t.Context(), "node")
	require.NoError(t, err)
	assert.Equal(t, "/acp/index.js", script)
	assert.NoFileExists(t, path)
	assert.Equal(t, []bool{true, false, false}, banners)
}

func TestSetupFixEventRefusesAgents(t *testing.T) {
	t.Parallel()
	loaded := make(chan struct{})
	close(loaded)
	a := &app{registry: newRegistry(), uiState: newUIState(), loaded: loaded}
	_, err := a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: "ws", Slot: mainSlot, NodeID: "main/setup-fix", Action: actSetupFix, Agent: true})
	assert.ErrorIs(t, err, errUserAction)
}

func TestLoginStatusCancelKillsTheWholeProcessGroup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	node := filepath.Join(dir, "node")
	require.NoError(t, os.WriteFile(node, []byte("#!/bin/sh\nsleep 300 &\necho $! > '"+pidFile+"'\nwait\n"), 0o700))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		loginStatus(ctx, node, "index.js")
	}()
	var child int
	testutil.Eventually(t, func() bool {
		raw, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(raw), "\n") {
			return false
		}
		child, err = strconv.Atoi(strings.TrimSpace(string(raw)))
		return err == nil
	}, 10*time.Second)
	cancel()
	testutil.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 10*time.Second)
	testutil.Eventually(t, func() bool { return syscall.Kill(child, 0) != nil }, 10*time.Second)
}
