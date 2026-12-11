package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestDeclareRefusesOrdinarySession(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	err := f.runAs(t, workspace, session, "agents.self-declare", map[string]any{"summary": "x"}, nil)
	assert.ErrorContains(t, err, "only a night session may declare changes")
}

func TestNightCannotUndo(t *testing.T) {
	t.Parallel()
	f := startNight(t, nil, nightEcho)
	workspace := f.workspace(t, newRepo(t))
	selfRepo(t, f)
	night := f.nightSession(t, workspace, t.TempDir())
	f.waitStatus(t, workspace, night, "done")
	err := f.runAs(t, workspace, night, "agents.self-undo", map[string]any{"change": strings.Repeat("1", 40)}, nil)
	assert.ErrorContains(t, err, "a night session can't undo a change")
}

func selfRepo(t *testing.T, f *fixture) string {
	t.Helper()
	dir := filepath.Join(f.h.Dirs.PluginState("agents"), "self")
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, ".git", "refs", "heads", "main"))
		return err == nil
	}, 5*time.Second)
	return dir
}

func (f *fixture) selfEvent(t *testing.T, action string, value any) {
	t.Helper()
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": "", "slot": "agents.settings", "nodeId": action, "action": action, "value": value}, nil))
}
