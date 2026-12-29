package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const nightEnv = "CLUBMATE_AGENTS_NIGHT_TEST=1"

var nightModes = map[string]any{"currentModeId": "auto", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Manual"}}}

func startNight(t *testing.T, env []string, steps []map[string]any, dirs ...string) *fixture {
	t.Helper()
	return startEnv(t, append(env, nightEnv), map[string]any{"modes": nightModes, "prompt": steps}, dirs...)
}

func (f *fixture) nightSession(t *testing.T, workspace, dir string) string {
	t.Helper()
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.night-spawn", map[string]any{"dir": dir, "kind": "improve"}, &out))
	require.NotEmpty(t, out.Session)
	return out.Session
}

func TestNightSessionRunsNoGitInItsSandbox(t *testing.T) {
	t.Parallel()
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "git.log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$PWD $*\" >> %q\nexec %q \"$@\"\n", calls, real)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700))
	sandbox := t.TempDir()
	git(t, sandbox, "init", "-q")
	f := startNight(t, []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, []map[string]any{
		{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Edit", "kind": "edit", "status": "completed"}},
	})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	night := f.nightSession(t, workspace, sandbox)
	f.waitStatus(t, workspace, night, "done")
	page, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.list", nil)
	require.NoError(t, err)
	page.Wait(t, func(w *testutil.ScreenWindow) bool {
		var n sdui.Node
		require.NoError(t, json.Unmarshal(w.Tree(), &n))
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), "Service")
	})

	require.NoError(t, f.run(t, workspace, "agents.export", map[string]any{"session": night, "dir": filepath.Join(t.TempDir(), "x")}, nil))
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": night}, nil))

	ordinary := f.newSession(t, workspace)
	f.prompt(t, workspace, ordinary, "control")
	f.waitStatus(t, workspace, ordinary, "done")
	var log string
	testutil.Eventually(t, func() bool {
		data, err := os.ReadFile(calls)
		log = string(data)
		return err == nil && strings.Contains(log, repo)
	}, wait)

	assert.NotContains(t, log, sandbox)
	assert.Empty(t, git(t, sandbox, "for-each-ref", "refs/clubmate"))
}
