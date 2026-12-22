package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type timesRow struct {
	ID      string `json:"id"`
	Session string `json:"s"`
	Turn    int    `json:"turn"`
}

func (f *fixture) timesRows(t *testing.T, session string) map[string]timesRow {
	t.Helper()
	days, err := filepath.Glob(filepath.Join(f.h.Dirs.PluginState("agents"), "times", "*.jsonl"))
	require.NoError(t, err)
	rows := map[string]timesRow{}
	for _, day := range days {
		raw, err := os.ReadFile(day)
		require.NoError(t, err)
		for line := range strings.Lines(string(raw)) {
			var r timesRow
			if json.Unmarshal([]byte(line), &r) == nil && r.ID != "" && r.Session == session {
				rows[r.ID] = r
			}
		}
	}
	return rows
}

func TestTimesSurviveARestartAndTheirLog(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_TIMES_AFTER=3s"}, map[string]any{"resume": true})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "one")
	f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, f.timesRows(t, session), "the plugin dies before the turn is read")

	f.restartPlugin(t, workspace)
	testutil.Eventually(t, func() bool { return len(f.timesRows(t, session)) == 1 }, wait)

	f.prompt(t, workspace, session, "two")
	f.waitStatus(t, workspace, session, "done")
	testutil.Eventually(t, func() bool { return len(f.timesRows(t, session)) == 2 }, wait)

	require.NoError(t, f.run(t, workspace, "agents.times-open", map[string]any{"session": session}, nil))
	testutil.Eventually(t, func() bool {
		return strings.Contains(f.slotTree(t, workspace, "agents.main"), "All 2 turns")
	}, wait)

	f.prompt(t, workspace, session, "three")
	f.waitRecord(t, workspace, session, "a third turn", func(r record) bool { return r.Status == "done" && r.Turns == 3 })
	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": session}, nil))
	testutil.Eventually(t, func() bool { return len(f.timesRows(t, session)) == 3 }, wait)
	assert.NoFileExists(t, filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"))
}
